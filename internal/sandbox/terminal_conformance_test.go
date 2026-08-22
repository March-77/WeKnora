package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

// runLivePTYConformance is shared by the Cube and E2B tagged integration
// suites. Keeping one scenario is intentional: provider parity is part of the
// Studio contract, rather than two independently drifting smoke tests.
func runLivePTYConformance(
	t *testing.T,
	ctx context.Context,
	client RemoteSandboxClient,
	handle RemoteSandboxHandle,
) {
	t.Helper()
	terminal, ok := client.(RemoteTerminalCapable)
	if !ok {
		t.Fatalf("%s client does not implement RemoteTerminalCapable", client.Provider())
	}

	stream, err := terminal.OpenPTY(ctx, handle, OpenPTYRequest{
		Cols: 80, Rows: 24, WorkDir: "/tmp", User: DefaultSandboxExecUser,
		Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatalf("OpenPTY: %v", err)
	}
	providerID := stream.ProviderID()
	if providerID == "" {
		t.Fatal("OpenPTY returned an empty provider ID")
	}
	first := newPTYTranscript(stream)
	marker1 := fmt.Sprintf("WEKNORA_PTY_OPEN_%d", time.Now().UnixNano())
	if err := terminal.SendPTYInput(ctx, handle, providerID, []byte("printf '"+marker1+"\\n'\n")); err != nil {
		t.Fatalf("SendPTYInput after open: %v", err)
	}
	first.expect(t, marker1, 20*time.Second)
	if err := terminal.ResizePTY(ctx, handle, providerID, 113, 37); err != nil {
		t.Fatalf("ResizePTY: %v", err)
	}
	if err := stream.Disconnect(); err != nil {
		t.Fatalf("Disconnect: %v", err)
	}
	first.waitDone(t, 10*time.Second)

	attached, err := terminal.AttachPTY(ctx, handle, providerID, 2*time.Minute)
	if err != nil {
		t.Fatalf("AttachPTY: %v", err)
	}
	if attached.ProviderID() != providerID {
		t.Fatalf("AttachPTY provider ID = %q, want %q", attached.ProviderID(), providerID)
	}
	second := newPTYTranscript(attached)
	marker2 := fmt.Sprintf("WEKNORA_PTY_ATTACH_%d", time.Now().UnixNano())
	if err := terminal.SendPTYInput(ctx, handle, providerID, []byte("printf '"+marker2+"\\n'\n")); err != nil {
		t.Fatalf("SendPTYInput after attach: %v", err)
	}
	second.expect(t, marker2, 20*time.Second)

	if err := terminal.SendPTYInput(ctx, handle, providerID, []byte("sleep 30\n")); err != nil {
		t.Fatalf("start interrupt target: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	if err := terminal.SignalPTY(ctx, handle, providerID, TerminalSignalInterrupt); err != nil {
		t.Fatalf("SignalPTY(SIGINT): %v", err)
	}
	marker3 := fmt.Sprintf("WEKNORA_PTY_SIGNAL_%d", time.Now().UnixNano())
	if err := terminal.SendPTYInput(ctx, handle, providerID, []byte("printf '"+marker3+"\\n'\n")); err != nil {
		t.Fatalf("SendPTYInput after SIGINT: %v", err)
	}
	second.expect(t, marker3, 20*time.Second)

	if err := terminal.SendPTYInput(ctx, handle, providerID, []byte("exit 7\n")); err != nil {
		t.Fatalf("exit terminal: %v", err)
	}
	select {
	case exit, ok := <-attached.Exit():
		if !ok {
			t.Fatal("terminal exit stream closed without an exit value")
		}
		if exit.ExitCode != 7 {
			t.Fatalf("terminal exit code = %d, want 7 (error=%q)", exit.ExitCode, exit.Error)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("timed out waiting for terminal exit")
	}
	second.waitDone(t, 10*time.Second)
}

type ptyTranscript struct {
	mu     sync.Mutex
	buffer bytes.Buffer
	update chan struct{}
	done   chan struct{}
}

func newPTYTranscript(stream TerminalStream) *ptyTranscript {
	transcript := &ptyTranscript{update: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(transcript.done)
		for chunk := range stream.Output() {
			transcript.mu.Lock()
			_, _ = transcript.buffer.Write(chunk)
			transcript.mu.Unlock()
			select {
			case transcript.update <- struct{}{}:
			default:
			}
		}
	}()
	return transcript
}

func (p *ptyTranscript) expect(t *testing.T, marker string, timeout time.Duration) {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		p.mu.Lock()
		found := bytes.Contains(p.buffer.Bytes(), []byte(marker))
		p.mu.Unlock()
		if found {
			return
		}
		select {
		case <-p.update:
		case <-p.done:
			p.mu.Lock()
			output := p.buffer.String()
			p.mu.Unlock()
			t.Fatalf("terminal output closed before marker %q; output=%q", marker, output)
		case <-deadline.C:
			p.mu.Lock()
			output := p.buffer.String()
			p.mu.Unlock()
			t.Fatalf("timed out waiting for marker %q; output=%q", marker, output)
		}
	}
}

func (p *ptyTranscript) waitDone(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case <-p.done:
	case <-time.After(timeout):
		t.Fatal("timed out waiting for terminal output stream to close")
	}
}
