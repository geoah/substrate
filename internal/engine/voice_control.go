package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const voiceControlSubscriberBuffer = 64

type voiceControlSub struct {
	id string
	ch chan substrate.VoiceControlEvent
}

// voiceControlHub fans out asynchronous events (pending approvals,
// interactions, settled proactive prompts, background job completions) per
// repository to connected active voice sessions and idle /api/v1/voice/control
// subscribers without ever blocking commit afterCommit hooks.
type voiceControlHub struct {
	mu     sync.RWMutex
	nextID uint64
	subs   map[string]map[uint64]voiceControlSub
}

func newVoiceControlHub() *voiceControlHub {
	return &voiceControlHub{
		subs: map[string]map[uint64]voiceControlSub{},
	}
}

func (h *voiceControlHub) subscribe(repo string) (<-chan substrate.VoiceControlEvent, func()) {
	ch := make(chan substrate.VoiceControlEvent, voiceControlSubscriberBuffer)
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	repoSubs := h.subs[repo]
	if repoSubs == nil {
		repoSubs = map[uint64]voiceControlSub{}
		h.subs[repo] = repoSubs
	}
	repoSubs[id] = voiceControlSub{id: fmt.Sprintf("%d", id), ch: ch}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			if repoSubs := h.subs[repo]; repoSubs != nil {
				delete(repoSubs, id)
				if len(repoSubs) == 0 {
					delete(h.subs, repo)
				}
			}
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

func (h *voiceControlHub) publish(repo string, ev substrate.VoiceControlEvent) {
	if h == nil || repo == "" {
		return
	}
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	h.mu.RLock()
	repoSubs := h.subs[repo]
	targets := make([]chan substrate.VoiceControlEvent, 0, len(repoSubs))
	for _, s := range repoSubs {
		targets = append(targets, s.ch)
	}
	h.mu.RUnlock()

	for _, ch := range targets {
		select {
		case ch <- ev:
		default:
			// Drop oldest queued notification if subscriber is lagging so
			// commits and active voice loops never stall.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

func (h *voiceControlHub) publishPushSignal(s substrate.PushSignal) {
	if h == nil || s.Repository == "" {
		return
	}
	at := s.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	switch s.Kind {
	case substrate.PushRaised:
		ev := controlEventFromPushItem(s.Thread, s.Item, at)
		h.publish(s.Repository, ev)
	case substrate.PushSettled:
		for _, item := range s.Raised {
			h.publish(s.Repository, controlEventFromPushItem(s.Thread, item, at))
		}
		if len(s.Raised) == 0 && s.Message != "" {
			h.publish(s.Repository, substrate.VoiceControlEvent{
				Type:     "proactive.prompt",
				ThreadID: s.Thread,
				ID:       s.Message,
				Summary:  "New message from agent",
				At:       at,
			})
		}
	case substrate.PushDecided:
		if s.Item.ID != "" {
			h.publish(s.Repository, substrate.VoiceControlEvent{
				Type:     "item.decided",
				Kind:     s.Item.Kind,
				ID:       s.Item.ID,
				Version:  s.Item.Version,
				ThreadID: s.Thread,
				Summary:  "Pending request resolved",
				At:       at,
			})
		}
	}
}

func controlEventFromPushItem(threadID string, item substrate.PushItem, at time.Time) substrate.VoiceControlEvent {
	evType := "proactive.prompt"
	summary := "An item needs your attention"
	switch item.Kind {
	case vocabulary.KindLLMApproval:
		evType = "approval.pending"
		summary = "An action is waiting for your approval"
	case vocabulary.KindLLMInteraction:
		evType = "interaction.pending"
		summary = "An agent has a question for you"
	}
	return substrate.VoiceControlEvent{
		Type:     evType,
		Kind:     item.Kind,
		ID:       item.ID,
		Version:  item.Version,
		ThreadID: threadID,
		Summary:  summary,
		Urgency:  "normal",
		At:       at,
	}
}

// SubscribeVoiceControl streams asynchronous voice notifications for this
// repository until ctx is done or the returned cancel function is called.
func (ds *dataset) SubscribeVoiceControl(ctx context.Context, _ substrate.Actor, _ string) (<-chan substrate.VoiceControlEvent, func(), error) {
	if ds.svc.voiceHub == nil {
		return nil, func() {}, fmt.Errorf("%w: voice control hub not initialized", substrate.ErrUnavailable)
	}
	ch, cancel := ds.svc.voiceHub.subscribe(ds.scope.Repository)
	go func() {
		<-ctx.Done()
		cancel()
	}()
	return ch, cancel, nil
}
