package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"
)

const (
	maxIDs         = 8
	scanInterval   = 5 * time.Minute
	repairInterval = 12 * time.Second
)

type hint struct {
	Version   int       `json:"version"`
	ChatID    string    `json:"chatID,omitempty"`
	Inventory *[]string `json:"inventory,omitempty"`
	IDs       []string  `json:"ids,omitempty"`
	Event     bool      `json:"event,omitempty"`
}

// Never reuse the webhook client to follow a redirect carrying a secret.
// Network errors can contain a URL, including the webhook key.
func (b *bridge) post(ctx context.Context, h hint) bool {
	data, _ := json.Marshal(h)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.hook, bytes.NewReader(data)) //nolint:gosec // G704: fixed operator URL validated by newBridge
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.key)
	res, err := b.client.Do(req) //nolint:gosec // G704: validated destination, redirects disabled
	if err != nil {
		return false
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusAccepted {
		return false
	}
	b.lastPost.Store(time.Now().Unix())
	return true
}

// Coalesce a short burst by chat and message. A slow receiver backpressures
// the reader, never the memory limit. Live work takes precedence over a scan.
func (b *bridge) deliver(ctx context.Context) {
	for ctx.Err() == nil {
		var first hint
		select {
		case <-ctx.Done():
			return
		case first = <-b.live:
		default:
			select {
			case <-ctx.Done():
				return
			case first = <-b.live:
			case first = <-b.repair:
			}
		}
		batch := []hint{first}
		timer := time.NewTimer(400 * time.Millisecond)
	collect:
		for range cap(b.live) {
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				break collect
			case h := <-b.live:
				batch = append(batch, h)
			}
		}
		timer.Stop()
		for _, h := range coalesce(batch) {
			for delay := time.Second; !b.post(ctx, h); delay = min(30*time.Second, delay*2) {
				slog.Warn("webhook unavailable", "retry", delay)
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
		}
	}
}

func coalesce(batch []hint) []hint {
	var out []hint
	ids := make(map[string][]string)
	events := make(map[string]bool)
	var order []string
	for _, h := range batch {
		if h.Inventory != nil {
			out = append(out, h)
			continue
		}
		if _, ok := ids[h.ChatID]; !ok {
			order = append(order, h.ChatID)
			ids[h.ChatID] = nil
		}
		events[h.ChatID] = events[h.ChatID] || h.Event
		for _, id := range h.IDs {
			if id != "" && !slices.Contains(ids[h.ChatID], id) {
				ids[h.ChatID] = append(ids[h.ChatID], id)
			}
		}
	}
	for _, chat := range order {
		for rest := ids[chat]; ; {
			n := min(len(rest), maxIDs)
			out = append(out, hint{Version: 1, ChatID: chat, IDs: rest[:n], Event: events[chat]})
			rest = rest[n:]
			if len(rest) == 0 {
				break
			}
		}
	}
	return out
}

type page struct {
	Items   []json.RawMessage `json:"items"`
	HasMore bool              `json:"hasMore"`
	Cursor  string            `json:"oldestCursor"`
}

func (b *bridge) chats(ctx context.Context, cursor string) (page, error) {
	var p page
	q := url.Values{"limit": {"200"}}
	if cursor != "" {
		q.Set("cursor", cursor)
		q.Set("direction", "before")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"/v1/chats?"+q.Encode(), nil) //nolint:gosec // G704: fixed private origin, cursor encoded as a query parameter
	if err != nil {
		return p, err
	}
	req.Header.Set("Authorization", "Bearer "+b.token)
	res, err := b.client.Do(req) //nolint:gosec // G704: validated destination, redirects disabled
	if err != nil {
		return p, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return p, errors.New("chat list unavailable")
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(&p)
	return p, err
}

type index map[string][sha256.Size]byte

// The first page includes the newest previews. Revisit that head even when
// the chat is unchanged (a non-preview message may have been edited), and
// rotate through the rest. A missing id is only a hint to GET the chat.
func (b *bridge) changes(ctx context.Context, previous index, round int) (index, []string, error) {
	current := make(index)
	var changed []string
	seen := map[string]bool{}
	for cursor := ""; ; {
		if seen[cursor] || len(seen) >= 500 {
			return nil, nil, errors.New("chat pagination stalled")
		}
		seen[cursor] = true
		p, err := b.chats(ctx, cursor)
		if err != nil {
			return nil, nil, err
		}
		if p.Items == nil {
			return nil, nil, errors.New("missing chat list")
		}
		for _, item := range p.Items {
			var c struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(item, &c) != nil || c.ID == "" {
				return nil, nil, errors.New("missing chat id")
			}
			if _, ok := current[c.ID]; ok {
				continue
			}
			sum := sha256.Sum256(item)
			if previous[c.ID] != sum || len(current) < 3 || len(current)%60 == round%60 {
				changed = append(changed, c.ID)
			}
			current[c.ID] = sum
		}
		if !p.HasMore {
			break
		}
		cursor = p.Cursor
	}
	for id := range previous {
		if _, ok := current[id]; !ok {
			changed = append(changed, id)
		}
	}
	return current, changed, nil
}

// A 202 means spooled, not committed. Pace repairs before they enter the
// server queue. A fresh scan can overtake a long cold walk at any time.
func (b *bridge) scan(ctx context.Context) {
	b.scanPaced(ctx, repairInterval)
}

func (b *bridge) scanPaced(ctx context.Context, spacing time.Duration) {
	var previous index
	var pending []string
	ticker := time.NewTicker(scanInterval)
	defer ticker.Stop()
	next := time.NewTimer(0)
	defer next.Stop()
	ready := false
	for round := 0; ; {
		var send chan hint
		var h hint
		if ready && len(pending) != 0 {
			send, h = b.repair, hint{Version: 1, ChatID: pending[0]}
		}
		select {
		case <-ctx.Done():
			return
		case <-next.C:
			ready = true
			continue
		case send <- h:
			pending = pending[1:]
			ready = false
			next.Reset(spacing)
			continue
		case <-b.reconcile:
		case <-ticker.C:
		}
		current, changed, err := b.changes(ctx, previous, round)
		if err != nil {
			slog.Warn("Beeper chat reconciliation failed")
			continue
		}
		b.lastScan.Store(time.Now().Unix())
		slog.Info("reconciling Beeper", "chats", len(changed))
		// On a cold start memory cannot tell which chats disappeared
		// while the bridge was down. A compact inventory lets the provider
		// verify missing records. Bound it below the webhook body limit.
		if round == 0 && len(current) <= 20000 {
			hashes := make([]string, 0, len(current))
			for id := range current {
				sum := sha256.Sum256([]byte(id))
				hashes = append(hashes, hex.EncodeToString(sum[:16]))
			}
			select {
			case <-ctx.Done():
				return
			case b.repair <- hint{Version: 1, Inventory: &hashes}:
			}
		}
		pending = prioritize(changed, pending)
		previous = current
		round++
	}
}

func prioritize(changed, pending []string) []string {
	// Leave at least half a normal interval for queued repairs. Otherwise
	// each scan can push the same cold chats (including removals) back
	// forever. Live socket events travel separately and always go first.
	n := min(len(changed), int(scanInterval/repairInterval)/2)
	queue := make([]string, 0, len(changed)+len(pending))
	seen := make(map[string]bool, len(pending))
	for _, group := range [][]string{changed[:n], pending, changed[n:]} {
		for _, id := range group {
			if !seen[id] {
				queue = append(queue, id)
				seen[id] = true
			}
		}
	}
	return queue
}
