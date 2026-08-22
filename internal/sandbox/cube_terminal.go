package sandbox

import (
	"context"
	"fmt"
	"strconv"
	"time"

	cubesandbox "github.com/tencentcloud/CubeSandbox/sdk/go"
)

func (c *CubeRemoteClient) OpenPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	request OpenPTYRequest,
) (TerminalStream, error) {
	sandbox, err := cubeHandleSandbox("OpenPTY", handle)
	if err != nil {
		return nil, err
	}
	cols, rows := normalizePTYSize(request.Cols, request.Rows)
	timeout := request.Timeout
	if timeout <= 0 {
		timeout = cubeTerminalNoSDKTimeout
	}
	user := request.User
	if user == "" {
		user = DefaultSandboxExecUser
	}
	streamCtx, cancelStream, stopPropagation := terminalStreamContext(ctx)
	native, err := sandbox.Pty().Create(
		streamCtx,
		cubesandbox.PtySize{Cols: int(cols), Rows: int(rows)},
		cubesandbox.PtyCreateOptions{
			User:    user,
			Cwd:     request.WorkDir,
			Envs:    cloneMetadata(request.Env),
			Timeout: timeout,
		},
	)
	if err != nil {
		stopPropagation()
		cancelStream()
		return nil, normalizeCubeError("OpenPTY", err)
	}
	if !stopPropagation() && ctx.Err() != nil {
		_ = native.Disconnect()
		cancelStream()
		return nil, normalizeCubeError("OpenPTY", ctx.Err())
	}
	providerID := strconv.Itoa(native.PID())
	return newManagedTerminalStream(
		providerID,
		func(onData func([]byte)) (int, error) {
			defer cancelStream()
			return native.Wait(onData)
		},
		func() error {
			cancelStream()
			return native.Disconnect()
		},
	), nil
}

func (c *CubeRemoteClient) AttachPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	timeout time.Duration,
) (TerminalStream, error) {
	sandbox, err := cubeHandleSandbox("AttachPTY", handle)
	if err != nil {
		return nil, err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return nil, cubeInvalidRequest("AttachPTY", err.Error(), err)
	}
	if timeout <= 0 {
		timeout = cubeTerminalNoSDKTimeout
	}
	streamCtx, cancelStream, stopPropagation := terminalStreamContext(ctx)
	native, err := sandbox.Pty().Connect(streamCtx, int(pid), cubesandbox.PtyConnectOptions{Timeout: timeout})
	if err != nil {
		stopPropagation()
		cancelStream()
		return nil, normalizeCubeError("AttachPTY", err)
	}
	if !stopPropagation() && ctx.Err() != nil {
		_ = native.Disconnect()
		cancelStream()
		return nil, normalizeCubeError("AttachPTY", ctx.Err())
	}
	return newManagedTerminalStream(
		strconv.FormatUint(uint64(pid), 10),
		func(onData func([]byte)) (int, error) {
			defer cancelStream()
			return native.Wait(onData)
		},
		func() error {
			cancelStream()
			return native.Disconnect()
		},
	), nil
}

func (c *CubeRemoteClient) SendPTYInput(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	data []byte,
) error {
	sandbox, err := cubeHandleSandbox("SendPTYInput", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return cubeInvalidRequest("SendPTYInput", err.Error(), err)
	}
	if err := sandbox.Pty().SendStdin(ctx, int(pid), data); err != nil {
		return normalizeCubeError("SendPTYInput", err)
	}
	return nil
}

func (c *CubeRemoteClient) ResizePTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	cols, rows uint32,
) error {
	sandbox, err := cubeHandleSandbox("ResizePTY", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return cubeInvalidRequest("ResizePTY", err.Error(), err)
	}
	cols, rows = normalizePTYSize(cols, rows)
	if err := sandbox.Pty().Resize(ctx, int(pid), cubesandbox.PtySize{Cols: int(cols), Rows: int(rows)}); err != nil {
		return normalizeCubeError("ResizePTY", err)
	}
	return nil
}

func (c *CubeRemoteClient) SignalPTY(
	ctx context.Context,
	handle RemoteSandboxHandle,
	providerID string,
	signal TerminalSignal,
) error {
	if err := validateTerminalSignal(signal); err != nil {
		return cubeInvalidRequest("SignalPTY", err.Error(), err)
	}
	sandbox, err := cubeHandleSandbox("SignalPTY", handle)
	if err != nil {
		return err
	}
	pid, err := parseTerminalProviderPID(providerID)
	if err != nil {
		return cubeInvalidRequest("SignalPTY", err.Error(), err)
	}
	switch signal {
	case TerminalSignalInterrupt:
		if err := sandbox.Pty().SendStdin(ctx, int(pid), []byte{0x03}); err != nil {
			return normalizeCubeError("SignalPTY", err)
		}
		return nil
	case TerminalSignalTerminate:
		return terminalSignalCommand(ctx, c, handle, providerID)
	case TerminalSignalKill:
		killed, err := sandbox.Pty().Kill(ctx, int(pid))
		if err != nil {
			return normalizeCubeError("SignalPTY", err)
		}
		if !killed {
			return NewRemoteError(SandboxTypeCube, "SignalPTY", RemoteErrorKindNotFound,
				fmt.Sprintf("terminal PID %d was not found", pid), nil)
		}
		return nil
	default:
		return cubeInvalidRequest("SignalPTY", "unreachable terminal signal", nil)
	}
}

func (c *CubeRemoteClient) Rename(
	ctx context.Context,
	handle RemoteSandboxHandle,
	source, destination string,
) error {
	sandbox, err := cubeHandleSandbox("Rename", handle)
	if err != nil {
		return err
	}
	if _, err := sandbox.Files().Rename(ctx, source, destination); err != nil {
		return normalizeCubeError("Rename", err)
	}
	return nil
}

var (
	_ RemoteTerminalCapable = (*CubeRemoteClient)(nil)
	_ RemoteFileRenamer     = (*CubeRemoteClient)(nil)
)
