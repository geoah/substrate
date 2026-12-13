package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/strictjson"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	propDesktopExpiresAt = "desktopExpiresAt"
	propDesktopStop      = "desktopStop"
	desktopStopRequested = "requested"
	desktopStopped       = "stopped"
	desktopStopFailed    = "failed"
	desktopStopReceipt   = `{"stopped":true}`
)

type desktopLaunch struct {
	Session   string    `json:"session"`
	App       string    `json:"app"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Read the worker's single JSON reply inside the saved tool result. Never
// take a session, scope or destination from a stop request or a transcript.
func savedDesktop(props map[string]any, output any) (desktopLaunch, bool) {
	target, _ := props["mcp"].(map[string]any)
	// A custom MCP server can use the same tool name and return identical
	// JSON. The engine freezes the sandbox marker when asking for approval.
	if target["sandbox"] != true || target["tool"] != "desktop_start" {
		return desktopLaunch{}, false
	}
	args, _ := props["arguments"].(map[string]any)
	raw, _ := output.(string)
	header, body, ok := strings.Cut(raw, "\n")
	if !ok || !strings.HasPrefix(header, "<mcp-tool-result server=") || !strings.HasSuffix(header, ` tool="desktop_start">`) {
		return desktopLaunch{}, false
	}
	body, ok = strings.CutSuffix(body, "\n</mcp-tool-result>")
	var launch desktopLaunch
	if !ok || strictjson.DecodeBytes([]byte(body), &launch, false) != nil || !vocabulary.ValidID(launch.Session) ||
		(launch.App != "editor" && launch.App != "calculator") || launch.App != args["app"] || launch.ExpiresAt.IsZero() {
		return desktopLaunch{}, false
	}
	return launch, true
}

func (t *txn) guardDesktopStop(sp *applySpec) error {
	next, named := sp.props[propDesktopStop]
	if !named {
		return nil
	}
	row := sp.existing
	cur := propString(row, propDesktopStop)
	if row.States[propApprovalState] != approvalDone || propString(row, propDesktopExpiresAt) == "" {
		return fmt.Errorf("%w: only a completed offline desktop launch can be stopped", substrate.ErrForbidden)
	}
	if t.approvalRun && (next == desktopStopped || next == desktopStopFailed && cur == desktopStopRequested) {
		return nil
	}
	held, ok := storedHoldersOf(row.Props[propHeldTo])
	if sp.op != substrate.OpPatch || sp.resurrect || len(sp.props) != 1 || len(sp.states) != 0 ||
		t.installedCode() || t.scoped || t.policyDecision || !substrate.IsPerson(t.actor) || !ok || held.onBehalfOf != actorID(t.actor) ||
		next != desktopStopRequested || cur == desktopStopped {
		return fmt.Errorf("%w: only the person who started this desktop can request a stop", substrate.ErrForbidden)
	}
	if cur == desktopStopRequested {
		return nil // A duplicate PATCH must not schedule a second stop.
	}
	launch, ok := savedDesktop(row.Props, row.Props["output"])
	if !ok || !launch.ExpiresAt.After(t.now) || (cur != "" && cur != desktopStopFailed) {
		return fmt.Errorf("%w: desktop session unavailable or expired", substrate.ErrValidation)
	}
	ds, id := t.ds, sp.id
	t.afterCommit = append(t.afterCommit, func() { ds.queueDesktopStop(id) })
	return nil
}

func (ds *dataset) queueDesktopStop(id string) {
	ds.spawn("stop offline desktop", func(bg context.Context) {
		ctx, cancel := context.WithTimeout(bg, 30*time.Second)
		defer cancel()
		row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMApproval, ID: id})
		if err != nil || row == nil || row.DeletedAt != nil || propString(row, propDesktopStop) != desktopStopRequested {
			return
		}
		state := desktopStopFailed
		if ds.stopApprovedDesktop(ctx, row) == nil {
			state = desktopStopped
		}
		ds.recordDesktopStop(bg, id, propRefID(row.Props["agent"]), state)
	})
}

// Rebuild the original agent's root conversation and every holder of the
// approval, including tokens. The same workerArgs path as the start checks
// their current access and derives the private scope just before the call.
func (ds *dataset) stopApprovedDesktop(ctx context.Context, row *erow) error {
	launch, ok := savedDesktop(row.Props, row.Props["output"])
	if !ok || row.States[propApprovalState] != approvalDone || propString(row, propDesktopExpiresAt) == "" || !launch.ExpiresAt.After(nowUTC()) {
		return errors.New("desktop launch unavailable or expired")
	}
	ctx, err := ds.heldBy(ctx, vocabulary.KindLLMApproval, row.ID)
	if err != nil {
		return err
	}
	if !substrate.IsPerson(substrate.OnBehalfOfFrom(ctx)) {
		return errors.New("desktop session requires a person")
	}
	ag, err := ds.registry().ResolveAgent(propRefID(row.Props["agent"]))
	if err != nil {
		return err
	}
	l := &agentLoop{ds: ds, ag: ag, threadID: propRefID(row.Props[msgRelThread])}
	target, _ := row.Props["mcp"].(map[string]any)
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: propRefID(target["server"])})
	if err != nil {
		return err
	}
	if server == nil || server.DeletedAt != nil || !mcpServerEnabled(server) || propString(server, "status") != mcpStatusConnected || !desktopConnectionMatches(server, target) {
		return errors.New("desktop connection unavailable or changed")
	}
	// Only the original owner can request this exact cleanup. Keep the
	// connection policy and tool selector, but do not require a live grant
	// to start another session or a still-enabled environment.
	remote, ok := findDiscoveredMCPTool(server, "desktop_stop")
	if !ok {
		return errors.New("desktop stop unavailable")
	}
	stop := mcpServerForAgent(server, ag).resolve(remote)
	if stop == nil || stop.effect != vocabulary.FunctionEffectWrite || stop.approval != mcpApprovalNone {
		return errors.New("desktop stop blocked")
	}
	out, ok := l.callMCPTool(ctx, server, stop, map[string]any{"session": launch.Session})
	if !ok || out != toolJSON(map[string]any{"output": wrapMCPToolResult(stop.serverLabel, stop.remoteName, desktopStopReceipt)}) {
		return errors.New("desktop stop unconfirmed")
	}
	return nil
}

// Pending starts remain bound to the full target digest, including grant
// and environment revisions. Once started, only the worker identity is
// relevant to matching the saved session for cleanup.
func desktopConnectionMatches(server *erow, target map[string]any) bool {
	if propString(server, "preset") != "sandbox" || propRefID(target["server"]) != server.ID {
		return false
	}
	if digest, ok := target["desktopConnection"]; ok {
		return digest == fmt.Sprintf("%x", mcpConnectionDigest(server))
	}
	// Older launch cards predate environment grants.
	start, ok := findDiscoveredMCPTool(server, "desktop_start")
	return ok && (agentMCPServer{row: server}).targetDigest(start, vocabulary.FunctionEffectExternal, vocabulary.FunctionApprovalRequired) == target["targetDigest"]
}

// An agent can also stop its own desktop. Match the original person, agent,
// thread, worker and session before clearing the owner's stop control.
func (l *agentLoop) noteDesktopStop(ctx context.Context, server *erow, session string) {
	if session == "" {
		return
	}
	query := substrate.Query{Filter: substrate.Filter{Kinds: []string{vocabulary.KindLLMApproval}, Properties: map[string]substrate.Cond{
		msgRelThread:         {Eq: vocabulary.RecordPath(typeThread, l.rootThread())},
		propDesktopExpiresAt: {Gt: nowUTC().Format(time.RFC3339Nano)},
	}}}
	for {
		page, err := l.ds.List(ctx, query)
		if err != nil {
			return
		}
		for _, card := range page.Records {
			props := card.Properties
			target, _ := props["mcp"].(map[string]any)
			held, _ := storedHoldersOf(props[propHeldTo])
			if props[propDesktopStop] == desktopStopped ||
				propRefID(props["agent"]) != l.ag.Identity() || held.onBehalfOf != actorID(l.ds.personActorFor(ctx, substrate.OnBehalfOfFrom(ctx))) {
				continue
			}
			launch, ok := savedDesktop(props, props["output"])
			if !ok || launch.Session != session || !desktopConnectionMatches(server, target) {
				continue
			}
			l.ds.recordDesktopStop(ctx, card.ID, l.ag.Identity(), desktopStopped)
			return
		}
		if page.Cursor == "" {
			return
		}
		query.After = page.Cursor
	}
}

func (ds *dataset) recordDesktopStop(ctx context.Context, id, agent, state string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), agentSettleTimeout)
	defer cancel()
	actor := substrate.Actor(agentActorOf(ds, agent))
	err := ds.runRecordTx(ctx, actor, exemptConversation, func(t *txn) error {
		ref := eref{Kind: vocabulary.KindLLMApproval, ID: id}
		cur, err := t.loadRow(ref, true)
		if err != nil || cur == nil || cur.DeletedAt != nil || propString(cur, propDesktopStop) == desktopStopped {
			return err
		}
		t.approvalRun = true
		_, err = t.patch(ref, substrate.PatchInput{Properties: map[string]any{propDesktopStop: state}})
		return err
	})
	if err != nil {
		ds.svc.log.Warn("substrate: recording a desktop stop failed", "approval", id, "error", err)
	}
}
