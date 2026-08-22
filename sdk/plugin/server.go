// Package plugin provides the public Go SDK for implementing an out-of-process
// WeKnora plugin.
package plugin

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/grpc"
)

const (
	// PluginSocketEnv is the environment variable containing the Unix socket on
	// which a plugin must expose PluginService.
	PluginSocketEnv = "WEKNORA_PLUGIN_SOCKET"
	// HostSocketEnv is the environment variable containing the host-side Unix
	// socket on which HostService is exposed.
	HostSocketEnv = "WEKNORA_HOST_SOCKET"
	// PluginInstanceIDEnv identifies the installed plugin instance. The SDK
	// binds this value to every secret-resolution request.
	PluginInstanceIDEnv = "WEKNORA_PLUGIN_INSTANCE_ID"
)

var (
	// ErrServerNotStarted indicates that Wait was called before Start.
	ErrServerNotStarted = errors.New("plugin server has not been started")
	// ErrServerStarted indicates that Start was called more than once.
	ErrServerStarted = errors.New("plugin server has already been started")
	// ErrSocketInUse indicates that another process is accepting connections on
	// the configured plugin socket.
	ErrSocketInUse = errors.New("plugin socket is already in use")
)

// ServerOption configures a plugin Server.
type ServerOption func(*serverConfig) error

type serverConfig struct {
	socketPath string
	grpcOpts   []grpc.ServerOption
}

// WithPluginSocket overrides PluginSocketEnv. It is primarily useful for
// local development and tests. path may be an absolute path or a unix:/// URL.
func WithPluginSocket(path string) ServerOption {
	return func(cfg *serverConfig) error {
		parsed, err := parseUnixSocketPath(path, "plugin socket")
		if err != nil {
			return err
		}
		cfg.socketPath = parsed
		return nil
	}
}

// WithGRPCServerOptions appends trusted gRPC server options. Plugins should
// normally rely on the defaults supplied by the host contract.
func WithGRPCServerOptions(opts ...grpc.ServerOption) ServerOption {
	return func(cfg *serverConfig) error {
		cfg.grpcOpts = append(cfg.grpcOpts, opts...)
		return nil
	}
}

// Server owns the Unix listener and gRPC server for one plugin process.
// A Server is single-use.
type Server struct {
	mu         sync.Mutex
	grpcServer *grpc.Server
	socketPath string
	listener   net.Listener
	socketInfo os.FileInfo
	started    bool
	finished   bool
	serveErr   error
	done       chan struct{}
	stopOnce   sync.Once
	graceDone  chan struct{}
}

// NewServer constructs a Server and registers service as PluginService. By
// default the socket path is read from PluginSocketEnv.
func NewServer(service pluginv1.PluginServiceServer, opts ...ServerOption) (*Server, error) {
	if service == nil {
		return nil, errors.New("plugin service is required")
	}
	cfg := serverConfig{}
	for _, opt := range opts {
		if opt == nil {
			continue
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.socketPath == "" {
		path, err := parseUnixSocketPath(os.Getenv(PluginSocketEnv), PluginSocketEnv)
		if err != nil {
			return nil, err
		}
		cfg.socketPath = path
	}

	grpcServer := grpc.NewServer(cfg.grpcOpts...)
	pluginv1.RegisterPluginServiceServer(grpcServer, service)
	return &Server{
		grpcServer: grpcServer,
		socketPath: cfg.socketPath,
		done:       make(chan struct{}),
		graceDone:  make(chan struct{}),
	}, nil
}

// SocketPath returns the validated filesystem path used by the server.
func (s *Server) SocketPath() string { return s.socketPath }

// Start creates the Unix listener and begins serving in the background.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started || s.finished {
		return ErrServerStarted
	}

	if err := os.MkdirAll(filepath.Dir(s.socketPath), 0o700); err != nil {
		return fmt.Errorf("create plugin socket directory: %w", err)
	}
	if err := removeStaleSocket(s.socketPath); err != nil {
		return err
	}
	listener, err := net.Listen("unix", s.socketPath)
	if err != nil {
		return fmt.Errorf("listen on plugin socket: %w", err)
	}
	if unixListener, ok := listener.(*net.UnixListener); ok {
		unixListener.SetUnlinkOnClose(false)
	}
	if err := secureSocketPermissions(s.socketPath); err != nil {
		_ = listener.Close()
		_ = os.Remove(s.socketPath)
		return fmt.Errorf("secure plugin socket: %w", err)
	}
	info, err := os.Lstat(s.socketPath)
	if err != nil {
		_ = listener.Close()
		_ = os.Remove(s.socketPath)
		return fmt.Errorf("inspect plugin socket: %w", err)
	}

	s.listener = listener
	s.socketInfo = info
	s.started = true
	go s.serve()
	return nil
}

func secureSocketPermissions(socketPath string) error {
	return secureSocketPermissionsWith(socketPath, os.Chmod)
}

func secureSocketPermissionsWith(socketPath string, chmod func(string, os.FileMode) error) error {
	err := chmod(socketPath, 0o600)
	if err == nil {
		return nil
	}
	// Docker Desktop/Colima virtiofs can reject chmod on a Unix socket even
	// though the containing bind-mounted directory is private. Only accept
	// that filesystem limitation when traversal is already restricted to the
	// owning user; all other chmod failures remain fatal.
	if !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	parent, statErr := os.Stat(filepath.Dir(socketPath))
	if statErr != nil || !parent.IsDir() || parent.Mode().Perm()&0o077 != 0 {
		return err
	}
	return nil
}

func (s *Server) serve() {
	err := s.grpcServer.Serve(s.listener)
	if errors.Is(err, grpc.ErrServerStopped) || errors.Is(err, net.ErrClosed) {
		err = nil
	}
	s.cleanupSocket()

	s.mu.Lock()
	s.serveErr = err
	s.finished = true
	s.mu.Unlock()
	close(s.done)
}

// Stop gracefully drains active RPCs. If ctx expires, active RPCs are
// cancelled and Stop returns ctx.Err after the server has terminated.
func (s *Server) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	started := s.started
	finished := s.finished
	s.mu.Unlock()
	if !started {
		return ErrServerNotStarted
	}
	if finished {
		return s.Wait()
	}

	s.stopOnce.Do(func() {
		go func() {
			s.grpcServer.GracefulStop()
			close(s.graceDone)
		}()
	})

	forced := false
	select {
	case <-s.graceDone:
	case <-ctx.Done():
		forced = true
		s.grpcServer.Stop()
		<-s.graceDone
	}
	<-s.done
	if forced {
		return ctx.Err()
	}
	return s.Wait()
}

// Wait blocks until serving ends and returns the Serve error, if any. Start
// must be called before Wait.
func (s *Server) Wait() error {
	s.mu.Lock()
	started := s.started
	s.mu.Unlock()
	if !started {
		return ErrServerNotStarted
	}
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.serveErr
}

// Serve starts a plugin server, waits for ctx cancellation, and performs a
// bounded graceful shutdown. It also returns early if serving fails.
func Serve(ctx context.Context, service pluginv1.PluginServiceServer, opts ...ServerOption) error {
	if ctx == nil {
		ctx = context.Background()
	}
	server, err := NewServer(service, opts...)
	if err != nil {
		return err
	}
	if err := server.Start(); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Stop(shutdownCtx)
	case <-server.done:
		return server.Wait()
	}
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect plugin socket: %w", err)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("plugin socket path already exists and is not a socket")
	}
	conn, dialErr := net.DialTimeout("unix", path, 100*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		return ErrSocketInUse
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove stale plugin socket: %w", err)
	}
	return nil
}

func (s *Server) cleanupSocket() {
	s.mu.Lock()
	path := s.socketPath
	want := s.socketInfo
	s.mu.Unlock()
	got, err := os.Lstat(path)
	if err == nil && want != nil && os.SameFile(got, want) {
		_ = os.Remove(path)
	}
}
