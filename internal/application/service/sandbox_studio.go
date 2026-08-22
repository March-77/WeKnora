package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/artifact"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	defaultStudioMaxConcurrentTerminals = 2
	defaultStudioIdleTimeout            = 10 * time.Minute
	defaultStudioMaxRuntime             = 60 * time.Minute
	defaultStudioReconnectLease         = 60 * time.Second
	defaultStudioSignalGrace            = 2 * time.Second
	defaultStudioMaxFileSize            = int64(50 << 20)
	defaultStudioMaxWorkspaceSize       = int64(200 << 20)
	defaultStudioMaxFiles               = 200
	defaultStudioRingBytes              = 1 << 20
)

var (
	ErrSandboxStudioDisabled             = errors.New("sandbox studio: disabled for this session")
	ErrSandboxStudioTerminalUnsupported  = errors.New("sandbox studio: terminal capability unavailable")
	ErrSandboxStudioWorkspaceUnsupported = errors.New("sandbox studio: workspace capability unavailable")
	ErrSandboxStudioQuotaExceeded        = errors.New("sandbox studio: workspace quota exceeded")
	ErrSandboxStudioFileTypeDenied       = errors.New("sandbox studio: file type denied")
	ErrSandboxStudioIdentityMissing      = errors.New("sandbox studio: authenticated identity missing")
)

// SandboxStudioLimits is returned to the UI and also enforced by the service.
// Values are deliberately bounded defaults; tenant JSON configuration may
// tighten them but never disables the server's absolute guards.
type SandboxStudioLimits struct {
	MaxConcurrentTerminals int           `json:"max_concurrent_terminals"`
	IdleTimeout            time.Duration `json:"-"`
	IdleTimeoutSeconds     int64         `json:"idle_timeout_seconds"`
	MaxRuntime             time.Duration `json:"-"`
	MaxRuntimeSeconds      int64         `json:"max_runtime_seconds"`
	ReconnectLease         time.Duration `json:"-"`
	ReconnectLeaseSeconds  int64         `json:"reconnect_lease_seconds"`
	SignalGrace            time.Duration `json:"-"`
	MaxFileSizeBytes       int64         `json:"max_file_size_bytes"`
	MaxWorkspaceBytes      int64         `json:"max_workspace_bytes"`
	MaxFiles               int           `json:"max_files"`
	OutputRingBytes        int           `json:"output_ring_bytes"`
	MaxCPUTimeMillis       int64         `json:"max_cpu_time_millis"`
	MaxMemoryBytes         int64         `json:"max_memory_bytes"`
	MaxDiskBytes           int64         `json:"max_disk_bytes"`
	AllowedExtensions      []string      `json:"allowed_extensions"`
}

func DefaultSandboxStudioLimits() SandboxStudioLimits {
	limits := SandboxStudioLimits{
		MaxConcurrentTerminals: defaultStudioMaxConcurrentTerminals,
		IdleTimeout:            defaultStudioIdleTimeout,
		MaxRuntime:             defaultStudioMaxRuntime,
		ReconnectLease:         defaultStudioReconnectLease,
		SignalGrace:            defaultStudioSignalGrace,
		MaxFileSizeBytes:       defaultStudioMaxFileSize,
		MaxWorkspaceBytes:      defaultStudioMaxWorkspaceSize,
		MaxFiles:               defaultStudioMaxFiles,
		OutputRingBytes:        defaultStudioRingBytes,
		MaxCPUTimeMillis:       types.DefaultSandboxStudioMaxCPUTimeMillis,
		MaxMemoryBytes:         types.DefaultSandboxStudioMaxMemoryBytes,
		MaxDiskBytes:           types.DefaultSandboxStudioMaxDiskBytes,
		AllowedExtensions: []string{
			".csv", ".gif", ".htm", ".html", ".jpeg", ".jpg", ".json",
			".md", ".pdf", ".png", ".ppt", ".pptx", ".svg", ".txt",
			".xls", ".xlsx", ".yaml", ".yml", ".zip",
		},
	}
	limits.normalize()
	return limits
}

func (l *SandboxStudioLimits) normalize() {
	if l.MaxConcurrentTerminals <= 0 || l.MaxConcurrentTerminals > 16 {
		l.MaxConcurrentTerminals = defaultStudioMaxConcurrentTerminals
	}
	if l.IdleTimeout <= 0 || l.IdleTimeout > 24*time.Hour {
		l.IdleTimeout = defaultStudioIdleTimeout
	}
	if l.MaxRuntime <= 0 || l.MaxRuntime > 24*time.Hour {
		l.MaxRuntime = defaultStudioMaxRuntime
	}
	if l.ReconnectLease <= 0 || l.ReconnectLease > 10*time.Minute {
		l.ReconnectLease = defaultStudioReconnectLease
	}
	if l.SignalGrace <= 0 || l.SignalGrace > 30*time.Second {
		l.SignalGrace = defaultStudioSignalGrace
	}
	if l.MaxFileSizeBytes <= 0 || l.MaxFileSizeBytes > 1<<30 {
		l.MaxFileSizeBytes = defaultStudioMaxFileSize
	}
	if l.MaxWorkspaceBytes <= 0 || l.MaxWorkspaceBytes > 10<<30 {
		l.MaxWorkspaceBytes = defaultStudioMaxWorkspaceSize
	}
	if l.MaxWorkspaceBytes < l.MaxFileSizeBytes {
		l.MaxWorkspaceBytes = l.MaxFileSizeBytes
	}
	if l.MaxFiles <= 0 || l.MaxFiles > 100_000 {
		l.MaxFiles = defaultStudioMaxFiles
	}
	if l.OutputRingBytes < 64<<10 || l.OutputRingBytes > 16<<20 {
		l.OutputRingBytes = defaultStudioRingBytes
	}
	if l.MaxCPUTimeMillis < 1000 || l.MaxCPUTimeMillis > 24*60*60*1000 {
		l.MaxCPUTimeMillis = types.DefaultSandboxStudioMaxCPUTimeMillis
	}
	if l.MaxMemoryBytes < 64<<20 || l.MaxMemoryBytes > 64<<30 {
		l.MaxMemoryBytes = types.DefaultSandboxStudioMaxMemoryBytes
	}
	if l.MaxDiskBytes < 1<<20 || l.MaxDiskBytes > 10<<30 {
		l.MaxDiskBytes = types.DefaultSandboxStudioMaxDiskBytes
	}
	allowed := make([]string, 0, len(l.AllowedExtensions))
	seen := make(map[string]struct{}, len(l.AllowedExtensions))
	for _, ext := range l.AllowedExtensions {
		ext = strings.ToLower(strings.TrimSpace(ext))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if strings.ContainsAny(ext, "/\\\x00") {
			continue
		}
		if _, ok := seen[ext]; ok {
			continue
		}
		seen[ext] = struct{}{}
		allowed = append(allowed, ext)
	}
	if len(allowed) == 0 {
		allowed = DefaultSandboxStudioLimits().AllowedExtensions
	}
	sort.Strings(allowed)
	l.AllowedExtensions = allowed
	l.IdleTimeoutSeconds = int64(l.IdleTimeout / time.Second)
	l.MaxRuntimeSeconds = int64(l.MaxRuntime / time.Second)
	l.ReconnectLeaseSeconds = int64(l.ReconnectLease / time.Second)
}

type sandboxStudioSessionReader interface {
	GetOwnedSession(context.Context, string) (*types.Session, error)
}

type sandboxStudioAgentReader interface {
	GetAgentByID(context.Context, string) (*types.CustomAgent, error)
}

type sandboxStudioConfigCatalog interface {
	List(context.Context, uint64) ([]*types.TenantSandboxConfigEntity, error)
}

type SandboxStudioServiceDeps struct {
	Sessions      sandboxStudioSessionReader
	Agents        sandboxStudioAgentReader
	Resolver      sandbox.TenantSandboxResolver
	ConfigLoader  sandbox.TenantSandboxConfigLoader
	ConfigCatalog sandboxStudioConfigCatalog
	Fallback      sandbox.Manager
	Pinner        *SessionSandboxPinner
	Policy        WorkspaceSandboxPolicy
	Audit         interfaces.AuditLogService
	Tickets       *SandboxStudioTicketStore
	ExecutionHub  *sandbox.ExecutionHub
	Limits        SandboxStudioLimits
}

type SandboxStudioService struct {
	sessions      sandboxStudioSessionReader
	agents        sandboxStudioAgentReader
	resolver      sandbox.TenantSandboxResolver
	configLoader  sandbox.TenantSandboxConfigLoader
	configCatalog sandboxStudioConfigCatalog
	fallback      sandbox.Manager
	pinner        *SessionSandboxPinner
	policy        WorkspaceSandboxPolicy
	audit         interfaces.AuditLogService
	tickets       *SandboxStudioTicketStore
	executionHub  *sandbox.ExecutionHub
	limits        SandboxStudioLimits
	terminals     *sandboxStudioTerminalRegistry
}

func NewSandboxStudioService(deps SandboxStudioServiceDeps) *SandboxStudioService {
	limits := deps.Limits
	if limits.MaxConcurrentTerminals == 0 {
		limits = DefaultSandboxStudioLimits()
	} else {
		limits.normalize()
	}
	tickets := deps.Tickets
	if tickets == nil {
		tickets = NewSandboxStudioTicketStore()
	}
	svc := &SandboxStudioService{
		sessions: deps.Sessions, agents: deps.Agents, resolver: deps.Resolver,
		configLoader: deps.ConfigLoader, configCatalog: deps.ConfigCatalog,
		fallback: deps.Fallback, pinner: deps.Pinner, policy: deps.Policy,
		audit: deps.Audit, tickets: tickets, executionHub: deps.ExecutionHub,
		limits: limits,
	}
	svc.terminals = newSandboxStudioTerminalRegistry(svc, limits)
	return svc
}

type SandboxStudioCapabilities struct {
	Enabled      bool                         `json:"enabled"`
	Backend      sandbox.SandboxType          `json:"backend,omitempty"`
	ConfigID     string                       `json:"sandbox_config_id,omitempty"`
	Terminal     bool                         `json:"terminal"`
	Workspace    bool                         `json:"workspace"`
	Reconnect    bool                         `json:"reconnect"`
	Artifacts    bool                         `json:"artifacts"`
	PreviewKinds []string                     `json:"preview_kinds"`
	Limits       SandboxStudioLimits          `json:"limits"`
	OutputRoot   string                       `json:"output_root"`
	Backends     []SandboxStudioBackendOption `json:"backends"`
}

type SandboxStudioBackendOption struct {
	ID        string              `json:"id"`
	Name      string              `json:"name"`
	Type      sandbox.SandboxType `json:"type"`
	Available bool                `json:"available"`
	Reason    string              `json:"reason,omitempty"`
}

type SandboxStudioTicketRequest struct {
	SandboxConfigID string `json:"sandbox_config_id,omitempty"`
	TerminalID      string `json:"terminal_id,omitempty"`
	Origin          string `json:"-"`
}

type SandboxStudioTicketResult struct {
	Ticket       string                    `json:"ticket"`
	ExpiresAt    time.Time                 `json:"expires_at"`
	Capabilities SandboxStudioCapabilities `json:"capabilities"`
}

type sandboxStudioResolved struct {
	session   *types.Session
	configID  string
	manager   sandbox.Manager
	terminal  sandbox.SessionTerminalManager
	workspace sandbox.StudioWorkspaceStore
	resource  sandbox.SessionResourceMonitor
	limits    SandboxStudioLimits
}

func (s *SandboxStudioService) Capabilities(
	ctx context.Context, sessionID, requestedConfigID string,
) (SandboxStudioCapabilities, error) {
	resolved, err := s.resolve(ctx, sessionID, requestedConfigID, false)
	backends, listErr := s.listStudioBackends(ctx)
	if listErr != nil && err == nil {
		return SandboxStudioCapabilities{}, listErr
	}
	if err != nil {
		if errors.Is(err, ErrSandboxStudioDisabled) {
			return SandboxStudioCapabilities{
				Enabled: false, ConfigID: resolved.configID, Limits: resolved.limits,
				OutputRoot: sandbox.SessionOutputRoot, Backends: backends,
			}, nil
		}
		return SandboxStudioCapabilities{}, err
	}
	caps := s.capabilitiesFor(resolved)
	caps.Backends = backends
	return caps, nil
}

func (s *SandboxStudioService) listStudioBackends(ctx context.Context) ([]SandboxStudioBackendOption, error) {
	if s == nil || s.configCatalog == nil {
		return nil, nil
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return nil, ErrSandboxStudioIdentityMissing
	}
	entities, err := s.configCatalog.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	options := make([]SandboxStudioBackendOption, 0, len(entities))
	for _, entity := range entities {
		if entity == nil || entity.Config == nil || entity.Config.Studio == nil || !entity.Config.Studio.Enabled {
			continue
		}
		backend, parseErr := sandbox.ParseSandboxType(entity.SandboxType)
		if parseErr != nil || (backend != sandbox.SandboxTypeCube && backend != sandbox.SandboxTypeE2B) {
			continue
		}
		option := SandboxStudioBackendOption{
			ID: entity.ID, Name: entity.Name, Type: backend, Available: true,
		}
		if entity.IsCordoned(now, types.SandboxCordonLease) {
			option.Available = false
			option.Reason = "configuration is being updated"
		}
		options = append(options, option)
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].Name == options[j].Name {
			return options[i].ID < options[j].ID
		}
		return options[i].Name < options[j].Name
	})
	return options, nil
}

func (s *SandboxStudioService) IssueTicket(
	ctx context.Context, sessionID string, req SandboxStudioTicketRequest,
) (SandboxStudioTicketResult, error) {
	resolved, err := s.resolve(ctx, sessionID, req.SandboxConfigID, true)
	if err != nil {
		return SandboxStudioTicketResult{}, err
	}
	tenantID, userID, role, principal, err := sandboxStudioIdentity(ctx)
	if err != nil {
		return SandboxStudioTicketResult{}, err
	}
	if resolved.session.TenantID != tenantID {
		return SandboxStudioTicketResult{}, ErrSandboxStudioIdentityMissing
	}
	token, issued, err := s.tickets.Issue(SandboxStudioTicket{
		TenantID: tenantID, UserID: userID, Role: role, Principal: principal,
		SessionID: sessionID, TerminalID: strings.TrimSpace(req.TerminalID), Origin: req.Origin,
	})
	if err != nil {
		return SandboxStudioTicketResult{}, err
	}
	return SandboxStudioTicketResult{
		Ticket: token, ExpiresAt: issued.ExpiresAt,
		Capabilities: s.capabilitiesFor(resolved),
	}, nil
}

func (s *SandboxStudioService) ConsumeTicket(token, origin string) (SandboxStudioTicket, error) {
	return s.tickets.Consume(token, origin)
}

func (s *SandboxStudioService) capabilitiesFor(r sandboxStudioResolved) SandboxStudioCapabilities {
	c := SandboxStudioCapabilities{
		Enabled: true, Backend: r.manager.GetType(), ConfigID: r.configID,
		Terminal: r.terminal != nil, Workspace: r.workspace != nil,
		Reconnect: r.terminal != nil, Artifacts: r.workspace != nil,
		PreviewKinds: []string{"pptx", "xlsx", "html"},
		Limits:       r.limits, OutputRoot: sandbox.SessionOutputRoot,
	}
	return c
}

func (s *SandboxStudioService) resolve(
	ctx context.Context, sessionID, requestedConfigID string, pin bool,
) (sandboxStudioResolved, error) {
	result := sandboxStudioResolved{limits: s.limits}
	if s == nil || s.sessions == nil {
		return result, ErrSandboxStudioDisabled
	}
	sessionID = strings.TrimSpace(sessionID)
	owned, err := s.sessions.GetOwnedSession(ctx, sessionID)
	if err != nil {
		return result, err
	}
	result.session = owned
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 || owned == nil || owned.TenantID != tenantID {
		return result, ErrSandboxStudioIdentityMissing
	}

	configID, err := s.sessionConfigID(ctx, owned, requestedConfigID)
	if err != nil {
		return result, err
	}
	result.configID = configID
	if configID == "" || configID == types.SandboxConfigIDGlobalDefault {
		return result, ErrSandboxStudioDisabled
	}
	if s.configLoader != nil {
		loaded, loadErr := s.configLoader.Load(ctx, tenantID, configID)
		if loadErr != nil {
			return result, loadErr
		}
		if !loaded.Found || loaded.Config == nil {
			return result, sandbox.ErrSandboxConfigNotFound
		}
		studioConfig := types.EffectiveSandboxStudioConfig(loaded.Config.Studio)
		if validateErr := studioConfig.Validate(); validateErr != nil {
			return result, validateErr
		}
		result.limits = sandboxStudioLimitsFromConfig(studioConfig)
		if !studioConfig.Enabled {
			return result, ErrSandboxStudioDisabled
		}
	}

	var mgr sandbox.Manager
	if pin {
		mgr, result.configID, err = resolveSandboxForExecution(
			ctx, s.resolver, s.fallback, s.pinner,
			tenantID, sessionID, configID, s.policy,
		)
	} else {
		mgr, err = resolveTenantSandboxForConfig(
			ctx, s.resolver, s.fallback, tenantID, configID, s.policy,
		)
	}
	if err != nil {
		return result, err
	}
	result.manager = mgr
	if mgr == nil || mgr.GetType() == sandbox.SandboxTypeDisabled {
		return result, ErrSandboxStudioDisabled
	}
	if p, ok := mgr.(sandbox.SessionTerminalCapabilityProvider); ok && p != nil {
		result.terminal = p.SessionTerminalManager()
	}
	if p, ok := mgr.(sandbox.SessionWorkspaceCapabilityProvider); ok && p != nil {
		result.workspace = p.StudioWorkspaceStore()
	}
	if monitor, ok := result.terminal.(sandbox.SessionResourceMonitor); ok {
		result.resource = monitor
	} else if monitor, ok := mgr.(sandbox.SessionResourceMonitor); ok {
		result.resource = monitor
	}
	return result, nil
}

func (s *SandboxStudioService) sessionConfigID(
	ctx context.Context, session *types.Session, requested string,
) (string, error) {
	if session == nil {
		return "", ErrSandboxStudioDisabled
	}
	if s.pinner != nil {
		pinned, err := s.pinner.Read(ctx, session.ID)
		if err != nil {
			return "", err
		}
		if pinned != "" {
			return pinned, nil
		}
	}
	if pinned := strings.TrimSpace(session.SandboxConfigID); pinned != "" {
		return pinned, nil
	}
	requested = strings.TrimSpace(requested)
	derived := ""
	if s.agents != nil && session.LastRequestState != nil {
		agentID := strings.TrimSpace(session.LastRequestState.AgentID)
		if agentID != "" {
			agent, err := s.agents.GetAgentByID(ctx, agentID)
			if err != nil {
				return "", err
			}
			if agent != nil {
				derived = strings.TrimSpace(agent.Config.SandboxConfigID)
			}
		}
	}
	if derived != "" {
		if requested != "" && requested != derived {
			return "", fmt.Errorf("sandbox studio: requested config does not match session agent")
		}
		return derived, nil
	}
	// A brand-new session may not have a remembered agent yet. Selecting a
	// named config is safe because the resolver always scopes lookup by the
	// authenticated tenant; the resulting pin makes subsequent calls stable.
	return requested, nil
}

func sandboxStudioIdentity(
	ctx context.Context,
) (uint64, string, types.TenantRole, types.Principal, error) {
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		return 0, "", "", types.Principal{}, ErrSandboxStudioIdentityMissing
	}
	principal, _ := types.PrincipalFromContext(ctx)
	userID, _ := types.UserIDFromContext(ctx)
	if userID == "" && principal.Valid() {
		userID = principal.StorageID()
	}
	if userID == "" {
		return 0, "", "", types.Principal{}, ErrSandboxStudioIdentityMissing
	}
	return tenantID, userID, types.TenantRoleFromContext(ctx), principal, nil
}

func sandboxStudioLimitsFromConfig(config *types.SandboxStudioConfig) SandboxStudioLimits {
	effective := types.EffectiveSandboxStudioConfig(config)
	limits := SandboxStudioLimits{
		MaxConcurrentTerminals: effective.MaxConcurrentTerminals,
		IdleTimeout:            time.Duration(effective.IdleTimeoutSec) * time.Second,
		MaxRuntime:             time.Duration(effective.MaxRuntimeSec) * time.Second,
		ReconnectLease:         defaultStudioReconnectLease,
		SignalGrace:            defaultStudioSignalGrace,
		MaxFileSizeBytes:       effective.MaxFileSizeBytes,
		MaxWorkspaceBytes:      effective.MaxTotalBytes,
		MaxFiles:               effective.MaxFiles,
		OutputRingBytes:        effective.OutputRingBytes,
		MaxCPUTimeMillis:       effective.MaxCPUTimeMillis,
		MaxMemoryBytes:         effective.MaxMemoryBytes,
		MaxDiskBytes:           effective.MaxDiskBytes,
		AllowedExtensions:      append([]string(nil), effective.AllowedExtensions...),
	}
	limits.normalize()
	return limits
}

// SandboxStudioWorkspaceUsage is computed from provider metadata and used for
// pre-write enforcement. It never downloads file contents.
type SandboxStudioWorkspaceUsage struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

type SandboxStudioArtifact struct {
	ID                  string                `json:"id"`
	Kind                string                `json:"kind"`
	MIMEType            string                `json:"mime_type"`
	Title               string                `json:"title"`
	Entrypoint          string                `json:"entrypoint"`
	Size                int64                 `json:"size"`
	SHA256              string                `json:"sha256"`
	Preview             types.ArtifactPreview `json:"preview"`
	PreviewStatus       string                `json:"preview_status"`
	PreviewRenderer     string                `json:"preview_renderer,omitempty"`
	ThumbnailEntrypoint string                `json:"thumbnail_entrypoint,omitempty"`
	ModifiedAt          time.Time             `json:"modified_at,omitempty"`
}

// ListArtifacts derives manifests from content, never from a claimed file
// extension. Invalid/unsafe archives are returned as failed previews rather
// than being fed to a browser renderer.
func (s *SandboxStudioService) ListArtifacts(
	ctx context.Context, sessionID string,
) ([]SandboxStudioArtifact, error) {
	r, err := s.resolve(ctx, sessionID, "", true)
	if err != nil {
		return nil, err
	}
	if r.workspace == nil {
		return nil, ErrSandboxStudioWorkspaceUnsupported
	}
	entries, err := r.workspace.List(ctx, sessionID, sandbox.SessionOutputRoot)
	if err != nil {
		return nil, err
	}
	result := make([]SandboxStudioArtifact, 0, len(entries))
	availableFiles := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		logical := path.Clean(entry.Path)
		if entry.Type == sandbox.RemoteEntryFile && sandboxStudioPathWithinRoot(logical) {
			availableFiles[strings.TrimPrefix(logical, sandbox.SessionOutputRoot+"/")] = struct{}{}
		}
	}
	for _, entry := range entries {
		if entry.Type != sandbox.RemoteEntryFile || entry.Size < 0 || entry.Size > r.limits.MaxFileSizeBytes {
			continue
		}
		logicalPath := path.Clean(entry.Path)
		logicalEntrypoint := strings.TrimPrefix(logicalPath, sandbox.SessionOutputRoot+"/")
		if strings.HasSuffix(strings.ToLower(logicalEntrypoint), ".thumbnail.png") {
			continue
		}
		if !sandboxStudioPathWithinRoot(logicalPath) {
			continue
		}
		data, readErr := r.workspace.Read(ctx, sessionID, logicalPath)
		if readErr != nil || int64(len(data)) > r.limits.MaxFileSizeBytes {
			continue
		}
		manifest, inspectErr := artifact.Inspect(path.Base(logicalPath), data)
		if inspectErr != nil {
			manifest = &types.ArtifactManifest{
				Kind: "file", Title: path.Base(logicalPath), Entrypoint: logicalPath,
				Size: int64(len(data)), Preview: types.ArtifactPreview{
					Status: types.ArtifactPreviewFailed, Reason: "unsafe_or_invalid_content",
				},
			}
		}
		manifest.Entrypoint = strings.TrimPrefix(logicalPath, sandbox.SessionOutputRoot+"/")
		if manifest.Entrypoint == logicalPath {
			continue
		}
		id := manifest.SHA256
		if id == "" {
			id = fmt.Sprintf("%s:%d", manifest.Entrypoint, entry.ModTime.UnixNano())
		}
		thumbnailEntrypoint := manifest.Preview.ThumbnailEntrypoint
		if manifest.Kind == "presentation" && thumbnailEntrypoint == "" {
			candidate := strings.TrimSuffix(manifest.Entrypoint, path.Ext(manifest.Entrypoint)) + ".thumbnail.png"
			if _, ok := availableFiles[candidate]; ok {
				thumbnailEntrypoint = candidate
			}
		}
		result = append(result, SandboxStudioArtifact{
			ID: id, Kind: manifest.Kind, MIMEType: manifest.MIME,
			Title: manifest.Title, Entrypoint: manifest.Entrypoint,
			Size: manifest.Size, SHA256: manifest.SHA256, Preview: manifest.Preview,
			PreviewStatus:   manifest.Preview.Status,
			PreviewRenderer: manifest.Preview.Renderer, ThumbnailEntrypoint: thumbnailEntrypoint,
			ModifiedAt: entry.ModTime,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ModifiedAt.Equal(result[j].ModifiedAt) {
			return result[i].Entrypoint < result[j].Entrypoint
		}
		return result[i].ModifiedAt.After(result[j].ModifiedAt)
	})
	return result, nil
}

func (s *SandboxStudioService) ListWorkspace(
	ctx context.Context, sessionID, rawPath string,
) ([]sandbox.RemoteDirEntry, SandboxStudioWorkspaceUsage, error) {
	r, err := s.resolve(ctx, sessionID, "", true)
	if err != nil {
		return nil, SandboxStudioWorkspaceUsage{}, err
	}
	if r.workspace == nil {
		return nil, SandboxStudioWorkspaceUsage{}, ErrSandboxStudioWorkspaceUnsupported
	}
	target, err := s.safeWorkspacePath(ctx, r, rawPath, true)
	if err != nil {
		s.auditWorkspace(ctx, r, types.AuditActionSandboxAccessDenied, target, "", types.AuditOutcomeDenied, err)
		return nil, SandboxStudioWorkspaceUsage{}, err
	}
	entries, err := r.workspace.List(ctx, sessionID, target)
	if err != nil {
		s.auditWorkspace(ctx, r, types.AuditActionSandboxFileListed, target, "", types.AuditOutcomeFailed, err)
		return nil, SandboxStudioWorkspaceUsage{}, err
	}
	usage := workspaceUsage(entries)
	s.auditWorkspace(ctx, r, types.AuditActionSandboxFileListed, target, "", types.AuditOutcomeSuccess, nil)
	return entries, usage, nil
}

func (s *SandboxStudioService) ReadWorkspaceFile(
	ctx context.Context, sessionID, rawPath string,
) ([]byte, *sandbox.RemoteStatEntry, error) {
	r, err := s.resolve(ctx, sessionID, "", true)
	if err != nil {
		return nil, nil, err
	}
	if r.workspace == nil {
		return nil, nil, ErrSandboxStudioWorkspaceUnsupported
	}
	target, err := s.safeWorkspacePath(ctx, r, rawPath, false)
	if err != nil {
		s.auditWorkspace(ctx, r, types.AuditActionSandboxAccessDenied, target, "", types.AuditOutcomeDenied, err)
		return nil, nil, err
	}
	stat, err := r.workspace.Stat(ctx, sessionID, target)
	if err != nil {
		s.auditWorkspace(ctx, r, types.AuditActionSandboxFileRead, target, "", types.AuditOutcomeFailed, err)
		return nil, nil, err
	}
	if stat.Type != sandbox.RemoteEntryFile || stat.Size < 0 || stat.Size > r.limits.MaxFileSizeBytes {
		err = ErrSandboxStudioQuotaExceeded
		s.auditWorkspace(ctx, r, types.AuditActionSandboxFileRead, target, "", types.AuditOutcomeDenied, err)
		return nil, stat, err
	}
	data, err := r.workspace.Read(ctx, sessionID, target)
	if err == nil && int64(len(data)) > r.limits.MaxFileSizeBytes {
		err = ErrSandboxStudioQuotaExceeded
		data = nil
	}
	outcome := types.AuditOutcomeSuccess
	if err != nil {
		outcome = types.AuditOutcomeFailed
	}
	s.auditWorkspace(ctx, r, types.AuditActionSandboxFileRead, target, "", outcome, err)
	return data, stat, err
}

func (s *SandboxStudioService) WriteWorkspaceFile(
	ctx context.Context, sessionID, rawPath string, data []byte,
) error {
	r, err := s.resolve(ctx, sessionID, "", true)
	if err != nil {
		return err
	}
	if r.workspace == nil {
		return ErrSandboxStudioWorkspaceUnsupported
	}
	target, err := s.safeWorkspacePath(ctx, r, rawPath, false)
	if err == nil {
		err = s.validateWrite(ctx, r, target, int64(len(data)))
	}
	if err == nil {
		// Canonicalize again immediately before mutation, reducing the window in
		// which a concurrently replaced symlink could alter the destination.
		target, err = s.safeWorkspaceAbsolute(ctx, r, target)
	}
	if err == nil {
		err = r.workspace.Write(ctx, sessionID, target, data)
	}
	outcome := types.AuditOutcomeSuccess
	if err != nil {
		outcome = types.AuditOutcomeDenied
		if !errors.Is(err, ErrSandboxStudioInvalidPath) &&
			!errors.Is(err, ErrSandboxStudioPathEscape) &&
			!errors.Is(err, ErrSandboxStudioQuotaExceeded) &&
			!errors.Is(err, ErrSandboxStudioFileTypeDenied) {
			outcome = types.AuditOutcomeFailed
		}
	}
	s.auditWorkspace(ctx, r, types.AuditActionSandboxFileWritten, target, "", outcome, err)
	return err
}

func (s *SandboxStudioService) MkdirWorkspace(
	ctx context.Context, sessionID, rawPath string,
) error {
	return s.workspaceMutation(ctx, sessionID, rawPath, "", types.AuditActionSandboxDirectoryMade,
		func(ctx context.Context, r sandboxStudioResolved, target, _ string) error {
			return r.workspace.Mkdir(ctx, sessionID, target)
		})
}

func (s *SandboxStudioService) RemoveWorkspace(
	ctx context.Context, sessionID, rawPath string,
) error {
	return s.workspaceMutation(ctx, sessionID, rawPath, "", types.AuditActionSandboxFileDeleted,
		func(ctx context.Context, r sandboxStudioResolved, target, _ string) error {
			return r.workspace.Remove(ctx, sessionID, target)
		})
}

func (s *SandboxStudioService) RenameWorkspace(
	ctx context.Context, sessionID, rawSource, rawDestination string,
) error {
	return s.workspaceMutation(ctx, sessionID, rawSource, rawDestination, types.AuditActionSandboxFileRenamed,
		func(ctx context.Context, r sandboxStudioResolved, source, destination string) error {
			stat, err := r.workspace.Stat(ctx, sessionID, source)
			if err != nil {
				return err
			}
			if stat.Type == sandbox.RemoteEntryFile {
				if err := validateStudioExtension(r.limits, destination); err != nil {
					return err
				}
			}
			return r.workspace.Rename(ctx, sessionID, source, destination)
		})
}

func (s *SandboxStudioService) workspaceMutation(
	ctx context.Context,
	sessionID, rawSource, rawDestination string,
	action types.AuditAction,
	fn func(context.Context, sandboxStudioResolved, string, string) error,
) error {
	r, err := s.resolve(ctx, sessionID, "", true)
	if err != nil {
		return err
	}
	if r.workspace == nil {
		return ErrSandboxStudioWorkspaceUnsupported
	}
	source, err := s.safeWorkspacePath(ctx, r, rawSource, false)
	destination := ""
	if err == nil && rawDestination != "" {
		destination, err = s.safeWorkspacePath(ctx, r, rawDestination, false)
	}
	if err == nil {
		// Revalidate both operands at the operation boundary.
		source, err = s.safeWorkspaceAbsolute(ctx, r, source)
	}
	if err == nil && destination != "" {
		destination, err = s.safeWorkspaceAbsolute(ctx, r, destination)
	}
	if err == nil {
		err = fn(ctx, r, source, destination)
	}
	outcome := types.AuditOutcomeSuccess
	if err != nil {
		outcome = types.AuditOutcomeFailed
		if errors.Is(err, ErrSandboxStudioInvalidPath) || errors.Is(err, ErrSandboxStudioPathEscape) ||
			errors.Is(err, ErrSandboxStudioFileTypeDenied) {
			outcome = types.AuditOutcomeDenied
		}
	}
	s.auditWorkspace(ctx, r, action, source, destination, outcome, err)
	return err
}

func (s *SandboxStudioService) safeWorkspacePath(
	ctx context.Context, r sandboxStudioResolved, raw string, allowRoot bool,
) (string, error) {
	target, err := ResolveSandboxStudioPath(raw, allowRoot)
	if err != nil {
		return "", err
	}
	return s.safeWorkspaceAbsolute(ctx, r, target)
}

func (s *SandboxStudioService) safeWorkspaceAbsolute(
	ctx context.Context, r sandboxStudioResolved, target string,
) (string, error) {
	canonical, err := r.workspace.Canonicalize(ctx, r.session.ID, target)
	if err != nil {
		return "", err
	}
	canonical = path.Clean(canonical)
	canonicalRoot, err := r.workspace.Canonicalize(ctx, r.session.ID, sandbox.SessionOutputRoot)
	if err != nil {
		return "", err
	}
	canonicalRoot = path.Clean(canonicalRoot)
	if canonical != canonicalRoot && !strings.HasPrefix(canonical, canonicalRoot+"/") {
		return "", ErrSandboxStudioPathEscape
	}
	// Return the lexical path, not the provider's realpath. StudioWorkspaceStore
	// repeats the canonical check and intentionally accepts only logical paths
	// below /workspace/output.
	return path.Clean(target), nil
}

func (s *SandboxStudioService) validateWrite(
	ctx context.Context, r sandboxStudioResolved, target string, incoming int64,
) error {
	if incoming < 0 || incoming > r.limits.MaxFileSizeBytes {
		return ErrSandboxStudioQuotaExceeded
	}
	if err := validateStudioExtension(r.limits, target); err != nil {
		return err
	}
	entries, err := r.workspace.List(ctx, r.session.ID, sandbox.SessionOutputRoot)
	if err != nil {
		return err
	}
	usage := workspaceUsage(entries)
	oldSize := int64(0)
	found := false
	for _, entry := range entries {
		if path.Clean(entry.Path) == path.Clean(target) && entry.Type == sandbox.RemoteEntryFile {
			oldSize = entry.Size
			found = true
			break
		}
	}
	if !found && usage.Files+1 > r.limits.MaxFiles {
		return ErrSandboxStudioQuotaExceeded
	}
	if usage.Bytes-oldSize+incoming > r.limits.MaxWorkspaceBytes {
		return ErrSandboxStudioQuotaExceeded
	}
	return nil
}

func validateStudioExtension(limits SandboxStudioLimits, target string) error {
	ext := strings.ToLower(path.Ext(target))
	for _, allowed := range limits.AllowedExtensions {
		if ext == allowed {
			return nil
		}
	}
	return ErrSandboxStudioFileTypeDenied
}

func workspaceUsage(entries []sandbox.RemoteDirEntry) SandboxStudioWorkspaceUsage {
	usage := SandboxStudioWorkspaceUsage{}
	for _, entry := range entries {
		if entry.Type != sandbox.RemoteEntryFile {
			continue
		}
		usage.Files++
		if entry.Size > 0 {
			usage.Bytes += entry.Size
		}
	}
	return usage
}

func (s *SandboxStudioService) auditWorkspace(
	ctx context.Context,
	r sandboxStudioResolved,
	action types.AuditAction,
	source, destination string,
	outcome types.AuditOutcome,
	opErr error,
) {
	if s == nil || s.audit == nil || r.session == nil {
		return
	}
	details := map[string]any{"path": source, "backend": string(r.manager.GetType())}
	if destination != "" {
		details["destination"] = destination
	}
	if requestID, ok := types.RequestIDFromContext(ctx); ok {
		details["request_id"] = requestID
	}
	if opErr != nil {
		details["error_kind"] = sandboxStudioErrorKind(opErr)
	}
	encoded, _ := json.Marshal(details)
	userID, _ := types.UserIDFromContext(ctx)
	entry := &types.AuditLog{
		TenantID: r.session.TenantID, ActorUserID: userID,
		ActorRole: string(types.TenantRoleFromContext(ctx)), Action: action,
		ScopeType: "session", ScopeID: r.session.ID,
		TargetType: "sandbox_file", TargetID: source,
		Outcome: outcome, Details: types.JSON(encoded),
	}
	_ = s.audit.Log(ctx, entry)
}

func sandboxStudioErrorKind(err error) string {
	switch {
	case errors.Is(err, ErrSandboxStudioInvalidPath):
		return "invalid_path"
	case errors.Is(err, ErrSandboxStudioPathEscape):
		return "path_escape"
	case errors.Is(err, ErrSandboxStudioQuotaExceeded):
		return "quota_exceeded"
	case errors.Is(err, ErrSandboxStudioFileTypeDenied):
		return "file_type_denied"
	case sandbox.IsRemoteNotFound(err):
		return "not_found"
	default:
		return "provider_error"
	}
}

func (s *SandboxStudioService) ListAudit(
	ctx context.Context, sessionID string, afterID uint64, limit int,
	action types.AuditAction, outcome types.AuditOutcome,
) ([]*types.AuditLog, uint64, error) {
	r, err := s.resolve(ctx, sessionID, "", false)
	if err != nil && !errors.Is(err, ErrSandboxStudioDisabled) {
		return nil, 0, err
	}
	if r.session == nil || s.audit == nil {
		return nil, 0, nil
	}
	entries, err := s.audit.List(ctx, r.session.TenantID, &interfaces.AuditLogQuery{
		AfterID: afterID, Limit: limit, Action: action, Outcome: outcome,
		ScopeType: "session", ScopeID: r.session.ID,
	})
	if err != nil {
		return nil, 0, err
	}
	next := uint64(0)
	if len(entries) > 0 {
		next = entries[len(entries)-1].ID
	}
	return entries, next, nil
}
