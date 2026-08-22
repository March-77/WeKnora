package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/extension"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type pluginHandlerTestRunner struct{}

func (pluginHandlerTestRunner) Start(context.Context, extension.RuntimeSpec) (*extension.RunningRuntime, error) {
	return nil, errors.New("test runner is intentionally unavailable")
}
func (pluginHandlerTestRunner) Inspect(context.Context, string) (extension.RuntimeInspection, error) {
	return extension.RuntimeInspection{}, extension.ErrRuntimeUnavailable
}
func (pluginHandlerTestRunner) Stop(context.Context, string) error { return nil }

func newPluginHandlerTest(t *testing.T, enabled bool) (*gin.Engine, *extension.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared&_foreign_keys=on"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.PluginCatalog{}, &types.PluginInstance{}, &types.PluginEvent{}))
	manager, err := extension.NewManager(
		repository.NewPluginRepository(db), pluginHandlerTestRunner{}, datasource.NewConnectorRegistry(), extension.ManagerOptions{},
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Close()) })
	h := NewPluginHandler(manager, &config.Config{Extensions: &config.ExtensionConfig{Enabled: enabled}})
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		ctx := context.WithValue(c.Request.Context(), types.UserIDContextKey, "operator-1")
		c.Request = c.Request.WithContext(ctx)
	})
	group := engine.Group("/plugins")
	group.GET("", h.List)
	group.POST("/install", h.Install)
	group.POST("/:instance_id/start", h.Start)
	return engine, manager
}

func pluginHandlerManifest() string {
	return `apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.weknora.github
  name: GitHub
  version: 1.0.0
spec:
  protocol: grpc
  image: ghcr.io/weknora/github@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  connector:
    type: github_plugin
    authType: token
    capabilities: [incremental]
  compatibility:
    weknora: ">=0.1.0"
  permissions:
    network:
      mode: none
    filesystem:
      read: [/workspace/state]
      write: [/workspace/state]
    secrets: [token]
  resources:
    cpu: "0.5"
    memory: 128MiB
    timeout: 1m
  configSchema: config.schema.json
`
}

func pluginInstallBody(t *testing.T, instanceConfig any) []byte {
	t.Helper()
	value := map[string]any{
		"manifest_yaml": pluginHandlerManifest(),
		"config_schema": map[string]any{"type": "object", "additionalProperties": true},
		"tenant_id":     7, "instance_name": "github-main", "instance_config": instanceConfig,
	}
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return encoded
}

func TestPluginHandlerInstallListAndResponseRedaction(t *testing.T) {
	engine, _ := newPluginHandlerTest(t, true)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/plugins/install", bytes.NewReader(pluginInstallBody(t, map[string]any{"public": "value"})))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())

	var installed map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &installed))
	instance := installed["instance"].(map[string]any)
	for _, forbidden := range []string{"config", "runtime_ref", "node_id"} {
		_, exists := instance[forbidden]
		require.False(t, exists, "response exposed %s", forbidden)
	}
	catalog := installed["catalog"].(map[string]any)
	require.Equal(t, "github_plugin", catalog["connector_type"])
	require.Equal(t, "operator-1", catalog["created_by"])

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/plugins?tenant_id=7", nil))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	var listed struct {
		Enabled   bool             `json:"enabled"`
		Catalogs  []map[string]any `json:"catalogs"`
		Instances []map[string]any `json:"instances"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &listed))
	require.True(t, listed.Enabled)
	require.Len(t, listed.Catalogs, 1)
	require.Len(t, listed.Instances, 1)
}

func TestPluginHandlerRejectsSecretPersistenceAndDisabledRuntime(t *testing.T) {
	engine, _ := newPluginHandlerTest(t, true)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/plugins/install", bytes.NewReader(pluginInstallBody(t,
		map[string]any{"nested": map[string]any{"token": "plaintext"}},
	)))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	require.Equal(t, http.StatusUnprocessableEntity, recorder.Code, recorder.Body.String())
	require.NotContains(t, recorder.Body.String(), "plaintext")

	disabled, _ := newPluginHandlerTest(t, false)
	recorder = httptest.NewRecorder()
	disabled.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/plugins/unknown/start?tenant_id=7", nil))
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Contains(t, recorder.Body.String(), "plugins_disabled")
}

func TestPluginHandlerValidatesOptionalInstanceBeforeInstallingCatalog(t *testing.T) {
	engine, manager := newPluginHandlerTest(t, true)
	body := pluginInstallBody(t, map[string]any{"public": "value"})
	var request map[string]any
	require.NoError(t, json.Unmarshal(body, &request))
	delete(request, "instance_name")
	body, err := json.Marshal(request)
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	httpRequest := httptest.NewRequest(http.MethodPost, "/plugins/install", bytes.NewReader(body))
	httpRequest.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, httpRequest)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())

	catalogs, err := manager.ListCatalog(context.Background())
	require.NoError(t, err)
	require.Empty(t, catalogs, "invalid composite request must not commit a catalog revision")
}
