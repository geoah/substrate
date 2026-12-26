package engine

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	watchKindSandboxCheck = "sandboxcheck"
	watchKindSandboxExec  = "sandboxexec"

	watchStateActive    = "active"
	watchStateCompleted = "completed"
	watchStateFailed    = "failed"
	watchStateCanceled  = "canceled"
	watchStateExpired   = "expired"

	maxSandboxWatchesPerThread = 4
	maxSandboxWatchesPerRepo   = 16
	// A worker that restarts is back within minutes, so a watch gives up only
	// after this many polls in a row failed over at least this long.
	sandboxPollFailures = 3
	sandboxPollPatience = 5 * time.Minute

	// watchPollBudget is how long a worker or GitHub has to answer a poll.
	watchPollBudget = 45 * time.Second
	// A worker says how long a run may take, and is believed up to
	// sandboxRunMaxSeconds. The watch outlasts the run by sandboxWatchMargin,
	// in which its end arrives. sandboxWatchDefaultTTL serves a worker that
	// does not say.
	sandboxWatchDefaultTTL = 17 * time.Minute
	sandboxRunMaxSeconds   = 2 * 60 * 60
	sandboxWatchMargin     = 2 * time.Minute
	watchCallbackSkew      = 5 * time.Minute
	watchOutputHead        = 2 << 10
	watchOutputTail        = 4 << 10

	sandboxUnknown = "Read workspace_status for what became of it."

	// watchNotStopped begins the summary of a run that goes on although it was
	// to be canceled, until it is over.
	watchNotStopped = "Could not be stopped, still running"
)

type pendingWatchCallback struct {
	secret   string
	received atomic.Bool
}

// runStop is a call of workspace_cancel. The worker may report the end of the
// run before it answers the call, so a poll waits for the answer.
type runStop struct {
	answered chan struct{}
	stopped  bool // set before answered is closed
}

type pendingWatchEntry struct {
	ds      *dataset
	watchID string
	cb      *pendingWatchCallback
	cleared atomic.Bool
}

func (e *pendingWatchEntry) cleanup() {
	if e != nil && e.cleared.CompareAndSwap(false, true) {
		e.ds.pendingWatchCallbacks.Delete(e.watchID)
	}
}

// ProcessWorkspaceWatches starts a poll of every active workspace watch that
// is due, expired or canceled, and answers how many it started. The polls run
// behind the pass, because a repository's triggers wait for it and a worker or
// GitHub may take long to answer.
func (ds *dataset) ProcessWorkspaceWatches(ctx context.Context) (int, error) {
	look := ds.lookForWork(idleWatches, nowUTC)
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return 0, err
	}
	now := nowUTC()
	var due []*erow
	for _, row := range rows {
		if propString(row, "state") != watchStateActive {
			continue
		}
		if row.Props["cancelRequested"] == true {
			due = append(due, row)
			continue
		}
		if exp, ok := parseWatchTime(row.Props["expiresAt"]); ok {
			if !now.Before(exp) {
				due = append(due, row)
				continue
			}
			look.until(exp)
		}
		nextAt, ok := parseWatchTime(row.Props["nextCheckAt"])
		if !ok || !nextAt.After(now) {
			due = append(due, row)
			continue
		}
		look.until(nextAt)
	}
	if len(due) == 0 {
		look.nothingLeft()
	}
	sort.Slice(due, func(i, j int) bool {
		ti, _ := parseWatchTime(due[i].Props["nextCheckAt"])
		tj, _ := parseWatchTime(due[j].Props["nextCheckAt"])
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return due[i].ID < due[j].ID
	})

	pulls := 0
	ds.runningWatches.Range(func(_, kind any) bool {
		if kind == watchKindGitHubCI {
			pulls++
		}
		return true
	})
	started := 0
	for _, row := range due {
		kind := propString(row, "kind")
		if kind == watchKindGitHubCI && pulls >= maxPullPolls {
			continue // The next pass starts it.
		}
		if ds.startWatchPoll(row.ID, kind) {
			started++
			if kind == watchKindGitHubCI {
				pulls++
			}
		}
	}
	return started, nil
}

// startWatchPoll polls a watch in the background, unless a poll of it runs.
func (ds *dataset) startWatchPoll(watchID, kind string) bool {
	if _, running := ds.runningWatches.LoadOrStore(watchID, kind); running {
		return false
	}
	if ds.spawn("workspace watch poll", func(bg context.Context) {
		defer ds.runningWatches.Delete(watchID)
		// What a poll that ran out of time found is still saved.
		ctx, cancel := context.WithTimeout(bg, 2*watchPollBudget)
		defer cancel()
		ds.pollWorkspaceWatch(ctx, watchID)
	}) {
		return true
	}
	ds.runningWatches.Delete(watchID)
	return false
}

// CheckWorkspaceWatch reports whether watchID names an active workspace watch
// that accepts completion callbacks, without opening its secret or reading a
// request body. Unknown, inactive or callback-less watches return ErrNotFound.
func (ds *dataset) CheckWorkspaceWatch(ctx context.Context, watchID string) error {
	if !vocabulary.ValidID(watchID) {
		return substrate.ErrNotFound
	}
	if v, ok := ds.pendingWatchCallbacks.Load(watchID); ok {
		if cb, _ := v.(*pendingWatchCallback); cb != nil {
			return nil
		}
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMWatch, ID: watchID})
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil || propString(row, "state") != watchStateActive || propString(row, "callbackSecretRef") == "" {
		return substrate.ErrNotFound
	}
	return nil
}

// TriggerWorkspaceWatch verifies an HMAC-signed sandbox completion callback and
// triggers an authoritative watch poll outside the HTTP request lifecycle.
func (ds *dataset) TriggerWorkspaceWatch(ctx context.Context, watchID, timestamp, signature string, body []byte) error {
	if !vocabulary.ValidID(watchID) {
		return substrate.ErrNotFound
	}
	ts, err := strconv.ParseInt(strings.TrimSpace(timestamp), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: invalid watch callback timestamp", substrate.ErrAuth)
	}
	nowUnix := nowUTC().Unix()
	if abs64(nowUnix-ts) > int64(watchCallbackSkew.Seconds()) {
		return fmt.Errorf("%w: expired watch callback timestamp", substrate.ErrAuth)
	}
	hexSig, ok := strings.CutPrefix(strings.TrimSpace(signature), "sha256=")
	if !ok {
		return fmt.Errorf("%w: invalid watch callback signature", substrate.ErrAuth)
	}
	gotSig, err := hex.DecodeString(hexSig)
	if err != nil || len(gotSig) != sha256.Size {
		return fmt.Errorf("%w: invalid watch callback signature", substrate.ErrAuth)
	}

	if v, ok := ds.pendingWatchCallbacks.Load(watchID); ok {
		cb, _ := v.(*pendingWatchCallback)
		if cb != nil {
			if !validWatchHMAC(cb.secret, timestamp, body, gotSig) {
				return fmt.Errorf("%w: invalid watch callback signature", substrate.ErrAuth)
			}
			cb.received.Store(true)
			return nil
		}
	}

	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMWatch, ID: watchID})
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt != nil || propString(row, "state") != watchStateActive {
		return substrate.ErrNotFound
	}
	secretRef := propString(row, "callbackSecretRef")
	if secretRef == "" {
		return fmt.Errorf("%w: watch accepts no callbacks", substrate.ErrAuth)
	}
	secret, err := ds.openSecretValue(ctx, secretRef)
	if err != nil || secret == "" {
		return fmt.Errorf("%w: watch callback secret unavailable", substrate.ErrAuth)
	}
	if !validWatchHMAC(secret, timestamp, body, gotSig) {
		return fmt.Errorf("%w: invalid watch callback signature", substrate.ErrAuth)
	}
	ds.startWatchPoll(watchID, propString(row, "kind"))
	return nil
}

func validWatchHMAC(secret, timestamp string, body, gotSig []byte) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strings.TrimSpace(timestamp) + "\n"))
	_, _ = mac.Write(body)
	return hmac.Equal(mac.Sum(nil), gotSig)
}

func (t *txn) guardWorkspaceWatch(sp *applySpec) error {
	row := sp.existing
	if row == nil || sp.op != substrate.OpPatch || sp.resurrect {
		return fmt.Errorf("%w: workspace watches are managed by the engine", substrate.ErrForbidden)
	}
	next, named := sp.props["cancelRequested"]
	if !named || len(sp.props) != 1 || len(sp.states) != 0 || next != true {
		return fmt.Errorf("%w: only cancelRequested=true may be updated on a workspace watch", substrate.ErrForbidden)
	}
	held, ok := storedHoldersOf(row.Props[propHeldTo])
	if !t.personalAgentDecision() || !ok || held.onBehalfOf != actorID(t.actor) {
		return fmt.Errorf("%w: only the owner who started this watch can cancel it", substrate.ErrForbidden)
	}
	if propString(row, "state") != watchStateActive {
		return fmt.Errorf("%w: only active watches can be canceled", substrate.ErrValidation)
	}
	if row.Props["cancelRequested"] == true {
		return nil
	}
	ds, id, kind := t.ds, sp.id, propString(row, "kind")
	t.afterCommit = append(t.afterCommit, func() { ds.startWatchPoll(id, kind) })
	return nil
}

// cancelThreadWatches cancels the sandbox work a stopped thread waits for. A
// pull request goes on being followed: it needs nothing from the thread until
// it changes, and a stopped thread reads that at its person's next message.
func (ds *dataset) cancelThreadWatches(ctx context.Context, threadID string) {
	if threadID == "" {
		return
	}
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return
	}
	var toCancel []*erow
	for _, row := range rows {
		if propString(row, "state") != watchStateActive || propString(row, "kind") == watchKindGitHubCI {
			continue
		}
		if propRefID(row.Props["thread"]) == threadID || propRefID(row.Props["rootThread"]) == threadID {
			toCancel = append(toCancel, row)
		}
	}
	if len(toCancel) == 0 {
		return
	}
	_ = ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		for _, row := range toCancel {
			_, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: row.ID}, substrate.PatchInput{
				Properties: map[string]any{"cancelRequested": true},
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	for _, row := range toCancel {
		ds.startWatchPoll(row.ID, propString(row, "kind"))
	}
}

// prepareSandboxWatchCallback lets a worker call back when a background run is
// over. A machine is asked over its link instead: it may have no way to this
// server's address.
func (l *agentLoop) prepareSandboxWatchCallback(srvRow *erow, args map[string]any) (*pendingWatchEntry, map[string]any) {
	if machine.IsURL(propString(srvRow, "url")) {
		return nil, nil
	}
	if l.ds.svc.publicURL == "" || l.rootThread() == "" || l.threadID == "" || l.ds.info.ID == "" {
		return nil, nil
	}
	watchID, err := newID()
	if err != nil {
		return nil, nil
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, nil
	}
	secret := hex.EncodeToString(raw)
	cb := &pendingWatchCallback{secret: secret}
	l.ds.pendingWatchCallbacks.Store(watchID, cb)

	cbArgs := maps.Clone(args)
	if cbArgs == nil {
		cbArgs = map[string]any{}
	}
	cbArgs["callbackUrl"] = l.ds.svc.publicURL + "/webhooks/sandbox/" + l.ds.info.ID + "/" + watchID
	cbArgs["callbackToken"] = secret
	return &pendingWatchEntry{ds: l.ds, watchID: watchID, cb: cb}, cbArgs
}

// stopRun notes that this thread is about to have the worker stop what runs on
// a draft. The returned func takes whether the worker did.
func (l *agentLoop) stopRun(ctx context.Context, task string) func(stopped bool) {
	stop := &runStop{answered: make(chan struct{})}
	var watches []string
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		l.ds.svc.log.Warn("substrate: the watch of a run to stop was not found", "error", err)
	}
	for _, row := range rows {
		if propString(row, "state") != watchStateActive || propString(row, "kind") == watchKindGitHubCI ||
			propRefID(row.Props["thread"]) != l.threadID || propString(row, "remoteTask") != task {
			continue
		}
		if _, asked := l.ds.runStops.LoadOrStore(row.ID, stop); !asked {
			watches = append(watches, row.ID)
		}
	}
	return func(stopped bool) {
		stop.stopped = stopped
		close(stop.answered)
		if !stopped {
			for _, id := range watches {
				l.ds.runStops.CompareAndDelete(id, stop)
			}
		}
	}
}

// stoppedByItsThread says whether the worker stopped a watch's run because the
// watch's own thread asked it to.
func (ds *dataset) stoppedByItsThread(ctx context.Context, watchID string) bool {
	v, _ := ds.runStops.Load(watchID)
	stop, _ := v.(*runStop)
	if stop == nil {
		return false
	}
	select {
	case <-stop.answered:
		return stop.stopped
	case <-ctx.Done():
		return false
	}
}

func (l *agentLoop) registerWorkspaceWatches(ctx context.Context, srvRow *erow, tool *resolvedMCPTool, args map[string]any, rawContent string, pendingCB *pendingWatchEntry) string {
	if propString(srvRow, "preset") != "sandbox" || l.rootThread() == "" || l.threadID == "" {
		return rawContent
	}
	resMap, rootMap, wrappedAnswer := decodeWorkspaceResult(rawContent)
	if resMap == nil {
		return rawContent
	}
	switch tool.remoteName {
	case "workspace_check", "workspace_exec":
		if resMap["running"] != true {
			return rawContent
		}
		watchKind := watchKindSandboxCheck
		if tool.remoteName == "workspace_exec" {
			watchKind = watchKindSandboxExec
		}
		remoteTask, _ := resMap["task"].(string)
		if remoteTask == "" {
			remoteTask, _ = args["task"].(string)
		}
		rev := intFrom(resMap["revision"])
		if remoteTask == "" || rev < 1 {
			return rawContent
		}
		ttl := sandboxWatchDefaultTTL
		if limit := intFrom(resMap["limitSeconds"]); limit > 0 {
			ttl = time.Duration(min(limit, sandboxRunMaxSeconds))*time.Second + sandboxWatchMargin
		}
		watchID, note, err := l.registerSandboxWatch(ctx, srvRow, tool, watchKind, remoteTask, rev, ttl, pendingCB)
		if err != nil {
			l.ds.svc.log.Warn("substrate: could not register sandbox watch", "error", err)
			if note != "" {
				resMap["note"] = note
			}
		} else if watchID != "" {
			resMap["watch"] = watchID
			resMap["note"] = note
			if pendingCB != nil && pendingCB.cb != nil {
				received := pendingCB.cb.received.Load()
				pendingCB.cleanup()
				if received {
					l.ds.startWatchPoll(watchID, watchKind)
				}
			}
		} else if note != "" {
			resMap["note"] = note
		}
		return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
	case "workspace_ci":
		s := readPullSnapshot(resMap)
		if s.number > 0 {
			s.shorten(resMap, l.mcpResultCap(tool.maxResultBytes))
		}
		if args["watch"] != true {
			return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
		}
		watchID, mode, note, err := l.followPull(ctx, srvRow, tool, args, s)
		if err != nil {
			l.ds.svc.log.Warn("substrate: could not follow a pull request", "error", err)
			note = "This pull request could not be followed. Ask again with watch: true."
		}
		if watchID != "" {
			resMap["watch"] = watchID
			resMap["watchMode"] = mode
		}
		if note != "" {
			resMap["note"] = note
		}
		return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
	case "workspace_publish":
		watchID, note, err := l.followPublished(ctx, srvRow, tool, args, resMap)
		if err != nil {
			l.ds.svc.log.Warn("substrate: could not follow a published pull request", "error", err)
			note = "This pull request is published but could not be followed. Call workspace_ci with watch: true to follow it."
		}
		if note == "" {
			return rawContent
		}
		if watchID != "" {
			resMap["watch"] = watchID
		}
		if said, _ := resMap["note"].(string); said != "" {
			note = said + " " + note
		}
		resMap["note"] = note
		return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
	default:
		return rawContent
	}
}

func (l *agentLoop) registerSandboxWatch(ctx context.Context, srvRow *erow, tool *resolvedMCPTool, watchKind, remoteTask string, rev int, ttl time.Duration, pendingCB *pendingWatchEntry) (string, string, error) {
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return "", "", err
	}
	var existing *erow
	var replaced []*erow
	threadActive, repoActive := 0, 0
	for _, r := range rows {
		if propString(r, "state") != watchStateActive || propString(r, "kind") == watchKindGitHubCI {
			continue
		}
		ours := propRefID(r.Props["thread"]) == l.threadID
		if ours && propString(r, "remoteTask") == remoteTask {
			if propString(r, "kind") == watchKind && intFrom(r.Props["revision"]) == rev {
				existing = r
			} else {
				// A draft runs one check or command at a time, so an earlier
				// one is over and the agent has moved on from it.
				replaced = append(replaced, r)
				continue
			}
		}
		repoActive++
		if ours {
			threadActive++
		}
	}
	for _, r := range replaced {
		l.ds.settleWatch(ctx, r, watchStateCanceled, "Replaced by a newer run", "", nil)
	}
	if existing == nil && (threadActive >= maxSandboxWatchesPerThread || repoActive >= maxSandboxWatchesPerRepo) {
		return "", "Active background watch limit reached; check status manually.", nil
	}

	watchID := ""
	if existing != nil {
		watchID = existing.ID
	} else if pendingCB != nil && pendingCB.watchID != "" {
		watchID = pendingCB.watchID
	} else {
		watchID, err = newID()
		if err != nil {
			return "", "", err
		}
	}

	taskKey := remoteTask
	if watchKind == watchKindSandboxExec {
		taskKey = fmt.Sprintf("%s/exec/%d", remoteTask, rev)
	}
	props := l.watchProps(ctx, srvRow, tool, watchKind, remoteTask, taskKey, rev)
	now := nowUTC()
	expiresAt := now.Add(ttl)
	if id, _ := props["task"].(string); id != "" {
		if task, lerr := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: id}); lerr == nil && task != nil {
			if until, ok := parseWatchTime(task.Props["expiresAt"]); ok && until.After(now) && until.Before(expiresAt) {
				expiresAt = until
			}
		}
	}
	props["lastSummary"] = "Running in background"
	props["nextCheckAt"] = watchTime(now.Add(5 * time.Second))
	props["expiresAt"] = watchTime(expiresAt)
	props["failures"], props["failingSince"], props["error"] = nil, nil, nil
	if existing == nil && pendingCB != nil && pendingCB.cb != nil && pendingCB.cb.secret != "" {
		props["callbackSecretRef"] = pendingCB.cb.secret
	}

	if err := l.ds.persistWorkspaceWatch(ctx, watchID, existing != nil, props); err != nil {
		return "", "", err
	}
	return watchID, "Background watcher active; the thread will be notified automatically when this completes. Do not poll workspace_status in a loop.", nil
}

// watchProps is what every watch records: whom it tells, and the worker,
// draft and repository it is bound to. taskKey names the draft's saved task.
func (l *agentLoop) watchProps(ctx context.Context, srvRow *erow, tool *resolvedMCPTool, kind, remoteTask, taskKey string, revision int) map[string]any {
	props := map[string]any{
		"thread":     l.threadID,
		"rootThread": l.rootThread(),
		"agent":      l.ag.Identity(),
		"server":     srvRow.ID,
		"kind":       kind,
		"remoteTask": remoteTask,
		"revision":   revision,
		"state":      watchStateActive,
		"attempts":   0,
	}
	if tool.registered {
		if scope, err := l.workerScope(ctx, srvRow); err == nil {
			id := workerTaskID(workerWorkspaceID(scope), taskKey)
			if task, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: id}); err == nil && task != nil && task.DeletedAt == nil {
				props["task"] = id
			}
		}
		if env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: srvRow.ID}); err == nil && env != nil && env.DeletedAt == nil {
			props["environment"] = env.ID
			if repo := propString(env, "repository"); repo != "" {
				props["repository"] = repo
			}
			if base := propString(env, "base"); base != "" {
				props["base"] = base
			}
		}
	}
	if g := l.githubGrant(ctx, srvRow); g != nil {
		if props["repository"] == nil && g.Project != "" {
			props["repository"] = g.Project
		}
		if props["base"] == nil && g.Base != "" {
			props["base"] = g.Base
		}
	}
	return props
}

func (ds *dataset) persistWorkspaceWatch(ctx context.Context, watchID string, update bool, props map[string]any) error {
	return ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		if update {
			_, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: watchID}, substrate.PatchInput{Properties: props})
			return err
		}
		_, err := t.put(substrate.PutInput{Kind: vocabulary.KindLLMWatch, ID: watchID, Properties: props})
		return err
	})
}

func (ds *dataset) pollWorkspaceWatch(ctx context.Context, watchID string) {
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMWatch, ID: watchID})
	if err != nil || row == nil || row.DeletedAt != nil || propString(row, "state") != watchStateActive {
		return
	}
	threadID, rootThread := propRefID(row.Props["thread"]), propRefID(row.Props["rootThread"])
	thread, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: threadID})
	if err != nil {
		ds.svc.log.Warn("substrate: a workspace watch poll could not read its thread", "watch", row.ID, "error", err)
		return
	}
	if thread == nil || thread.DeletedAt != nil {
		ds.settleWatch(ctx, row, watchStateCanceled, "Its conversation was deleted", "", nil)
		return
	}

	asking, cancel := context.WithTimeout(ctx, watchPollBudget)
	defer cancel()
	wctx, err := ds.heldBy(asking, vocabulary.KindLLMWatch, row.ID)
	if err == nil {
		_, err = ds.runReads(wctx)
	}
	switch {
	case err == nil:
	case errors.Is(err, errAskAgain), errors.Is(err, substrate.ErrForbidden), errors.Is(err, substrate.ErrNotPermitted), errors.Is(err, substrate.ErrAuth):
		ds.loseWatch(ctx, row)
		return
	default:
		ds.svc.log.Warn("substrate: a workspace watch poll could not read whose rules hold it", "watch", row.ID, "error", err)
		return
	}

	kind := propString(row, "kind")
	expires, bounded := parseWatchTime(row.Props["expiresAt"])
	expired := bounded && !nowUTC().Before(expires)
	if expired && row.Props["cancelRequested"] != true && kind != watchKindGitHubCI {
		summary := propString(row, "lastSummary")
		ev := watchEvent(row, "workspaceWatchExpired")
		ev["summary"], ev["next"] = summary, "It has not reported back in time. "+sandboxUnknown
		ds.settleWatch(ctx, row, watchStateExpired, summary, "", ev)
		return
	}

	ag, err := ds.registry().ResolveAgent(propRefID(row.Props["agent"]))
	if err != nil {
		ds.settleWatch(ctx, row, watchStateFailed, "", "agent is no longer available", nil)
		return
	}

	envID := propRefID(row.Props["environment"])
	var binding string
	var accounts []string
	if rootRow, rerr := ds.loadRowDB(wctx, eref{Kind: typeThread, ID: rootThread}); rerr == nil && rootRow != nil && rootRow.DeletedAt == nil {
		binding = propString(rootRow, "environmentBinding")
		if pinnedEnv := threadEnvironment(rootRow); pinnedEnv != "" {
			envID = pinnedEnv
		}
		accounts = normalizeAccounts(anyStrings(rootRow.Props["accounts"]))
	}
	l := &agentLoop{
		ds:       ds,
		ag:       ag,
		actor:    substrate.Actor(ag.Actor()),
		threadID: threadID,
		in: agentInvocation{
			root:               rootThread,
			environment:        envID,
			environmentBinding: binding,
			accounts:           accounts,
			accountsRestricted: len(accounts) > 0,
		},
	}

	switch {
	case row.Props["cancelRequested"] == true:
		ds.cancelWatch(wctx, ctx, l, row)
	case kind == watchKindSandboxCheck, kind == watchKindSandboxExec:
		ds.pollSandboxWatch(wctx, ctx, l, row)
	case kind == watchKindGitHubCI:
		ds.pollPullWatch(wctx, ctx, l, row, expired)
	default:
		ds.settleWatch(ctx, row, watchStateFailed, "", "unknown watch kind", nil)
	}
}

func (ds *dataset) cancelWatch(wctx, sysCtx context.Context, l *agentLoop, row *erow) {
	// Nobody waits for a pull request that is no longer to be followed.
	if propString(row, "kind") == watchKindGitHubCI {
		ds.settleWatch(sysCtx, row, watchStateCanceled, "Canceled", "", nil)
		return
	}
	srvRow, statusTool, err := l.liveMCPTool(wctx, propRefID(row.Props["server"]), "workspace_status")
	if err == nil {
		// The stop is the owner's, and a helper has no tool for it.
		if cancelTool := ownersTool(srvRow, "workspace_cancel"); cancelTool != nil {
			raw, _, ok := l.invokeRawMCPTool(wctx, srvRow, cancelTool, map[string]any{"task": propString(row, "remoteTask"), "revision": intFrom(row.Props["revision"])})
			if answer, _, _ := decodeWorkspaceResult(raw); ok && answer["canceled"] == true && answer["running"] != true {
				if rawStatus, _, ok := l.invokeRawMCPTool(wctx, srvRow, statusTool, map[string]any{}); ok && statusTool.registered {
					_ = l.recordWorkspace(wctx, srvRow, "workspace_status", nil, rawStatus)
				}
				ds.settleWatch(sysCtx, row, watchStateCanceled, "Canceled", "", watchEvent(row, "workspaceWatchCanceled"))
				return
			}
		}
	}
	// Without the worker's word the run may go on. The watch follows it as
	// before, and takes another request to cancel.
	ds.writeWatch(sysCtx, row, map[string]any{"cancelRequested": false, "lastSummary": watchNotStopped}, nil)
	row, err = ds.loadRowDB(sysCtx, row.ref())
	if err != nil || row == nil || row.DeletedAt != nil || propString(row, "state") != watchStateActive || row.Props["cancelRequested"] == true {
		return
	}
	ds.pollSandboxWatch(wctx, sysCtx, l, row)
}

func (ds *dataset) pollSandboxWatch(wctx, sysCtx context.Context, l *agentLoop, row *erow) {
	kind, remoteTask := propString(row, "kind"), propString(row, "remoteTask")
	srvRow, statusTool, err := l.liveMCPTool(wctx, propRefID(row.Props["server"]), "workspace_status")
	if errors.Is(err, errEnvironmentRemoved) {
		// Unlike a machine that is away, it does not come back.
		ev := watchEvent(row, "workspaceWatchCompleted")
		ev["state"], ev["error"] = watchStateFailed, err.Error()
		ds.settleWatch(sysCtx, row, watchStateFailed, "Its environment was removed", err.Error(), ev)
		return
	}
	if err != nil {
		ds.sandboxUnread(sysCtx, row, "Worker access lost", err.Error())
		return
	}
	rawStatus, errOut, ok := l.invokeRawMCPTool(wctx, srvRow, statusTool, map[string]any{})
	if !ok {
		ds.sandboxUnread(sysCtx, row, "Status poll failed", errOut)
		return
	}
	attempts := intFrom(row.Props["attempts"]) + 1
	statusMap, _, _ := decodeWorkspaceResult(rawStatus)
	cp, _ := statusMap["checkpoint"].(map[string]any)
	cpTask, _ := cp["task"].(string)
	checkRunning, _ := statusMap["checkRunning"].(bool)
	notStopped := strings.HasPrefix(propString(row, "lastSummary"), watchNotStopped)
	if checkRunning && (cpTask == "" || cpTask == remoteTask) {
		doing := "Running in background"
		if waits, _ := statusMap["waiting"].(string); waits != "" {
			doing = "Waiting in line"
		}
		if notStopped {
			doing = watchNotStopped
		}
		ds.writeWatch(sysCtx, row, map[string]any{
			"attempts": attempts, "failures": nil, "failingSince": nil, "error": nil,
			"nextCheckAt": watchTime(nowUTC().Add(sandboxBackoff(attempts))),
			"lastSummary": fmt.Sprintf("%s (poll %d)", doing, attempts),
		}, nil)
		return
	}
	// Only the same agent in the same conversation can open another draft
	// here, so it knows that this one is over.
	if cpTask != "" && cpTask != remoteTask {
		ds.settleWatch(sysCtx, row, watchStateCanceled, "Its draft was replaced by another", "", nil)
		return
	}

	if statusTool.registered {
		_ = l.recordWorkspace(wctx, srvRow, "workspace_status", nil, rawStatus)
	}

	last := "lastCheck"
	if kind == watchKindSandboxExec {
		last = "lastExec"
	}
	resultBlock, _ := statusMap[last].(map[string]any)
	exitFloat, hasExit := resultBlock["exitCode"].(float64)
	hasExit = hasExit && float64(int(exitFloat)) == exitFloat
	exitCode := int(exitFloat)
	output, _ := resultBlock["output"].(string)
	preview, cut := watchOutput(output)
	phase, _ := cp["phase"].(string)
	if kind == watchKindSandboxExec {
		switch {
		case !hasExit:
			phase = "interrupted"
		case exitCode == 0:
			phase = "completed"
		default:
			phase = "failed"
		}
	} else if !hasExit {
		phase = "check interrupted"
	}

	// The thread that stopped its run has the worker's answer already. A run
	// that ended by itself first has an exit code, which is news.
	if !hasExit && ds.stoppedByItsThread(wctx, row.ID) {
		ds.settleWatch(sysCtx, row, watchStateCanceled, "Stopped by its conversation", "", nil)
		return
	}

	if !hasExit && notStopped {
		ds.settleWatch(sysCtx, row, watchStateCanceled, "Canceled", "", watchEvent(row, "workspaceWatchCanceled"))
		return
	}

	watchState := watchStateCompleted
	summary := fmt.Sprintf("Finished (%s, exit %d)", phase, exitCode)
	if !hasExit || phase == "interrupted" || phase == "check interrupted" {
		watchState = watchStateFailed
		summary = fmt.Sprintf("Interrupted (%s)", phase)
	}
	if resultBlock["notRun"] == true {
		summary = "Did not run"
	}
	ev := watchEvent(row, "workspaceWatchCompleted")
	ev["state"], ev["phase"], ev["output"], ev["truncated"] = watchState, phase, preview, cut || resultBlock["truncated"] == true
	if cut {
		ev["next"] = "workspace_status has more of the output, in " + last + "."
	}
	if hasExit {
		ev["exitCode"] = exitCode
	} else if output == "" {
		ev["next"] = cutOff(kind, cpTask != "")
	}
	if kind == watchKindSandboxCheck {
		ev["verified"] = cp["verified"] == true
	}
	ds.settleWatch(sysCtx, row, watchState, summary, "", ev)
}

// cutOff says what became of a run that has neither an exit code nor output.
func cutOff(kind string, draft bool) string {
	what, then := "The command", " It may have changed things already, so look at what is there before you start it again."
	if kind == watchKindSandboxCheck {
		what, then = "The check", " It says nothing about the draft. Start it again."
	}
	if !draft {
		then = " Its draft is no longer there."
	}
	return what + " was cut off before its end, for example because the machine or its program restarted, and its output is lost." + then
}

// sandboxUnread keeps a watch whose worker gave no answer, and tells its
// conversation once that has gone on for longer than a restart takes.
func (ds *dataset) sandboxUnread(ctx context.Context, row *erow, summary, failure string) {
	if ctx.Err() != nil {
		return // The server is stopping. The next one polls again.
	}
	now := nowUTC()
	props, giveUp := watchFailure(row, now, sandboxPollFailures, sandboxPollPatience)
	msg := clampWatchUTF8(toolErrorText(failure), 512)
	props["attempts"], props["error"] = intFrom(row.Props["attempts"])+1, msg
	if !giveUp {
		props["nextCheckAt"] = watchTime(now.Add(watchRetryDelay(intFrom(props["failures"]), 5*time.Second, time.Minute)))
		ds.writeWatch(ctx, row, props, nil)
		return
	}
	ev := watchEvent(row, "workspaceWatchCompleted")
	ev["state"], ev["error"] = watchStateFailed, msg
	props["state"], props["finishedAt"], props["lastSummary"] = watchStateFailed, watchTime(now), summary
	ds.writeWatch(ctx, row, props, ev)
}

// watchFailure counts a poll that got no answer. Only failures in a row count
// and only over a while, so an answer in between starts the count again.
func watchFailure(row *erow, now time.Time, least int, over time.Duration) (props map[string]any, giveUp bool) {
	n := intFrom(row.Props["failures"]) + 1
	since, ok := parseWatchTime(row.Props["failingSince"])
	if n == 1 || !ok {
		since = now
	}
	return map[string]any{"failures": n, "failingSince": watchTime(since)}, n >= least && now.Sub(since) >= over
}

// watchRetryDelay doubles the wait after each failure in a row, up to most.
func watchRetryDelay(failures int, first, most time.Duration) time.Duration {
	for range failures - 1 {
		if first >= most {
			break
		}
		first *= 2
	}
	return min(first, most)
}

func watchEvent(row *erow, event string) map[string]any {
	return map[string]any{
		"event":    event,
		"watch":    row.ID,
		"kind":     propString(row, "kind"),
		"task":     propString(row, "remoteTask"),
		"revision": intFrom(row.Props["revision"]),
	}
}

// loseWatch ends a watch that may no longer act for whoever asked for it, as
// when an app's token was revoked. No run may start for them, so the row that
// tells of it is held to nobody and waits for the person's next message.
func (ds *dataset) loseWatch(ctx context.Context, row *erow) {
	const lost = "whoever asked for this watch no longer has the access it needs"
	ev := watchEvent(row, "workspaceWatchCompleted")
	ev["state"], ev["next"] = watchStateFailed, sandboxUnknown
	if propString(row, "kind") == watchKindGitHubCI {
		ev = pullGone(row, "workspaceWatchEvent", propString(row, "lastSummary"))
		ev["reason"] = pullAccessLost
	}
	ev["error"] = lost
	ds.saveWatch(ctx, row, map[string]any{"state": watchStateFailed, "finishedAt": watchTime(nowUTC()), "error": lost}, ev, nil)
}

func (ds *dataset) settleWatch(ctx context.Context, row *erow, state, summary, failure string, ev map[string]any) {
	props := map[string]any{"state": state, "finishedAt": watchTime(nowUTC())}
	if summary != "" {
		props["lastSummary"] = summary
	}
	if failure != "" {
		props["error"] = failure
	}
	ds.writeWatch(ctx, row, props, ev)
}

// writeWatch saves what a poll of a watch found and, with an event, tells its
// conversation in the same transaction.
func (ds *dataset) writeWatch(ctx context.Context, row *erow, props, ev map[string]any) {
	ds.saveWatch(ctx, row, props, ev, heldOf(row.Props[propHeldTo]))
}

// saveWatch is writeWatch with the holders of the row that tells of it. With
// none, a run that is going on reads the row and no other starts from it.
func (ds *dataset) saveWatch(ctx context.Context, row *erow, props, ev, held map[string]any) {
	threadID := propRefID(row.Props["thread"])
	var told string
	err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		if _, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: row.ID}, substrate.PatchInput{Properties: props, IfVersion: &row.Version}); err != nil {
			return err
		}
		if ev == nil {
			return nil
		}
		id, err := t.putThreadSystemRowID(threadID, ev, nil, held)
		told = id
		return err
	})
	if state, _ := props["state"].(string); err == nil && state != "" && state != watchStateActive {
		ds.runStops.Delete(row.ID)
	}
	switch {
	case errors.Is(err, substrate.ErrConflict):
		// A newer poll, cancellation or registration superseded this one.
	case err != nil:
		ds.svc.log.Warn("substrate: a workspace watch was not saved", "watch", row.ID, "error", err)
	case told == "":
	case held == nil:
		ds.postToRun(threadID, told, toolJSON(ev))
	default:
		ds.deliverSystemRow(threadID, told, toolJSON(ev))
	}
}

func decodeWorkspaceResult(raw string) (body, root map[string]any, wrapped bool) {
	if err := json.Unmarshal([]byte(raw), &root); err != nil || root == nil {
		return nil, nil, false
	}
	if ans, ok := root["answer"].(map[string]any); ok {
		return ans, root, true
	}
	return root, root, false
}

func encodeWorkspaceResult(body, root map[string]any, wrapped bool) string {
	if wrapped {
		root["answer"] = body
		return toolJSON(root)
	}
	return toolJSON(body)
}

func watchTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseWatchTime(v any) (time.Time, bool) {
	s, _ := v.(string)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

func sandboxBackoff(attempts int) time.Duration {
	switch {
	case attempts <= 6:
		return 5 * time.Second
	case attempts <= 18:
		return 10 * time.Second
	default:
		return 15 * time.Second
	}
}

// watchOutput is what a conversation is told of a command's output, and
// whether some is left out: the beginning, and more of the end, where a tool
// says what failed. The worker may have left some out before, so what is
// missing here is not counted.
func watchOutput(s string) (string, bool) { return cutOutput(s, watchOutputHead, watchOutputTail) }

func cutOutput(s string, first, last int) (string, bool) {
	if len(s) <= first+last {
		return s, false
	}
	head, end := clampWatchUTF8(s, first), len(s)-last
	for !utf8.RuneStart(s[end]) {
		end++
	}
	return head + "\n[the middle of the output is left out here]\n" + s[end:], true
}

func clampWatchUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
