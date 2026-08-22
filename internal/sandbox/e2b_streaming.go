package sandbox

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	e2b "github.com/matiasinsaurralde/go-e2b"
)

// ExecStream uses go-e2b's native Start/Wait stream. Passing WithTimeout even
// when the requested duration is zero is intentional: zero disables the SDK's
// otherwise implicit 60-second command timeout.
func (c *E2BRemoteClient) ExecStream(
	ctx context.Context,
	handle RemoteSandboxHandle,
	request RemoteExecRequest,
	sink RemoteExecutionSink,
) (*RemoteExecResult, error) {
	sandbox, err := e2bHandleSandbox("ExecStream", handle)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Command) == "" {
		return nil, e2bInvalidRequest("ExecStream", "command is required", nil)
	}
	if request.Shell && len(request.Args) != 0 {
		return nil, e2bInvalidRequest("ExecStream", "shell execution cannot include argv arguments", nil)
	}
	if request.Timeout < 0 {
		return nil, e2bInvalidRequest("ExecStream", "execution timeout cannot be negative", nil)
	}

	command := request.Command
	if !request.Shell {
		command = buildShellLine(request.Command, request.Args)
	}
	withStdin := request.Stdin != ""

	execCtx := ctx
	cancel := context.CancelFunc(func() {})
	if request.Timeout > 0 {
		execCtx, cancel = context.WithTimeout(ctx, request.Timeout)
	}
	defer cancel()

	options := []e2b.RunOption{
		e2b.WithTimeout(request.Timeout),
		e2b.WithStdin(withStdin),
	}
	if request.WorkDir != "" {
		options = append(options, e2b.WithCwd(request.WorkDir))
	}
	if len(request.Env) > 0 {
		options = append(options, e2b.WithEnv(cloneMetadata(request.Env)))
	}
	if request.User != "" {
		options = append(options, e2b.WithUser(request.User))
	}

	startedAt := time.Now()
	native, err := sandbox.Commands.Start(execCtx, command, options...)
	if err != nil {
		return nil, normalizeE2BError("ExecStream", err)
	}
	providerID := strconv.FormatUint(uint64(native.PID()), 10)
	emitRemoteExecution(sink, RemoteStreamEvent{
		Type: ExecutionEventStart, ProviderID: providerID, At: time.Now().UTC(),
	})

	if withStdin {
		if err := native.SendStdin(execCtx, []byte(request.Stdin)); err != nil {
			_, _ = native.Kill(context.WithoutCancel(execCtx))
			return nil, normalizeE2BError("ExecStream", err)
		}
		if err := native.CloseStdin(execCtx); err != nil {
			_, _ = native.Kill(context.WithoutCancel(execCtx))
			return nil, normalizeE2BError("ExecStream", err)
		}
	}

	result, waitErr := native.Wait(
		execCtx,
		e2b.WithWaitOnStdout(func(data []byte) {
			emitRemoteExecution(sink, RemoteStreamEvent{
				Type: ExecutionEventStdout, ProviderID: providerID,
				Data: append([]byte(nil), data...), At: time.Now().UTC(),
			})
		}),
		e2b.WithWaitOnStderr(func(data []byte) {
			emitRemoteExecution(sink, RemoteStreamEvent{
				Type: ExecutionEventStderr, ProviderID: providerID,
				Data: append([]byte(nil), data...), At: time.Now().UTC(),
			})
		}),
	)
	duration := time.Since(startedAt)
	if waitErr != nil {
		if isE2BExecTimeout(execCtx, waitErr) {
			out := &RemoteExecResult{Duration: duration, Killed: true, ExitCode: -1}
			if result != nil {
				out.Stdout, out.Stderr = result.Stdout, result.Stderr
			}
			return out, nil
		}
		var exitErr *e2b.CommandExitError
		if errors.As(waitErr, &exitErr) {
			return &RemoteExecResult{
				Stdout: exitErr.Stdout, Stderr: exitErr.Stderr,
				ExitCode: exitErr.ExitCode, Duration: duration,
			}, nil
		}
		return nil, normalizeE2BError("ExecStream", waitErr)
	}
	if result == nil {
		return nil, NewRemoteError(
			SandboxTypeE2B, "ExecStream", RemoteErrorKindInternal,
			"e2b returned an empty command result", nil,
		)
	}
	return &RemoteExecResult{
		Stdout: result.Stdout, Stderr: result.Stderr,
		ExitCode: result.ExitCode, Duration: duration,
	}, nil
}

func emitRemoteExecution(sink RemoteExecutionSink, event RemoteStreamEvent) {
	if sink != nil {
		sink(event)
	}
}

var _ RemoteStreamingExecutor = (*E2BRemoteClient)(nil)
