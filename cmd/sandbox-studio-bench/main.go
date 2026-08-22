package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type ticketEnvelope struct {
	Data struct {
		Ticket       string `json:"ticket"`
		WebSocketURL string `json:"websocket_url"`
	} `json:"data"`
}

type serverFrame struct {
	Type       string `json:"type"`
	TerminalID string `json:"terminal_id"`
	Data       string `json:"data"`
	Message    string `json:"message"`
	Fatal      bool   `json:"fatal"`
}

type sample struct {
	Index     int     `json:"index"`
	LatencyMS float64 `json:"latency_ms"`
}

type report struct {
	GeneratedAt     time.Time `json:"generated_at"`
	BaseURL         string    `json:"base_url"`
	SessionID       string    `json:"session_id"`
	SandboxConfigID string    `json:"sandbox_config_id,omitempty"`
	Samples         []sample  `json:"samples"`
	P50MS           float64   `json:"p50_ms"`
	P95MS           float64   `json:"p95_ms"`
	MaxMS           float64   `json:"max_ms"`
}

func main() {
	baseURL := flag.String("base-url", "http://127.0.0.1:8080", "WeKnora public base URL")
	sessionID := flag.String("session-id", "", "owned session UUID")
	configID := flag.String("sandbox-config-id", "", "Cube/E2B tenant sandbox config UUID")
	tenantID := flag.String("tenant-id", "", "optional X-Tenant-ID header value")
	sampleCount := flag.Int("samples", 30, "number of command first-byte samples")
	output := flag.String("output", "", "optional raw JSON output path")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	result, err := run(ctx, strings.TrimRight(*baseURL, "/"), *sessionID, *configID, *tenantID, *sampleCount)
	if err != nil {
		fmt.Fprintln(os.Stderr, "sandbox-studio-bench:", err)
		os.Exit(1)
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoded = append(encoded, '\n')
	if *output != "" {
		if err := os.WriteFile(*output, encoded, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	_, _ = os.Stdout.Write(encoded)
}

func run(
	ctx context.Context, baseURL, sessionID, configID, tenantID string, count int,
) (*report, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("--session-id is required")
	}
	if count < 1 || count > 1000 {
		return nil, errors.New("--samples must be between 1 and 1000")
	}
	originURL, err := url.Parse(baseURL)
	if err != nil || originURL.Host == "" || (originURL.Scheme != "http" && originURL.Scheme != "https") {
		return nil, errors.New("--base-url must be an absolute HTTP(S) URL")
	}
	origin := originURL.Scheme + "://" + originURL.Host
	ticketURL := fmt.Sprintf("%s/api/v1/sandbox-studio/sessions/%s/tickets", baseURL, url.PathEscape(sessionID))
	body, _ := json.Marshal(map[string]string{"sandbox_config_id": configID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ticketURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	if authorization := strings.TrimSpace(os.Getenv("WEKNORA_BENCH_AUTHORIZATION")); authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if apiKey := strings.TrimSpace(os.Getenv("WEKNORA_BENCH_API_KEY")); apiKey != "" {
		req.Header.Set("X-API-Key", apiKey)
	}
	if tenantID != "" {
		req.Header.Set("X-Tenant-ID", tenantID)
	}
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("ticket status=%d body=%s", response.StatusCode, strings.TrimSpace(string(payload)))
	}
	var ticket ticketEnvelope
	if err := json.Unmarshal(payload, &ticket); err != nil || ticket.Data.Ticket == "" {
		return nil, errors.New("ticket response is invalid")
	}
	wsPath := ticket.Data.WebSocketURL
	if wsPath == "" {
		wsPath = "/api/v1/sandbox-studio/ws"
	}
	wsURL, err := resolveWebSocketURL(originURL, wsPath)
	if err != nil {
		return nil, err
	}
	query := wsURL.Query()
	query.Set("ticket", ticket.Data.Ticket)
	wsURL.RawQuery = query.Encode()
	header := http.Header{"Origin": []string{origin}}
	connection, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL.String(), header)
	if err != nil {
		return nil, err
	}
	defer connection.Close()
	if err := connection.WriteJSON(map[string]any{
		"type": "open", "session_id": sessionID, "cols": 120, "rows": 32,
	}); err != nil {
		return nil, err
	}
	terminalID, err := awaitOpen(connection, 20*time.Second)
	if err != nil {
		return nil, err
	}

	result := &report{
		GeneratedAt: time.Now().UTC(), BaseURL: baseURL, SessionID: sessionID,
		SandboxConfigID: configID, Samples: make([]sample, 0, count),
	}
	latencies := make([]float64, 0, count)
	for index := 0; index < count; index++ {
		marker := fmt.Sprintf("__WEKNORA_BENCH_%d_%d__", index, time.Now().UnixNano())
		started := time.Now()
		if err := connection.WriteJSON(map[string]any{
			"type": "stdin", "terminal_id": terminalID,
			"data": base64.StdEncoding.EncodeToString([]byte("printf '" + marker + "\\n'\n")),
		}); err != nil {
			return nil, err
		}
		if err := awaitMarker(connection, marker, 20*time.Second); err != nil {
			return nil, err
		}
		latency := float64(time.Since(started).Microseconds()) / 1000
		result.Samples = append(result.Samples, sample{Index: index, LatencyMS: latency})
		latencies = append(latencies, latency)
	}
	_ = connection.WriteJSON(map[string]any{"type": "signal", "terminal_id": terminalID, "signal": "SIGTERM"})
	sort.Float64s(latencies)
	result.P50MS = percentile(latencies, 0.50)
	result.P95MS = percentile(latencies, 0.95)
	result.MaxMS = latencies[len(latencies)-1]
	return result, nil
}

// resolveWebSocketURL mirrors the browser client's BASE_URL-aware resolution.
// The API intentionally returns an application-root path, while LocalHub and
// reverse-proxy deployments can expose WeKnora below a public subpath.
func resolveWebSocketURL(baseURL *url.URL, raw string) (*url.URL, error) {
	if baseURL == nil {
		return nil, errors.New("missing base URL")
	}
	reference, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, err
	}
	if reference.String() == "" {
		return nil, errors.New("missing websocket URL")
	}

	resolved := reference
	if !reference.IsAbs() {
		base := *baseURL
		base.RawQuery = ""
		base.Fragment = ""
		basePath := strings.TrimSuffix(base.Path, "/")
		if basePath == "" {
			basePath = "/"
		}
		if strings.HasPrefix(reference.Path, "/") && basePath != "/" &&
			reference.Path != basePath && !strings.HasPrefix(reference.Path, basePath+"/") {
			copyOfReference := *reference
			copyOfReference.Path = basePath + reference.Path
			reference = &copyOfReference
		}
		base.Path = strings.TrimSuffix(base.Path, "/") + "/"
		resolved = base.ResolveReference(reference)
	}
	switch resolved.Scheme {
	case "https":
		resolved.Scheme = "wss"
	case "http":
		resolved.Scheme = "ws"
	case "ws", "wss":
	default:
		return nil, fmt.Errorf("unsupported websocket URL scheme %q", resolved.Scheme)
	}
	if resolved.Host == "" {
		return nil, errors.New("websocket URL has no host")
	}
	return resolved, nil
}

func awaitOpen(connection *websocket.Conn, timeout time.Duration) (string, error) {
	_ = connection.SetReadDeadline(time.Now().Add(timeout))
	for {
		var frame serverFrame
		if err := connection.ReadJSON(&frame); err != nil {
			return "", err
		}
		if frame.Type == "error" && frame.Fatal {
			return "", errors.New(frame.Message)
		}
		if frame.Type == "open" && frame.TerminalID != "" {
			return frame.TerminalID, nil
		}
	}
}

func awaitMarker(connection *websocket.Conn, marker string, timeout time.Duration) error {
	_ = connection.SetReadDeadline(time.Now().Add(timeout))
	for {
		var frame serverFrame
		if err := connection.ReadJSON(&frame); err != nil {
			return err
		}
		if frame.Type == "error" && frame.Fatal {
			return errors.New(frame.Message)
		}
		if frame.Type != "stdout" && frame.Type != "stderr" {
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(frame.Data)
		if err == nil && strings.Contains(string(decoded), marker) {
			return nil
		}
	}
}

func percentile(sorted []float64, fraction float64) float64 {
	index := int(float64(len(sorted))*fraction + 0.999999)
	if index < 1 {
		index = 1
	}
	if index > len(sorted) {
		index = len(sorted)
	}
	return sorted[index-1]
}
