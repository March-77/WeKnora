package githubplugin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
)

type githubFixture struct {
	mu           sync.Mutex
	treeSHA      string
	etag         string
	blobs        map[string]string
	contents     map[string][]byte
	treeRequests int
	blobRequests int
	statuses     []int
}

func newGitHubFixture() *githubFixture {
	return &githubFixture{treeSHA: "tree-1", etag: `"tree-1"`, blobs: map[string]string{}, contents: map[string][]byte{}}
}

func (f *githubFixture) serveHTTP(writer http.ResponseWriter, request *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if request.Header.Get("Authorization") != "Bearer fixture-token" {
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
		return
	}
	if len(f.statuses) > 0 {
		status := f.statuses[0]
		f.statuses = f.statuses[1:]
		if status != http.StatusOK {
			writer.Header().Set("Retry-After", "0")
			writer.Header().Set("X-RateLimit-Remaining", "0")
			writer.WriteHeader(status)
			return
		}
	}
	if strings.Contains(request.URL.Path, "/git/trees/") {
		f.treeRequests++
		if request.Header.Get("If-None-Match") == f.etag {
			writer.WriteHeader(http.StatusNotModified)
			return
		}
		paths := make([]string, 0, len(f.blobs))
		for path := range f.blobs {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		entries := make([]treeEntry, 0, len(paths))
		for _, path := range paths {
			sha := f.blobs[path]
			entries = append(entries, treeEntry{Path: path, Type: "blob", SHA: sha, Size: int64(len(f.contents[sha]))})
		}
		writer.Header().Set("ETag", f.etag)
		_ = json.NewEncoder(writer).Encode(treeResponse{SHA: f.treeSHA, Tree: entries})
		return
	}
	if strings.Contains(request.URL.Path, "/git/blobs/") {
		f.blobRequests++
		sha := request.URL.Path[strings.LastIndex(request.URL.Path, "/")+1:]
		content, ok := f.contents[sha]
		if !ok {
			http.NotFound(writer, request)
			return
		}
		_ = json.NewEncoder(writer).Encode(blobResponse{
			SHA: sha, Encoding: "base64", Content: base64.StdEncoding.EncodeToString(content), Size: int64(len(content)),
		})
		return
	}
	if request.URL.Path == "/repos/acme/docs" {
		_ = json.NewEncoder(writer).Encode(map[string]string{"full_name": "acme/docs"})
		return
	}
	http.NotFound(writer, request)
}

func (f *githubFixture) setFiles(treeSHA string, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.treeSHA = treeSHA
	f.etag = `"` + treeSHA + `"`
	f.blobs = make(map[string]string, len(files))
	for path, content := range files {
		sum := sha256.Sum256([]byte(content))
		sha := fmt.Sprintf("sha-%x", sum[:8])
		f.blobs[path] = sha
		f.contents[sha] = []byte(content)
	}
}

type captureSender struct {
	events     []*pluginv1.SyncEvent
	failItemAt int
	items      int
}

func (s *captureSender) Send(event *pluginv1.SyncEvent) error {
	if event.GetItem() != nil {
		s.items++
		if s.failItemAt > 0 && s.items == s.failItemAt {
			return context.Canceled
		}
	}
	s.events = append(s.events, event)
	return nil
}

func newSyncTestService(t *testing.T, fixture *githubFixture) *Service {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(fixture.serveHTTP))
	t.Cleanup(server.Close)
	api, err := newGitHubAPI(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	api.sleep = func(context.Context, time.Duration) error { return nil }
	return &Service{api: api}
}

func syncTestConfig() datasourceConfig {
	return datasourceConfig{Type: "github_plugin", Settings: Settings{Owner: "acme", Repository: "docs", Ref: "main"}}
}

func checkpointCursor(t *testing.T, sender *captureSender) *Cursor {
	t.Helper()
	if len(sender.events) == 0 || sender.events[len(sender.events)-1].GetCheckpoint() == nil {
		t.Fatal("final checkpoint missing")
	}
	var cursor Cursor
	if err := json.Unmarshal(sender.events[len(sender.events)-1].GetCheckpoint().GetCursorJson(), &cursor); err != nil {
		t.Fatal(err)
	}
	return &cursor
}

func TestIncrementalSyncFetchesTenThenOnlyOneChangedBlob(t *testing.T) {
	fixture := newGitHubFixture()
	files := make(map[string]string)
	for index := 0; index < 10; index++ {
		files[fmt.Sprintf("docs/%02d.md", index)] = fmt.Sprintf("version one %d", index)
	}
	fixture.setFiles("tree-1", files)
	service := newSyncTestService(t, fixture)

	firstSender := &captureSender{}
	firstEmitter, _ := pluginsdk.NewSyncEmitter(firstSender)
	count, err := service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), nil, firstEmitter)
	if err != nil {
		t.Fatal(err)
	}
	if count != 10 || firstSender.items != 10 || fixture.blobRequests != 10 {
		t.Fatalf("first sync count/items/blob requests = %d/%d/%d", count, firstSender.items, fixture.blobRequests)
	}
	firstCursor := checkpointCursor(t, firstSender)

	files["docs/03.md"] = "version two only this file changed"
	fixture.setFiles("tree-2", files)
	before := fixture.blobRequests
	secondSender := &captureSender{}
	secondEmitter, _ := pluginsdk.NewSyncEmitter(secondSender)
	count, err = service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), firstCursor, secondEmitter)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || secondSender.items != 1 || fixture.blobRequests-before != 1 {
		t.Fatalf("incremental count/items/new blob requests = %d/%d/%d", count, secondSender.items, fixture.blobRequests-before)
	}
	item := secondSender.events[0].GetItem()
	if item.GetMetadata()["path"] != "docs/03.md" || item.GetIsDeleted() {
		t.Fatalf("unexpected incremental item: %#v", item)
	}
}

func TestIncrementalSyncEmitsTombstoneAndETagNoop(t *testing.T) {
	fixture := newGitHubFixture()
	fixture.setFiles("tree-1", map[string]string{"keep.md": "keep", "remove.md": "remove"})
	service := newSyncTestService(t, fixture)
	first := &captureSender{}
	emitter, _ := pluginsdk.NewSyncEmitter(first)
	_, err := service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), nil, emitter)
	if err != nil {
		t.Fatal(err)
	}
	cursor := checkpointCursor(t, first)

	fixture.setFiles("tree-2", map[string]string{"keep.md": "keep"})
	before := fixture.blobRequests
	deleted := &captureSender{}
	emitter, _ = pluginsdk.NewSyncEmitter(deleted)
	count, err := service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), cursor, emitter)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || fixture.blobRequests != before || !deleted.events[0].GetItem().GetIsDeleted() {
		t.Fatalf("deletion did not emit one fetch-free tombstone: count=%d", count)
	}
	cursor = checkpointCursor(t, deleted)

	noop := &captureSender{}
	emitter, _ = pluginsdk.NewSyncEmitter(noop)
	count, err = service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), cursor, emitter)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || noop.items != 0 || len(noop.events) != 1 || noop.events[0].GetCheckpoint() == nil {
		t.Fatalf("ETag no-op events=%#v count=%d", noop.events, count)
	}
}

func TestSyncFailureNeverEmitsCheckpoint(t *testing.T) {
	fixture := newGitHubFixture()
	fixture.setFiles("tree-1", map[string]string{"a.md": "a", "b.md": "b"})
	service := newSyncTestService(t, fixture)
	sender := &captureSender{failItemAt: 2}
	emitter, _ := pluginsdk.NewSyncEmitter(sender)
	_, err := service.syncRepository(context.Background(), syncTestConfig(), []byte("fixture-token"), nil, emitter)
	if err == nil {
		t.Fatal("expected item send failure")
	}
	for _, event := range sender.events {
		if event.GetCheckpoint() != nil {
			t.Fatal("checkpoint emitted after item delivery failure")
		}
	}
}

func TestGitHubRateLimitRetryUsesBoundedBackoff(t *testing.T) {
	fixture := newGitHubFixture()
	fixture.setFiles("tree-1", map[string]string{})
	fixture.statuses = []int{http.StatusTooManyRequests, http.StatusOK}
	service := newSyncTestService(t, fixture)
	sleeps := 0
	service.api.sleep = func(context.Context, time.Duration) error { sleeps++; return nil }
	_, _, _, err := service.api.getTree(context.Background(), syncTestConfig(), []byte("fixture-token"), "")
	if err != nil {
		t.Fatal(err)
	}
	if sleeps != 1 || fixture.treeRequests != 1 {
		t.Fatalf("sleep/tree requests = %d/%d", sleeps, fixture.treeRequests)
	}
}
