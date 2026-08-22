package sandbox

import (
	"context"
	"errors"
	"testing"
)

type canonicalWorkspaceClient struct {
	*fakeRemoteClient
	existing  map[string]bool
	realpaths map[string]string
}

func (c *canonicalWorkspaceClient) Stat(
	_ context.Context, _ RemoteSandboxHandle, name string,
) (*RemoteStatEntry, error) {
	if c.existing[name] {
		return &RemoteStatEntry{Path: name, Type: RemoteEntryDir}, nil
	}
	return nil, NewRemoteError(c.Provider(), "Stat", RemoteErrorKindNotFound, "missing", nil)
}

func (c *canonicalWorkspaceClient) Exec(
	_ context.Context, _ RemoteSandboxHandle, request RemoteExecRequest,
) (*RemoteExecResult, error) {
	if request.Command != "realpath" || len(request.Args) != 2 || request.Args[0] != "--" {
		return nil, errors.New("unexpected command")
	}
	resolved, ok := c.realpaths[request.Args[1]]
	if !ok {
		return &RemoteExecResult{ExitCode: 1, Stderr: "missing"}, nil
	}
	return &RemoteExecResult{ExitCode: 0, Stdout: resolved + "\n"}, nil
}

func TestCanonicalizeStudioPathRejectsSymlinkEscapeAndAllowsNewChild(t *testing.T) {
	t.Parallel()
	client := &canonicalWorkspaceClient{
		fakeRemoteClient: newFakeRemoteClient(SandboxTypeCube),
		existing: map[string]bool{
			SessionOutputRoot:           true,
			SessionOutputRoot + "/link": true,
			SessionOutputRoot + "/safe": true,
		},
		realpaths: map[string]string{
			SessionOutputRoot:           SessionOutputRoot,
			SessionOutputRoot + "/link": "/etc",
			SessionOutputRoot + "/safe": SessionOutputRoot + "/safe",
		},
	}
	manager := &SessionBoundManager{client: client}
	handle := &fakeRemoteHandle{id: "sandbox", provider: SandboxTypeCube}

	if _, err := manager.canonicalizeStudioPath(
		context.Background(), handle, SessionOutputRoot+"/link/passwd",
	); !errors.Is(err, ErrStudioWorkspacePath) {
		t.Fatalf("symlink escape error=%v", err)
	}
	got, err := manager.canonicalizeStudioPath(
		context.Background(), handle, SessionOutputRoot+"/safe/new/deck.pptx",
	)
	if err != nil || got != SessionOutputRoot+"/safe/new/deck.pptx" {
		t.Fatalf("new child=%q error=%v", got, err)
	}
}

func TestValidateStudioAbsolutePathUsesSeparatorBoundary(t *testing.T) {
	t.Parallel()
	if _, err := validateStudioAbsolutePath(SessionOutputRoot + "-evil/file"); !errors.Is(err, ErrStudioWorkspacePath) {
		t.Fatalf("same-prefix sibling error=%v", err)
	}
	if _, err := validateStudioAbsolutePath(SessionOutputRoot + "/safe/file"); err != nil {
		t.Fatal(err)
	}
}
