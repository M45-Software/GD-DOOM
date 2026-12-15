package netgame

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"gddoom/internal/demo"
)

func TestServerDrainsQueuedInputBeforeFinalizingTic(t *testing.T) {
	match, world := newTestMatch(t)
	id, welcome := joinTestMatch(t, match)
	server, err := NewServer(match)
	if err != nil {
		t.Fatal(err)
	}
	server.incoming <- clientMessage{id: id, batch: InputBatch{
		Epoch:  welcome.Epoch,
		Inputs: []Input{{Tick: 1, Sequence: 1, Command: demo.Tic{Forward: 12}}},
	}}
	server.drainQueuedInputs()
	if _, err := match.Step(); err != nil {
		t.Fatal(err)
	}
	if got := world.last[welcome.PlayerID].Forward; got != 12 {
		t.Fatalf("first tick used forward %d, want queued input 12", got)
	}
}

func TestServerUsageLogsSuccessfulConnectionWithoutPlayerName(t *testing.T) {
	match, _ := newTestMatch(t)
	server, err := NewServer(match)
	if err != nil {
		t.Fatal(err)
	}
	var usage bytes.Buffer
	if err := server.SetUsageLog(&usage); err != nil {
		t.Fatal(err)
	}
	listener := newPipeListener()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, listener) }()

	rejected := listener.dial(t)
	if err := writeStreamMessage(rejected, Hello{Compatibility: "wrong-content", Name: "Hidden Name"}); err != nil {
		t.Fatal(err)
	}
	if reply, err := readGameplayTestMessage(rejected); err != nil {
		t.Fatal(err)
	} else if _, ok := reply.(Disconnect); !ok {
		t.Fatalf("rejected handshake got %T", reply)
	}
	rejected.Close()

	client := listener.dial(t)
	if err := writeStreamMessage(client, Hello{Compatibility: "test-content", Name: "Hidden Name"}); err != nil {
		t.Fatal(err)
	}
	if reply, err := readGameplayTestMessage(client); err != nil {
		t.Fatal(err)
	} else if _, ok := reply.(Welcome); !ok {
		t.Fatalf("accepted handshake got %T", reply)
	}
	if err := writeStreamMessage(client, Disconnect{Reason: "Leaving"}); err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := readGameplayTestMessage(client); err != nil {
			break
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}

	lines := strings.Split(strings.TrimSpace(usage.String()), "\n")
	if len(lines) != 2 ||
		!strings.HasPrefix(lines[0], UsageLogPrefix+"event=join epoch=63 connection=1 role=player") ||
		!strings.HasPrefix(lines[1], UsageLogPrefix+"event=disconnect epoch=63 connection=1 role=player reason=left duration_ms=") ||
		strings.Contains(usage.String(), "Hidden Name") {
		t.Fatalf("usage log = %q", usage.String())
	}
}
