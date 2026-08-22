package sandbox

import (
	"testing"
	"time"
)

func TestExecutionHubScopesReplayAndReportsTruncation(t *testing.T) {
	t.Parallel()
	hub := NewExecutionHub(2)
	for _, value := range []string{"one", "two", "three"} {
		hub.Publish(ExecutionEvent{TenantID: 1, SessionID: "s", Type: ExecutionEventStdout, Data: []byte(value)})
	}
	hub.Publish(ExecutionEvent{TenantID: 2, SessionID: "s", Type: ExecutionEventStdout, Data: []byte("other")})

	sub := hub.Subscribe(1, "s", 0, 2)
	defer sub.Close()
	if len(sub.Replay) != 2 || string(sub.Replay[0].Data) != "two" || string(sub.Replay[1].Data) != "three" {
		t.Fatalf("unexpected replay: %+v", sub.Replay)
	}
	if sub.Truncated {
		t.Fatal("a zero cursor requests the available tail and is not classified as truncated")
	}

	truncated := hub.Subscribe(1, "s", 1, 2)
	defer truncated.Close()
	if truncated.Truncated {
		t.Fatal("sequence 2 is still the earliest retained event")
	}
	veryOld := hub.Subscribe(1, "s", 0, 2)
	defer veryOld.Close()
	if len(veryOld.Replay) != 2 {
		t.Fatalf("tail replay length=%d", len(veryOld.Replay))
	}

	published := hub.Publish(ExecutionEvent{TenantID: 1, SessionID: "s", Type: ExecutionEventStderr, Data: []byte("live")})
	select {
	case live := <-sub.Events:
		if live.Sequence != published.Sequence || string(live.Data) != "live" {
			t.Fatalf("live=%+v published=%+v", live, published)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for scoped live event")
	}
}

func TestExecutionHubMarksCursorOlderThanRetainedRing(t *testing.T) {
	t.Parallel()
	hub := NewExecutionHub(2)
	for i := 0; i < 4; i++ {
		hub.Publish(ExecutionEvent{TenantID: 1, SessionID: "s", Type: ExecutionEventStdout})
	}
	sub := hub.Subscribe(1, "s", 1, 1)
	defer sub.Close()
	if !sub.Truncated {
		t.Fatal("cursor before the retained ring must be marked truncated")
	}
}
