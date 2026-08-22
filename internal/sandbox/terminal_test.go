package sandbox

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagedTerminalStreamDeliversOutputBeforeExit(t *testing.T) {
	t.Parallel()
	stream := newManagedTerminalStream("42", func(onData func([]byte)) (int, error) {
		onData([]byte("first"))
		onData([]byte("second"))
		return 7, nil
	}, nil)

	var output []byte
	for chunk := range stream.Output() {
		output = append(output, chunk...)
	}
	if string(output) != "firstsecond" {
		t.Fatalf("output=%q", output)
	}
	exit, ok := <-stream.Exit()
	if !ok || exit.ExitCode != 7 || exit.ExitedAt.IsZero() {
		t.Fatalf("exit=%+v ok=%v", exit, ok)
	}
	if _, stillOpen := <-stream.Exit(); stillOpen {
		t.Fatal("exit channel must close after its single value")
	}
}

func TestManagedTerminalStreamDisconnectUnblocksAndSuppressesExit(t *testing.T) {
	t.Parallel()
	entered := make(chan struct{})
	var disconnectCalls atomic.Int32
	stream := newManagedTerminalStream("9", func(onData func([]byte)) (int, error) {
		close(entered)
		onData([]byte("blocked until disconnect"))
		return 0, errors.New("transport closed")
	}, func() error {
		disconnectCalls.Add(1)
		return nil
	})

	<-entered
	if err := stream.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if err := stream.Disconnect(); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-stream.Output():
		if ok {
			t.Fatal("detached output must not be delivered")
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect did not release blocked output delivery")
	}
	if _, ok := <-stream.Exit(); ok {
		t.Fatal("an intentional detach must not look like process exit")
	}
	if got := disconnectCalls.Load(); got != 1 {
		t.Fatalf("disconnect calls=%d", got)
	}
}

func TestTerminalStreamContextStopsHandshakeCancellationPropagation(t *testing.T) {
	t.Parallel()
	parent, cancelParent := context.WithCancel(context.Background())
	streamContext, cancelStream, stopPropagation := terminalStreamContext(parent)
	if !stopPropagation() {
		t.Fatal("handshake cancellation won unexpectedly")
	}
	cancelParent()
	select {
	case <-streamContext.Done():
		t.Fatal("successful stream remained coupled to request context")
	case <-time.After(20 * time.Millisecond):
	}
	cancelStream()
	select {
	case <-streamContext.Done():
	case <-time.After(time.Second):
		t.Fatal("stream cancel did not close context")
	}
}

func TestTerminalProviderPIDAndSizeValidation(t *testing.T) {
	t.Parallel()
	for _, invalid := range []string{"", "0", "-1", " 12", "12 ", "1.5", "4294967296"} {
		if _, err := parseTerminalProviderPID(invalid); err == nil {
			t.Errorf("provider PID %q was accepted", invalid)
		}
	}
	if got, err := parseTerminalProviderPID("4294967295"); err != nil || got != ^uint32(0) {
		t.Fatalf("max provider PID=%d err=%v", got, err)
	}
	cols, rows := normalizePTYSize(0, 0)
	if cols != defaultTerminalCols || rows != defaultTerminalRows {
		t.Fatalf("default PTY size=%dx%d", cols, rows)
	}
}

func TestTerminalSignalCommandUsesValidatedArgv(t *testing.T) {
	t.Parallel()
	client := newFakeRemoteClient(SandboxTypeCube)
	handle := &fakeRemoteHandle{id: "sandbox-1", provider: SandboxTypeCube}
	if err := terminalSignalCommand(context.Background(), client, handle, "321"); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.execRequests) != 1 {
		t.Fatalf("exec requests=%d", len(client.execRequests))
	}
	request := client.execRequests[0]
	if request.Command != "kill" || len(request.Args) != 2 || request.Args[0] != "-TERM" || request.Args[1] != "321" || request.Shell {
		t.Fatalf("unsafe signal request: %+v", request)
	}
}
