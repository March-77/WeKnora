package extension

import (
	"context"
	"errors"
	"sync"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/grpc"
)

var (
	ErrRuntimeUnavailable   = errors.New("plugin runtime is unavailable")
	ErrAllowlistUnavailable = errors.New("network allowlist enforcement is unavailable")
)

type RuntimeSpec struct {
	InstanceID string
	TenantID   uint64
	Manifest   *Manifest
	Resources  EffectiveResources
}

type RuntimeInspection struct {
	Running     bool
	OOMKilled   bool
	ExitCode    int
	NetworkMode string
	Error       string
}

type RunningRuntime struct {
	InstanceID   string
	RuntimeRef   string
	PluginSocket string
	HostSocket   string
	StateDir     string
	Client       pluginv1.PluginServiceClient
	Broker       *SecretBroker

	conn         *grpc.ClientConn
	brokerServer *SecretBrokerServer
	closeOnce    sync.Once
	closeErr     error
	stop         func(context.Context) error
	inspect      func(context.Context) (RuntimeInspection, error)
}

func (r *RunningRuntime) Stop(ctx context.Context) error {
	if r == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		if r.conn != nil {
			r.closeErr = errors.Join(r.closeErr, r.conn.Close())
		}
		if r.stop != nil {
			r.closeErr = errors.Join(r.closeErr, r.stop(ctx))
		}
		if r.brokerServer != nil {
			r.closeErr = errors.Join(r.closeErr, r.brokerServer.Close())
		}
	})
	return r.closeErr
}

func (r *RunningRuntime) Inspect(ctx context.Context) (RuntimeInspection, error) {
	if r == nil || r.inspect == nil {
		return RuntimeInspection{}, ErrRuntimeUnavailable
	}
	return r.inspect(ctx)
}

type Runner interface {
	Start(ctx context.Context, spec RuntimeSpec) (*RunningRuntime, error)
	Inspect(ctx context.Context, runtimeRef string) (RuntimeInspection, error)
	Stop(ctx context.Context, runtimeRef string) error
}

type NetworkAttachment struct {
	DockerArgs []string
	Env        map[string]string
	Cleanup    func(context.Context) error
}

// AllowlistProvisioner is implemented by the trusted egress sidecar control
// plane. A nil provisioner makes allowlist manifests fail closed.
type AllowlistProvisioner interface {
	Prepare(ctx context.Context, instanceID string, hosts []string) (*NetworkAttachment, error)
}

func effectiveCallTimeout(resources EffectiveResources) time.Duration {
	if resources.Timeout <= 0 {
		return time.Minute
	}
	return resources.Timeout
}
