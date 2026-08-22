package githubplugin

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
	"google.golang.org/grpc"
)

//go:embed config.schema.json
var configSchemaJSON []byte

var githubNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

type Settings struct {
	Owner      string `json:"owner"`
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
}

func (s Settings) normalizedRef() string {
	if strings.TrimSpace(s.Ref) == "" {
		return "HEAD"
	}
	return strings.TrimSpace(s.Ref)
}

type datasourceConfig struct {
	Type        string   `json:"type"`
	ResourceIDs []string `json:"resource_ids"`
	Settings    Settings `json:"settings"`
}

func (c datasourceConfig) validate() error {
	if c.Type != "github_plugin" {
		return errors.New("type must be github_plugin")
	}
	if !githubNamePattern.MatchString(c.Settings.Owner) {
		return errors.New("settings.owner is invalid")
	}
	if !githubNamePattern.MatchString(c.Settings.Repository) {
		return errors.New("settings.repository is invalid")
	}
	if ref := c.Settings.normalizedRef(); len(ref) > 255 || strings.ContainsAny(ref, "\x00\r\n") {
		return errors.New("settings.ref is invalid")
	}
	return nil
}

type Envelope interface {
	DecodeConfig(any) error
	Secret(context.Context, string) ([]byte, error)
	Close()
}

type EnvelopeFactory func(configJSON []byte, callID string, refs []*pluginv1.SecretReference) (Envelope, error)

type ServiceOption func(*serviceOptions) error

type serviceOptions struct {
	apiBaseURL      string
	httpClient      *http.Client
	envelopeFactory EnvelopeFactory
}

func WithAPIBaseURL(rawURL string) ServiceOption {
	return func(options *serviceOptions) error {
		options.apiBaseURL = rawURL
		return nil
	}
}

func WithHTTPClient(client *http.Client) ServiceOption {
	return func(options *serviceOptions) error {
		if client == nil {
			return errors.New("HTTP client is required")
		}
		options.httpClient = client
		return nil
	}
}

func WithEnvelopeFactory(factory EnvelopeFactory) ServiceOption {
	return func(options *serviceOptions) error {
		if factory == nil {
			return errors.New("envelope factory is required")
		}
		options.envelopeFactory = factory
		return nil
	}
}

type Service struct {
	pluginv1.UnimplementedPluginServiceServer

	api       *githubAPI
	envelopes EnvelopeFactory

	mu      sync.RWMutex
	running bool

	syncsTotal       atomic.Uint64
	syncsFailed      atomic.Uint64
	itemsEmitted     atomic.Uint64
	lastSyncDuration atomic.Int64
}

func NewService(host *pluginsdk.HostClient, opts ...ServiceOption) (*Service, error) {
	options := serviceOptions{}
	for _, option := range opts {
		if option != nil {
			if err := option(&options); err != nil {
				return nil, err
			}
		}
	}
	if options.envelopeFactory == nil {
		if host == nil {
			return nil, errors.New("HostService client or envelope factory is required")
		}
		options.envelopeFactory = func(
			configJSON []byte, callID string, refs []*pluginv1.SecretReference,
		) (Envelope, error) {
			return host.NewEnvelope(configJSON, callID, refs)
		}
	}
	api, err := newGitHubAPI(options.apiBaseURL, options.httpClient)
	if err != nil {
		return nil, err
	}
	return &Service{api: api, envelopes: options.envelopeFactory}, nil
}

func (*Service) GetInfo(context.Context, *pluginv1.Empty) (*pluginv1.PluginInfo, error) {
	return &pluginv1.PluginInfo{
		ApiVersion: "weknora.io/plugin/v1alpha1", Id: "io.weknora.github",
		Name: "GitHub Repository", Version: "1.0.0", Kind: "DatasourcePlugin",
		ConnectorType: "github_plugin", Capabilities: []string{"deletion_sync", "incremental"},
		ConfigSchemaJson: append([]byte(nil), configSchemaJSON...),
	}, nil
}

func (s *Service) ValidateConfig(
	ctx context.Context, request *pluginv1.ValidateConfigRequest,
) (*pluginv1.ValidateConfigResponse, error) {
	config, token, closeCall, err := s.openCall(ctx, request.GetConfigJson(), request.GetCallId(), request.GetSecrets())
	if closeCall != nil {
		defer closeCall()
	}
	if err != nil {
		return &pluginv1.ValidateConfigResponse{Violations: []*pluginv1.FieldViolation{{
			Field: "config", Description: safeValidationMessage(err),
		}}}, nil
	}
	if err := s.api.checkRepository(ctx, config, token); err != nil {
		return &pluginv1.ValidateConfigResponse{Violations: []*pluginv1.FieldViolation{{
			Field: "settings.repository", Description: "repository is not reachable with the supplied credential",
		}}}, nil
	}
	return &pluginv1.ValidateConfigResponse{Valid: true}, nil
}

func (s *Service) Start(_ context.Context, request *pluginv1.StartRequest) (*pluginv1.LifecycleResponse, error) {
	if request.GetInstanceId() == "" || request.GetStateDirectory() != "/workspace/state" || !json.Valid(defaultJSON(request.GetConfigJson())) {
		return nil, errors.New("invalid runtime start request")
	}
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	return &pluginv1.LifecycleResponse{State: "running"}, nil
}

func (s *Service) Stop(context.Context, *pluginv1.StopRequest) (*pluginv1.LifecycleResponse, error) {
	s.mu.Lock()
	s.running = false
	s.mu.Unlock()
	return &pluginv1.LifecycleResponse{State: "stopped"}, nil
}

func (s *Service) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	s.mu.RLock()
	running := s.running
	s.mu.RUnlock()
	state, message := "unhealthy", "plugin is stopped"
	if running {
		state, message = "healthy", "ready"
	}
	return &pluginv1.HealthResponse{State: state, Message: message, CheckedAtUnixMs: time.Now().UnixMilli()}, nil
}

func (s *Service) ListResources(
	ctx context.Context, request *pluginv1.ListResourcesRequest,
) (*pluginv1.ListResourcesResponse, error) {
	config, token, closeCall, err := s.openCall(ctx, request.GetConfigJson(), request.GetCallId(), request.GetSecrets())
	if closeCall != nil {
		defer closeCall()
	}
	if err != nil {
		return nil, err
	}
	if request.GetParentId() != "" {
		return &pluginv1.ListResourcesResponse{}, nil
	}
	if err := s.api.checkRepository(ctx, config, token); err != nil {
		return nil, err
	}
	fullName := config.Settings.Owner + "/" + config.Settings.Repository
	return &pluginv1.ListResourcesResponse{Resources: []*pluginv1.Resource{{
		ExternalId: fullName, Name: fullName, Type: "repository",
		Url: "https://github.com/" + fullName, HasChildren: false,
		Metadata: map[string]string{"ref": config.Settings.normalizedRef()},
	}}}, nil
}

func (*Service) ResolveResourceAncestors(
	context.Context, *pluginv1.ResolveResourceAncestorsRequest,
) (*pluginv1.ResolveResourceAncestorsResponse, error) {
	return &pluginv1.ResolveResourceAncestorsResponse{}, nil
}

func (s *Service) FullSync(
	request *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent],
) error {
	return s.sync(request, stream, true)
}

func (s *Service) IncrementalSync(
	request *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent],
) error {
	return s.sync(request, stream, false)
}

func (s *Service) sync(
	request *pluginv1.SyncRequest,
	stream grpc.ServerStreamingServer[pluginv1.SyncEvent],
	full bool,
) (resultErr error) {
	started := time.Now()
	s.syncsTotal.Add(1)
	defer func() {
		s.lastSyncDuration.Store(time.Since(started).Milliseconds())
		if resultErr != nil {
			s.syncsFailed.Add(1)
		}
	}()
	ctx := stream.Context()
	config, token, closeCall, err := s.openCall(ctx, request.GetConfigJson(), request.GetCallId(), request.GetSecrets())
	if closeCall != nil {
		defer closeCall()
	}
	if err != nil {
		return err
	}
	cursor, err := decodeCursor(request.GetCursorJson(), config)
	if err != nil {
		return err
	}
	if full {
		cursor = nil
	}
	emitter, err := pluginsdk.NewSyncEmitter(stream)
	if err != nil {
		return err
	}
	count, err := s.syncRepository(ctx, config, token, cursor, emitter)
	if err != nil {
		return err
	}
	s.itemsEmitted.Add(uint64(count))
	return nil
}

func (s *Service) GetMetrics(context.Context, *pluginv1.Empty) (*pluginv1.MetricsResponse, error) {
	return &pluginv1.MetricsResponse{
		SyncsTotal: s.syncsTotal.Load(), SyncsFailed: s.syncsFailed.Load(),
		ItemsEmitted: s.itemsEmitted.Load(), LastSyncDurationMs: s.lastSyncDuration.Load(),
	}, nil
}

func (s *Service) openCall(
	ctx context.Context, configJSON []byte, callID string, references []*pluginv1.SecretReference,
) (datasourceConfig, []byte, func(), error) {
	if s.envelopes == nil {
		return datasourceConfig{}, nil, nil, errors.New("HostService envelope factory is unavailable")
	}
	envelope, err := s.envelopes(configJSON, callID, references)
	if err != nil {
		return datasourceConfig{}, nil, nil, err
	}
	closeCall := func() { envelope.Close() }
	var config datasourceConfig
	if err := envelope.DecodeConfig(&config); err != nil {
		return datasourceConfig{}, nil, closeCall, err
	}
	if err := config.validate(); err != nil {
		return datasourceConfig{}, nil, closeCall, err
	}
	token, err := envelope.Secret(ctx, "token")
	if err != nil || len(token) == 0 {
		return datasourceConfig{}, nil, closeCall, errors.New("credentials.token is required")
	}
	return config, token, func() {
		zero(token)
		envelope.Close()
	}, nil
}

func safeValidationMessage(err error) string {
	if err == nil {
		return "invalid configuration"
	}
	message := err.Error()
	for _, safePrefix := range []string{"type ", "settings.", "credentials."} {
		if strings.HasPrefix(message, safePrefix) {
			return message
		}
	}
	return "invalid configuration or credential"
}

func defaultJSON(value []byte) []byte {
	if len(value) == 0 {
		return []byte("{}")
	}
	return value
}

func zero(value []byte) {
	for index := range value {
		value[index] = 0
	}
}

func (s *Service) String() string {
	return fmt.Sprintf("GitHubPlugin{syncs=%d,failed=%d}", s.syncsTotal.Load(), s.syncsFailed.Load())
}
