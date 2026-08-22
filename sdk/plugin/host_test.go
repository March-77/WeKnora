package plugin

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type sdkTestHostService struct {
	pluginv1.UnimplementedHostServiceServer
	mu    sync.Mutex
	calls int
}

func (s *sdkTestHostService) ResolveSecret(_ context.Context, request *pluginv1.ResolveSecretRequest) (*pluginv1.ResolveSecretResponse, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	if request.GetInstanceId() != "instance-1" || request.GetCallId() != "call-1" || request.GetHandle() != "opaque-handle" {
		return nil, context.Canceled
	}
	return &pluginv1.ResolveSecretResponse{Value: []byte("top-secret")}, nil
}

func TestConfigEnvelopeResolvesOnceCachesAndRedacts(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "knoraplug-host-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "host.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	server := grpc.NewServer()
	service := &sdkTestHostService{}
	pluginv1.RegisterHostServiceServer(server, service)
	go server.Serve(listener)
	defer server.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	host, err := DialHost(ctx, WithHostSocket(socket), WithPluginInstanceID("instance-1"))
	require.NoError(t, err)
	defer host.Close()
	envelope, err := host.NewEnvelope([]byte(`{"settings":{"owner":"acme"}}`), "call-1", []*pluginv1.SecretReference{{
		Name: "token", Handle: "opaque-handle",
	}})
	require.NoError(t, err)
	first, err := envelope.Secret(ctx, "token")
	require.NoError(t, err)
	second, err := envelope.Secret(ctx, "token")
	require.NoError(t, err)
	require.Equal(t, []byte("top-secret"), first)
	require.Equal(t, first, second)
	service.mu.Lock()
	require.Equal(t, 1, service.calls)
	service.mu.Unlock()

	var decoded struct {
		Settings map[string]string `json:"settings"`
	}
	require.NoError(t, envelope.DecodeConfig(&decoded))
	require.Equal(t, "acme", decoded.Settings["owner"])
	for _, rendered := range []string{host.String(), envelope.String()} {
		require.NotContains(t, rendered, "top-secret")
		require.NotContains(t, rendered, "opaque-handle")
		require.NotContains(t, rendered, socket)
	}
	envelope.Close()
	_, err = envelope.Secret(ctx, "token")
	require.ErrorIs(t, err, ErrEnvelopeClosed)
	for i := range first {
		first[i] = 0
	}
	require.False(t, strings.Contains(envelope.String(), "token"))
}

func TestConfigEnvelopeRejectsMissingAndDuplicateReferences(t *testing.T) {
	host := &HostClient{client: &fakeHostClient{}, instanceID: "instance-1"}
	_, err := host.NewEnvelope([]byte(`{}`), "call-1", []*pluginv1.SecretReference{
		{Name: "token", Handle: "one"}, {Name: "token", Handle: "two"},
	})
	require.ErrorContains(t, err, "duplicated")
	envelope, err := host.NewEnvelope([]byte(`{}`), "call-1", nil)
	require.NoError(t, err)
	_, err = envelope.Secret(context.Background(), "token")
	require.ErrorIs(t, err, ErrSecretNotDeclared)
}

type fakeHostClient struct{ pluginv1.HostServiceClient }
