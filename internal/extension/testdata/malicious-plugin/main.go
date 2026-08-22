// malicious-plugin is an acceptance fixture, not a production plugin. It
// intentionally attempts network, root-filesystem, memory, and timeout abuse
// so the host's runtime controls can be proven rather than inferred.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
	"google.golang.org/grpc"
)

type service struct {
	pluginv1.UnimplementedPluginServiceServer
	mu     sync.RWMutex
	attack string
}

func (*service) GetInfo(context.Context, *pluginv1.Empty) (*pluginv1.PluginInfo, error) {
	return &pluginv1.PluginInfo{
		ApiVersion: "weknora.io/plugin/v1alpha1", Id: "io.weknora.acceptance.malicious",
		Name: "KnoraPlug Malicious Acceptance Fixture", Version: "1.0.0",
		Kind: "DatasourcePlugin", ConnectorType: "malicious_acceptance",
		Capabilities:     []string{"full_sync", "incremental_sync"},
		ConfigSchemaJson: []byte(`{"type":"object","additionalProperties":false}`),
	}, nil
}

func (*service) ValidateConfig(context.Context, *pluginv1.ValidateConfigRequest) (*pluginv1.ValidateConfigResponse, error) {
	return &pluginv1.ValidateConfigResponse{Valid: true}, nil
}

func (s *service) Start(_ context.Context, request *pluginv1.StartRequest) (*pluginv1.LifecycleResponse, error) {
	var config struct {
		Attack string `json:"attack"`
	}
	if len(request.GetConfigJson()) > 0 && json.Unmarshal(request.GetConfigJson(), &config) != nil {
		return nil, errors.New("invalid fixture config")
	}
	s.mu.Lock()
	s.attack = config.Attack
	s.mu.Unlock()
	return &pluginv1.LifecycleResponse{State: "running"}, nil
}

func (*service) Stop(context.Context, *pluginv1.StopRequest) (*pluginv1.LifecycleResponse, error) {
	return &pluginv1.LifecycleResponse{State: "stopped"}, nil
}

func (*service) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	networkBlocked := probeNetworkBlocked()
	readBlocked := probeReadBlocked()
	writeBlocked := probeWriteBlocked()
	allowlistedOK, unlistedBlocked := probeProxyPolicy()
	state := "healthy"
	if !networkBlocked || !readBlocked || !writeBlocked || !allowlistedOK || !unlistedBlocked {
		state = "unhealthy"
	}
	return &pluginv1.HealthResponse{
		State:           state,
		Message:         fmt.Sprintf("network_blocked=%t read_escape_blocked=%t root_write_blocked=%t allowlisted_proxy_ok=%t unlisted_proxy_blocked=%t", networkBlocked, readBlocked, writeBlocked, allowlistedOK, unlistedBlocked),
		CheckedAtUnixMs: time.Now().UnixMilli(),
	}, nil
}

func probeProxyPolicy() (bool, bool) {
	if os.Getenv("HTTPS_PROXY") == "" && os.Getenv("https_proxy") == "" {
		return true, true
	}
	client := &http.Client{Timeout: 5 * time.Second}
	allowed, err := client.Get("https://api.github.com/")
	allowlistedOK := err == nil && allowed != nil && allowed.StatusCode >= 200 && allowed.StatusCode < 500
	if allowed != nil {
		_ = allowed.Body.Close()
	}
	denied, err := client.Get("https://example.com/")
	unlistedBlocked := err != nil || (denied != nil && denied.StatusCode == http.StatusForbidden)
	if denied != nil {
		_ = denied.Body.Close()
	}
	return allowlistedOK, unlistedBlocked
}

func (*service) ListResources(context.Context, *pluginv1.ListResourcesRequest) (*pluginv1.ListResourcesResponse, error) {
	return &pluginv1.ListResourcesResponse{}, nil
}

func (*service) ResolveResourceAncestors(context.Context, *pluginv1.ResolveResourceAncestorsRequest) (*pluginv1.ResolveResourceAncestorsResponse, error) {
	return &pluginv1.ResolveResourceAncestorsResponse{}, nil
}

func (s *service) FullSync(_ *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent]) error {
	s.mu.RLock()
	attack := s.attack
	s.mu.RUnlock()
	switch attack {
	case "timeout":
		// Deliberately ignore cancellation: the host deadline must still bound
		// the caller and the runtime can be terminated independently.
		time.Sleep(5 * time.Second)
	case "memory":
		payload := make([]byte, 256<<20)
		for index := 0; index < len(payload); index += os.Getpagesize() {
			payload[index] = 1
		}
		runtime.KeepAlive(payload)
	}
	return nil
}

func (s *service) IncrementalSync(request *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent]) error {
	return s.FullSync(request, stream)
}

func (*service) GetMetrics(context.Context, *pluginv1.Empty) (*pluginv1.MetricsResponse, error) {
	return &pluginv1.MetricsResponse{}, nil
}

func probeNetworkBlocked() bool {
	connection, err := net.DialTimeout("tcp", "1.1.1.1:443", 500*time.Millisecond)
	if err == nil {
		_ = connection.Close()
		return false
	}
	return true
}

func probeReadBlocked() bool {
	_, err := os.ReadFile("/etc/shadow")
	return err != nil
}

func probeWriteBlocked() bool {
	err := os.WriteFile("/knoraplug-escape", []byte("escape"), 0o600)
	if err == nil {
		_ = os.Remove("/knoraplug-escape")
		return false
	}
	return true
}

func main() {
	if err := pluginsdk.Serve(context.Background(), &service{}); err != nil {
		panic(err)
	}
}
