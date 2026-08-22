package githubplugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	"github.com/Tencent/WeKnora/sdk/plugin/contracttest"
)

type contractEnvelope struct {
	config []byte
	secret []byte
	closed bool
	record func([]byte)
}

func (e *contractEnvelope) DecodeConfig(target any) error { return json.Unmarshal(e.config, target) }
func (e *contractEnvelope) Secret(context.Context, string) ([]byte, error) {
	if e.secret == nil {
		e.secret = []byte("contract-token")
		if e.record != nil {
			e.record(e.secret)
		}
	}
	return e.secret, nil
}
func (e *contractEnvelope) Close() { e.closed = true }

func TestGitHubPluginPublicContractAndSecretBoundary(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Header.Get("Authorization") != "Bearer contract-token" {
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case request.URL.Path == "/repos/acme/docs":
			_ = json.NewEncoder(writer).Encode(map[string]string{"full_name": "acme/docs"})
		case request.URL.Path == "/repos/acme/docs/git/trees/main":
			writer.Header().Set("ETag", `"contract-tree"`)
			_ = json.NewEncoder(writer).Encode(treeResponse{SHA: "contract-tree", Tree: []treeEntry{{
				Path: "README.md", Type: "blob", SHA: "blob-1", Size: 5,
			}}})
		case request.URL.Path == "/repos/acme/docs/git/blobs/blob-1":
			_ = json.NewEncoder(writer).Encode(blobResponse{
				SHA: "blob-1", Encoding: "base64", Content: base64.StdEncoding.EncodeToString([]byte("hello")), Size: 5,
			})
		default:
			http.NotFound(writer, request)
		}
	}))
	defer api.Close()

	configJSON := []byte(`{"type":"github_plugin","resource_ids":["acme/docs"],"settings":{"owner":"acme","repository":"docs","ref":"main"}}`)
	var mu sync.Mutex
	var secrets [][]byte
	var configs [][]byte
	factory := func(config []byte, _ string, _ []*pluginv1.SecretReference) (Envelope, error) {
		mu.Lock()
		configs = append(configs, append([]byte(nil), config...))
		mu.Unlock()
		return &contractEnvelope{config: append([]byte(nil), config...), record: func(secret []byte) {
			mu.Lock()
			secrets = append(secrets, secret)
			mu.Unlock()
		}}, nil
	}
	service, err := NewService(nil, WithAPIBaseURL(api.URL), WithHTTPClient(api.Client()), WithEnvelopeFactory(factory))
	if err != nil {
		t.Fatal(err)
	}
	info, _ := service.GetInfo(context.Background(), &pluginv1.Empty{})
	refs := []*pluginv1.SecretReference{{Name: "token", Handle: "opaque-contract-handle"}}
	contracttest.Run(t, service, contracttest.Options{
		ExpectedInfo: info, ValidConfigJSON: configJSON,
		InvalidConfigJSON: []byte(`{"type":"wrong","settings":{}}`),
		FullSyncRequest: &pluginv1.SyncRequest{
			ConfigJson: configJSON, CallId: "full-call", Secrets: refs, MaxItemBytes: 1 << 20,
		},
		IncrementalSyncRequest: &pluginv1.SyncRequest{
			ConfigJson: configJSON, CallId: "incremental-call", Secrets: refs, MaxItemBytes: 1 << 20,
		},
	})

	mu.Lock()
	defer mu.Unlock()
	if len(secrets) < 3 {
		t.Fatalf("expected validation + sync secret resolutions, got %d", len(secrets))
	}
	for _, secret := range secrets {
		for _, value := range secret {
			if value != 0 {
				t.Fatal("service did not zero resolved secret bytes after call")
			}
		}
	}
	for _, config := range configs {
		if string(config) == "contract-token" || containsBytes(config, []byte("contract-token")) {
			t.Fatal("PluginService config_json carried a plaintext secret")
		}
	}
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 || len(haystack) < len(needle) {
		return false
	}
	for index := 0; index <= len(haystack)-len(needle); index++ {
		match := true
		for offset := range needle {
			if haystack[index+offset] != needle[offset] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
