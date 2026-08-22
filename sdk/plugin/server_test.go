package plugin

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type sdkTestPluginService struct {
	pluginv1.UnimplementedPluginServiceServer
}

func TestSocketPermissionFallbackRequiresPrivateParent(t *testing.T) {
	privateDir := t.TempDir()
	require.NoError(t, os.Chmod(privateDir, 0o700))
	socket := filepath.Join(privateDir, "plugin.sock")
	require.NoError(t, os.WriteFile(socket, nil, 0o600))
	unsupported := func(string, os.FileMode) error { return syscall.EINVAL }
	require.NoError(t, secureSocketPermissionsWith(socket, unsupported))

	require.NoError(t, os.Chmod(privateDir, 0o755))
	require.ErrorIs(t, secureSocketPermissionsWith(socket, unsupported), syscall.EINVAL)
	denied := func(string, os.FileMode) error { return syscall.EPERM }
	require.ErrorIs(t, secureSocketPermissionsWith(socket, denied), syscall.EPERM)
}

func (sdkTestPluginService) GetInfo(context.Context, *pluginv1.Empty) (*pluginv1.PluginInfo, error) {
	return &pluginv1.PluginInfo{Id: "io.weknora.test", ConnectorType: "test_plugin"}, nil
}

func TestServerServesOnProtectedUnixSocketAndCleansIt(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "knoraplug-sdk-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "plugin.sock")
	server, err := NewServer(sdkTestPluginService{}, WithPluginSocket(socket))
	require.NoError(t, err)
	require.NoError(t, server.Start())
	info, err := os.Stat(socket)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	conn, err := grpc.NewClient("passthrough:///sdk-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}))
	require.NoError(t, err)
	response, err := pluginv1.NewPluginServiceClient(conn).GetInfo(ctx, &pluginv1.Empty{})
	require.NoError(t, err)
	require.Equal(t, "io.weknora.test", response.GetId())
	require.NoError(t, conn.Close())

	stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Second)
	defer stopCancel()
	require.NoError(t, server.Stop(stopCtx))
	_, err = os.Stat(socket)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestServerRejectsLiveSocketAndUnsafePaths(t *testing.T) {
	_, err := NewServer(sdkTestPluginService{}, WithPluginSocket("relative.sock"))
	require.Error(t, err)
	dir, err := os.MkdirTemp("/tmp", "knoraplug-sdk-")
	require.NoError(t, err)
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "live.sock")
	listener, err := net.Listen("unix", socket)
	require.NoError(t, err)
	defer listener.Close()
	server, err := NewServer(sdkTestPluginService{}, WithPluginSocket(socket))
	require.NoError(t, err)
	require.ErrorIs(t, server.Start(), ErrSocketInUse)
}
