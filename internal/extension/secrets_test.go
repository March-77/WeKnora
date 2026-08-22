package extension

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

func TestSecretBrokerHandlesAreCallBoundAndSingleUse(t *testing.T) {
	broker, err := NewSecretBroker("instance-1", time.Minute)
	require.NoError(t, err)
	refs, cleanup, err := broker.Issue("call-1", map[string]interface{}{
		"github_token": "top-secret",
		"ignored":      "not-declared",
	}, []string{"github_token"})
	require.NoError(t, err)
	defer cleanup()
	require.Len(t, refs, 1)
	assert.NotContains(t, refs[0].Handle, "top-secret")

	_, err = broker.ResolveSecret(context.Background(), &pluginv1.ResolveSecretRequest{
		InstanceId: "instance-1", CallId: "wrong-call", Handle: refs[0].Handle,
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))

	// A mismatched call consumes the opaque handle rather than leaving a
	// probing/replay oracle behind.
	_, err = broker.ResolveSecret(context.Background(), &pluginv1.ResolveSecretRequest{
		InstanceId: "instance-1", CallId: "call-1", Handle: refs[0].Handle,
	})
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestSecretBrokerResolveOnce(t *testing.T) {
	broker, err := NewSecretBroker("instance-1", time.Minute)
	require.NoError(t, err)
	refs, cleanup, err := broker.Issue("call-1", map[string]interface{}{"token": "value"}, []string{"token"})
	require.NoError(t, err)
	defer cleanup()

	request := &pluginv1.ResolveSecretRequest{InstanceId: "instance-1", CallId: "call-1", Handle: refs[0].Handle}
	response, err := broker.ResolveSecret(context.Background(), request)
	require.NoError(t, err)
	assert.Equal(t, []byte("value"), response.Value)
	_, err = broker.ResolveSecret(context.Background(), request)
	assert.Equal(t, codes.PermissionDenied, status.Code(err))
}

func TestSecretBrokerRejectsNestedCredentials(t *testing.T) {
	broker, err := NewSecretBroker("instance-1", time.Minute)
	require.NoError(t, err)
	_, _, err = broker.Issue("call-1", map[string]interface{}{"token": map[string]string{"nested": "secret"}}, []string{"token"})
	assert.ErrorContains(t, err, "flat string")
}

func TestSecretBrokerServerUsesPrivateUnixSocket(t *testing.T) {
	directory, err := os.MkdirTemp("/tmp", "knoraplug-secret-test-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	socketPath := filepath.Join(directory, "host.sock")
	server, err := StartSecretBrokerServer(socketPath, "instance-1", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Close()) })

	refs, cleanup, err := server.Broker().Issue("call-1", map[string]interface{}{"token": "value"}, []string{"token"})
	require.NoError(t, err)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, err := grpc.NewClient("passthrough:///host", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(
		func(context.Context, string) (net.Conn, error) { return net.Dial("unix", socketPath) },
	))
	require.NoError(t, err)
	defer conn.Close()
	client := pluginv1.NewHostServiceClient(conn)
	response, err := client.ResolveSecret(ctx, &pluginv1.ResolveSecretRequest{
		InstanceId: "instance-1", CallId: "call-1", Handle: refs[0].Handle,
	})
	require.NoError(t, err)
	assert.Equal(t, []byte("value"), response.Value)
}
