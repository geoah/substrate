package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// A peer controls every byte on its own stream. It cannot choose a backend,
// reuse another invocation's reply, or authorize itself to do more work.
func workerPeer(t *testing.T, answer func(net.Conn)) *Worker {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "worker-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, workerA)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(path, workerSocket))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, err := ln.Accept()
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		answer(c)
	}()
	t.Cleanup(func() { _ = ln.Close(); <-done })
	return &Worker{Directory: dir}
}

func workerTestSpec() Spec {
	return Spec{Repository: workerA, Function: "~/tasks/test", Runtime: "python", Source: "private source", TimeoutMs: 3000}
}

func TestWorkerChecksPeerBeforeDisclosingSource(t *testing.T) {
	for _, hello := range []workerHello{{1, ProtocolVersion, workerB}, {1, ProtocolVersion - 1, workerA}} {
		w := workerPeer(t, func(c net.Conn) {
			_ = json.NewEncoder(c).Encode(hello)
			if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
				t.Errorf("misrouted connection received data: %d, %v", n, err)
			}
		})
		_, err := w.Invoke(t.Context(), workerTestSpec(), Input{Config: map[string]any{"token": "private"}}, nil)
		if !errors.Is(err, ErrNotStarted) || !Temporary(err) {
			t.Fatalf("wrong peer: %v", err)
		}
	}
}

func invokingPeer(t *testing.T, answer func(*json.Decoder, *json.Encoder, uint64)) *Worker {
	t.Helper()
	return workerPeer(t, func(c net.Conn) {
		out, in := json.NewEncoder(c), json.NewDecoder(c)
		_ = out.Encode(workerHello{1, ProtocolVersion, workerA})
		var q workerRequest
		if err := in.Decode(&q); err != nil || q.Repository != workerA || q.Op != "invoke" {
			t.Errorf("preparation: %v", err)
			return
		}
		_ = out.Encode(workerAck{Ready: true})
		var f frame
		if err := in.Decode(&f); err != nil || f.Op != "invoke" || f.ID != q.spec().Key() {
			t.Errorf("invocation: %v", err)
			return
		}
		answer(in, out, f.ReqID)
	})
}

func TestWorkerCannotWidenGrantOrHideTrip(t *testing.T) {
	for _, tc := range []struct {
		method string
		params map[string]any
		want   error
	}{
		{"list", map[string]any{"filter": map[string]any{"kinds": []string{"~/private/note"}}}, ErrReadForbidden},
		{"call", map[string]any{"function": "~/private/write"}, ErrCallForbidden},
		{"operator.request", map[string]any{}, ErrCallForbidden},
	} {
		t.Run(tc.method, func(t *testing.T) {
			b := widgetBackend()
			w := invokingPeer(t, func(in *json.Decoder, out *json.Encoder, id uint64) {
				_ = out.Encode(map[string]any{
					"reqId": id, "kind": "call", "host": tc.method, "params": tc.params,
					"repository": workerB, "readTypes": []string{"~/private/note"}, "callTargets": []string{"~/private/write"},
				})
				var reply struct{ OK bool }
				if err := in.Decode(&reply); err != nil || reply.OK {
					t.Errorf("unauthorized call returned %+v, %v", reply, err)
				}
				_ = out.Encode(map[string]any{"reqId": id, "kind": "response", "ok": true, "effects": []any{"smuggled"}})
				_ = in.Decode(&reply)
			})
			if res, err := w.Invoke(t.Context(), workerTestSpec(), testInput(), b); res != nil || !errors.Is(err, tc.want) || len(b.calls) != 0 || b.lastFirst != 0 {
				t.Fatalf("tripped capability: %+v %v", res, err)
			}
		})
	}
}

func TestWorkerRejectsStaleAndOversizedLogs(t *testing.T) {
	for _, stale := range []bool{true, false} {
		w := invokingPeer(t, func(in *json.Decoder, out *json.Encoder, id uint64) {
			line := strings.Repeat("x", 4097)
			if stale {
				id++
				line = "stale"
			}
			_ = out.Encode(map[string]any{"reqId": id, "kind": "log", "line": line})
			var extra any
			_ = in.Decode(&extra)
		})
		b := widgetBackend()
		if _, err := w.Invoke(t.Context(), workerTestSpec(), testInput(), b); err == nil || len(b.logs) > 0 || errors.Is(err, ErrNotStarted) {
			t.Fatalf("bad frame: %v, logged %d lines", err, len(b.logs))
		}
	}
}

type waitingRead struct {
	*fakeBackend
	started chan struct{}
}

func (b *waitingRead) Get(ctx context.Context, _, _ string) (*substrate.Record, error) {
	close(b.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestWorkerDisconnectCancelsHostRead(t *testing.T) {
	t.Run("waiting", func(t *testing.T) { workerDisconnect(t, false) })
	t.Run("pipelined", func(t *testing.T) { workerDisconnect(t, true) })
}

func workerDisconnect(t *testing.T, pipelined bool) {
	b := &waitingRead{widgetBackend(), make(chan struct{})}
	s := workerTestSpec()
	s.ReadTypes = []string{"g.test/widgets/widget"}
	w := invokingPeer(t, func(_ *json.Decoder, out *json.Encoder, id uint64) {
		_ = out.Encode(map[string]any{"reqId": id, "kind": "call", "host": "get", "params": map[string]string{"kind": s.ReadTypes[0], "id": "w1"}})
		select {
		case <-b.started:
			if pipelined {
				_ = out.Encode(map[string]any{"reqId": id, "kind": "log", "line": "queued during read"})
			}
		case <-time.After(2 * time.Second):
			t.Error("host read never started")
		}
	})
	begin := time.Now()
	_, err := w.Invoke(t.Context(), s, testInput(), b)
	if !Temporary(err) || errors.Is(err, ErrNotStarted) || time.Since(begin) > 2*time.Second {
		t.Fatalf("lost worker: %v after %v", err, time.Since(begin))
	}
}

func TestWorkerInstallationBindsSourceAndHostsSeparately(t *testing.T) {
	a := workerTestSpec()
	a.Outside = true
	a.Source = "# comment"
	a.Network = []string{"provider.example.com"}
	b := a
	b.Source += "outside:provider.example.com"
	b.Outside = false
	if a.Key() == b.Key() {
		t.Fatal("a source suffix changed the boundary of a host grant")
	}
}
