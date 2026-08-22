package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const (
	pluginSocketName = "plugin.sock"
	hostSocketName   = "host.sock"
)

type CommandExecutor interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

type OSCommandExecutor struct{}

func (OSCommandExecutor) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if len(output) > 64<<10 {
		output = output[:64<<10]
	}
	if err != nil {
		return output, fmt.Errorf("%s failed: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

type DockerRunnerConfig struct {
	Binary               string
	BaseDir              string
	RuntimeDir           string
	SocketReadyTimeout   time.Duration
	StopTimeout          time.Duration
	SecretTTL            time.Duration
	Pull                 bool
	AllowlistProvisioner AllowlistProvisioner
	Executor             CommandExecutor
}

type DockerRunner struct {
	binary             string
	baseDir            string
	runtimeDir         string
	socketReadyTimeout time.Duration
	stopTimeout        time.Duration
	secretTTL          time.Duration
	pull               bool
	allowlist          AllowlistProvisioner
	executor           CommandExecutor
}

func NewDockerRunner(cfg DockerRunnerConfig) (*DockerRunner, error) {
	binary := strings.TrimSpace(cfg.Binary)
	if binary == "" {
		binary = "docker"
	}
	baseDir := strings.TrimSpace(cfg.BaseDir)
	if baseDir == "" {
		baseDir = filepath.Join("data", "plugins")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve plugin runtime directory: %w", err)
	}
	if strings.Contains(absBase, ",") {
		return nil, errors.New("plugin runtime directory may not contain a comma")
	}
	runtimeDir := strings.TrimSpace(cfg.RuntimeDir)
	if runtimeDir == "" {
		runtimeDir = filepath.Join(os.TempDir(), "weknora-plugin-runtime")
	}
	absRuntime, err := filepath.Abs(runtimeDir)
	if err != nil {
		return nil, fmt.Errorf("resolve plugin socket directory: %w", err)
	}
	if strings.Contains(absRuntime, ",") {
		return nil, errors.New("plugin socket directory may not contain a comma")
	}
	socketTimeout := cfg.SocketReadyTimeout
	if socketTimeout <= 0 {
		socketTimeout = 30 * time.Second
	}
	stopTimeout := cfg.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 10 * time.Second
	}
	executor := cfg.Executor
	if executor == nil {
		executor = OSCommandExecutor{}
	}
	return &DockerRunner{
		binary: binary, baseDir: absBase, runtimeDir: absRuntime, socketReadyTimeout: socketTimeout,
		stopTimeout: stopTimeout, secretTTL: cfg.SecretTTL, pull: cfg.Pull,
		allowlist: cfg.AllowlistProvisioner, executor: executor,
	}, nil
}

func (r *DockerRunner) Start(ctx context.Context, spec RuntimeSpec) (*RunningRuntime, error) {
	if spec.InstanceID == "" || spec.Manifest == nil {
		return nil, errors.New("runtime instance id and manifest are required")
	}
	validatedResources, err := spec.Manifest.Validate(ManifestValidationOptions{})
	if err != nil {
		return nil, err
	}
	spec.Resources = validatedResources
	if spec.Manifest.Spec.Permissions.Network.Mode == NetworkAllowlist && r.allowlist == nil {
		return nil, ErrAllowlistUnavailable
	}

	runtimeDir := filepath.Join(r.runtimeDir, safeRuntimeSegment(spec.InstanceID))
	stateDir := filepath.Join(r.baseDir, safeRuntimeSegment(spec.InstanceID), "state")
	if err := prepareRuntimeDirectories(runtimeDir, stateDir); err != nil {
		return nil, err
	}
	pluginSocket := filepath.Join(runtimeDir, pluginSocketName)
	hostSocket := filepath.Join(runtimeDir, hostSocketName)
	brokerServer, err := StartSecretBrokerServer(hostSocket, spec.InstanceID, r.secretTTL)
	if err != nil {
		return nil, err
	}

	var attachment *NetworkAttachment
	if spec.Manifest.Spec.Permissions.Network.Mode == NetworkAllowlist {
		attachment, err = r.allowlist.Prepare(ctx, spec.InstanceID, spec.Manifest.Spec.Permissions.Network.Hosts)
		if err != nil {
			_ = brokerServer.Close()
			return nil, fmt.Errorf("prepare enforced egress allowlist: %w", err)
		}
	}

	if r.pull {
		if _, err := r.executor.Run(ctx, r.binary, "pull", spec.Manifest.Spec.Image); err != nil {
			_ = cleanupAttachment(ctx, attachment)
			_ = brokerServer.Close()
			return nil, err
		}
	}
	args, err := r.buildRunArgs(spec, runtimeDir, stateDir, attachment)
	if err != nil {
		_ = cleanupAttachment(ctx, attachment)
		_ = brokerServer.Close()
		return nil, err
	}
	output, err := r.executor.Run(ctx, r.binary, args...)
	if err != nil {
		_ = cleanupAttachment(ctx, attachment)
		_ = brokerServer.Close()
		return nil, err
	}
	containerID := strings.TrimSpace(string(output))
	if containerID == "" {
		_ = cleanupAttachment(ctx, attachment)
		_ = brokerServer.Close()
		return nil, errors.New("docker returned an empty container id")
	}

	conn, err := dialPluginSocket(ctx, pluginSocket, spec.Resources.OutputBytes, r.socketReadyTimeout)
	if err != nil {
		_ = r.stopContainer(context.Background(), containerID)
		_ = cleanupAttachment(context.Background(), attachment)
		_ = brokerServer.Close()
		return nil, err
	}

	runtime := &RunningRuntime{
		InstanceID: spec.InstanceID, RuntimeRef: containerID, PluginSocket: pluginSocket,
		HostSocket: hostSocket, StateDir: stateDir, Client: pluginv1.NewPluginServiceClient(conn),
		Broker: brokerServer.Broker(), conn: conn, brokerServer: brokerServer,
	}
	runtime.stop = func(stopCtx context.Context) error {
		return errors.Join(r.stopContainer(stopCtx, containerID), cleanupAttachment(stopCtx, attachment))
	}
	runtime.inspect = func(inspectCtx context.Context) (RuntimeInspection, error) {
		return r.Inspect(inspectCtx, containerID)
	}
	return runtime, nil
}

func (r *DockerRunner) buildRunArgs(spec RuntimeSpec, runtimeDir, stateDir string, attachment *NetworkAttachment) ([]string, error) {
	if spec.Manifest == nil {
		return nil, errors.New("manifest is required")
	}
	uid, gid := runtimeUIDGID()
	containerName := "weknora-plugin-" + safeRuntimeSegment(spec.InstanceID)
	args := []string{
		"run", "--detach", "--name", containerName,
		"--label", "io.weknora.knoraplug=true",
		"--label", "io.weknora.plugin.instance=" + spec.InstanceID,
		"--label", "io.weknora.plugin.id=" + spec.Manifest.Metadata.ID,
		"--user", fmt.Sprintf("%d:%d", uid, gid),
		"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--pids-limit", strconv.Itoa(spec.Resources.PIDs),
		"--memory", strconv.FormatInt(spec.Resources.MemoryBytes, 10),
		"--cpus", strconv.FormatFloat(spec.Resources.CPUs, 'f', -1, 64),
		"--mount", "type=bind,src=" + runtimeDir + ",dst=/run/weknora",
		"--env", "WEKNORA_PLUGIN_SOCKET=/run/weknora/" + pluginSocketName,
		"--env", "WEKNORA_HOST_SOCKET=/run/weknora/" + hostSocketName,
		"--env", "WEKNORA_PLUGIN_INSTANCE_ID=" + spec.InstanceID,
	}
	if attachment == nil {
		args = append(args, "--network", "none")
	} else {
		args = append(args, attachment.DockerArgs...)
		for _, key := range sortedMapKeys(attachment.Env) {
			args = append(args, "--env", key+"="+attachment.Env[key])
		}
	}
	if len(spec.Manifest.Spec.Permissions.Filesystem.Write) > 0 {
		args = append(args, "--mount", "type=bind,src="+stateDir+",dst=/workspace/state")
	} else if len(spec.Manifest.Spec.Permissions.Filesystem.Read) > 0 {
		args = append(args, "--mount", "type=bind,src="+stateDir+",dst=/workspace/state,readonly=true")
	}
	if spec.Manifest.Spec.Entrypoint != "" {
		args = append(args, "--entrypoint", spec.Manifest.Spec.Entrypoint)
	}
	args = append(args, spec.Manifest.Spec.Image)
	return args, nil
}

func (r *DockerRunner) Stop(ctx context.Context, runtimeRef string) error {
	return r.stopContainer(ctx, runtimeRef)
}

func (r *DockerRunner) stopContainer(ctx context.Context, runtimeRef string) error {
	if strings.TrimSpace(runtimeRef) == "" {
		return nil
	}
	timeout := strconv.Itoa(max(1, int(r.stopTimeout.Seconds())))
	_, stopErr := r.executor.Run(ctx, r.binary, "stop", "--time", timeout, runtimeRef)
	_, removeErr := r.executor.Run(ctx, r.binary, "rm", "--force", runtimeRef)
	return errors.Join(stopErr, removeErr)
}

func (r *DockerRunner) Inspect(ctx context.Context, runtimeRef string) (RuntimeInspection, error) {
	if strings.TrimSpace(runtimeRef) == "" {
		return RuntimeInspection{}, errors.New("runtime reference is required")
	}
	output, err := r.executor.Run(ctx, r.binary, "inspect", runtimeRef)
	if err != nil {
		return RuntimeInspection{}, err
	}
	var rows []struct {
		State struct {
			Running   bool   `json:"Running"`
			OOMKilled bool   `json:"OOMKilled"`
			ExitCode  int    `json:"ExitCode"`
			Error     string `json:"Error"`
		} `json:"State"`
		HostConfig struct {
			NetworkMode string `json:"NetworkMode"`
		} `json:"HostConfig"`
	}
	if err := json.Unmarshal(output, &rows); err != nil {
		return RuntimeInspection{}, fmt.Errorf("decode docker inspect: %w", err)
	}
	if len(rows) != 1 {
		return RuntimeInspection{}, fmt.Errorf("decode docker inspect: expected one object, got %d", len(rows))
	}
	row := rows[0]
	return RuntimeInspection{
		Running: row.State.Running, OOMKilled: row.State.OOMKilled, ExitCode: row.State.ExitCode,
		NetworkMode: row.HostConfig.NetworkMode, Error: row.State.Error,
	}, nil
}

func prepareRuntimeDirectories(runtimeDir, stateDir string) error {
	for _, directory := range []string{runtimeDir, stateDir} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return fmt.Errorf("create plugin runtime directory: %w", err)
		}
		if err := os.Chmod(directory, 0o700); err != nil {
			return fmt.Errorf("protect plugin runtime directory: %w", err)
		}
	}
	uid, gid := runtimeUIDGID()
	if os.Geteuid() == 0 {
		for _, directory := range []string{runtimeDir, stateDir} {
			if err := os.Chown(directory, uid, gid); err != nil {
				return fmt.Errorf("assign plugin runtime directory ownership: %w", err)
			}
		}
	}
	return nil
}

func runtimeUIDGID() (int, int) {
	uid, gid := os.Geteuid(), os.Getegid()
	if uid == 0 {
		return 65532, 65532
	}
	return uid, gid
}

func safeRuntimeSegment(value string) string {
	var builder strings.Builder
	for _, char := range strings.ToLower(value) {
		if (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9') || char == '-' || char == '_' {
			builder.WriteRune(char)
		}
	}
	result := strings.Trim(builder.String(), "-_")
	if len(result) > 48 {
		result = result[:48]
	}
	if result == "" {
		return "unknown"
	}
	return result
}

func dialPluginSocket(ctx context.Context, socketPath string, outputLimit int64, readyTimeout time.Duration) (*grpc.ClientConn, error) {
	deadline := time.Now().Add(readyTimeout)
	for {
		if _, err := os.Stat(socketPath); err == nil {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("plugin socket did not become ready within %s", readyTimeout)
		}
		time.Sleep(25 * time.Millisecond)
	}
	maxMessage := int(outputLimit)
	if maxMessage <= 0 || maxMessage > 64<<20 {
		maxMessage = 16 << 20
	}
	conn, err := grpc.NewClient(
		"passthrough:///plugin",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return net.DialTimeout("unix", socketPath, 2*time.Second)
		}),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(maxMessage+(1<<20)),
			grpc.MaxCallSendMsgSize(2<<20),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("dial plugin socket: %w", err)
	}
	return conn, nil
}

func cleanupAttachment(ctx context.Context, attachment *NetworkAttachment) error {
	if attachment == nil || attachment.Cleanup == nil {
		return nil
	}
	return attachment.Cleanup(ctx)
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
