package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// A private draft is editable after the owner opens it. Only the fixed
// local operations below may bypass a card. A remote hint or tool override
// cannot turn publication or execution into a read.
func (s agentMCPServer) sandboxPermission(name string, ceiling []string) (bool, string, string) {
	// A cloud lookup uses its own operator-configured identity and has no
	// dependency on a checkout. Its grant and individual review still apply.
	if name != "workspace_cloud" && s.environment != nil && propRefID(s.environment.Props["environmentProvider"]) != "" && propRefID(s.environment.Props["codeRepository"]) == "" && strings.HasPrefix(name, "workspace_") {
		return false, "", ""
	}
	if s.policy["mode"] != mcpPolicyReadwrite || matchMCPToolName(anyStrings(s.policy["deniedTools"]), name) {
		return false, "", ""
	}
	// Adding a seed exposes the whole project, beyond any draft's
	// editable directory. Cloud reads also have a separate identity.
	// Existing unmanaged connections never inherit either.
	if (name == "workspace_source" || name == "workspace_run" || name == "workspace_cloud") && (s.environment == nil || s.grant == nil) {
		return false, "", ""
	}
	effect, approval := vocabulary.FunctionEffectExternal, vocabulary.FunctionApprovalRequired
	switch name {
	case "desktop_observe", "workspace_source", "workspace_preflight", "workspace_status", "workspace_read", "workspace_search", "workspace_diff", "workspace_ci":
		effect, approval = vocabulary.FunctionEffectRead, mcpApprovalNone
	case "desktop_stop", "workspace_edit", workspaceTake, "workspace_checkpoint", "workspace_cancel":
		effect, approval = vocabulary.FunctionEffectWrite, mcpApprovalNone
	case "desktop_start", "desktop_action", "run_script", "workspace_run", "workspace_cloud", "workspace_open", "workspace_check", "workspace_exec", "workspace_publish", "workspace_close":
	default:
		return false, "", ""
	}
	for _, obj := range mcpAnySlice(s.policy["toolOverrides"]) {
		rule, _ := obj.(map[string]any)
		if rule["tool"] == name && rule["approval"] == vocabulary.FunctionApprovalRequired {
			approval = vocabulary.FunctionApprovalRequired
		}
	}
	if len(ceiling) > 0 && !slices.Contains(ceiling, effect) {
		return false, "", ""
	}
	return true, effect, approval
}

// Persistent worker actions use the initiating person's private scope.
// A scoped app or policy decision cannot stand in for their review.
func (t *txn) guardWorkerApproval(row *erow) error {
	target, _ := row.Props["mcp"].(map[string]any)
	if target["sandbox"] != true || target["tool"] == "run_script" || target["tool"] == "sandbox_info" {
		return nil
	}
	held, ok := storedHoldersOf(row.Props[propHeldTo])
	if t.scoped || t.policyDecision || !substrate.IsPerson(t.actor) || !ok || held.onBehalfOf != actorID(t.actor) {
		return fmt.Errorf("%w: only the person who started this task can approve a worker action", substrate.ErrForbidden)
	}
	return nil
}

// The shipped agents that share a draft's work with the agent that calls them.
const (
	helperAgent   = vocabulary.PackageAssistant + "/helper"
	reviewerAgent = vocabulary.PackageAssistant + "/reviewer"
)

// reviewerTools are what a review may do to a draft, which is its caller's.
var reviewerTools = []string{"workspace_status", "workspace_diff", "workspace_read", "workspace_search"}

var errNoCaller = errors.New("a review reads the draft of the agent that asked for it, and no agent did")

// caller is the thread that called this run's, and the agent there. What the
// engine stored says so where the run was not started by a call: an approval
// runs a call in a loop of its own, and a thread can go on by itself.
func (l *agentLoop) caller(ctx context.Context) (thread, agent string, err error) {
	thread = l.in.parent
	if thread == "" {
		own, err := l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: cmp.Or(l.threadID, l.in.threadID)})
		if err != nil {
			return "", "", err
		}
		if own != nil {
			thread = propRefID(own.Props[threadRelPare])
		}
	}
	if thread == "" {
		return "", "", errNoCaller
	}
	row, err := l.ds.loadRowDB(ctx, eref{Kind: typeThread, ID: thread})
	if err != nil {
		return "", "", err
	}
	if row == nil || row.DeletedAt != nil {
		return "", "", errNoCaller
	}
	return thread, propRefID(row.Props["agent"]), nil
}

// draftOwner is the thread and the agent whose draft this run works on: its
// conversation's. A helper can be called more than once in one turn, so each
// of its threads has a draft of its own. A reviewer has none and reads its
// caller's.
func (l *agentLoop) draftOwner(ctx context.Context) (thread, agent string, err error) {
	thread, agent = l.threadID, l.ag.Identity()
	if agent == reviewerAgent {
		if thread, agent, err = l.caller(ctx); err != nil {
			return "", "", err
		}
	}
	if agent != helperAgent {
		return l.rootThread(), agent, nil
	}
	if thread == "" {
		return "", "", errors.New("a helper needs its own thread")
	}
	return thread, agent, nil
}

// Only a signed-in person's conversation has persistent worker state. Use
// the same identity on a direct call, approval settlement and resumption.
// Never forward names, credentials or the underlying thread identifier.
func (l *agentLoop) workerScope(ctx context.Context, row *erow) (string, error) {
	if !substrate.IsPerson(substrate.OnBehalfOfFrom(ctx)) || l.rootThread() == "" {
		return "", errors.New("a workspace requires a person's conversation")
	}
	kinds := []string{vocabulary.KindLLMMCPServer}
	if l.githubGrant(ctx, row) != nil {
		kinds = append(kinds, githubAccountKind)
	}
	if err := l.ds.heldReads(ctx, kinds...); err != nil {
		return "", err
	}
	thread, agent, err := l.draftOwner(ctx)
	if err != nil {
		return "", err
	}
	return l.draftScope(ctx, row, thread, agent), nil
}

func (l *agentLoop) draftScope(ctx context.Context, row *erow, thread, agent string) string {
	data, _ := json.Marshal([]any{l.ds.info.ID, l.ds.turnPerson(ctx), thread, agent, mcpConnectionDigest(row)})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (l *agentLoop) workerArgs(ctx context.Context, row *erow, name string, args map[string]any) (map[string]any, error) {
	if propString(row, "preset") != "sandbox" || name == "run_script" || name == "sandbox_info" {
		return args, nil
	}
	if l.ag.Identity() == reviewerAgent && !slices.Contains(reviewerTools, name) {
		return nil, errors.New("a review only reads the draft")
	}
	scope, err := l.workerScope(ctx, row)
	if err != nil {
		return nil, err
	}
	out := make(map[string]any)
	maps.Copy(out, args)
	out["_scope"] = scope
	if name == workspaceTake {
		if err := l.takeArgs(ctx, row, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Assemble the review independently of the model. The worker will recompute
// this exact string against the same task and revision before contacting
// GitHub. No approval is issued for an incomplete or stale preview, nor while
// a check runs on the draft: the worker publishes nothing meanwhile, and the
// check's outcome changes the review.
func (l *agentLoop) preparePublication(ctx context.Context, row *erow, args map[string]any) (map[string]any, error) {
	if err := l.publishRefusal(ctx, row); err != nil {
		return nil, err
	}
	preview, tool, err := l.liveMCPTool(ctx, row.ID, "workspace_diff")
	if err != nil {
		return nil, err
	}
	if tool.effect != vocabulary.FunctionEffectRead || tool.approval != mcpApprovalNone || mcpConnectionDigest(row) != mcpConnectionDigest(preview) {
		return nil, errors.New("the current worker must allow workspace_diff as a read before publishing")
	}
	params, err := l.workerArgs(ctx, preview, tool.remoteName, map[string]any{"task": args["task"], "revision": args["revision"]})
	if err != nil {
		return nil, err
	}
	cfg, _, err := l.ds.buildMCPClientConfig(ctx, preview, l.ds.mcpHTTPClient())
	if err != nil {
		return nil, errors.New("worker configuration unavailable")
	}
	client, err := mcp.NewClient(cfg)
	if err != nil {
		return nil, errors.New("worker unavailable")
	}
	timeout := tool.timeoutSeconds
	if n := l.ag.Budgets.ToolTimeoutSeconds; n > 0 {
		timeout = min(timeout, n)
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	var review strings.Builder
	const maxReview = 192 << 10
	for range 32 {
		params["offset"] = review.Len()
		response, err := client.CallTool(ctx, "workspace_diff", params)
		if err == nil && response.IsError && strings.Contains(response.Content, agentgithub.ErrNoChanges.Error()) {
			return nil, errors.New("this draft has no changes, so there is nothing to open a pull request with. Files that a command wrote are in the draft only if it ran with keep=true")
		}
		if err != nil || response.IsError {
			return nil, errors.New("cannot read the current patch. Check workspace_status and workspace_diff")
		}
		var page struct {
			Chunk   string `json:"chunk"`
			Next    int    `json:"nextOffset"`
			Bytes   int    `json:"bytes"`
			Running bool   `json:"running"`
		}
		if json.Unmarshal([]byte(response.Content), &page) != nil || page.Chunk == "" || page.Bytes > maxReview || review.Len()+len(page.Chunk) > page.Bytes {
			break
		}
		if page.Running {
			return nil, errors.New("a check or command is still running on this draft. Wait for it. If the owner wants the pull request without it, stop it with workspace_cancel")
		}
		review.WriteString(page.Chunk)
		if page.Next == 0 && review.Len() == page.Bytes {
			if err := l.keepVariablesIn(ctx, row.ID, args, review.String()); err != nil {
				return nil, err
			}
			out := maps.Clone(args)
			out["review"] = review.String()
			if grant := l.githubGrant(ctx, row); grant != nil {
				stamp, err := grant.stamp(ctx, l.ds)
				if err != nil {
					return nil, err
				}
				out["githubAccount"] = stamp
			}
			return out, nil
		}
		if page.Next != review.Len() {
			break
		}
	}
	return nil, errors.New("invalid, incomplete or oversized workspace review")
}
