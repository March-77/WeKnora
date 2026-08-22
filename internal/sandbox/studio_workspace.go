package sandbox

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// ErrStudioWorkspacePath classifies paths that fail the output-workspace
// boundary check. Handlers may map it to a caller error without exposing the
// provider's filesystem layout.
var ErrStudioWorkspacePath = errors.New("sandbox: invalid Studio workspace path")

const workspaceCanonicalizeTimeout = 5 * time.Second

// RemoteFileRenamer is an optional extension because rename was not part of
// the original RemoteSandboxClient contract. Cube and E2B implement it using
// their native filesystem move APIs.
type RemoteFileRenamer interface {
	Rename(context.Context, RemoteSandboxHandle, string, string) error
}

// StudioWorkspaceStore is the session-scoped, output-only filesystem surface.
// Every path must be an already URL-decoded, clean absolute path beneath
// SessionOutputRoot. Methods repeat lexical and canonical checks immediately
// before the provider operation so callers cannot accidentally bypass the
// boundary by invoking a lower-level SessionFileStore method.
type StudioWorkspaceStore interface {
	List(context.Context, string, string) ([]RemoteDirEntry, error)
	Stat(context.Context, string, string) (*RemoteStatEntry, error)
	Read(context.Context, string, string) ([]byte, error)
	Write(context.Context, string, string, []byte) error
	Mkdir(context.Context, string, string) error
	Remove(context.Context, string, string) error
	Rename(context.Context, string, string, string) error
	Canonicalize(context.Context, string, string) (string, error)
}

// SessionWorkspaceCapabilityProvider remains separate from the historical
// SessionCapabilityProvider so existing mocks keep satisfying that interface.
type SessionWorkspaceCapabilityProvider interface {
	StudioWorkspaceStore() StudioWorkspaceStore
}

func (m *SessionBoundManager) StudioWorkspaceStore() StudioWorkspaceStore {
	if m == nil || m.remoteDisabled() || m.client == nil {
		return nil
	}
	if !m.client.Capabilities().SupportsFilesystemEnumeration {
		return nil
	}
	return m
}

func (m *SessionBoundManager) List(
	ctx context.Context,
	sessionID, absolutePath string,
) ([]RemoteDirEntry, error) {
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return nil, err
	}
	entries, err := m.listStudioWorkspaceRecursive(ctx, handle, canonical)
	if err != nil {
		return nil, fmt.Errorf("sandbox: list Studio workspace path: %w", err)
	}
	return entries, nil
}

func (m *SessionBoundManager) Stat(
	ctx context.Context,
	sessionID, absolutePath string,
) (*RemoteStatEntry, error) {
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return nil, err
	}
	entry, err := m.client.Stat(ctx, handle, canonical)
	if err != nil {
		return nil, fmt.Errorf("sandbox: stat Studio workspace path: %w", err)
	}
	return entry, nil
}

func (m *SessionBoundManager) Read(
	ctx context.Context,
	sessionID, absolutePath string,
) ([]byte, error) {
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return nil, err
	}
	content, err := m.client.ReadFile(ctx, handle, canonical)
	if err != nil {
		return nil, fmt.Errorf("sandbox: read Studio workspace path: %w", err)
	}
	return content, nil
}

func (m *SessionBoundManager) Write(
	ctx context.Context,
	sessionID, absolutePath string,
	content []byte,
) error {
	handle, err := m.resolveStudioSession(ctx, sessionID)
	if err != nil {
		return err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return err
	}
	root, err := m.realpathStudioRoot(ctx, handle)
	if err != nil {
		return err
	}
	if canonical == root {
		return fmt.Errorf("%w: workspace root is not a file", ErrStudioWorkspacePath)
	}
	if err := m.client.WriteFile(ctx, handle, canonical, content); err != nil {
		return fmt.Errorf("sandbox: write Studio workspace path: %w", err)
	}
	return nil
}

func (m *SessionBoundManager) Mkdir(
	ctx context.Context,
	sessionID, absolutePath string,
) error {
	handle, err := m.resolveStudioSession(ctx, sessionID)
	if err != nil {
		return err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return err
	}
	if err := m.client.MakeDir(ctx, handle, canonical); err != nil {
		return fmt.Errorf("sandbox: mkdir Studio workspace path: %w", err)
	}
	return nil
}

func (m *SessionBoundManager) Remove(
	ctx context.Context,
	sessionID, absolutePath string,
) error {
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return err
	}
	canonical, err := m.canonicalizeStudioPath(ctx, handle, absolutePath)
	if err != nil {
		return err
	}
	root, err := m.realpathStudioRoot(ctx, handle)
	if err != nil {
		return err
	}
	if canonical == root {
		return fmt.Errorf("%w: workspace root cannot be removed", ErrStudioWorkspacePath)
	}
	if err := m.client.Remove(ctx, handle, canonical); err != nil {
		return fmt.Errorf("sandbox: remove Studio workspace path: %w", err)
	}
	return nil
}

func (m *SessionBoundManager) Rename(
	ctx context.Context,
	sessionID, sourcePath, destinationPath string,
) error {
	renamer, ok := m.client.(RemoteFileRenamer)
	if !ok {
		return NewRemoteError(
			m.client.Provider(), "Rename", RemoteErrorKindUnsupported,
			"remote sandbox provider does not support rename", nil,
		)
	}
	handle, err := m.requireExistingSessionHandle(ctx, sessionID)
	if err != nil {
		return err
	}
	source, err := m.canonicalizeStudioPath(ctx, handle, sourcePath)
	if err != nil {
		return err
	}
	destination, err := m.canonicalizeStudioPath(ctx, handle, destinationPath)
	if err != nil {
		return err
	}
	root, err := m.realpathStudioRoot(ctx, handle)
	if err != nil {
		return err
	}
	if source == root || destination == root {
		return fmt.Errorf("%w: workspace root cannot be renamed", ErrStudioWorkspacePath)
	}
	if err := renamer.Rename(ctx, handle, source, destination); err != nil {
		return fmt.Errorf("sandbox: rename Studio workspace path: %w", err)
	}
	return nil
}

func (m *SessionBoundManager) Canonicalize(
	ctx context.Context,
	sessionID, absolutePath string,
) (string, error) {
	// Canonicalization is the first operation performed by the application
	// service, including before the first upload in a new session. Provisioning
	// here makes the file workspace independently usable without requiring a
	// terminal or a prior skill execution.
	handle, err := m.resolveStudioSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return m.canonicalizeStudioPath(ctx, handle, absolutePath)
}

func (m *SessionBoundManager) listStudioWorkspaceRecursive(
	ctx context.Context,
	handle RemoteSandboxHandle,
	root string,
) ([]RemoteDirEntry, error) {
	stack := []string{root}
	entries := make([]RemoteDirEntry, 0)
	visited := make(map[string]struct{})
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		canonical, err := m.canonicalizeStudioPath(ctx, handle, current)
		if err != nil {
			return nil, err
		}
		if _, seen := visited[canonical]; seen {
			continue
		}
		visited[canonical] = struct{}{}
		children, err := m.client.ListDir(ctx, handle, canonical)
		if err != nil {
			return nil, err
		}
		for _, entry := range children {
			if entry.Type != RemoteEntryDir && entry.Type != RemoteEntryFile {
				// Symlinks, sockets, and devices are never returned or traversed.
				continue
			}
			// Never trust a provider-reported absolute path. A directory entry's
			// logical identity is its single base name beneath the directory we
			// just authorized; deriving it here also keeps List results rooted at
			// /workspace/output when a provider omits or mangles Path.
			if entry.Name == "" || entry.Name == "." || entry.Name == ".." || path.Base(entry.Name) != entry.Name {
				return nil, fmt.Errorf("%w: provider returned malformed entry name", ErrStudioWorkspacePath)
			}
			entry.Path = path.Join(current, entry.Name)
			if _, err := m.canonicalizeStudioPath(ctx, handle, entry.Path); err != nil {
				return nil, err
			}
			switch entry.Type {
			case RemoteEntryDir:
				entries = append(entries, entry)
				stack = append(stack, entry.Path)
			case RemoteEntryFile:
				entries = append(entries, entry)
			}
		}
	}
	return entries, nil
}

func (m *SessionBoundManager) resolveStudioSession(
	ctx context.Context,
	sessionID string,
) (RemoteSandboxHandle, error) {
	if err := m.requireRemoteBackend(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("sandbox: session ID required for Studio workspace")
	}
	handle, err := m.resolveSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if err := m.ensureStudioWorkspace(ctx, handle); err != nil {
		return nil, err
	}
	return handle, nil
}

func (m *SessionBoundManager) ensureStudioWorkspace(
	ctx context.Context,
	handle RemoteSandboxHandle,
) error {
	if err := m.client.MakeDir(ctx, handle, SessionOutputRoot); err != nil {
		return fmt.Errorf("sandbox: create Studio workspace root: %w", err)
	}
	result, err := m.client.Exec(ctx, handle, RemoteExecRequest{
		Command: "chown",
		Args: []string{
			DefaultSandboxExecUser + ":" + DefaultSandboxExecUser,
			SessionOutputRoot,
		},
		User:    "root",
		Timeout: workspaceCanonicalizeTimeout,
	})
	if err != nil {
		return fmt.Errorf("sandbox: own Studio workspace root: %w", err)
	}
	if result == nil || result.ExitCode != 0 {
		return errors.New("sandbox: unable to prepare Studio workspace root")
	}
	return nil
}

func validateStudioAbsolutePath(raw string) (string, error) {
	if raw == "" || raw != strings.TrimSpace(raw) || strings.ContainsRune(raw, '\x00') {
		return "", fmt.Errorf("%w: malformed absolute path", ErrStudioWorkspacePath)
	}
	if !path.IsAbs(raw) || path.Clean(raw) != raw {
		return "", fmt.Errorf("%w: path must be clean and absolute", ErrStudioWorkspacePath)
	}
	if !pathWithinRoot(SessionOutputRoot, raw) {
		return "", fmt.Errorf("%w: path is outside %s", ErrStudioWorkspacePath, SessionOutputRoot)
	}
	return raw, nil
}

func pathWithinRoot(root, candidate string) bool {
	return candidate == root || strings.HasPrefix(candidate, root+"/")
}

// canonicalizeStudioPath resolves every existing symlink component. For a
// destination that does not exist yet it climbs to the nearest existing
// parent, resolves that parent with direct argv-mode realpath, then rejoins the
// missing suffix. Both lexical and canonical root boundaries are checked.
func (m *SessionBoundManager) canonicalizeStudioPath(
	ctx context.Context,
	handle RemoteSandboxHandle,
	absolutePath string,
) (string, error) {
	candidate, err := validateStudioAbsolutePath(absolutePath)
	if err != nil {
		return "", err
	}
	canonicalRoot, err := m.realpathStudioRoot(ctx, handle)
	if err != nil {
		return "", err
	}

	existing := candidate
	missing := make([]string, 0, 4)
	for {
		_, statErr := m.client.Stat(ctx, handle, existing)
		if statErr == nil {
			break
		}
		if !IsRemoteNotFound(statErr) {
			return "", fmt.Errorf("sandbox: inspect Studio workspace path: %w", statErr)
		}
		if existing == SessionOutputRoot {
			return "", fmt.Errorf("sandbox: Studio workspace root is unavailable: %w", statErr)
		}
		parent := path.Dir(existing)
		if parent == existing || !pathWithinRoot(SessionOutputRoot, parent) {
			return "", fmt.Errorf("%w: no existing parent inside workspace", ErrStudioWorkspacePath)
		}
		missing = append(missing, path.Base(existing))
		existing = parent
	}

	resolved, err := m.realpathOnHandle(ctx, handle, existing)
	if err != nil {
		return "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = path.Join(resolved, missing[i])
	}
	resolved = path.Clean(resolved)
	if !pathWithinRoot(canonicalRoot, resolved) {
		return "", fmt.Errorf("%w: canonical path escapes workspace", ErrStudioWorkspacePath)
	}
	return resolved, nil
}

func (m *SessionBoundManager) realpathStudioRoot(
	ctx context.Context,
	handle RemoteSandboxHandle,
) (string, error) {
	resolved, err := m.realpathOnHandle(ctx, handle, SessionOutputRoot)
	if err != nil {
		return "", fmt.Errorf("sandbox: canonicalize Studio workspace root: %w", err)
	}
	if !path.IsAbs(resolved) || path.Clean(resolved) != resolved {
		return "", fmt.Errorf("%w: provider returned malformed workspace root", ErrStudioWorkspacePath)
	}
	return resolved, nil
}

func (m *SessionBoundManager) realpathOnHandle(
	ctx context.Context,
	handle RemoteSandboxHandle,
	absolutePath string,
) (string, error) {
	result, err := m.client.Exec(ctx, handle, RemoteExecRequest{
		Command: "realpath",
		Args:    []string{"--", absolutePath},
		User:    DefaultSandboxExecUser,
		Timeout: workspaceCanonicalizeTimeout,
	})
	if err != nil {
		return "", fmt.Errorf("sandbox: run realpath: %w", err)
	}
	if result == nil {
		return "", errors.New("sandbox: realpath returned no result")
	}
	if result.ExitCode != 0 {
		return "", fmt.Errorf("sandbox: realpath failed with exit code %d: %s", result.ExitCode, strings.TrimSpace(result.Stderr))
	}
	resolved := strings.TrimSpace(result.Stdout)
	if resolved == "" || strings.ContainsRune(resolved, '\x00') || strings.Contains(resolved, "\n") {
		return "", errors.New("sandbox: realpath returned malformed output")
	}
	return resolved, nil
}

var (
	_ StudioWorkspaceStore               = (*SessionBoundManager)(nil)
	_ SessionWorkspaceCapabilityProvider = (*SessionBoundManager)(nil)
)
