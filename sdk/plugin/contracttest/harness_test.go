package contracttest

import (
	"context"
	"testing"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
	"google.golang.org/grpc"
)

type conformingService struct {
	pluginv1.UnimplementedPluginServiceServer
	info *pluginv1.PluginInfo
}

func (s *conformingService) GetInfo(context.Context, *pluginv1.Empty) (*pluginv1.PluginInfo, error) {
	return s.info, nil
}
func (s *conformingService) ValidateConfig(_ context.Context, request *pluginv1.ValidateConfigRequest) (*pluginv1.ValidateConfigResponse, error) {
	if string(request.GetConfigJson()) == `{"valid":true}` {
		return &pluginv1.ValidateConfigResponse{Valid: true}, nil
	}
	return &pluginv1.ValidateConfigResponse{Violations: []*pluginv1.FieldViolation{{Field: "valid", Description: "required"}}}, nil
}
func (s *conformingService) Start(context.Context, *pluginv1.StartRequest) (*pluginv1.LifecycleResponse, error) {
	return &pluginv1.LifecycleResponse{State: "running"}, nil
}
func (s *conformingService) Stop(context.Context, *pluginv1.StopRequest) (*pluginv1.LifecycleResponse, error) {
	return &pluginv1.LifecycleResponse{State: "stopped"}, nil
}
func (s *conformingService) Health(context.Context, *pluginv1.HealthRequest) (*pluginv1.HealthResponse, error) {
	return &pluginv1.HealthResponse{State: "healthy"}, nil
}
func (s *conformingService) GetMetrics(context.Context, *pluginv1.Empty) (*pluginv1.MetricsResponse, error) {
	return &pluginv1.MetricsResponse{}, nil
}
func (s *conformingService) FullSync(request *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent]) error {
	return sendContractStream(stream, "full")
}
func (s *conformingService) IncrementalSync(request *pluginv1.SyncRequest, stream grpc.ServerStreamingServer[pluginv1.SyncEvent]) error {
	return sendContractStream(stream, "incremental")
}

func sendContractStream(stream grpc.ServerStreamingServer[pluginv1.SyncEvent], mode string) error {
	emitter, err := pluginsdk.NewSyncEmitter(stream)
	if err != nil {
		return err
	}
	if _, err := emitter.EmitItem(&pluginv1.FetchedItem{ExternalId: mode + "-1"}); err != nil {
		return err
	}
	_, err = emitter.EmitCheckpoint([]byte(`{"done":true}`), mode+"-batch")
	return err
}

func TestRunAcceptsConformingPlugin(t *testing.T) {
	info := &pluginv1.PluginInfo{
		ApiVersion: "weknora.io/plugin/v1alpha1", Id: "io.weknora.test", Name: "Test",
		Version: "1.0.0", Kind: "DatasourcePlugin", ConnectorType: "test_plugin",
		Capabilities: []string{"incremental"}, ConfigSchemaJson: []byte(`{"type":"object"}`),
	}
	Run(t, &conformingService{info: info}, Options{
		ExpectedInfo: info, ValidConfigJSON: []byte(`{"valid":true}`), InvalidConfigJSON: []byte(`{"valid":false}`),
	})
}
