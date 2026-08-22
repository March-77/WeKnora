// Package contracttest provides a reusable conformance harness for third-party
// KnoraPlug implementations. A plugin repository can import this package and
// prove protocol compatibility without importing WeKnora internal code.
package contracttest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

type Options struct {
	ExpectedInfo           *pluginv1.PluginInfo
	ValidConfigJSON        []byte
	InvalidConfigJSON      []byte
	RuntimeConfigJSON      []byte
	FullSyncRequest        *pluginv1.SyncRequest
	IncrementalSyncRequest *pluginv1.SyncRequest
	Timeout                time.Duration
}

// Run exercises discovery, config validation, lifecycle, health, metrics, and
// both streaming sync modes. It also validates the host-facing sequence and
// checkpoint invariants that make cursor persistence atomic.
func Run(t *testing.T, service pluginv1.PluginServiceServer, options Options) {
	t.Helper()
	require.NotNil(t, service)
	require.NotNil(t, options.ExpectedInfo)
	if options.Timeout <= 0 {
		options.Timeout = 5 * time.Second
	}
	if len(options.ValidConfigJSON) == 0 {
		options.ValidConfigJSON = []byte(`{}`)
	}
	if options.FullSyncRequest == nil {
		options.FullSyncRequest = &pluginv1.SyncRequest{ConfigJson: options.ValidConfigJSON, CallId: "contract-full"}
	}
	if options.IncrementalSyncRequest == nil {
		options.IncrementalSyncRequest = &pluginv1.SyncRequest{ConfigJson: options.ValidConfigJSON, CallId: "contract-incremental"}
	}

	listener := bufconn.Listen(4 << 20)
	server := grpc.NewServer()
	pluginv1.RegisterPluginServiceServer(server, service)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), options.Timeout)
	t.Cleanup(cancel)
	conn, err := grpc.NewClient("passthrough:///knoraplug-contract",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := pluginv1.NewPluginServiceClient(conn)

	t.Run("GetInfo", func(t *testing.T) {
		actual, err := client.GetInfo(ctx, &pluginv1.Empty{})
		require.NoError(t, err)
		assertInfo(t, options.ExpectedInfo, actual)
	})
	t.Run("ValidateConfig", func(t *testing.T) {
		actual, err := client.ValidateConfig(ctx, &pluginv1.ValidateConfigRequest{
			ConfigJson: options.ValidConfigJSON, CallId: "contract-valid",
		})
		require.NoError(t, err)
		require.True(t, actual.GetValid(), "valid fixture rejected: %#v", actual.GetViolations())
		if len(options.InvalidConfigJSON) > 0 {
			actual, err = client.ValidateConfig(ctx, &pluginv1.ValidateConfigRequest{
				ConfigJson: options.InvalidConfigJSON, CallId: "contract-invalid",
			})
			require.NoError(t, err)
			require.False(t, actual.GetValid(), "invalid fixture unexpectedly accepted")
			require.NotEmpty(t, actual.GetViolations())
		}
	})
	t.Run("Lifecycle", func(t *testing.T) {
		started, err := client.Start(ctx, &pluginv1.StartRequest{
			InstanceId: "contract-instance", TenantId: 1, StateDirectory: "/workspace/state",
			ConfigJson: options.RuntimeConfigJSON,
		})
		require.NoError(t, err)
		require.Contains(t, []string{"running", "started", "ready"}, strings.ToLower(started.GetState()))
		health, err := client.Health(ctx, &pluginv1.HealthRequest{InstanceId: "contract-instance"})
		require.NoError(t, err)
		require.Contains(t, []string{"healthy", "ready"}, strings.ToLower(health.GetState()))
		metrics, err := client.GetMetrics(ctx, &pluginv1.Empty{})
		require.NoError(t, err)
		require.NotNil(t, metrics)
	})
	t.Run("FullSync", func(t *testing.T) {
		stream, err := client.FullSync(ctx, options.FullSyncRequest)
		require.NoError(t, err)
		assertStream(t, stream)
	})
	t.Run("IncrementalSync", func(t *testing.T) {
		stream, err := client.IncrementalSync(ctx, options.IncrementalSyncRequest)
		require.NoError(t, err)
		assertStream(t, stream)
	})
	t.Run("Stop", func(t *testing.T) {
		stopped, err := client.Stop(ctx, &pluginv1.StopRequest{InstanceId: "contract-instance", Reason: "contract complete"})
		require.NoError(t, err)
		require.Contains(t, []string{"stopped", "stopping"}, strings.ToLower(stopped.GetState()))
	})
}

func assertInfo(t *testing.T, expected, actual *pluginv1.PluginInfo) {
	t.Helper()
	require.NotNil(t, actual)
	require.Equal(t, expected.GetApiVersion(), actual.GetApiVersion())
	require.Equal(t, expected.GetId(), actual.GetId())
	require.Equal(t, expected.GetName(), actual.GetName())
	require.Equal(t, expected.GetVersion(), actual.GetVersion())
	require.Equal(t, expected.GetKind(), actual.GetKind())
	require.Equal(t, expected.GetConnectorType(), actual.GetConnectorType())
	require.ElementsMatch(t, expected.GetCapabilities(), actual.GetCapabilities())
	var expectedSchema, actualSchema any
	require.NoError(t, json.Unmarshal(expected.GetConfigSchemaJson(), &expectedSchema))
	require.NoError(t, json.Unmarshal(actual.GetConfigSchemaJson(), &actualSchema))
	require.True(t, reflect.DeepEqual(expectedSchema, actualSchema), "config schemas differ")
}

type eventStream interface {
	Recv() (*pluginv1.SyncEvent, error)
}

func assertStream(t *testing.T, stream eventStream) {
	t.Helper()
	var nextSequence uint64 = 1
	var checkpointSequence uint64
	sawCheckpoint := false
	for {
		event, err := stream.Recv()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		require.NotNil(t, event)
		switch payload := event.GetPayload().(type) {
		case *pluginv1.SyncEvent_Item:
			require.NotNil(t, payload.Item)
			require.NotEmpty(t, payload.Item.GetExternalId())
			require.Equal(t, nextSequence, payload.Item.GetSequence())
			nextSequence++
		case *pluginv1.SyncEvent_Checkpoint:
			require.NotNil(t, payload.Checkpoint)
			require.NotEmpty(t, payload.Checkpoint.GetBatchId())
			require.NotEmpty(t, payload.Checkpoint.GetCursorJson())
			require.True(t, json.Valid(payload.Checkpoint.GetCursorJson()))
			require.Equal(t, nextSequence-1, payload.Checkpoint.GetThroughSequence(),
				"checkpoint advanced beyond successfully sent items")
			require.GreaterOrEqual(t, payload.Checkpoint.GetThroughSequence(), checkpointSequence)
			checkpointSequence = payload.Checkpoint.GetThroughSequence()
			sawCheckpoint = true
		case *pluginv1.SyncEvent_Progress, *pluginv1.SyncEvent_Warning:
		default:
			require.FailNow(t, fmt.Sprintf("sync event has unknown payload %T", payload))
		}
	}
	require.True(t, sawCheckpoint, "stream ended without a durable checkpoint")
	require.Equal(t, nextSequence-1, checkpointSequence, "final checkpoint did not cover all items")
}
