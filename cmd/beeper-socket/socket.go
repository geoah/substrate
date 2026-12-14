package main

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

type frame struct {
	Type    string   `json:"type"`
	ChatIDs []string `json:"chatIDs"`
	ChatID  string   `json:"chatID"`
	IDs     []string `json:"ids"`
	Seq     uint64   `json:"seq"`
	Entries []struct {
		ID string `json:"id"`
	} `json:"entries"`
}

func (b *bridge) rescan() {
	select {
	case b.reconcile <- struct{}{}:
	default:
	}
}

func (b *bridge) watch(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		b.session(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > time.Minute {
			delay = time.Second
		}
		slog.Warn("Beeper subscription unavailable", "retry", delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(time.Minute, 2*delay)
	}
}

func (b *bridge) session(ctx context.Context) {
	dialer := websocket.Dialer{HandshakeTimeout: 8 * time.Second}
	conn, response, err := dialer.DialContext(ctx, "ws"+strings.TrimPrefix(b.base, "http")+"/v1/ws",
		http.Header{"Authorization": {"Bearer " + b.token}})
	if response != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	conn.SetReadLimit(8 << 20)
	deadline := time.Now().Add(10 * time.Second)
	_ = conn.SetReadDeadline(deadline)
	_ = conn.SetWriteDeadline(deadline)
	var ready, ack frame
	if conn.ReadJSON(&ready) != nil || ready.Type != "ready" ||
		conn.WriteJSON(frameSubscription) != nil ||
		conn.ReadJSON(&ack) != nil || ack.Type != "subscriptions.updated" || !slices.Equal(ack.ChatIDs, []string{"*"}) {
		return
	}

	b.connected.Store(true)
	defer b.connected.Store(false)
	slog.Info("subscribed to Beeper")
	b.rescan() // seq starts over on every connection. Beeper offers no replay.
	extend := func(string) error { return conn.SetReadDeadline(time.Now().Add(time.Minute)) }
	_ = extend("")
	conn.SetPongHandler(extend)
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	var seq uint64
	for {
		var f frame
		if conn.ReadJSON(&f) != nil || f.Type == "error" {
			return
		}
		if f.Seq != 0 {
			if f.Seq <= seq {
				continue
			}
			if f.Seq != seq+1 {
				b.rescan()
			}
			seq = f.Seq
		}
		switch f.Type {
		case "message.upserted", "message.deleted":
			for _, entry := range f.Entries {
				if entry.ID != "" {
					f.IDs = append(f.IDs, entry.ID)
				}
			}
		case "chat.upserted", "chat.deleted":
			f.IDs = nil // chat ids, never message ids
		default:
			continue
		}
		if f.ChatID == "" {
			b.rescan()
			continue
		}
		for {
			n := min(len(f.IDs), maxIDs)
			select {
			case b.live <- hint{Version: 1, ChatID: f.ChatID, IDs: f.IDs[:n:n], Event: true}:
			case <-ctx.Done():
				return
			}
			f.IDs = f.IDs[n:]
			if len(f.IDs) == 0 {
				break
			}
		}
	}
}

var frameSubscription = map[string]any{"type": "subscriptions.set", "chatIDs": []string{"*"}}
