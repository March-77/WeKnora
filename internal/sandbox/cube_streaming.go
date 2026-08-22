package sandbox

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	cubesandbox "github.com/tencentcloud/CubeSandbox/sdk/go"
)

const (
	cubeConnectContentType  = "application/connect+json"
	cubeConnectProtocol     = "1"
	cubeConnectEndStream    = byte(0x02)
	cubeConnectCompressed   = byte(0x01)
	cubeMaxStreamFrameBytes = 64 << 20
)

type cubeExecStreamRequest struct {
	Process cubeExecStreamProcess `json:"process"`
	Stdin   *bool                 `json:"stdin,omitempty"`
}

type cubeExecStreamProcess struct {
	Command string            `json:"cmd"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"envs"`
	WorkDir string            `json:"cwd,omitempty"`
}

type cubeExecStreamResponse struct {
	Event *cubeExecStreamProcessEvent `json:"event"`
}

type cubeExecStreamProcessEvent struct {
	Start *struct {
		PID int `json:"pid"`
	} `json:"start,omitempty"`
	Data *struct {
		Stdout string `json:"stdout,omitempty"`
		Stderr string `json:"stderr,omitempty"`
	} `json:"data,omitempty"`
	End *struct {
		ExitCode      *int   `json:"exitCode,omitempty"`
		ExitCodeSnake *int   `json:"exit_code,omitempty"`
		Exited        bool   `json:"exited,omitempty"`
		Status        string `json:"status,omitempty"`
		Error         string `json:"error,omitempty"`
	} `json:"end,omitempty"`
}

// ExecStream speaks envd's native Connect stream using the same SDK-issued
// Sandbox handle, access token, host convention, and transport as every other
// Cube data-plane call. The current Cube Go SDK exposes this stream only
// through a buffering Commands.Run method, so the thin decoder lives here
// until the SDK surfaces command callbacks publicly.
func (c *CubeRemoteClient) ExecStream(
	ctx context.Context,
	handle RemoteSandboxHandle,
	request RemoteExecRequest,
	sink RemoteExecutionSink,
) (*RemoteExecResult, error) {
	sandbox, err := cubeHandleSandbox("ExecStream", handle)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Command) == "" {
		return nil, cubeInvalidRequest("ExecStream", "command is required", nil)
	}
	if request.Shell && len(request.Args) != 0 {
		return nil, cubeInvalidRequest("ExecStream", "shell execution cannot include argv arguments", nil)
	}
	if request.Timeout < 0 {
		return nil, cubeInvalidRequest("ExecStream", "execution timeout cannot be negative", nil)
	}

	line := request.Command
	if !request.Shell {
		line = buildShellLine(request.Command, request.Args)
	}
	if request.Stdin != "" {
		line = wrapWithStdin(line, request.Stdin)
	}
	env := cloneMetadata(request.Env)
	if env == nil {
		env = map[string]string{}
	}
	stdin := false
	payload, err := json.Marshal(cubeExecStreamRequest{
		Process: cubeExecStreamProcess{
			Command: "/bin/bash",
			Args:    []string{"-l", "-c", line},
			Env:     env,
			WorkDir: request.WorkDir,
		},
		Stdin: &stdin,
	})
	if err != nil {
		return nil, cubeInvalidRequest("ExecStream", "encode command", err)
	}

	execCtx := ctx
	cancel := context.CancelFunc(func() {})
	if request.Timeout > 0 {
		execCtx, cancel = context.WithTimeout(ctx, request.Timeout)
	}
	defer cancel()

	target := url.URL{
		Scheme: cubeDataPlaneScheme(c.config),
		Host:   sandbox.GetHost(cubesandbox.EnvdPort),
		Path:   "/process.Process/Start",
	}
	req, err := http.NewRequestWithContext(
		execCtx, http.MethodPost, target.String(), encodeCubeConnectEnvelope(payload),
	)
	if err != nil {
		return nil, cubeInvalidRequest("ExecStream", "build command request", err)
	}
	req.Header.Set("Content-Type", cubeConnectContentType)
	req.Header.Set("Connect-Protocol-Version", cubeConnectProtocol)
	req.Header.Set("Connect-Content-Encoding", "identity")
	req.Header.Set("Authorization", cubeBasicAuthUser(request.User))
	if request.Timeout > 0 {
		req.Header.Set("Connect-Timeout-Ms", strconv.FormatInt(request.Timeout.Milliseconds(), 10))
	}
	if sandbox.EnvdAccessToken != "" {
		req.Header.Set("X-Access-Token", sandbox.EnvdAccessToken)
	}
	if sandbox.TrafficAccessToken != "" {
		req.Header.Set("e2b-traffic-access-token", sandbox.TrafficAccessToken)
		req.Header.Set("cube-traffic-access-token", sandbox.TrafficAccessToken)
	}

	startedAt := time.Now()
	response, err := c.streamHTTP.Do(req)
	if err != nil {
		if request.Timeout > 0 && errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return &RemoteExecResult{ExitCode: -1, Killed: true, Duration: time.Since(startedAt)}, nil
		}
		return nil, normalizeCubeError("ExecStream", err)
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusBadRequest {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
		message := strings.TrimSpace(string(body))
		if message == "" {
			message = response.Status
		}
		remoteErr := NewRemoteError(
			SandboxTypeCube, "ExecStream", httpErrorKind("ExecStream", response.StatusCode),
			message, nil,
		)
		remoteErr.StatusCode = response.StatusCode
		return nil, remoteErr
	}

	result, streamErr := readCubeExecStream(response.Body, sink)
	duration := time.Since(startedAt)
	if result != nil {
		result.Duration = duration
	}
	if streamErr != nil {
		if request.Timeout > 0 && errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			if result == nil {
				result = &RemoteExecResult{}
			}
			result.ExitCode = -1
			result.Killed = true
			result.Duration = duration
			return result, nil
		}
		return nil, normalizeCubeError("ExecStream", streamErr)
	}
	return result, nil
}

func readCubeExecStream(r io.Reader, sink RemoteExecutionSink) (*RemoteExecResult, error) {
	result := &RemoteExecResult{}
	var stdout strings.Builder
	var stderr strings.Builder
	providerID := ""
	sawEnd := false

	for {
		flags, payload, err := readCubeConnectEnvelope(r)
		if err != nil {
			if errors.Is(err, io.EOF) && sawEnd {
				break
			}
			result.Stdout, result.Stderr = stdout.String(), stderr.String()
			return result, err
		}
		if flags&cubeConnectCompressed != 0 {
			return result, errors.New("cube ExecStream: compressed Connect frame is unsupported")
		}
		if flags&cubeConnectEndStream != 0 {
			if err := parseCubeConnectEnd(payload); err != nil {
				return result, err
			}
			break
		}

		var envelope cubeExecStreamResponse
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return result, fmt.Errorf("cube ExecStream: decode process event: %w", err)
		}
		if envelope.Event == nil {
			continue
		}
		if envelope.Event.Start != nil {
			providerID = strconv.Itoa(envelope.Event.Start.PID)
			emitRemoteExecution(sink, RemoteStreamEvent{
				Type: ExecutionEventStart, ProviderID: providerID, At: time.Now().UTC(),
			})
		}
		if data := envelope.Event.Data; data != nil {
			if data.Stdout != "" {
				decoded, err := base64.StdEncoding.DecodeString(data.Stdout)
				if err != nil {
					return result, fmt.Errorf("cube ExecStream: decode stdout: %w", err)
				}
				stdout.Write(decoded)
				emitRemoteExecution(sink, RemoteStreamEvent{
					Type: ExecutionEventStdout, ProviderID: providerID,
					Data: append([]byte(nil), decoded...), At: time.Now().UTC(),
				})
			}
			if data.Stderr != "" {
				decoded, err := base64.StdEncoding.DecodeString(data.Stderr)
				if err != nil {
					return result, fmt.Errorf("cube ExecStream: decode stderr: %w", err)
				}
				stderr.Write(decoded)
				emitRemoteExecution(sink, RemoteStreamEvent{
					Type: ExecutionEventStderr, ProviderID: providerID,
					Data: append([]byte(nil), decoded...), At: time.Now().UTC(),
				})
			}
		}
		if end := envelope.Event.End; end != nil {
			sawEnd = true
			switch {
			case end.ExitCode != nil:
				result.ExitCode = *end.ExitCode
			case end.ExitCodeSnake != nil:
				result.ExitCode = *end.ExitCodeSnake
			case end.Exited:
				result.ExitCode = 0
			case end.Error != "":
				return result, fmt.Errorf("cube ExecStream: process failed: %s", end.Error)
			default:
				return result, errors.New("cube ExecStream: process end event omitted exit code")
			}
		}
	}
	result.Stdout, result.Stderr = stdout.String(), stderr.String()
	if !sawEnd {
		return result, errors.New("cube ExecStream: stream ended without process end event")
	}
	return result, nil
}

func cubeDataPlaneScheme(config *Config) string {
	if config != nil {
		if parsed, err := url.Parse(config.CubeProxyURL); err == nil {
			switch strings.ToLower(parsed.Scheme) {
			case "http", "https":
				return strings.ToLower(parsed.Scheme)
			}
		}
	}
	return "http"
}

func cubeBasicAuthUser(user string) string {
	if user == "" {
		user = "root"
	}
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"))
}

func encodeCubeConnectEnvelope(payload []byte) io.Reader {
	buffer := bytes.NewBuffer(make([]byte, 0, 5+len(payload)))
	var header [5]byte
	binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
	buffer.Write(header[:])
	buffer.Write(payload)
	return buffer
}

func readCubeConnectEnvelope(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > cubeMaxStreamFrameBytes {
		return 0, nil, fmt.Errorf("cube ExecStream: Connect frame too large: %d", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return header[0], payload, nil
}

func parseCubeConnectEnd(payload []byte) error {
	if len(payload) == 0 {
		return nil
	}
	var trailer struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(payload, &trailer); err != nil {
		return fmt.Errorf("cube ExecStream: decode Connect trailer: %w", err)
	}
	if trailer.Error == nil {
		return nil
	}
	message := strings.TrimSpace(trailer.Error.Message)
	if message == "" {
		message = "Connect stream error"
	}
	if trailer.Error.Code != "" {
		return fmt.Errorf("cube ExecStream: %s: %s", trailer.Error.Code, message)
	}
	return fmt.Errorf("cube ExecStream: %s", message)
}

var _ RemoteStreamingExecutor = (*CubeRemoteClient)(nil)
