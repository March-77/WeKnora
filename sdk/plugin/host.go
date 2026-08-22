package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

var (
	// ErrEnvelopeClosed indicates that an operation was attempted after Close.
	ErrEnvelopeClosed = errors.New("plugin config envelope is closed")
	// ErrSecretNotDeclared indicates that the call did not contain a reference
	// with the requested name.
	ErrSecretNotDeclared = errors.New("secret is not declared for this call")
	// ErrSecretResolution intentionally hides host RPC details, which are not a
	// safe error surface for opaque handles or secret material.
	ErrSecretResolution = errors.New("host could not resolve secret")
)

// HostOption configures DialHost.
type HostOption func(*hostConfig) error

type hostConfig struct {
	socketPath string
	instanceID string
}

// WithHostSocket overrides HostSocketEnv. path may be an absolute path or a
// unix:/// URL.
func WithHostSocket(path string) HostOption {
	return func(cfg *hostConfig) error {
		parsed, err := parseUnixSocketPath(path, "host socket")
		if err != nil {
			return err
		}
		cfg.socketPath = parsed
		return nil
	}
}

// WithPluginInstanceID overrides PluginInstanceIDEnv for local development
// and tests.
func WithPluginInstanceID(instanceID string) HostOption {
	return func(cfg *hostConfig) error {
		if err := validateIdentifier(instanceID, "plugin instance ID"); err != nil {
			return err
		}
		cfg.instanceID = instanceID
		return nil
	}
}

// HostClient is a connection to the per-instance HostService. It is safe for
// concurrent use.
type HostClient struct {
	mu         sync.RWMutex
	conn       *grpc.ClientConn
	client     pluginv1.HostServiceClient
	instanceID string
	closed     bool
}

// DialHost connects to HostService using HostSocketEnv and binds all future
// calls to PluginInstanceIDEnv. Both values are strictly validated before any
// connection is attempted.
func DialHost(ctx context.Context, opts ...HostOption) (*HostClient, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cfg := hostConfig{}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.socketPath == "" {
		path, err := parseUnixSocketPath(os.Getenv(HostSocketEnv), HostSocketEnv)
		if err != nil {
			return nil, err
		}
		cfg.socketPath = path
	}
	if cfg.instanceID == "" {
		cfg.instanceID = os.Getenv(PluginInstanceIDEnv)
		if err := validateIdentifier(cfg.instanceID, PluginInstanceIDEnv); err != nil {
			return nil, err
		}
	}

	dialer := func(ctx context.Context, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", cfg.socketPath)
	}
	conn, err := grpc.DialContext(
		ctx,
		"passthrough:///weknora-host",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(dialer),
		grpc.WithBlock(),
	)
	if err != nil {
		return nil, fmt.Errorf("connect to host service: %w", err)
	}
	return &HostClient{
		conn:       conn,
		client:     pluginv1.NewHostServiceClient(conn),
		instanceID: cfg.instanceID,
	}, nil
}

// NewEnvelope constructs a call-scoped, non-sensitive configuration view.
// refs remain opaque and are usable only through Secret. The caller must Close
// the envelope as soon as the plugin RPC completes.
func (c *HostClient) NewEnvelope(configJSON []byte, callID string, refs []*pluginv1.SecretReference) (*ConfigEnvelope, error) {
	if err := validateIdentifier(callID, "call ID"); err != nil {
		return nil, err
	}
	if len(configJSON) == 0 || !json.Valid(configJSON) {
		return nil, errors.New("datasource config must be valid JSON")
	}
	c.mu.RLock()
	closed := c.closed
	instanceID := c.instanceID
	client := c.client
	c.mu.RUnlock()
	if closed {
		return nil, errors.New("host client is closed")
	}

	handles := make(map[string][]byte, len(refs))
	for _, ref := range refs {
		if ref == nil {
			zeroHandleMap(handles)
			return nil, errors.New("secret reference is nil")
		}
		if err := validateSecretName(ref.GetName()); err != nil {
			zeroHandleMap(handles)
			return nil, err
		}
		if ref.GetHandle() == "" || len(ref.GetHandle()) > 4096 {
			zeroHandleMap(handles)
			return nil, errors.New("secret reference has an invalid opaque handle")
		}
		if _, exists := handles[ref.GetName()]; exists {
			zeroHandleMap(handles)
			return nil, fmt.Errorf("secret reference %q is duplicated", ref.GetName())
		}
		handles[ref.GetName()] = []byte(ref.GetHandle())
	}

	return &ConfigEnvelope{
		client:     client,
		instanceID: instanceID,
		callID:     callID,
		configJSON: append([]byte(nil), configJSON...),
		handles:    handles,
		cache:      make(map[string][]byte, len(handles)),
	}, nil
}

// Close closes the transport. Existing envelopes retain their call-scoped
// client reference but should also be closed by their owners.
func (c *HostClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.conn.Close()
}

// String deliberately omits the socket path and instance identifier.
func (c *HostClient) String() string { return "HostClient{transport=unix}" }

// ConfigEnvelope binds non-sensitive datasource configuration and opaque
// secret references to exactly one host-issued call ID.
type ConfigEnvelope struct {
	mu         sync.Mutex
	client     pluginv1.HostServiceClient
	instanceID string
	callID     string
	configJSON []byte
	handles    map[string][]byte
	cache      map[string][]byte
	closed     bool
}

// ConfigJSON returns an isolated copy of the non-sensitive datasource config.
func (e *ConfigEnvelope) ConfigJSON() []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	return append([]byte(nil), e.configJSON...)
}

// DecodeConfig decodes the non-sensitive datasource config into dst.
func (e *ConfigEnvelope) DecodeConfig(dst any) error {
	if dst == nil {
		return errors.New("config destination is required")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return ErrEnvelopeClosed
	}
	if err := json.Unmarshal(e.configJSON, dst); err != nil {
		return errors.New("decode datasource config")
	}
	return nil
}

// Secret resolves a named reference at most once within this envelope. It
// returns a defensive copy; callers should overwrite that copy immediately
// after use. Host RPC errors are intentionally redacted.
func (e *ConfigEnvelope) Secret(ctx context.Context, name string) ([]byte, error) {
	if err := validateSecretName(name); err != nil {
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, ErrEnvelopeClosed
	}
	if value, ok := e.cache[name]; ok {
		return append([]byte(nil), value...), nil
	}
	handle, ok := e.handles[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrSecretNotDeclared, name)
	}
	response, err := e.client.ResolveSecret(ctx, &pluginv1.ResolveSecretRequest{
		InstanceId: e.instanceID,
		CallId:     e.callID,
		Handle:     string(handle),
	})
	if err != nil || response == nil {
		return nil, fmt.Errorf("resolve secret %q: %w", name, ErrSecretResolution)
	}
	value := append([]byte(nil), response.GetValue()...)
	zero(response.Value)
	e.cache[name] = value
	return append([]byte(nil), value...), nil
}

// Close overwrites envelope-owned config, handles, and cached secret bytes.
// It is idempotent.
func (e *ConfigEnvelope) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return
	}
	zero(e.configJSON)
	zeroHandleMap(e.handles)
	zeroHandleMap(e.cache)
	e.configJSON = nil
	e.handles = nil
	e.cache = nil
	e.closed = true
}

// String reports only lifecycle state and counts; it never includes config,
// call IDs, secret names, handles, or values.
func (e *ConfigEnvelope) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return fmt.Sprintf("ConfigEnvelope{closed=%t,secrets=%d}", e.closed, len(e.handles))
}

func zero(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

func zeroHandleMap(values map[string][]byte) {
	for _, value := range values {
		zero(value)
	}
}
