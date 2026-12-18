package engine

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/reach"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const voiceControlSubscriberBuffer = 64

type voiceControlSubscriber struct {
	callerActorID string
	personActorID string
	isApp         bool
	isAdmin       bool
}

type voiceControlSub struct {
	id string
	voiceControlSubscriber
	ch chan substrate.VoiceControlEvent
}

func (s voiceControlSub) matches(eventPersonID string) bool {
	if s.callerActorID == "" || s.personActorID == "" {
		return false
	}
	if eventPersonID == "" {
		// Unowned automation/trigger events are for admin persons only.
		return !s.isApp && s.isAdmin
	}
	return s.personActorID == eventPersonID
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

func (h *voiceControlHub) subscribe(repo string, sub voiceControlSubscriber) (<-chan substrate.VoiceControlEvent, func()) {
	ch := make(chan substrate.VoiceControlEvent, voiceControlSubscriberBuffer)
	h.mu.Lock()
	h.nextID++
	id := h.nextID
	repoSubs := h.subs[repo]
	if repoSubs == nil {
		repoSubs = map[uint64]voiceControlSub{}
		h.subs[repo] = repoSubs
	}
	repoSubs[id] = voiceControlSub{
		id:                     fmt.Sprintf("%d", id),
		voiceControlSubscriber: sub,
		ch:                     ch,
	}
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

func (h *voiceControlHub) publish(repo, personActorID string, ev substrate.VoiceControlEvent) {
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
		if !s.matches(personActorID) {
			continue
		}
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
		ev := controlEventFromPushItem(s.Thread, s.Agent, s.Item, at)
		h.publish(s.Repository, s.Person, ev)
	case substrate.PushSettled:
		for _, item := range s.Raised {
			h.publish(s.Repository, s.Person, controlEventFromPushItem(s.Thread, s.Agent, item, at))
		}
		if len(s.Raised) == 0 && s.Message != "" {
			h.publish(s.Repository, s.Person, substrate.VoiceControlEvent{
				Type:     "proactive.prompt",
				ThreadID: s.Thread,
				Agent:    s.Agent,
				ID:       s.Message,
				Summary:  "New message from agent",
				At:       at,
			})
		}
	case substrate.PushDecided:
		if s.Item.ID != "" {
			h.publish(s.Repository, s.Person, substrate.VoiceControlEvent{
				Type:     "item.decided",
				Kind:     s.Item.Kind,
				ID:       s.Item.ID,
				Version:  s.Item.Version,
				ThreadID: s.Thread,
				Agent:    s.Agent,
				Summary:  "Pending request resolved",
				At:       at,
			})
		}
	}
}

func controlEventFromPushItem(threadID, agent string, item substrate.PushItem, at time.Time) substrate.VoiceControlEvent {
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
		Agent:    agent,
		Summary:  summary,
		Urgency:  "normal",
		At:       at,
	}
}

// SubscribeVoiceControl streams asynchronous voice notifications for this
// repository until ctx is done or the returned cancel function is called.
func (ds *dataset) SubscribeVoiceControl(ctx context.Context, actor substrate.Actor, _ string) (<-chan substrate.VoiceControlEvent, func(), error) {
	if ds.svc.voiceHub == nil {
		return nil, func() {}, fmt.Errorf("%w: voice control hub not initialized", substrate.ErrUnavailable)
	}
	caller, onBehalfOf := ds.resolveVoiceActors(ctx, actor)
	isPerson := substrate.IsPerson(caller)
	isApp := substrate.IsAppActor(caller)
	if (!isPerson && !isApp) || onBehalfOf == "" {
		return nil, func() {}, fmt.Errorf("%w: voice control requires an authenticated person or app", substrate.ErrForbidden)
	}
	isAdmin := false
	if isPerson {
		roles, err := ds.rolesIn(ctx, ds.db, caller)
		if err != nil {
			return nil, func() {}, err
		}
		isAdmin = roles.Admin()
	}
	rawCh, unsub := ds.svc.voiceHub.subscribe(ds.scope.Repository, voiceControlSubscriber{
		callerActorID: actorID(caller),
		personActorID: actorID(onBehalfOf),
		isApp:         isApp,
		isAdmin:       isAdmin,
	})
	if !isApp && isAdmin {
		stop := context.AfterFunc(ctx, unsub)
		cancel := func() {
			stop()
			unsub()
		}
		return rawCh, cancel, nil
	}
	subCtx, subCancel := context.WithCancel(ctx)
	out := make(chan substrate.VoiceControlEvent, voiceControlSubscriberBuffer)
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			subCancel()
			unsub()
		})
	}
	go func() {
		defer close(out)
		defer cancel()
		for {
			select {
			case <-subCtx.Done():
				return
			case ev, ok := <-rawCh:
				if !ok {
					return
				}
				if !ds.canObserveVoiceControlEvent(subCtx, caller, isApp, isAdmin, ev) {
					continue
				}
				select {
				case out <- ev:
				default:
					select {
					case <-out:
					default:
					}
					select {
					case out <- ev:
					default:
					}
				}
			}
		}
	}()
	return out, cancel, nil
}

func (ds *dataset) canObserveVoiceControlEvent(ctx context.Context, caller substrate.Actor, isApp, isAdmin bool, ev substrate.VoiceControlEvent) bool {
	if !isApp && isAdmin {
		return true
	}
	if ev.ThreadID == "" {
		return false
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: ev.ThreadID})
	if err != nil || row == nil || row.DeletedAt != nil {
		return false
	}
	agentID := referenceID(row.Props["agent"])
	if agentID == "" {
		return false
	}
	if ev.Agent != "" {
		names := ds.names()
		if vocabulary.LocalizeID(kindAgent, ev.Agent, names...) != vocabulary.LocalizeID(kindAgent, agentID, names...) {
			return false
		}
	}
	reg := ds.registry()
	if isApp {
		if ds.mayContinue(ctx, caller, ev.ThreadID, false) != nil {
			return false
		}
		if ev.Kind == vocabulary.KindRecordPatchRequest {
			grants, err := ds.appGrants(ctx, ds.db, []string{substrate.PrincipalFrom(ctx)})
			if err != nil {
				return false
			}
			for _, g := range grants {
				if !g.Decides(agentID) && !g.Reads(patternKind(reg, vocabulary.KindRecordPatchRequest)) {
					return false
				}
			}
		}
		return true
	}
	rec, err := ds.Get(ctx, kindAgent, agentID)
	if err != nil {
		return false
	}
	entries, err := reach.Callable(ctx, ds, rec)
	if err != nil {
		return false
	}
	roles, err := ds.rolesIn(ctx, ds.db, caller)
	if err != nil {
		return false
	}
	controls, _ := controlAndInternalKinds(reg)
	for _, e := range entries {
		if e.Write {
			continue
		}
		if !roles.Covers(scope.Read, e.Pattern, patternKind(reg, e.Pattern), controls) {
			return false
		}
	}
	if ev.Kind == vocabulary.KindRecordPatchRequest {
		rk := patternKind(reg, vocabulary.KindRecordPatchRequest)
		if !roles.Reaches(scope.Read, rk) && !roles.Reaches(scope.Write, rk) {
			return false
		}
	}
	return true
}
