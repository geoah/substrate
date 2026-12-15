package live

import (
	"context"
	"sync"
)

// ReconnectableSession wraps a live Session and transparently replaces the
// underlying provider WebSocket when `goAway` arrives using the latest
// session resumption handle, keeping the consumer channel continuous.
type ReconnectableSession struct {
	dial   DialFactory
	cfg    Config
	events chan Event

	mu       sync.Mutex
	current  Session
	handle   string
	closed   bool
	parentCx context.Context
	cancel   context.CancelFunc
}

// NewReconnectable dials an initial session using dial (defaults to Dial when nil)
// and transparently handles `EventSessionResumption` + `EventGoAway`.
func NewReconnectable(ctx context.Context, cfg Config, dial DialFactory) (*ReconnectableSession, error) {
	if dial == nil {
		dial = Dial
	}
	sess, err := dial(ctx, cfg)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	rs := &ReconnectableSession{
		dial:     dial,
		cfg:      cfg,
		events:   make(chan Event, 128),
		current:  sess,
		handle:   cfg.ResumeHandle,
		parentCx: runCtx,
		cancel:   cancel,
	}
	go rs.pump(sess)
	return rs, nil
}

func (rs *ReconnectableSession) getCurrent() Session {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.current
}

func (rs *ReconnectableSession) SendAudio(ctx context.Context, pcm16 []byte) error {
	return rs.getCurrent().SendAudio(ctx, pcm16)
}

func (rs *ReconnectableSession) SendAudioEnd(ctx context.Context) error {
	return rs.getCurrent().SendAudioEnd(ctx)
}

func (rs *ReconnectableSession) SendText(ctx context.Context, text string, turnComplete bool) error {
	return rs.getCurrent().SendText(ctx, text, turnComplete)
}

func (rs *ReconnectableSession) SendToolResponse(ctx context.Context, resp ToolResponse) error {
	return rs.getCurrent().SendToolResponse(ctx, resp)
}

func (rs *ReconnectableSession) SendSystemEvent(ctx context.Context, content string, urgent bool) error {
	curr := rs.getCurrent()
	if s, ok := curr.(SystemEventSender); ok {
		return s.SendSystemEvent(ctx, content, urgent)
	}
	return curr.SendText(ctx, content, true)
}

func (rs *ReconnectableSession) StopAgentOutput(ctx context.Context, playedMs int) error {
	curr := rs.getCurrent()
	if c, ok := curr.(OutputController); ok {
		return c.StopAgentOutput(ctx, playedMs)
	}
	return nil
}

func (rs *ReconnectableSession) ReportPlaybackPosition(ctx context.Context, playedMs int, playing bool) error {
	curr := rs.getCurrent()
	if c, ok := curr.(OutputController); ok {
		return c.ReportPlaybackPosition(ctx, playedMs, playing)
	}
	return nil
}

func (rs *ReconnectableSession) Events() <-chan Event {
	return rs.events
}

func (rs *ReconnectableSession) Close() error {
	rs.mu.Lock()
	if rs.closed {
		rs.mu.Unlock()
		return nil
	}
	rs.closed = true
	curr := rs.current
	rs.mu.Unlock()
	rs.cancel()
	if curr != nil {
		return curr.Close()
	}
	return nil
}

func (rs *ReconnectableSession) pump(initial Session) {
	defer close(rs.events)
	sess := initial
	for {
		var reconnectNext Session
		for ev := range sess.Events() {
			switch ev.Kind {
			case EventSessionResumption:
				rs.mu.Lock()
				if ev.ResumeHandle != "" {
					rs.handle = ev.ResumeHandle
				}
				rs.mu.Unlock()
				rs.emit(ev)
			case EventGoAway:
				rs.emit(ev)
				next, err := rs.redial()
				if err == nil {
					// Swap live session immediately unless Close raced with redial.
					rs.mu.Lock()
					if rs.closed {
						rs.mu.Unlock()
						_ = next.Close()
						return
					}
					old := rs.current
					rs.current = next
					rs.mu.Unlock()
					reconnectNext = next
					if old != nil {
						_ = old.Close()
					}
					break
				}
				rs.emit(Event{Kind: EventError, Err: err, Fatal: false})
			default:
				rs.emit(ev)
			}
			if reconnectNext != nil {
				break
			}
		}
		if reconnectNext == nil {
			return
		}
		sess = reconnectNext
	}
}

func (rs *ReconnectableSession) redial() (Session, error) {
	rs.mu.Lock()
	if rs.closed {
		rs.mu.Unlock()
		return nil, context.Canceled
	}
	cfg := rs.cfg
	cfg.ResumeHandle = rs.handle
	// Already replayed on the initial dial; resumption handle holds state.
	if cfg.ResumeHandle != "" {
		cfg.History = nil
	}
	rs.mu.Unlock()
	return rs.dial(rs.parentCx, cfg)
}

func (rs *ReconnectableSession) emit(ev Event) {
	select {
	case rs.events <- ev:
	case <-rs.parentCx.Done():
	}
}
