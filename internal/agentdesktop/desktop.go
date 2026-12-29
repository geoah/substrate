// Package agentdesktop provides the optional single-owner desktop on the
// sandbox worker. Each desktop owns a private display in an offline guest.
package agentdesktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	lifetime = 10 * time.Minute
	freshFor = 90 * time.Second
	maxCall  = 12 * time.Second
)

var (
	sha         = regexp.MustCompile(`^[0-9a-f]{64}$`)
	imageID     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	plainText   = regexp.MustCompile(`^[ -~]{1,256}$`)
	displayText = regexp.MustCompile(`^[0-9.,Ee+() /*%=-]{1,80}$`)
	buttonText  = regexp.MustCompile(`^([0-9.()+*/=%-]|<-|C|AC|sqrt|MS|MR|M\+|\+/-)$`)
	keys        = []string{"BackSpace", "Delete", "Home", "End", "Return", "Left", "Right", "Up", "Down"}
	errMissing  = errors.New("no active desktop for this session and task")
	errStale    = errors.New("stale desktop observation, call desktop_observe again before requesting another action")
)

// New uses an operator-selected local image. Neither the model nor the
// caller supplies a Docker argument, container name or display address.
func New(image string) ([]mcp.Tool, error) {
	if !imageID.MatchString(image) {
		return nil, errors.New("desktop requires a local sha256 image ID")
	}
	return (&worker{guest: dockerGuest{image: image}}).tools(), nil
}

type guest interface {
	start(ctx context.Context, name, app string) error
	step(ctx context.Context, name string, input operation) (snapshot, error)
	remove(name string) error
}

type worker struct {
	guest  guest
	mu     sync.Mutex
	active *session
	// Recover a lost stop acknowledgement without retaining guest data or
	// accepting an old session for any other operation.
	stopped     [16]stopReceipt
	nextReceipt int
}

type stopReceipt struct {
	key     [sha256.Size]byte
	expires time.Time
}

func receiptKey(scope, id string) [sha256.Size]byte {
	return sha256.Sum256([]byte(scope + "\x00" + id))
}

type session struct {
	scope, id, name, app string
	expires              time.Time
	timer                *time.Timer
	busy, stopping       bool
	observation, digest  string
	validUntil           time.Time
	buttons              []string
}

type arguments struct {
	Scope       string `json:"_scope"`
	Session     string `json:"session"`
	Observation string `json:"observation"`
	operation
}

// Only this subset crosses into the guest. The worker supplies App and
// Prior before every step, including after an asynchronous approval.
type operation struct {
	App        string `json:"app"`
	Prior      string `json:"prior,omitempty"`
	ValidUntil int64  `json:"validUntil,omitempty"`
	Action     string `json:"action"`
	Target     int    `json:"target,omitempty"`
	Label      string `json:"label,omitempty"`
	Text       string `json:"text,omitempty"`
	Key        string `json:"key,omitempty"`
}

type snapshot struct {
	Digest     string   `json:"digest"`
	Buttons    []string `json:"buttons"`
	Display    string   `json:"display"`
	Characters int      `json:"characters"`
	Caret      int      `json:"caret"`
	Stale      bool     `json:"stale"`
	Applied    bool     `json:"applied"`
}

// How a call of each tool reads to a person (decision record 0381).
var (
	startLine   = mcp.MustLine("tool", "Start a desktop", "Starting a desktop", "Started a desktop")
	observeLine = mcp.MustLine("tool", "Inspect an app", "Inspecting an app", "Inspected an app")
	actionLine  = mcp.MustLine("tool", "Control an app", "Controlling an app", "Controlled an app")
	stopLine    = mcp.MustLine("tool", "Stop a desktop", "Stopping a desktop", "Stopped a desktop")
)

func (w *worker) tools() []mcp.Tool {
	token := map[string]any{"type": "string", "minLength": 1}
	sessionProps := map[string]any{"session": token}
	tool := func(name, title string, line *vocabulary.Line, description string, fields map[string]any, required ...string) mcp.Tool {
		return mcp.Tool{
			Name: name, Title: title, Line: line, Description: description,
			Hints: mcp.Hints{ReadOnly: name == "desktop_observe"},
			Input: map[string]any{"type": "object", "properties": fields, "additionalProperties": false, "required": required},
			Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				// _scope is reserved to the engine and absent from the model schema.
				var args arguments
				var supplied map[string]json.RawMessage
				if strictjson.DecodeBytes(raw, &args, false) != nil || !sha.MatchString(args.Scope) || json.Unmarshal(raw, &supplied) != nil {
					return nil, errors.New("desktop requires a task scope and valid arguments")
				}
				for k, v := range supplied {
					if (k != "_scope" && fields[k] == nil) || string(v) == "null" {
						return nil, errors.New("unexpected desktop argument")
					}
				}
				for _, k := range required {
					if supplied[k] == nil {
						return nil, errors.New("missing desktop argument")
					}
				}
				return w.run(ctx, name, args)
			},
		}
	}
	return []mcp.Tool{
		tool("desktop_start", "Start a desktop", startLine,
			"Ask for consent to start a private offline desktop for up to ten minutes. Call desktop_observe with the returned session before each action.",
			map[string]any{"app": map[string]any{"type": "string", "enum": []string{"calculator", "editor"}}}, "app"),
		tool("desktop_observe", "Inspect an app", observeLine,
			"Observe the numeric display and numbered buttons or editor character count and caret. Use the latest observation once within 90 seconds.",
			sessionProps, "session"),
		tool("desktop_action", "Control an app", actionLine,
			"Request approval for one action. Click with both target and label of a calculator button, type printable ASCII in the editor or press one editor key. Never type secrets. Observe again to verify.",
			map[string]any{
				"session": token, "observation": token,
				"action": map[string]any{"type": "string", "enum": []string{"click", "type", "key"}},
				"target": map[string]any{"type": "integer", "minimum": 1},
				"label":  map[string]any{"type": "string", "maxLength": 4},
				"text":   map[string]any{"type": "string", "minLength": 1, "maxLength": 256},
				"key":    map[string]any{"type": "string", "enum": keys},
			}, "session", "observation", "action"),
		tool("desktop_stop", "Stop a desktop", stopLine,
			"Stop this desktop immediately and discard the entire session, including unsaved changes.",
			sessionProps, "session"),
	}
}

func (w *worker) run(ctx context.Context, name string, in arguments) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, maxCall)
	defer cancel()
	w.mu.Lock()
	defer w.mu.Unlock()
	if name == "desktop_start" {
		return w.start(ctx, in.Scope, in.App)
	}
	s := w.active
	if s == nil || s.scope != in.Scope || s.id != in.Session {
		if name == "desktop_stop" {
			key := receiptKey(in.Scope, in.Session)
			for _, receipt := range w.stopped {
				if receipt.key == key && time.Now().Before(receipt.expires) {
					return map[string]any{"stopped": true}, nil
				}
			}
		}
		return nil, errMissing
	}
	if name == "desktop_stop" {
		if err := w.stop(s); err != nil {
			return nil, err
		}
		return map[string]any{"stopped": true}, nil
	}
	if s.stopping || !time.Now().Before(s.expires) {
		return nil, errMissing
	}
	if s.busy {
		return nil, errors.New("desktop is busy")
	}

	op := operation{App: s.app, Action: "observe"}
	if name == "desktop_action" {
		if s.observation == "" || s.observation != in.Observation || !time.Now().Before(s.validUntil) {
			return nil, errStale
		}
		if !s.permits(in.operation) {
			return nil, errors.New("use one observed calculator target or one permitted editor input")
		}
		op = in.operation
		op.App, op.Prior, op.ValidUntil = s.app, s.digest, s.validUntil.UnixMilli()
	}
	// Consume the ticket before any I/O. A missing reply must never make an
	// already applied action replayable. Release the lock so Stop can kill
	// a guest even while its accessibility bridge is blocked.
	s.observation, s.digest = "", ""
	s.buttons = nil
	s.busy = true
	w.mu.Unlock()
	screen, err := w.guest.step(ctx, s.name, op)
	w.mu.Lock()
	s.busy = false
	if w.active != s || s.stopping || !time.Now().Before(s.expires) {
		return nil, errMissing
	}
	if err != nil {
		_ = w.stop(s)
		return nil, errors.New("desktop unavailable, session ended and last action outcome is unknown")
	}
	if screen.Stale {
		return nil, errStale
	}
	if name == "desktop_action" {
		if !screen.Applied {
			return nil, errors.New("desktop action unconfirmed, observe again")
		}
		return map[string]any{"applied": true}, nil
	}
	return s.observe(screen)
}

func (w *worker) start(ctx context.Context, scope, app string) (any, error) {
	if app != "calculator" && app != "editor" {
		return nil, errors.New("choose calculator or editor")
	}
	if w.active != nil {
		return nil, errors.New("desktop already in use")
	}
	s := &session{scope: scope, id: rand.Text(), name: "substrate-desktop-" + rand.Text(), app: app, expires: time.Now().UTC().Add(lifetime)}
	if err := w.guest.start(ctx, s.name, app); err != nil {
		_ = w.guest.remove(s.name)
		return nil, errors.New("could not start the offline desktop")
	}
	w.active = s
	s.timer = time.AfterFunc(time.Until(s.expires), func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.active == s {
			_ = w.stop(s)
		}
	})
	return map[string]any{"app": app, "session": s.id, "expiresAt": s.expires}, nil
}

// Invalidate before cleanup. If the daemon is unreachable, Stop can be
// retried and the guest's independent timeout still bounds its lifetime.
func (w *worker) stop(s *session) error {
	s.stopping = true
	err := w.guest.remove(s.name)
	if err == nil || !time.Now().Before(s.expires) {
		s.timer.Stop()
		w.active = nil
	}
	if err != nil {
		return errors.New("desktop access revoked, removal unconfirmed, retry stop or wait for expiry")
	}
	w.stopped[w.nextReceipt] = stopReceipt{key: receiptKey(s.scope, s.id), expires: s.expires}
	w.nextReceipt = (w.nextReceipt + 1) % len(w.stopped)
	return nil
}

func (s *session) permits(op operation) bool {
	switch op.Action {
	case "click":
		return s.app == "calculator" && op.Target > 0 && op.Target <= len(s.buttons) && s.buttons[op.Target-1] == op.Label && op.Key == "" && op.Text == ""
	case "type":
		return s.app == "editor" && op.Target == 0 && op.Label == "" && op.Key == "" && plainText.MatchString(op.Text)
	case "key":
		return s.app == "editor" && op.Target == 0 && op.Label == "" && op.Text == "" && slices.Contains(keys, op.Key)
	}
	return false
}

func (s *session) observe(screen snapshot) (any, error) {
	if !sha.MatchString(screen.Digest) || len(screen.Buttons) > 48 {
		return nil, errors.New("invalid desktop observation")
	}
	// The model sees only the app's small allowlist. Never forward the
	// accessibility tree, raw pixels, document contents or their digest.
	out := map[string]any{"app": s.app, "session": s.id}
	if s.app == "editor" {
		out["characters"], out["caret"] = screen.Characters, screen.Caret
	} else {
		controls := make([]map[string]any, 0, len(screen.Buttons))
		for i, label := range screen.Buttons {
			if !buttonText.MatchString(label) {
				return nil, fmt.Errorf("unexpected calculator control %d", i+1)
			}
			controls = append(controls, map[string]any{"target": i + 1, "label": label})
		}
		out["controls"] = controls
		if displayText.MatchString(screen.Display) {
			out["display"] = screen.Display
		}
	}
	s.observation, s.digest, s.buttons = rand.Text(), screen.Digest, screen.Buttons
	s.validUntil = time.Now().UTC().Add(freshFor)
	if s.validUntil.After(s.expires) {
		s.validUntil = s.expires
	}
	out["observation"], out["validUntil"] = s.observation, s.validUntil
	return out, nil
}
