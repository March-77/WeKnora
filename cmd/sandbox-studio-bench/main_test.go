package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestPercentileUsesNearestRank(t *testing.T) {
	t.Parallel()
	values := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if got := percentile(values, 0.50); got != 10 {
		t.Fatalf("p50=%v", got)
	}
	if got := percentile(values, 0.95); got != 19 {
		t.Fatalf("p95=%v", got)
	}
}

func TestResolveWebSocketURLPreservesPublicSubpath(t *testing.T) {
	t.Parallel()
	base, err := url.Parse("https://example.com/localhub/weknora")
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveWebSocketURL(base, "/api/v1/sandbox-studio/ws?transport=websocket")
	if err != nil {
		t.Fatal(err)
	}
	if want := "wss://example.com/localhub/weknora/api/v1/sandbox-studio/ws?transport=websocket"; got.String() != want {
		t.Fatalf("url=%q want=%q", got, want)
	}

	alreadyPrefixed, err := resolveWebSocketURL(base, "/localhub/weknora/api/v1/sandbox-studio/ws")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(alreadyPrefixed.Path, "/localhub/weknora") != 1 {
		t.Fatalf("public subpath was duplicated: %s", alreadyPrefixed)
	}
}

func TestRunExercisesTicketWebSocketAndLatencyReport(t *testing.T) {
	t.Setenv("WEKNORA_BENCH_AUTHORIZATION", "Bearer benchmark-token")
	t.Setenv("WEKNORA_BENCH_API_KEY", "benchmark-api-key")

	const publicPrefix = "/localhub/weknora"
	signalReceived := make(chan struct{}, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc(publicPrefix+"/api/v1/sandbox-studio/sessions/session-1/tickets", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("ticket method=%s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer benchmark-token" {
			t.Errorf("authorization=%q", got)
		}
		if got := r.Header.Get("X-API-Key"); got != "benchmark-api-key" {
			t.Errorf("api key=%q", got)
		}
		if got := r.Header.Get("X-Tenant-ID"); got != "7" {
			t.Errorf("tenant=%q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"ticket": "one-use-ticket", "websocket_url": "/api/v1/sandbox-studio/ws",
		}})
	})
	mux.HandleFunc(publicPrefix+"/api/v1/sandbox-studio/ws", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("ticket"); got != "one-use-ticket" {
			t.Errorf("ticket=%q", got)
		}
		connection, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer connection.Close()
		for {
			var frame map[string]any
			if err := connection.ReadJSON(&frame); err != nil {
				return
			}
			switch frame["type"] {
			case "open":
				_ = connection.WriteJSON(map[string]any{"type": "open", "terminal_id": "term-1"})
			case "stdin":
				_ = connection.WriteJSON(map[string]any{
					"type": "stdout", "terminal_id": "term-1", "data": frame["data"],
				})
			case "signal":
				if frame["signal"] != "SIGTERM" {
					t.Errorf("signal=%v", frame["signal"])
				}
				signalReceived <- struct{}{}
				return
			}
		}
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := run(ctx, server.URL+publicPrefix, "session-1", "config-1", "7", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Samples) != 3 || got.P50MS < 0 || got.P95MS < got.P50MS || got.MaxMS < got.P95MS {
		t.Fatalf("invalid latency report: %+v", got)
	}
	select {
	case <-signalReceived:
	case <-time.After(time.Second):
		t.Fatal("benchmark did not terminate its terminal")
	}
}
