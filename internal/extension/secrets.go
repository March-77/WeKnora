package extension

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const defaultSecretTTL = 2 * time.Minute

type secretRecord struct {
	callID    string
	name      string
	value     []byte
	expiresAt time.Time
}

// SecretBroker is scoped to exactly one runtime instance and exposed through
// that instance's private host Unix socket. Handles are random, call-bound,
// short-lived, and single-use. The broker never persists or logs secret bytes.
type SecretBroker struct {
	pluginv1.UnimplementedHostServiceServer

	instanceID string
	ttl        time.Duration
	now        func() time.Time

	mu      sync.Mutex
	records map[string]*secretRecord
}

func NewSecretBroker(instanceID string, ttl time.Duration) (*SecretBroker, error) {
	if instanceID == "" {
		return nil, errors.New("secret broker instance id is required")
	}
	if ttl <= 0 {
		ttl = defaultSecretTTL
	}
	return &SecretBroker{
		instanceID: instanceID,
		ttl:        ttl,
		now:        time.Now,
		records:    make(map[string]*secretRecord),
	}, nil
}

// Issue converts only manifest-declared, flat string credentials into opaque
// references. Optional declared secrets may be absent. Returned cleanup must be
// called at RPC completion to revoke every unconsumed handle for the call.
func (b *SecretBroker) Issue(callID string, credentials map[string]interface{}, allowed []string) ([]*pluginv1.SecretReference, func(), error) {
	if b == nil {
		return nil, func() {}, errors.New("secret broker is nil")
	}
	if callID == "" {
		return nil, func() {}, errors.New("secret call id is required")
	}

	refs := make([]*pluginv1.SecretReference, 0, len(allowed))
	handles := make([]string, 0, len(allowed))
	for _, name := range uniqueSorted(allowed) {
		raw, exists := credentials[name]
		if !exists || raw == nil {
			continue
		}
		value, ok := raw.(string)
		if !ok {
			b.revoke(handles)
			return nil, func() {}, fmt.Errorf("credential %q must be a flat string", name)
		}
		handle, err := newSecretHandle()
		if err != nil {
			b.revoke(handles)
			return nil, func() {}, fmt.Errorf("issue credential %q: %w", name, err)
		}
		copyValue := []byte(value)
		b.mu.Lock()
		b.records[handle] = &secretRecord{
			callID: callID, name: name, value: copyValue, expiresAt: b.now().Add(b.ttl),
		}
		b.mu.Unlock()
		handles = append(handles, handle)
		refs = append(refs, &pluginv1.SecretReference{Name: name, Handle: handle})
	}

	return refs, func() { b.revoke(handles) }, nil
}

func newSecretHandle() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (b *SecretBroker) ResolveSecret(_ context.Context, req *pluginv1.ResolveSecretRequest) (*pluginv1.ResolveSecretResponse, error) {
	if req == nil || req.GetHandle() == "" || req.GetCallId() == "" {
		return nil, status.Error(codes.InvalidArgument, "handle and call_id are required")
	}
	// This comparison is defense in depth. Socket isolation is the primary
	// boundary; a request-supplied instance id never selects another broker.
	if req.GetInstanceId() != b.instanceID {
		return nil, status.Error(codes.PermissionDenied, "secret handle is not valid for this runtime")
	}

	b.mu.Lock()
	record, ok := b.records[req.GetHandle()]
	if ok {
		delete(b.records, req.GetHandle()) // consume before returning
	}
	b.mu.Unlock()
	if !ok || record.callID != req.GetCallId() || !b.now().Before(record.expiresAt) {
		if ok {
			zeroBytes(record.value)
		}
		return nil, status.Error(codes.PermissionDenied, "secret handle is invalid or expired")
	}

	value := make([]byte, len(record.value))
	copy(value, record.value)
	zeroBytes(record.value)
	return &pluginv1.ResolveSecretResponse{Value: value}, nil
}

func (b *SecretBroker) revoke(handles []string) {
	if b == nil || len(handles) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, handle := range handles {
		if record, ok := b.records[handle]; ok {
			zeroBytes(record.value)
			delete(b.records, handle)
		}
	}
}

func (b *SecretBroker) Close() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for handle, record := range b.records {
		zeroBytes(record.value)
		delete(b.records, handle)
	}
}

func zeroBytes(value []byte) {
	for i := range value {
		value[i] = 0
	}
}

// SecretBrokerServer owns the host-facing UDS and gRPC server for one runtime.
type SecretBrokerServer struct {
	broker   *SecretBroker
	server   *grpc.Server
	listener net.Listener
	path     string
	done     chan struct{}
}

func StartSecretBrokerServer(socketPath, instanceID string, ttl time.Duration) (*SecretBrokerServer, error) {
	broker, err := NewSecretBroker(instanceID, ttl)
	if err != nil {
		return nil, err
	}
	if socketPath == "" {
		return nil, errors.New("secret broker socket path is required")
	}
	if err := os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale secret broker socket: %w", err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("listen on secret broker socket: %w", err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("protect secret broker socket: %w", err)
	}
	uid, gid := runtimeUIDGID()
	if err := os.Chown(socketPath, uid, gid); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("assign secret broker socket ownership: %w", err)
	}

	server := grpc.NewServer()
	pluginv1.RegisterHostServiceServer(server, broker)
	result := &SecretBrokerServer{
		broker: broker, server: server, listener: listener, path: socketPath, done: make(chan struct{}),
	}
	go func() {
		defer close(result.done)
		_ = server.Serve(listener)
	}()
	return result, nil
}

func (s *SecretBrokerServer) Broker() *SecretBroker {
	if s == nil {
		return nil
	}
	return s.broker
}

func (s *SecretBrokerServer) Close() error {
	if s == nil {
		return nil
	}
	s.server.GracefulStop()
	_ = s.listener.Close()
	<-s.done
	s.broker.Close()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// declaredSecretNames is kept separate to make the adapter's allowlist check
// explicit and testable.
func declaredSecretNames(manifest *Manifest) []string {
	if manifest == nil {
		return nil
	}
	result := slices.Clone(manifest.Spec.Permissions.Secrets)
	slices.Sort(result)
	return result
}
