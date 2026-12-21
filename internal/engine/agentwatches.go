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

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	watchKindSandboxCheck = "sandboxcheck"
	watchKindSandboxExec  = "sandboxexec"
	watchKindGitHubCI     = "githubci"

	watchStateActive    = "active"
	watchStateCompleted = "completed"
	watchStateFailed    = "failed"
	watchStateCanceled  = "canceled"
	watchStateExpired   = "expired"

	watchModeCI      = "ci"
	watchModeReviews = "reviews"
	watchModeAll     = "all"

	maxWatchesPerThread    = 4
	maxWatchesPerRepo      = 16
	watchPassBudget        = 2 * time.Minute
	sandboxWatchDefaultTTL = 17 * time.Minute
	watchCallbackSkew      = 5 * time.Minute
	watchOutputPreviewMax  = 2048
)

type pendingWatchCallback struct {
	secret   string
	received atomic.Bool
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

// ProcessWorkspaceWatches polls due or canceled active workspace watches and
// delivers completion or status-change events to their threads.
func (ds *dataset) ProcessWorkspaceWatches(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, watchPassBudget)
	defer cancel()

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
		if exp, ok := parseWatchTime(row.Props["expiresAt"]); ok && !now.Before(exp) {
			due = append(due, row)
			continue
		}
		if nextAt, ok := parseWatchTime(row.Props["nextCheckAt"]); !ok || !nextAt.After(now) {
			due = append(due, row)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		ti, _ := parseWatchTime(due[i].Props["nextCheckAt"])
		tj, _ := parseWatchTime(due[j].Props["nextCheckAt"])
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return due[i].ID < due[j].ID
	})

	processed := 0
	for _, row := range due {
		if ctx.Err() != nil {
			return processed, ctx.Err()
		}
		if ds.pollWorkspaceWatch(ctx, row.ID) {
			processed++
		}
	}
	return processed, nil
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
	ds.pollWorkspaceWatchAsync(watchID)
	return nil
}

func validWatchHMAC(secret, timestamp string, body, gotSig []byte) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strings.TrimSpace(timestamp) + "\n"))
	_, _ = mac.Write(body)
	return hmac.Equal(mac.Sum(nil), gotSig)
}

func (ds *dataset) pollWorkspaceWatchAsync(watchID string) {
	if watchID == "" {
		return
	}
	ds.spawn("workspace watch poll", func(bg context.Context) {
		ctx, cancel := context.WithTimeout(bg, 45*time.Second)
		defer cancel()
		ds.pollWorkspaceWatch(ctx, watchID)
	})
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
	ds, id := t.ds, sp.id
	t.afterCommit = append(t.afterCommit, func() { ds.pollWorkspaceWatchAsync(id) })
	return nil
}

func (ds *dataset) cancelThreadWatches(ctx context.Context, threadID string) {
	if threadID == "" {
		return
	}
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return
	}
	var toCancel []string
	for _, row := range rows {
		if propString(row, "state") != watchStateActive {
			continue
		}
		if propRefID(row.Props["thread"]) == threadID || propRefID(row.Props["rootThread"]) == threadID {
			toCancel = append(toCancel, row.ID)
		}
	}
	if len(toCancel) == 0 {
		return
	}
	_ = ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		for _, id := range toCancel {
			_, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: id}, substrate.PatchInput{
				Properties: map[string]any{"cancelRequested": true},
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	for _, id := range toCancel {
		ds.pollWorkspaceWatchAsync(id)
	}
}

func (l *agentLoop) prepareSandboxWatchCallback(args map[string]any) (*pendingWatchEntry, map[string]any) {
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
		watchID, note, err := l.registerSandboxWatch(ctx, srvRow, tool, watchKind, remoteTask, rev, pendingCB)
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
					l.ds.pollWorkspaceWatchAsync(watchID)
				}
			}
		} else if note != "" {
			resMap["note"] = note
		}
		return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
	case "workspace_ci":
		if args["watch"] != true {
			return rawContent
		}
		watchID, mode, note, err := l.registerGitHubCIWatch(ctx, srvRow, tool, args, resMap)
		if err != nil {
			l.ds.svc.log.Warn("substrate: could not register GitHub CI watch", "error", err)
			return rawContent
		}
		if watchID != "" {
			resMap["watch"] = watchID
			resMap["watchMode"] = mode
		}
		if note != "" {
			resMap["note"] = note
		}
		return encodeWorkspaceResult(resMap, rootMap, wrappedAnswer)
	default:
		return rawContent
	}
}

func (l *agentLoop) registerSandboxWatch(ctx context.Context, srvRow *erow, tool *resolvedMCPTool, watchKind, remoteTask string, rev int, pendingCB *pendingWatchEntry) (string, string, error) {
	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return "", "", err
	}
	var existing *erow
	threadActive, repoActive := 0, 0
	for _, r := range rows {
		if propString(r, "state") != watchStateActive {
			continue
		}
		repoActive++
		if propRefID(r.Props["thread"]) == l.threadID {
			threadActive++
			if propString(r, "kind") == watchKind && propString(r, "remoteTask") == remoteTask && intFrom(r.Props["revision"]) == rev {
				existing = r
			}
		}
	}
	if existing == nil && (threadActive >= maxWatchesPerThread || repoActive >= maxWatchesPerRepo) {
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

	now := nowUTC()
	expiresAt := now.Add(sandboxWatchDefaultTTL)
	taskID := ""
	var taskRow *erow
	if tool.registered {
		if scope, serr := l.workerScope(ctx, srvRow); serr == nil {
			wid := fmt.Sprintf("%x", sha256.Sum256([]byte("workspace/"+scope)))
			taskKey := remoteTask
			if watchKind == watchKindSandboxExec {
				taskKey = fmt.Sprintf("%s/exec/%d", remoteTask, rev)
			}
			tid := fmt.Sprintf("%x", sha256.Sum256([]byte(wid+"/"+taskKey)))
			if tr, lerr := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: tid}); lerr == nil && tr != nil && tr.DeletedAt == nil {
				taskID = tid
				taskRow = tr
			}
		}
	}
	if taskRow != nil {
		if tExp, ok := parseWatchTime(taskRow.Props["expiresAt"]); ok && tExp.After(now) && tExp.Before(expiresAt) {
			expiresAt = tExp
		}
	}

	props := map[string]any{
		"thread":      l.threadID,
		"rootThread":  l.rootThread(),
		"agent":       l.ag.Identity(),
		"server":      srvRow.ID,
		"kind":        watchKind,
		"remoteTask":  remoteTask,
		"revision":    rev,
		"state":       watchStateActive,
		"lastSummary": "Running in background",
		"nextCheckAt": now.Add(5 * time.Second).Format(time.RFC3339Nano),
		"expiresAt":   expiresAt.Format(time.RFC3339Nano),
		"attempts":    0,
	}
	if taskID != "" {
		props["task"] = taskID
	}
	if tool.registered {
		if envRow, lerr := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: srvRow.ID}); lerr == nil && envRow != nil && envRow.DeletedAt == nil {
			props["environment"] = envRow.ID
			if repo := propString(envRow, "repository"); repo != "" {
				props["repository"] = repo
			}
			if base := propString(envRow, "base"); base != "" {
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
	if existing == nil && pendingCB != nil && pendingCB.cb != nil && pendingCB.cb.secret != "" {
		props["callbackSecretRef"] = pendingCB.cb.secret
	}

	if err := l.ds.persistWorkspaceWatch(ctx, watchID, existing != nil, props); err != nil {
		return "", "", err
	}
	return watchID, "Background watcher active; the thread will be notified automatically when this completes. Do not poll workspace_status in a loop.", nil
}

func (l *agentLoop) registerGitHubCIWatch(ctx context.Context, srvRow *erow, tool *resolvedMCPTool, args, resMap map[string]any) (string, string, string, error) {
	mode, _ := args["on"].(string)
	switch mode {
	case watchModeCI, watchModeReviews, watchModeAll:
	default:
		mode = watchModeAll
	}
	includeReviews := mode != watchModeCI
	if inc, ok := args["includeReviews"].(bool); ok {
		includeReviews = inc
	}
	timeoutMin := intFrom(args["timeoutMinutes"])
	if timeoutMin <= 0 {
		timeoutMin = 60
	}
	if timeoutMin < 5 {
		timeoutMin = 5
	} else if timeoutMin > 240 {
		timeoutMin = 240
	}

	snap := analyzeGitHubCISnapshot(resMap, includeReviews)
	remoteTask, _ := args["task"].(string)
	if remoteTask == "" {
		remoteTask, _ = strings.CutPrefix(snap.branch, "substrate/")
	}
	if remoteTask == "" || snap.prNumber <= 0 {
		return "", mode, "", nil
	}
	rev := intFrom(args["revision"])
	if rev < 1 {
		rev = 1
	}

	if snap.baseMoved {
		return "", mode, snap.summary + ". No background watch started.", nil
	}
	if snap.prState != "open" || snap.prMerged || (mode == watchModeCI && snap.total > 0 && snap.pending == 0) {
		return "", mode, "CI or pull request is already settled; no background watch started.", nil
	}

	rows, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMWatch)
	if err != nil {
		return "", mode, "", err
	}
	var existing *erow
	threadActive, repoActive := 0, 0
	for _, r := range rows {
		if propString(r, "state") != watchStateActive {
			continue
		}
		repoActive++
		if propRefID(r.Props["thread"]) == l.threadID {
			threadActive++
			if propString(r, "kind") == watchKindGitHubCI && propString(r, "remoteTask") == remoteTask && intFrom(r.Props["prNumber"]) == snap.prNumber {
				existing = r
			}
		}
	}
	if existing == nil && (threadActive >= maxWatchesPerThread || repoActive >= maxWatchesPerRepo) {
		return "", mode, "Active background watch limit reached; check workspace_ci manually.", nil
	}
	watchID := ""
	if existing != nil {
		watchID = existing.ID
	} else {
		watchID, err = newID()
		if err != nil {
			return "", mode, "", err
		}
	}

	now := nowUTC()
	props := map[string]any{
		"thread":          l.threadID,
		"rootThread":      l.rootThread(),
		"agent":           l.ag.Identity(),
		"server":          srvRow.ID,
		"kind":            watchKindGitHubCI,
		"remoteTask":      remoteTask,
		"revision":        rev,
		"prNumber":        snap.prNumber,
		"prUrl":           snap.prURL,
		"headSha":         snap.headSHA,
		"includeReviews":  includeReviews,
		"watchMode":       mode,
		"state":           watchStateActive,
		"lastSummary":     snap.summary,
		"lastFingerprint": snap.fingerprint,
		"lastChecks":      snap.checksMap(),
		"nextCheckAt":     now.Add(30 * time.Second).Format(time.RFC3339Nano),
		"expiresAt":       now.Add(time.Duration(timeoutMin) * time.Minute).Format(time.RFC3339Nano),
		"attempts":        0,
	}
	if tool.registered {
		if scope, serr := l.workerScope(ctx, srvRow); serr == nil {
			wid := fmt.Sprintf("%x", sha256.Sum256([]byte("workspace/"+scope)))
			tid := fmt.Sprintf("%x", sha256.Sum256([]byte(wid+"/"+remoteTask)))
			if tr, lerr := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: tid}); lerr == nil && tr != nil && tr.DeletedAt == nil {
				props["task"] = tid
			}
		}
		if envRow, lerr := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: srvRow.ID}); lerr == nil && envRow != nil && envRow.DeletedAt == nil {
			props["environment"] = envRow.ID
			if repo := propString(envRow, "repository"); repo != "" {
				props["repository"] = repo
			}
			if base := propString(envRow, "base"); base != "" {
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

	if err := l.ds.persistWorkspaceWatch(ctx, watchID, existing != nil, props); err != nil {
		return "", mode, "", err
	}
	return watchID, mode, "GitHub CI/review watch active; this conversation will be notified automatically when status or reviews change.", nil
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

func (ds *dataset) pollWorkspaceWatch(ctx context.Context, watchID string) bool {
	if _, loaded := ds.runningWatches.LoadOrStore(watchID, struct{}{}); loaded {
		return false
	}
	defer ds.runningWatches.Delete(watchID)

	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMWatch, ID: watchID})
	if err != nil || row == nil || row.DeletedAt != nil || propString(row, "state") != watchStateActive {
		return false
	}

	kind := propString(row, "kind")
	threadID := propRefID(row.Props["thread"])
	rootThread := propRefID(row.Props["rootThread"])
	remoteTask := propString(row, "remoteTask")
	rev := intFrom(row.Props["revision"])
	serverID := propRefID(row.Props["server"])

	wctx, err := ds.heldBy(ctx, vocabulary.KindLLMWatch, row.ID)
	if err != nil {
		if errors.Is(err, errAskAgain) || errors.Is(err, substrate.ErrForbidden) || errors.Is(err, substrate.ErrNotPermitted) || errors.Is(err, substrate.ErrAuth) {
			ds.settleWorkspaceWatch(ctx, row, watchStateFailed, "", "", "watch permissions or holders are no longer valid", nil, false)
			return true
		}
		ds.svc.log.Warn("substrate: a workspace watch poll could not read its holders", "watch", row.ID, "error", err)
		return false
	}
	if _, err := ds.runReads(wctx); err != nil {
		if errors.Is(err, substrate.ErrForbidden) || errors.Is(err, substrate.ErrNotPermitted) || errors.Is(err, substrate.ErrAuth) {
			ds.settleWorkspaceWatch(ctx, row, watchStateFailed, "", "", "watch permissions or holders are no longer valid", nil, false)
			return true
		}
		ds.svc.log.Warn("substrate: a workspace watch poll could not read its rules", "watch", row.ID, "error", err)
		return false
	}

	if row.Props["cancelRequested"] != true {
		if exp, ok := parseWatchTime(row.Props["expiresAt"]); ok && !nowUTC().Before(exp) {
			ev := map[string]any{
				"event":    "workspaceWatchExpired",
				"watch":    row.ID,
				"kind":     kind,
				"task":     remoteTask,
				"revision": rev,
				"summary":  propString(row, "lastSummary"),
			}
			ds.settleWorkspaceWatch(ctx, row, watchStateExpired, propString(row, "lastSummary"), "", "", ev, true)
			return true
		}
	}

	ag, err := ds.registry().ResolveAgent(propRefID(row.Props["agent"]))
	if err != nil {
		ds.settleWorkspaceWatch(ctx, row, watchStateFailed, "", "", "agent is no longer available", nil, false)
		return true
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

	if row.Props["cancelRequested"] == true {
		return ds.handleWatchCancel(wctx, ctx, l, row, serverID, kind, remoteTask, rev)
	}

	switch kind {
	case watchKindSandboxCheck, watchKindSandboxExec:
		return ds.pollSandboxWatch(wctx, ctx, l, row, serverID, kind, remoteTask, rev)
	case watchKindGitHubCI:
		return ds.pollGitHubCIWatch(wctx, ctx, l, row, serverID, remoteTask, rev)
	default:
		ds.settleWorkspaceWatch(ctx, row, watchStateFailed, "", "", "unknown watch kind", nil, false)
		return true
	}
}

func (ds *dataset) handleWatchCancel(wctx, sysCtx context.Context, l *agentLoop, row *erow, serverID, kind, remoteTask string, rev int) bool {
	if kind == watchKindSandboxCheck || kind == watchKindSandboxExec {
		if srvRow, cancelTool, err := l.liveMCPTool(wctx, serverID, "workspace_cancel"); err == nil {
			_, _, _ = l.invokeRawMCPTool(wctx, srvRow, cancelTool, map[string]any{"task": remoteTask, "revision": rev})
		}
		if srvRow, statusTool, err := l.liveMCPTool(wctx, serverID, "workspace_status"); err == nil {
			if rawStatus, _, ok := l.invokeRawMCPTool(wctx, srvRow, statusTool, map[string]any{}); ok && statusTool.registered {
				_ = l.recordWorkspace(wctx, srvRow, "workspace_status", nil, rawStatus)
			}
		}
	}
	ev := map[string]any{
		"event":    "workspaceWatchCanceled",
		"watch":    row.ID,
		"kind":     kind,
		"task":     remoteTask,
		"revision": rev,
	}
	ds.settleWorkspaceWatch(sysCtx, row, watchStateCanceled, "Canceled", "", "", ev, true)
	return true
}

func (ds *dataset) pollSandboxWatch(wctx, sysCtx context.Context, l *agentLoop, row *erow, serverID, kind, remoteTask string, rev int) bool {
	srvRow, statusTool, err := l.liveMCPTool(wctx, serverID, "workspace_status")
	if err != nil {
		ev := map[string]any{
			"event": "workspaceWatchCompleted", "watch": row.ID, "kind": kind, "task": remoteTask, "revision": rev,
			"state": watchStateFailed, "error": err.Error(),
		}
		ds.settleWorkspaceWatch(sysCtx, row, watchStateFailed, "Worker access lost", "", err.Error(), ev, true)
		return true
	}
	rawStatus, errOut, ok := l.invokeRawMCPTool(wctx, srvRow, statusTool, map[string]any{})
	attempts := intFrom(row.Props["attempts"]) + 1
	if !ok {
		if attempts < 3 {
			nextAt := nowUTC().Add(sandboxBackoff(attempts))
			_ = ds.updateWatchPollState(sysCtx, row, attempts, nextAt, "Retrying workspace status", "", nil, "")
			return true
		}
		ev := map[string]any{
			"event": "workspaceWatchCompleted", "watch": row.ID, "kind": kind, "task": remoteTask, "revision": rev,
			"state": watchStateFailed, "error": clampWatchUTF8(errOut, 512),
		}
		ds.settleWorkspaceWatch(sysCtx, row, watchStateFailed, "Status poll failed", "", clampWatchUTF8(errOut, 512), ev, true)
		return true
	}
	statusMap, _, _ := decodeWorkspaceResult(rawStatus)
	cp, _ := statusMap["checkpoint"].(map[string]any)
	cpTask, _ := cp["task"].(string)
	checkRunning, _ := statusMap["checkRunning"].(bool)
	if checkRunning && (cpTask == "" || cpTask == remoteTask) {
		nextAt := nowUTC().Add(sandboxBackoff(attempts))
		summary := fmt.Sprintf("Running in background (poll %d)", attempts)
		_ = ds.updateWatchPollState(sysCtx, row, attempts, nextAt, summary, "", nil, "")
		return true
	}
	if cpTask != "" && cpTask != remoteTask {
		msg := "workspace switched to another task"
		ev := map[string]any{
			"event": "workspaceWatchCompleted", "watch": row.ID, "kind": kind, "task": remoteTask, "revision": rev,
			"state": watchStateFailed, "error": msg,
		}
		ds.settleWorkspaceWatch(sysCtx, row, watchStateFailed, msg, "", msg, ev, true)
		return true
	}

	if statusTool.registered {
		_ = l.recordWorkspace(wctx, srvRow, "workspace_status", nil, rawStatus)
	}

	var resultBlock map[string]any
	if kind == watchKindSandboxExec {
		resultBlock, _ = statusMap["lastExec"].(map[string]any)
	} else {
		resultBlock, _ = statusMap["lastCheck"].(map[string]any)
	}
	exitFloat, hasExit := resultBlock["exitCode"].(float64)
	hasExit = hasExit && float64(int(exitFloat)) == exitFloat
	exitCode := int(exitFloat)
	output, _ := resultBlock["output"].(string)
	truncated := resultBlock["truncated"] == true
	preview := clampWatchUTF8(output, watchOutputPreviewMax)
	if len(output) > len(preview) {
		truncated = true
	}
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

	watchState := watchStateCompleted
	summary := fmt.Sprintf("Finished (%s, exit %d)", phase, exitCode)
	if !hasExit || phase == "interrupted" || phase == "check interrupted" {
		watchState = watchStateFailed
		summary = fmt.Sprintf("Interrupted (%s)", phase)
	}
	ev := map[string]any{
		"event":     "workspaceWatchCompleted",
		"watch":     row.ID,
		"kind":      kind,
		"task":      remoteTask,
		"revision":  rev,
		"state":     watchState,
		"phase":     phase,
		"output":    preview,
		"truncated": truncated,
	}
	if hasExit {
		ev["exitCode"] = exitCode
	}
	if kind == watchKindSandboxCheck {
		ev["verified"] = cp["verified"] == true
	}
	ds.settleWorkspaceWatch(sysCtx, row, watchState, summary, "", "", ev, true)
	return true
}

func (ds *dataset) pollGitHubCIWatch(wctx, sysCtx context.Context, l *agentLoop, row *erow, serverID, remoteTask string, rev int) bool {
	includeReviews := row.Props["includeReviews"] == true
	watchMode := propString(row, "watchMode")
	if watchMode == "" {
		watchMode = watchModeAll
	}
	srvRow, ciTool, err := l.liveMCPTool(wctx, serverID, "workspace_ci")
	if err != nil {
		ev := map[string]any{
			"event": "workspaceWatchEvent", "watch": row.ID, "kind": watchKindGitHubCI,
			"task": remoteTask, "revision": rev, "reason": "access_lost", "error": err.Error(),
		}
		ds.settleWorkspaceWatch(sysCtx, row, watchStateFailed, "Worker or GitHub access lost", "", err.Error(), ev, true)
		return true
	}
	rawCI, errOut, ok := l.invokeRawMCPTool(wctx, srvRow, ciTool, map[string]any{
		"task": remoteTask, "revision": rev, "includeReviews": includeReviews,
	})
	attempts := intFrom(row.Props["attempts"]) + 1
	if !ok {
		if attempts < 4 {
			nextAt := nowUTC().Add(githubBackoff(attempts))
			_ = ds.updateWatchPollState(sysCtx, row, attempts, nextAt, propString(row, "lastSummary"), "", nil, "")
			return true
		}
		ev := map[string]any{
			"event": "workspaceWatchEvent", "watch": row.ID, "kind": watchKindGitHubCI,
			"task": remoteTask, "revision": rev, "reason": "poll_failed", "error": clampWatchUTF8(errOut, 512),
		}
		ds.settleWorkspaceWatch(sysCtx, row, watchStateFailed, "GitHub CI poll failed", "", clampWatchUTF8(errOut, 512), ev, true)
		return true
	}

	ciMap, _, _ := decodeWorkspaceResult(rawCI)
	snap := analyzeGitHubCISnapshot(ciMap, includeReviews)
	prevChecks, _ := row.Props["lastChecks"].(map[string]any)
	prevFP := propString(row, "lastFingerprint")
	shouldWake, terminal, reason := shouldWakeGitHubWatch(watchMode, prevChecks, prevFP, snap)
	nextAt := nowUTC().Add(githubBackoff(attempts))

	if !shouldWake {
		if terminal {
			ds.settleWorkspaceWatch(sysCtx, row, watchStateCompleted, snap.summary, snap.fingerprint, "", nil, false)
			return true
		}
		_ = ds.updateWatchPollState(sysCtx, row, attempts, nextAt, snap.summary, snap.fingerprint, snap.checksMap(), snap.headSHA)
		return true
	}

	ev := map[string]any{
		"event":        "workspaceWatchEvent",
		"watch":        row.ID,
		"kind":         watchKindGitHubCI,
		"reason":       reason,
		"task":         remoteTask,
		"revision":     rev,
		"repository":   propString(row, "repository"),
		"prNumber":     snap.prNumber,
		"prUrl":        snap.prURL,
		"prState":      snap.prState,
		"merged":       snap.prMerged,
		"headSha":      snap.headSHA,
		"summary":      snap.summary,
		"passing":      snap.passing,
		"failing":      snap.failing,
		"pending":      snap.pending,
		"total":        snap.total,
		"reviewCount":  snap.reviewCount,
		"commentCount": snap.commentCount,
	}
	if snap.baseMoved {
		ev["testedBase"] = snap.testedBase
		ev["currentBase"] = snap.currentBase
		if snap.conflict {
			ev["conflict"] = true
		}
	}
	if len(snap.failedChecks) > 0 {
		ev["failedChecks"] = snap.failedChecks
	}
	if len(snap.reviewNotes) > 0 {
		ev["recentReviews"] = snap.reviewNotes
	}
	if len(snap.commentNotes) > 0 {
		ev["recentComments"] = snap.commentNotes
	}

	if terminal {
		ds.settleWorkspaceWatchWithChecks(sysCtx, row, watchStateCompleted, snap.summary, snap.fingerprint, snap.checksMap(), snap.headSHA, "", ev)
		return true
	}

	var sysRowID string
	threadID := propRefID(row.Props["thread"])
	if err := ds.runRecordTx(sysCtx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		patchProps := map[string]any{
			"attempts":        attempts,
			"nextCheckAt":     nextAt.Format(time.RFC3339Nano),
			"lastSummary":     snap.summary,
			"lastFingerprint": snap.fingerprint,
			"lastChecks":      snap.checksMap(),
		}
		if snap.headSHA != "" {
			patchProps["headSha"] = snap.headSHA
		}
		if _, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: row.ID}, substrate.PatchInput{Properties: patchProps, IfVersion: &row.Version}); err != nil {
			return err
		}
		id, perr := t.putThreadSystemRowID(threadID, ev, nil, heldOf(row.Props[propHeldTo]))
		sysRowID = id
		return perr
	}); err == nil && sysRowID != "" {
		ds.deliverSystemRow(threadID, sysRowID, toolJSON(ev))
	}
	return true
}

func (ds *dataset) updateWatchPollState(ctx context.Context, row *erow, attempts int, nextAt time.Time, summary, fp string, checks map[string]any, headSHA string) error {
	return ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		props := map[string]any{
			"attempts":    attempts,
			"nextCheckAt": nextAt.Format(time.RFC3339Nano),
		}
		if summary != "" {
			props["lastSummary"] = summary
		}
		if fp != "" {
			props["lastFingerprint"] = fp
		}
		if checks != nil {
			props["lastChecks"] = checks
		}
		if headSHA != "" {
			props["headSha"] = headSHA
		}
		_, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: row.ID}, substrate.PatchInput{Properties: props, IfVersion: &row.Version})
		return err
	})
}

func (ds *dataset) settleWorkspaceWatch(ctx context.Context, row *erow, state, summary, fp, errMsg string, ev map[string]any, notify bool) {
	ds.settleWorkspaceWatchWithChecks(ctx, row, state, summary, fp, nil, "", errMsg, func() map[string]any {
		if !notify {
			return nil
		}
		return ev
	}())
}

func (ds *dataset) settleWorkspaceWatchWithChecks(ctx context.Context, row *erow, state, summary, fp string, checks map[string]any, headSHA, errMsg string, ev map[string]any) {
	threadID := propRefID(row.Props["thread"])
	var sysRowID string
	err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		props := map[string]any{
			"state":      state,
			"finishedAt": nowUTC().Format(time.RFC3339Nano),
		}
		if summary != "" {
			props["lastSummary"] = summary
		}
		if fp != "" {
			props["lastFingerprint"] = fp
		}
		if checks != nil {
			props["lastChecks"] = checks
		}
		if headSHA != "" {
			props["headSha"] = headSHA
		}
		if errMsg != "" {
			props["error"] = errMsg
		}
		if _, err := t.patch(eref{Kind: vocabulary.KindLLMWatch, ID: row.ID}, substrate.PatchInput{Properties: props, IfVersion: &row.Version}); err != nil {
			return err
		}
		if ev != nil {
			id, perr := t.putThreadSystemRowID(threadID, ev, nil, heldOf(row.Props[propHeldTo]))
			if perr != nil {
				return perr
			}
			sysRowID = id
		}
		return nil
	})
	if errors.Is(err, substrate.ErrConflict) {
		// A newer poll, cancellation or re-registration superseded this callback.
		return
	}
	if err != nil {
		ds.svc.log.Warn("substrate: settle workspace watch failed", "watch", row.ID, "error", err)
		return
	}
	if ev != nil && sysRowID != "" {
		ds.deliverSystemRow(threadID, sysRowID, toolJSON(ev))
	}
}

type githubCISnapshot struct {
	prNumber      int
	prURL         string
	prState       string
	prMerged      bool
	branch        string
	headSHA       string
	baseMoved     bool
	testedBase    string
	currentBase   string
	conflict      bool
	passing       int
	failing       int
	pending       int
	total         int
	reviewCount   int
	commentCount  int
	ciDigest      string
	reviewsDigest string
	fingerprint   string
	summary       string
	failedChecks  []string
	reviewNotes   []string
	commentNotes  []string
}

func (s githubCISnapshot) checksMap() map[string]any {
	return map[string]any{
		"passing":       s.passing,
		"failing":       s.failing,
		"pending":       s.pending,
		"total":         s.total,
		"prState":       s.prState,
		"merged":        s.prMerged,
		"headSha":       s.headSHA,
		"reviewCount":   s.reviewCount,
		"commentCount":  s.commentCount,
		"ciDigest":      s.ciDigest,
		"reviewsDigest": s.reviewsDigest,
	}
}

func analyzeGitHubCISnapshot(ci map[string]any, includeReviews bool) githubCISnapshot {
	var snap githubCISnapshot
	pr, _ := ci["pullRequest"].(map[string]any)
	snap.prNumber = intFrom(pr["number"])
	snap.prURL, _ = pr["url"].(string)
	snap.prState, _ = pr["state"].(string)
	snap.prMerged = pr["merged"] == true
	snap.branch, _ = pr["branch"].(string)
	snap.headSHA, _ = pr["commit"].(string)
	snap.baseMoved = ci["baseMoved"] == true
	snap.conflict = ci["conflict"] == true
	snap.testedBase, _ = ci["testedBase"].(string)
	snap.currentBase, _ = ci["currentBase"].(string)

	var ciItems []string
	checks, _ := ci["checks"].([]any)
	for _, cv := range checks {
		c, _ := cv.(map[string]any)
		name, _ := c["name"].(string)
		status, _ := c["status"].(string)
		concl, _ := c["conclusion"].(string)
		ciItems = append(ciItems, fmt.Sprintf("check:%s:%s:%s", name, status, concl))
		switch {
		case status != "completed":
			snap.pending++
		case concl == "failure" || concl == "timed_out" || concl == "cancel"+"led" || concl == "canceled" || concl == "action_required" || concl == "stale" || concl == "startup_failure":
			snap.failing++
			label := name
			if out, _ := c["output"].(map[string]any); out != nil {
				if title, _ := out["title"].(string); title != "" {
					label += ": " + clampWatchUTF8(title, 120)
				}
			}
			snap.failedChecks = append(snap.failedChecks, label)
		default:
			snap.passing++
		}
	}
	if statusObj, _ := ci["status"].(map[string]any); statusObj != nil {
		statuses, _ := statusObj["statuses"].([]any)
		for _, sv := range statuses {
			st, _ := sv.(map[string]any)
			cName, _ := st["context"].(string)
			cState, _ := st["state"].(string)
			ciItems = append(ciItems, fmt.Sprintf("status:%s:%s", cName, cState))
			switch cState {
			case "pending":
				snap.pending++
			case "failure", "error":
				snap.failing++
				snap.failedChecks = append(snap.failedChecks, cName+": "+cState)
			case "success":
				snap.passing++
			}
		}
	}
	// Never announce a green PR based on the first page of checks.
	if missing := intFrom(ci["total"]) - len(checks); missing > 0 {
		snap.pending += missing
	} else if ci["partial"] == true {
		snap.pending++
	}
	snap.total = snap.passing + snap.failing + snap.pending
	if snap.baseMoved {
		ciItems = append(ciItems, "base:"+snap.currentBase+":"+strconv.FormatBool(snap.conflict))
	}
	sort.Strings(ciItems)
	ciSum := sha256.Sum256([]byte(snap.prState + "|" + strconv.FormatBool(snap.prMerged) + "|" + snap.headSHA + "|" + strings.Join(ciItems, "\n")))
	snap.ciDigest = hex.EncodeToString(ciSum[:])

	var reviewItems []string
	if includeReviews {
		reviews, _ := ci["reviews"].([]any)
		snap.reviewCount = len(reviews)
		for _, rv := range reviews {
			r, _ := rv.(map[string]any)
			author, _ := r["author"].(string)
			state, _ := r["state"].(string)
			body, _ := r["body"].(string)
			subAt, _ := r["submittedAt"].(string)
			reviewItems = append(reviewItems, fmt.Sprintf("rev:%d:%s:%s:%s:%s", intFrom(r["id"]), author, state, subAt, body))
			snap.reviewNotes = append(snap.reviewNotes, fmt.Sprintf("%s (%s): %s", author, state, clampWatchUTF8(body, 160)))
		}
		reviewComments, _ := ci["reviewComments"].([]any)
		issueComments, _ := ci["comments"].([]any)
		snap.commentCount = len(reviewComments) + len(issueComments)
		for _, rcv := range reviewComments {
			rc, _ := rcv.(map[string]any)
			author, _ := rc["author"].(string)
			path, _ := rc["path"].(string)
			line := intFrom(rc["line"])
			body, _ := rc["body"].(string)
			upd, _ := rc["updatedAt"].(string)
			if upd == "" {
				upd, _ = rc["createdAt"].(string)
			}
			reviewItems = append(reviewItems, fmt.Sprintf("rc:%d:%s:%s:%d:%s:%s", intFrom(rc["id"]), author, path, line, upd, body))
			snap.commentNotes = append(snap.commentNotes, fmt.Sprintf("%s on %s:%d: %s", author, path, line, clampWatchUTF8(body, 160)))
		}
		for _, icv := range issueComments {
			ic, _ := icv.(map[string]any)
			author, _ := ic["author"].(string)
			body, _ := ic["body"].(string)
			upd, _ := ic["updatedAt"].(string)
			if upd == "" {
				upd, _ = ic["createdAt"].(string)
			}
			reviewItems = append(reviewItems, fmt.Sprintf("ic:%d:%s:%s:%s", intFrom(ic["id"]), author, upd, body))
			snap.commentNotes = append(snap.commentNotes, fmt.Sprintf("%s: %s", author, clampWatchUTF8(body, 160)))
		}
	}
	sort.Strings(reviewItems)
	revSum := sha256.Sum256([]byte(strings.Join(reviewItems, "\n")))
	snap.reviewsDigest = hex.EncodeToString(revSum[:])
	if len(snap.reviewNotes) > 5 {
		snap.reviewNotes = snap.reviewNotes[len(snap.reviewNotes)-5:]
	}
	if len(snap.commentNotes) > 5 {
		snap.commentNotes = snap.commentNotes[len(snap.commentNotes)-5:]
	}

	fpSum := sha256.Sum256([]byte(snap.ciDigest + "|" + snap.reviewsDigest))
	snap.fingerprint = hex.EncodeToString(fpSum[:])
	snap.summary = fmt.Sprintf("PR #%d %s · %d/%d checks passing", snap.prNumber, snap.prState, snap.passing, snap.total)
	if snap.prMerged {
		snap.summary = fmt.Sprintf("PR #%d merged · %d/%d checks passing", snap.prNumber, snap.passing, snap.total)
	}
	if snap.failing > 0 {
		snap.summary += fmt.Sprintf(" · %d failing", snap.failing)
	}
	if snap.pending > 0 {
		snap.summary += fmt.Sprintf(" · %d pending", snap.pending)
	}
	if snap.baseMoved {
		snap.summary += " · base changed"
		if snap.conflict {
			snap.summary += " · merge conflict"
		}
		snap.summary += " · retest and get fresh approval before publishing"
	}
	if snap.reviewCount+snap.commentCount > 0 {
		snap.summary += fmt.Sprintf(" · %d reviews/%d comments", snap.reviewCount, snap.commentCount)
	}
	return snap
}

func shouldWakeGitHubWatch(mode string, prev map[string]any, prevFP string, cur githubCISnapshot) (wake, terminal bool, reason string) {
	if cur.prState != "open" || cur.prMerged {
		if cur.prMerged {
			return true, true, "pr_merged"
		}
		return true, true, "pr_closed"
	}
	if cur.baseMoved {
		if cur.conflict {
			return true, true, "pr_conflict"
		}
		return true, true, "base_changed"
	}
	if mode == watchModeCI && cur.total > 0 && cur.pending == 0 {
		terminal = true
	}
	if prevFP == cur.fingerprint {
		return false, terminal, ""
	}
	prevFailing := intFrom(prev["failing"])
	prevPending := intFrom(prev["pending"])
	prevTotal := intFrom(prev["total"])
	prevCIDigest, _ := prev["ciDigest"].(string)
	prevRevDigest, _ := prev["reviewsDigest"].(string)

	ciChanged := cur.ciDigest != prevCIDigest
	if cur.failing > 0 && (cur.failing > prevFailing || ciChanged) && mode != watchModeReviews {
		return true, terminal, "ci_failed"
	}
	if cur.total > 0 && cur.pending == 0 && cur.failing == 0 && (prevPending > 0 || prevTotal == 0 || prevFailing > 0 || ciChanged) && mode != watchModeReviews {
		return true, terminal, "ci_passed"
	}
	if mode != watchModeCI && (cur.reviewsDigest != prevRevDigest || cur.reviewCount > intFrom(prev["reviewCount"]) || cur.commentCount > intFrom(prev["commentCount"])) {
		return true, terminal, "review_activity"
	}
	return false, terminal, ""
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

func githubBackoff(attempts int) time.Duration {
	switch {
	case attempts <= 4:
		return 30 * time.Second
	case attempts <= 12:
		return 60 * time.Second
	default:
		return 120 * time.Second
	}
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
