package sandbox

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestCubeTerminalAdapterUsesNativePTYWireContract(t *testing.T) {
	t.Parallel()
	mock := newCubeMockServer(t)
	mock.SetExecutor(func(_, _ string, _ []string) (string, string, int) { return "", "", 0 })
	client := newTestCubeRemoteClient(t, mock)
	handle, err := client.Create(context.Background(), RemoteCreateRequest{
		TemplateID: "template-a",
		Timeout:    RemoteTimeoutPolicy{Mode: RemoteTimeoutServerDefault, Action: RemoteOnTimeoutKill},
	})
	if err != nil {
		t.Fatal(err)
	}

	stream, err := client.OpenPTY(context.Background(), handle, OpenPTYRequest{
		Cols: 100, Rows: 31, WorkDir: "/workspace/output", Env: map[string]string{"DEMO": "yes"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stream.ProviderID() != "1" {
		t.Fatalf("provider id=%q", stream.ProviderID())
	}
	awaitTerminalExit(t, stream)

	attached, err := client.AttachPTY(context.Background(), handle, "1", 2*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	awaitTerminalExit(t, attached)

	if err := client.SendPTYInput(context.Background(), handle, "1", []byte("echo hello\n")); err != nil {
		t.Fatal(err)
	}
	if err := client.ResizePTY(context.Background(), handle, "1", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := client.SignalPTY(context.Background(), handle, "1", TerminalSignalInterrupt); err != nil {
		t.Fatal(err)
	}
	if err := client.SignalPTY(context.Background(), handle, "1", TerminalSignalTerminate); err != nil {
		t.Fatal(err)
	}
	if err := client.SignalPTY(context.Background(), handle, "1", TerminalSignalKill); err != nil {
		t.Fatal(err)
	}

	mock.mu.Lock()
	history := append([]envdRequestRecord(nil), mock.envdHistory...)
	mock.mu.Unlock()
	start := requireEnvdRequest(t, history, "/process.Process/Start", 0)
	if start.headers.Get("Authorization") != "Basic "+base64.StdEncoding.EncodeToString([]byte(DefaultSandboxExecUser+":")) {
		t.Fatalf("PTY user authorization=%q", start.headers.Get("Authorization"))
	}
	if start.headers.Get("Connect-Timeout-Ms") != "86400000" {
		t.Fatalf("open timeout=%q", start.headers.Get("Connect-Timeout-Ms"))
	}
	startBody := decodeConnectJSON(t, start.body)
	process := startBody["process"].(map[string]any)
	pty := startBody["pty"].(map[string]any)
	size := pty["size"].(map[string]any)
	if process["cmd"] != "/bin/bash" || process["cwd"] != "/workspace/output" ||
		int(size["cols"].(float64)) != 100 || int(size["rows"].(float64)) != 31 {
		t.Fatalf("unexpected PTY start payload: %#v", startBody)
	}

	connect := requireEnvdRequest(t, history, "/process.Process/Connect", 0)
	if connect.headers.Get("Connect-Timeout-Ms") != "120000" {
		t.Fatalf("attach timeout=%q", connect.headers.Get("Connect-Timeout-Ms"))
	}
	assertJSONContains(t, decodeConnectJSON(t, connect.body), `"pid":1`)
	assertJSONContains(t, decodePlainJSON(t, requireEnvdRequest(t, history, "/process.Process/SendInput", 0).body), base64.StdEncoding.EncodeToString([]byte("echo hello\n")))
	assertJSONContains(t, decodePlainJSON(t, requireEnvdRequest(t, history, "/process.Process/SendInput", 1).body), base64.StdEncoding.EncodeToString([]byte{0x03}))
	assertJSONContains(t, decodePlainJSON(t, requireEnvdRequest(t, history, "/process.Process/Update", 0).body), `"cols":80`)
	assertJSONContains(t, decodePlainJSON(t, requireEnvdRequest(t, history, "/process.Process/Update", 0).body), `"rows":24`)
	assertJSONContains(t, decodePlainJSON(t, requireEnvdRequest(t, history, "/process.Process/SendSignal", 0).body), "SIGNAL_SIGKILL")

}

func awaitTerminalExit(t *testing.T, stream TerminalStream) {
	t.Helper()
	for range stream.Output() {
	}
	select {
	case exit, ok := <-stream.Exit():
		if !ok || exit.ExitCode != 0 || exit.Error != "" {
			t.Fatalf("exit=%+v ok=%v", exit, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for mock PTY exit")
	}
}

func requireEnvdRequest(t *testing.T, history []envdRequestRecord, suffix string, occurrence int) envdRequestRecord {
	t.Helper()
	for _, request := range history {
		if strings.HasSuffix(request.path, suffix) {
			if occurrence == 0 {
				return request
			}
			occurrence--
		}
	}
	t.Fatalf("missing envd request %s occurrence %d in %#v", suffix, occurrence, history)
	return envdRequestRecord{}
}

func decodeConnectJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	if len(body) < 5 {
		t.Fatalf("short Connect body: %x", body)
	}
	length := int(binary.BigEndian.Uint32(body[1:5]))
	if length < 0 || 5+length > len(body) {
		t.Fatalf("invalid Connect body length %d/%d", length, len(body))
	}
	return decodePlainJSON(t, body[5:5+length])
}

func decodePlainJSON(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatalf("decode JSON %q: %v", body, err)
	}
	return decoded
}

func assertJSONContains(t *testing.T, value map[string]any, needle string) {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), needle) {
		t.Fatalf("JSON %s does not contain %q", encoded, needle)
	}
}
