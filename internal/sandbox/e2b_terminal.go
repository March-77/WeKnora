package sandbox

import (
	"context"
	"fmt"
	"strconv"
	"time"

	e2b "github.com/matiasinsaurralde/go-e2b"
)

func (c *E2BRemoteClient) OpenPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	request OpenPTYRequest,
) (TerminalStream, error) {
	sandbox, err := e2bHandleSandbox("OpenPTY", handle)
	if err != nil {
		return nil, err
	}
	cols, rows := normalizePTYSize(request.Cols, request.Rows)
	user := request.User
	if user == "" {
		user = DefaultSandboxExecUser
	}
	options := []e2b.PtyOption{
		e2b.WithPtyTimeout(request.Timeout), // zero explicitly disables the SDK's 60s default
		e2b.WithPtyUser(user),
	}
	if request.WorkDir != "" {
		options = append(options, e2b.WithPtyCwd(request.WorkDir))
	}
	if len(request.Env) > 0 {
		options = append(options, e2b.WithPtyEnv(cloneMetadata(request.Env)))
	}
	streamCtx, cancelStream, stopPropagation := terminalStreamContext(ctx)
	native, err := sandbox.Pty.Create(streamCtx, cols, rows, options...)
	if err != nil {
		stopPropagation()
		cancelStream()
		return nil, normalizeE2BError("OpenPTY", err)
	}
	if !stopPropagation() && ctx.Err() != nil {
		_ = native.Disconnect()
		cancelStream()
		return nil, normalizeE2BError("OpenPTY", ctx.Err())
	}
	providerID := strconv.FormatUint(uint64(native.PID()), 10)
	return newManagedTerminalStream(
		providerID,
		func(onData func([]byte)) (int, error) {
			defer cancelStream()
			result, waitErr := native.Wait(streamCtx, e2b.WithWaitOnPty(onData))
			if result != nil {
				return result.ExitCode, waitErr
			}
			if code, done := native.ExitCode(); done {
				return code, waitErr
			}
			return 0, waitErr
		},
		func() error {
			cancelStream()
			return native.Disconnect()
		},
	), nil
}

func (c *E2BRemoteClient) AttachPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	timeout time.Duration,
) (TerminalStream, error) {
	sandbox, err := e2bHandleSandbox("AttachPTY", handle)
	if err != nil {
		return nil, err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return nil, e2bInvalidRequest("AttachPTY", err.Error(), err)
	}
	streamCtx, cancelStream, stopPropagation := terminalStreamContext(ctx)
	native, err := sandbox.Pty.Connect(streamCtx, pid, e2b.WithPtyTimeout(timeout))
	if err != nil {
		stopPropagation()
		cancelStream()
		return nil, normalizeE2BError("AttachPTY", err)
	}
	if !stopPropagation() && ctx.Err() != nil {
		_ = native.Disconnect()
		cancelStream()
		return nil, normalizeE2BError("AttachPTY", ctx.Err())
	}
	return newManagedTerminalStream(
		strconv.FormatUint(uint64(pid), 10),
		func(onData func([]byte)) (int, error) {
			defer cancelStream()
			result, waitErr := native.Wait(streamCtx, e2b.WithWaitOnPty(onData))
			if result != nil {
				return result.ExitCode, waitErr
			}
			if code, done := native.ExitCode(); done {
				return code, waitErr
			}
			return 0, waitErr
		},
		func() error {
			cancelStream()
			return native.Disconnect()
		},
	), nil
}

func (c *E2BRemoteClient) SendPTYInput(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	data []byte,
) error {
	sandbox, err := e2bHandleSandbox("SendPTYInput", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return e2bInvalidRequest("SendPTYInput", err.Error(), err)
	}
	if err := sandbox.Pty.SendInput(ctx, pid, data); err != nil {
		return normalizeE2BError("SendPTYInput", err)
	}
	return nil
}

func (c *E2BRemoteClient) ResizePTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	cols, rows uint32,
) error {
	sandbox, err := e2bHandleSandbox("ResizePTY", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return e2bInvalidRequest("ResizePTY", err.Error(), err)
	}
	cols, rows = normalizePTYSize(cols, rows)
	if err := sandbox.Pty.Resize(ctx, pid, cols, rows); err != nil {
		return normalizeE2BError("ResizePTY", err)
	}
	return nil
}

func (c *E2BRemoteClient) SignalPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	signal TerminalSignal,
) error {
	if err := validateTerminalSignal(signal); err != nil {
		return e2bInvalidRequest("SignalPTY", err.Error(), err)
	}
	sandbox, err := e2bHandleSandbox("SignalPTY", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return e2bInvalidRequest("SignalPTY", err.Error(), err)
	}
	switch signal {
	case TerminalSignalInterrupt:
		if err := sandbox.Pty.SendInput(ctx, pid, []byte{0x03}); err != nil {
			return normalizeE2BError("SignalPTY", err)
		}
		return nil
	case TerminalSignalTerminate:
		return terminalSignalCommand(ctx, c, handle, providerID)
	case TerminalSignalKill:
		killed, err := sandbox.Pty.Kill(ctx, pid)
		if err != nil {
			return normalizeE2BError("SignalPTY", err)
		}
		if !killed {
			return NewRemoteError(SandboxTypeE2B, "SignalPTY", RemoteErrorKindNotFound,
				fmt.Sprintf("terminal PID %d was not found", pid), nil)
		}
		return nil
	default:
		return e2bInvalidRequest("SignalPTY", "unreachable terminal signal", nil)
	}
}

func (c *E2BRemoteClient) Rename(
	ctx context.Context,
	handle RemoteSandboxHandle,
	source, destination string,
) error {
	sandbox, err := e2bHandleSandbox("Rename", handle)
	if err != nil {
		return err
	}
	if _, err := sandbox.Filesystem.Rename(
		ctx, source, destination, e2b.WithFileUser(DefaultSandboxExecUser),
	); err != nil {
		return normalizeE2BError("Rename", err)
	}
	return nil
}

var (
	_ RemoteTerminalCapable = (*E2BRemoteClient)(nil)
	_ RemoteFileRenamer     = (*E2BRemoteClient)(nil)
)
