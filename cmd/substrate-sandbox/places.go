package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

const (
	// maxWaiting bounds the checks that wait for a place, and placePatience how
	// long one does, which leaves a check in the foreground its own time within
	// a call.
	maxWaiting    = 4
	placePatience = 40 * time.Second
)

var errHeld = errors.New("new settings of this environment apply as soon as the commands that run have ended, and no new one starts until then. Read and edit this draft meanwhile, and try again in a few minutes")

// load is the processors, in thousandths, and the memory of a command, or what a
// machine or a worker of a cluster has for commands. The labels are the worker's
// own, or those that a command asks for.
type load struct {
	cpus, memory int64
	labels       map[string]string
}

// times is how often a command fits into what there is.
func (l load) times(one load) int {
	if one.cpus <= 0 || one.memory <= 0 || l.cpus < one.cpus || l.memory < one.memory || !contains(l.labels, one.labels) {
		return 0
	}
	return int(min(l.cpus/one.cpus, l.memory/one.memory, maxTasks))
}

// roomFor is how many more commands of a size there is room for beside those that
// run. Nobody knows which worker has which of them, so it takes the first that
// each fits into. The first command of an environment runs without room too, and
// then takes some from a worker that it may use.
func roomFor(has, running []load, one load) int {
	left := slices.Clone(has)
	running = slices.SortedFunc(slices.Values(running), func(a, b load) int { return cmp.Compare(b.memory, a.memory) })
	for _, r := range running {
		at := slices.IndexFunc(left, func(l load) bool { return l.times(r) > 0 })
		if at < 0 {
			at = slices.IndexFunc(left, func(l load) bool { return contains(l.labels, r.labels) })
		}
		if at >= 0 {
			left[at].cpus -= r.cpus
			left[at].memory -= r.memory
		}
	}
	n := 0
	for _, l := range left {
		n += l.times(one)
	}
	return n
}

// sharedRoom is what the commands of all environments on a machine, or in a
// cluster, use together.
type sharedRoom struct {
	mu      sync.Mutex
	running map[place]load
	freed   chan struct{} // closed when a command ends, nil without anybody who waits
}

type place struct {
	store *workspaceStore
	scope string
}

// allowance is what decides how many commands of an environment run at once.
// Without in, nothing but their number does.
type allowance struct {
	most int
	one  load
	has  []load
	in   *sharedRoom
}

// take gives a command its room in one step with the look at what is left. An
// environment that runs none gets it always. Those that are ahead of the command
// have to fit too.
func (a allowance) take(p place, mine, ahead int) bool {
	if mine+ahead >= a.most {
		return false
	}
	if a.in == nil {
		return true
	}
	a.in.mu.Lock()
	defer a.in.mu.Unlock()
	if mine+ahead > 0 && roomFor(a.has, slices.Collect(maps.Values(a.in.running)), a.one) <= ahead {
		return false
	}
	if a.in.running == nil {
		a.in.running = map[place]load{}
	}
	a.in.running[p] = a.one
	return true
}

func (r *sharedRoom) leave(p place) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.running, p)
	if r.freed != nil {
		close(r.freed)
		r.freed = nil
	}
}

// changes is closed when the next command ends. Whoever waits for room asks for
// it before looking, so that no end is missed.
func (r *sharedRoom) changes() <-chan struct{} {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.freed == nil {
		r.freed = make(chan struct{})
	}
	return r.freed
}

// needsPlace tells whether a call runs a command. In a template with a baked
// checkout, opening a draft runs an actor too.
func (s *workspaceStore) needsPlace(name string) bool {
	return name == "workspace_check" || name == "workspace_exec" || name == "workspace_open" && s.config.Actor != nil
}

// allowed is how many drafts may run a command at once. It can ask Docker, so
// nobody calls it with mu held.
func (s *workspaceStore) allowed(ctx context.Context) allowance {
	if s.capacity == nil {
		return allowance{most: 1}
	}
	return s.capacity(ctx)
}

// takePlaceLocked gives a draft one of the places, and waits for it if the call
// may. The caller holds mu, which is free during the wait. A draft that has a
// place already gets no second one, and the caller refuses the call.
func (s *workspaceStore) takePlaceLocked(ctx context.Context, scope string, allow allowance, wait bool) (taken bool, err error) {
	var patience <-chan time.Time
	for {
		elsewhere := allow.in.changes()
		_, has := s.placed[scope]
		switch {
		case s.held:
			return false, errHeld
		case has:
			return false, nil
		case allow.take(place{s, scope}, len(s.placed), 0):
			if s.placed == nil {
				s.placed = map[string]*sharedRoom{}
			}
			s.placed[scope] = allow.in
			return true, nil
		case !wait || s.waiting >= maxWaiting && patience == nil:
			return false, allTaken(len(s.placed), allow.most)
		}
		if patience == nil {
			timer := time.NewTimer(placePatience)
			defer timer.Stop()
			patience = timer.C
			s.waiting++
			defer func() { s.waiting-- }()
		}
		if s.freed == nil {
			s.freed = make(chan struct{})
		}
		freed, late := s.freed, false
		s.mu.Unlock()
		select {
		case <-freed:
		case <-elsewhere:
		case <-patience:
			late = true
		case <-ctx.Done():
		}
		s.mu.Lock()
		switch {
		case ctx.Err() != nil:
			return false, ctx.Err()
		case late:
			return false, allTaken(len(s.placed), allow.most)
		}
	}
}

// allTaken refuses a command. An environment that runs none is never refused.
func allTaken(running, most int) error {
	who := "a command of another draft is running, and there is no room for one more"
	switch {
	case most <= 1:
		who = "a command of another draft is running, and only one runs at a time"
	case running > 1:
		who = fmt.Sprintf("commands of %d other drafts are running, and there is no room for one more", running)
	}
	return errors.New(who + ". Read and edit this draft meanwhile, and try again in a few minutes")
}

func (s *workspaceStore) leavePlaceLocked(scope string) {
	s.placed[scope].leave(place{s, scope})
	delete(s.placed, scope)
	s.tellWaitingLocked()
}

func (s *workspaceStore) tellWaitingLocked() {
	if s.freed != nil {
		close(s.freed)
		s.freed = nil
	}
}

// hold keeps new commands from starting. With several drafts at work, a moment
// without any may otherwise never come.
func (s *workspaceStore) hold(yes bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.held = yes
	s.tellWaitingLocked()
}
