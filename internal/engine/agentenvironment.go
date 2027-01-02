package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func (t *txn) personalAgentDecision() bool {
	return !t.scoped && !t.installedCode() && !t.policyDecision && t.ds.personalControl(t.ctx, t.tx, t.actor)
}

// One provider connection per environment. Using the connection id also
// lets us distinguish a revoked registration from an older, unmanaged worker.
func (t *txn) guardEnvironmentWrite(sp *applySpec) error {
	if sp.ty.Identity == vocabulary.KindLLMMCPServer {
		if _, changes := sp.props["requireGrant"]; changes && !t.personalAgentDecision() {
			return fmt.Errorf("%w: only the owner chooses whether a connection requires grants", substrate.ErrForbidden)
		}
		if choice, changes := sp.props["requireGrant"]; changes && choice != true && sp.existing != nil && sp.existing.Props["requireGrant"] == true && propString(sp.existing, "preset") == "sandbox" {
			return fmt.Errorf("%w: a managed sandbox requires grants", substrate.ErrForbidden)
		}
		return t.guardMachineConnection(sp, sp.prop)
	}
	if sp.ty.Identity == typeThread {
		// A kind move carries an existing conversation and its original parent.
		if !t.exempts(typeThread) && !t.movingRecords {
			if choice, ok := sp.props["autonomy"]; ok && (sp.existing == nil || !jsonEqual(choice, sp.existing.Props["autonomy"])) {
				return fmt.Errorf("%w: choose tool review when sending a chat message", substrate.ErrForbidden)
			}
			// The parent determines review and where approval cards appear.
			if parent, ok := sp.props[threadRelPare]; ok && (sp.existing == nil || !jsonEqual(parent, sp.existing.Props[threadRelPare])) {
				return fmt.Errorf("%w: only the agent loop sets a conversation's parent", substrate.ErrForbidden)
			}
			for _, field := range []string{"modelRecord", "defaultModelRecord", "reasoningEffort", "environment", "environmentBinding", "sandboxDisabled", propSandboxByAgent, "accounts", "handedOffFrom", propThreadWriteLimit} {
				if val, ok := sp.props[field]; ok && (sp.existing == nil || !jsonEqual(val, sp.existing.Props[field])) {
					return fmt.Errorf("%w: only the agent loop sets a conversation's %s", substrate.ErrForbidden, field)
				}
			}
			if sp.existing != nil {
				for _, field := range []string{"agent", "provider", "model"} {
					if val, ok := sp.props[field]; ok && !jsonEqual(val, sp.existing.Props[field]) {
						return fmt.Errorf("%w: only the agent loop sets a conversation's %s", substrate.ErrForbidden, field)
					}
				}
			}
		}
		return nil
	}
	if t.exempts(sp.ty.Identity) {
		return nil
	}
	prop := sp.prop
	switch sp.ty.Identity {
	case vocabulary.KindLLMCodeRepository:
		return guardCodeRepository(prop)
	case vocabulary.KindLLMEnvironmentProvider:
		return t.guardEnvironmentProvider(sp, prop)
	case vocabulary.KindLLMAgentBridge:
		agentID := propRefID(prop("agent"))
		if sp.existing != nil && !sp.resurrect && agentID != propRefID(sp.existing.Props["agent"]) {
			return fmt.Errorf("%w: a bridge's agent cannot be changed after creation", substrate.ErrConflict)
		}
		ag, err := t.declarations().ResolveAgent(agentID)
		if err != nil || !ag.IsExternal() {
			return fmt.Errorf("%w: bridge %s must reference a runtime:external agent", substrate.ErrValidation, sp.id)
		}
		if sp.existing != nil && sp.existing.Props["enabled"] == true && prop("enabled") != true {
			bridges, bid := t.ds.bridges, sp.id
			t.afterCommit = append(t.afterCommit, func() { bridges.disconnect(bid) })
		}
		return nil
	case vocabulary.KindLLMAgentTarget:
		return nil
	case vocabulary.KindLLMGrant, vocabulary.KindLLMEnvironment:
	default:
		return nil
	}
	isEnv := sp.ty.Identity == vocabulary.KindLLMEnvironment
	id := propRefID(prop("provider"))
	var onMachine bool
	var err error
	if isEnv {
		// The owner must still be able to revoke a credential or pause work
		// after the provider, account or connection disappeared.
		if sp.existing != nil && !sp.resurrect && catalogSafetyEdit(sp.props) {
			_, a := sp.props["checkoutBinding"]
			_, b := sp.props["checkoutToken"]
			_, c := sp.props["checkoutTokenFrom"]
			if a != (b || c) {
				return fmt.Errorf("%w: clear the checkout credential and binding together", substrate.ErrValidation)
			}
			return nil
		}
		if _, changing := sp.props["allowedModels"]; changing {
			if !t.personalAgentDecision() {
				return fmt.Errorf("%w: only the owner chooses environment models", substrate.ErrForbidden)
			}
			for _, pair := range anyStrings(prop("allowedModels")) {
				provider, model, ok := strings.Cut(pair, ":")
				if !ok || !vocabulary.ValidID(provider) || model == "" || strings.ContainsAny(pair, " *\t\n\r") {
					return fmt.Errorf("%w: use exact provider:model pairs", substrate.ErrValidation)
				}
			}
		}
		if variables, changing := sp.props[propEnvironmentVariables]; changing {
			if err := t.guardEnvironmentVariables(variables); err != nil {
				return err
			}
		}
		if onMachine, err = t.fillMachineEnvironment(sp, prop); err != nil {
			return err
		}
		if id = propRefID(prop("provider")); id != sp.id {
			return fmt.Errorf("%w: environment id must match its provider connection", substrate.ErrValidation)
		}
		if prop("enabled") == true && prop("lifecycle") != "ondemand" {
			return fmt.Errorf("%w: persistent hosts cannot be enabled yet", substrate.ErrValidation)
		}
	}
	server, err := t.loadRow(eref{Kind: vocabulary.KindLLMMCPServer, ID: id}, false)
	if err != nil {
		return err
	}
	if server == nil || server.DeletedAt != nil {
		return fmt.Errorf("%w: choose an existing connection", substrate.ErrValidation)
	}
	if isEnv {
		if propString(server, "preset") != "sandbox" {
			return fmt.Errorf("%w: an environment needs a sandbox connection", substrate.ErrValidation)
		}
		if sp.existing != nil && propRefID(sp.existing.Props["environmentProvider"]) != "" && propRefID(prop("environmentProvider")) == "" {
			return fmt.Errorf("%w: choose an environment provider", substrate.ErrValidation)
		}
		if onMachine {
			err = t.guardMachineCheckout(sp, prop, server)
		} else {
			err = t.guardCheckoutSecret(sp, prop, server)
		}
		if err != nil {
			return err
		}
		if err = guardVariablesDestination(sp, prop); err != nil {
			return err
		}
		if _, err = t.checkEnvironmentProfiles(prop, onMachine); err != nil {
			return err
		}
		repo, _ := prop("repository").(string)
		base, _ := prop("base").(string)
		dir, _ := prop("directory").(string)
		ghAcct, _ := prop("githubAccount").(string)
		runtime, _ := prop("runtime").(string)
		if repo != "" || base != "" {
			if err := agentgithub.ValidateProject(repo, base); err != nil {
				return fmt.Errorf("%w: %w", substrate.ErrValidation, err)
			}
		}
		if dir != "" && !agentgithub.ValidEditableScope(dir) {
			return fmt.Errorf("%w: directory must be \".\" or a valid GitHub path", substrate.ErrValidation)
		}
		if runtime != "" && runtime != "docker" && runtime != "agentsubstrate" && !(onMachine && runtime == "host") {
			return fmt.Errorf("%w: unsupported environment runtime %q", substrate.ErrValidation, runtime)
		}
		if ghAcct != "" {
			if repo == "" || base == "" || dir == "" {
				return fmt.Errorf("%w: githubAccount requires repository, base, and directory", substrate.ErrValidation)
			}
			acctRow, err := t.loadRow(eref{Kind: githubAccountKind, ID: ghAcct}, false)
			if err != nil {
				if errors.Is(err, substrate.ErrNotFound) || errors.Is(err, substrate.ErrValidation) {
					return fmt.Errorf("%w: choose an existing GitHub account", substrate.ErrValidation)
				}
				return err
			}
			if acctRow == nil || acctRow.DeletedAt != nil {
				return fmt.Errorf("%w: choose an existing GitHub account", substrate.ErrValidation)
			}
		}
		// Keep the access restriction on the connection itself. A deleted
		// environment's tombstone is eventually collected.
		if server.Props["requireGrant"] != true {
			_, err = t.patch(eref{Kind: vocabulary.KindLLMMCPServer, ID: id}, substrate.PatchInput{Properties: map[string]any{"requireGrant": true}})
			return err
		}
		return nil
	}
	env, err := t.loadRow(eref{Kind: vocabulary.KindLLMEnvironment, ID: id}, false)
	if err != nil {
		return err
	}
	registered := env != nil && env.DeletedAt == nil && propString(server, "preset") == "sandbox"
	if !registered && server.Props["requireGrant"] != true {
		return fmt.Errorf("%w: require grants on this connection first", substrate.ErrValidation)
	}
	tools := anyStrings(prop("tools"))
	if len(tools) == 0 {
		return fmt.Errorf("%w: name at least one connection tool", substrate.ErrValidation)
	}
	for _, name := range tools {
		// Grants compare literal remote names. Only the model alias has a restricted alphabet.
		if strings.TrimSpace(name) == "" || name == "*" {
			return fmt.Errorf("%w: name exact connection tools", substrate.ErrValidation)
		}
	}
	for _, name := range anyStrings(prop("automatic")) {
		if !registered || !eligibleAutomatic(name) || !slices.Contains(tools, name) {
			return fmt.Errorf("%w: %q cannot run automatically under this grant", substrate.ErrValidation, name)
		}
	}
	others, err := t.ds.liveRowsOn(t.ctx, t.tx, vocabulary.KindLLMGrant)
	if err != nil {
		return err
	}
	for _, g := range others {
		if g.ID != sp.id && propRefID(g.Props["provider"]) == id && propRefID(g.Props["agent"]) == propRefID(prop("agent")) {
			return fmt.Errorf("%w: this agent already has a grant on this connection", substrate.ErrConflict)
		}
	}
	// A labels-only patch must never renew a stale grant. For access edits
	// the caller echoes the binding from the connection they reviewed.
	if sp.existing != nil && !sp.resurrect && len(sp.props) == 0 {
		return nil
	}
	if binding := propString(server, "grantBinding"); binding == "" || sp.props["binding"] != binding {
		return fmt.Errorf("%w: review the current connection before granting access", substrate.ErrConflict)
	}
	return nil
}

// Build the catalog once per discovery pass, even with many servers. A
// tombstone suppresses access until the durable connection setting takes over.
// Execution, evidence reads and approval settlement always read live rows.
type connectionCatalog struct {
	environments map[string]*erow
	grants       map[bool][]*erow
}

func (l *agentLoop) connectionEnvironment(ctx context.Context, id string, catalog *connectionCatalog) (*erow, error) {
	if catalog == nil {
		return l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: id})
	}
	if catalog.environments == nil {
		rows, err := l.ds.db.QueryContext(ctx, `SELECT `+recordCols+` FROM records WHERE kind = $1`, vocabulary.KindLLMEnvironment)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		catalog.environments = make(map[string]*erow)
		for rows.Next() {
			row, err := scanRecord(rows)
			if err != nil {
				return nil, err
			}
			catalog.environments[row.ID] = row
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	return catalog.environments[id], nil
}

// Use the same intersection at discovery, dispatch and approval settlement.
// Backend-specific credentials and instance handles never enter the model.
func (l *agentLoop) executionServer(ctx context.Context, row *erow, ag *vocabulary.Agent, catalog *connectionCatalog) (agentMCPServer, error) {
	s := mcpServerForAgent(row, ag)
	if ag.Identity() == reviewerAgent {
		return l.reviewedServer(ctx, s, catalog)
	}
	if ag.Identity() == helperAgent && (row.ID != l.in.environment || propString(row, "preset") != "sandbox" || row.Props["requireGrant"] != true) {
		s.requiresGrant = true
		s.entries = nil
		return s, nil
	}
	if len(s.entries) == 0 {
		return s, nil
	}
	env, err := l.connectionEnvironment(ctx, row.ID, catalog)
	if err != nil || (env == nil && row.Props["requireGrant"] != true) {
		return s, err
	}
	s.requiresGrant = true
	s.environment = env
	if env == nil && propString(row, "preset") == "sandbox" {
		// A managed worker needs a live registration as well as a grant.
		return s, nil
	}
	kinds := []string{vocabulary.KindLLMGrant, vocabulary.KindLLMMCPServer}
	if env != nil {
		if env.DeletedAt != nil || env.Props["enabled"] != true || propString(env, "lifecycle") != "ondemand" || propRefID(env.Props["provider"]) != row.ID || propString(row, "preset") != "sandbox" || !substrate.IsPerson(substrate.OnBehalfOfFrom(ctx)) {
			return s, nil
		}
		if !matchesWorker(env, row) || (propString(env, "checkoutBinding") != "" || len(variableNames(env)) > 0) && l.in.environment != env.ID {
			return s, nil
		}
		if ok, err := l.ds.sandboxCatalogAvailable(ctx, env); !ok {
			return s, err
		}
		if len(anyStrings(env.Props["allowedModels"])) > 0 && l.in.environment != env.ID {
			return s, nil
		}
		if s.machine, err = l.ds.machinePin(ctx, env); err != nil {
			return s, err
		}
		if s.machine != "" {
			repo, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMCodeRepository, ID: propRefID(env.Props["codeRepository"])})
			if err != nil {
				return s, err
			}
			ran := ranBy(repo)
			s.start, s.check = ran[1], ran[2]
		}
		if l.in.environment == env.ID && l.in.environmentBinding != "" && l.in.environmentBinding != sandboxDestination(env, row, s.machine) {
			return s, nil
		}
		kinds = append(kinds, vocabulary.KindLLMEnvironment)
	}
	grants, err := l.readConnectionGrants(ctx, kinds, catalog)
	if errors.Is(err, substrate.ErrForbidden) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	for _, g := range grants {
		if propRefID(g.Props["provider"]) != row.ID || propRefID(g.Props["agent"]) != ag.Identity() {
			continue
		}
		if binding := propString(row, "grantBinding"); binding == "" || s.grant != nil || propString(g, "binding") != binding {
			s.grant = nil
			return s, nil
		}
		s.grant = g
	}
	return s, nil
}

// reviewedServer is a connection as a review has it: what its caller holds
// there, on the caller's terms and for as long, cut to what the reviewer
// declares. All it sees of a draft its caller could have told it.
func (l *agentLoop) reviewedServer(ctx context.Context, s agentMCPServer, catalog *connectionCatalog) (agentMCPServer, error) {
	declared := s.entries
	s.requiresGrant, s.entries = true, nil
	if len(declared) == 0 {
		return s, nil
	}
	_, id, err := l.caller(ctx)
	if errors.Is(err, errNoCaller) || id == reviewerAgent {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	caller, err := l.ds.registry().ResolveAgent(id)
	if err != nil {
		return s, err
	}
	held, err := l.executionServer(ctx, s.row, caller, catalog)
	if err != nil {
		return s, err
	}
	s.requiresGrant, s.environment, s.machine, s.grant = held.requiresGrant, held.environment, held.machine, held.grant
	s.start, s.check = held.start, held.check
	s.entries, s.within = declared, &held
	return s, nil
}

func (l *agentLoop) readConnectionGrants(ctx context.Context, kinds []string, catalog *connectionCatalog) ([]*erow, error) {
	// Environment access requires one more kind than an ordinary connection.
	environment := slices.Contains(kinds, vocabulary.KindLLMEnvironment)
	if catalog != nil {
		if grants, ok := catalog.grants[environment]; ok {
			return grants, nil
		}
	}
	if err := l.ds.heldReads(ctx, kinds...); err != nil {
		return nil, err
	}
	grants, err := l.ds.liveRowsOf(ctx, vocabulary.KindLLMGrant)
	if catalog != nil && err == nil {
		catalog.grants[environment] = grants
	}
	return grants, err
}

// Keep history in the repository without copying source trees, scripts,
// secrets or the worker's private routing key. A task groups the receipts
// for one remote draft. A standalone script is a task in its own right.
func (l *agentLoop) recordWorkspace(ctx context.Context, row *erow, op string, args map[string]any, content string) error {
	switch op {
	case "run_script", "workspace_run", "workspace_status", "workspace_open", "workspace_edit", workspaceTake, "workspace_checkpoint", "workspace_check", "workspace_exec", "workspace_publish", "workspace_close":
	default:
		return nil
	}
	if l.ag.Identity() == reviewerAgent {
		return nil // its reads are no part of what happened to the draft
	}
	scope, err := l.workerScope(ctx, row)
	if err != nil {
		return err
	}
	wid := workerWorkspaceID(scope)
	var result map[string]any
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		result = nil
	}
	if answer, ok := result["answer"].(map[string]any); ok {
		result = answer
	}
	remote, _ := args["task"].(string)
	ended, helperTask := "", ""
	if op == workspaceTake {
		if _, ended, err = l.takenScope(ctx, row, args); err != nil {
			return err
		}
		helperTask, _ = result["helperTask"].(string)
	}
	// A background result is recorded on the first observation of the
	// finished revision. Other status reads must leave task history alone.
	settling := op == "workspace_status"
	// A command can take the files that it changed into the draft.
	edited := op == "workspace_exec" && result["phase"] == "edited"
	unchecked := false
	var statusResult map[string]any
	if settling {
		statusResult = result
		cp, _ := statusResult["checkpoint"].(map[string]any)
		remote, _ = cp["task"].(string)
		settled := statusResult["checkRunning"] == false
		// A check stops counting without a call of this conversation too, as
		// when the owner changes the settings. While one runs, nothing counts.
		unchecked = cp["verified"] == false && (settled || cp["phase"] != "check interrupted or in progress")
		if remote == "" || !settled && !unchecked || intFrom(cp["revision"]) < 1 {
			return nil
		}
		edited = cp["phase"] == "edited"
		check, _ := statusResult["lastCheck"].(map[string]any)
		result = map[string]any{"expiresAt": cp["expiresAt"], "revision": cp["revision"], "verified": cp["verified"], "exitCode": check["exitCode"], "output": check["output"], "truncated": check["truncated"]}
		op = "workspace_check"
	}
	taskKey := remote
	switch op {
	case "run_script", "workspace_run":
		remote = ""
		taskKey = ""
	case "workspace_open":
		remote, _ = result["task"].(string)
		taskKey = remote
	case "workspace_exec":
		if remote != "" {
			if rev := intFrom(result["revision"]); rev > 0 {
				taskKey = fmt.Sprintf("%s/exec/%d", remote, rev)
			} else {
				remote = ""
				taskKey = ""
			}
		} else {
			taskKey = ""
		}
	}
	id, err := newID()
	if err != nil {
		return err
	}
	tid := id
	if taskKey != "" {
		tid = workerTaskID(wid, taskKey)
	}
	props := map[string]any{"thread": l.threadID, "agent": l.ag.Identity(), "workspace": wid}
	goal, _ := args["goal"].(string)
	// A missing result is not a successful exit or publication.
	exit, hasExit := result["exitCode"].(float64)
	hasExit = hasExit && float64(int(exit)) == exit
	phase := "unknown"
	switch op {
	case "run_script", "workspace_run":
		goal = "Run an isolated script"
		if op == "workspace_run" {
			goal = "Run a script on a repository image"
		}
		if hasExit {
			phase = "completed"
			if exit != 0 {
				phase = "failed"
			}
		}
	case "workspace_open", "workspace_checkpoint":
		if status, ok := result["phase"].(string); ok && status != "" {
			phase = status
		}
	case "workspace_edit", workspaceTake:
		phase = "edited"
	case "workspace_check":
		if result["running"] == true {
			phase = "checking"
		} else if settling && !hasExit {
			phase = "interrupted"
		} else if verified, ok := result["verified"].(bool); ok {
			phase = "failed"
			if verified && hasExit && exit == 0 {
				phase = "checked"
			}
		}
	case "workspace_exec":
		if goal == "" {
			goal = "Run a command in the workspace"
		}
		if result["running"] == true {
			phase = "checking"
		} else if settling && !hasExit {
			phase = "interrupted"
		} else if hasExit {
			phase = "completed"
			if exit != 0 {
				phase = "failed"
			}
		}
	case "workspace_publish":
		if url, _ := result["url"].(string); url != "" && intFrom(result["number"]) > 0 {
			phase = "published"
		}
	case "workspace_close":
		if result["discarded"] == true {
			phase = draftClosed
		}
	}
	props["phase"] = phase
	if op != "run_script" && op != "workspace_run" {
		if rev := intFrom(result["revision"]); rev > 0 {
			props["revision"] = rev
		}
		for _, k := range []string{"completed", "next", "evidence", "expiresAt"} {
			if v, ok := result[k].(string); ok && v != "" {
				props[k] = v
			}
		}
	}
	return l.ds.runRecordTx(ctx, l.actor, exemptConversation, func(t *txn) error {
		if op == workspaceTake {
			if err := t.endTakenDraft(ended, helperTask); err != nil || len(listOf(result["files"])) == 0 {
				return err // Without a file this draft is as it was.
			}
		}
		workspace, err := t.loadRow(eref{Kind: vocabulary.KindLLMWorkspace, ID: wid}, false)
		if err != nil {
			return err
		}
		if settling && workspace == nil {
			return nil
		}
		if workspace == nil {
			_, err = t.put(substrate.PutInput{Kind: vocabulary.KindLLMWorkspace, ID: wid, Properties: map[string]any{
				"thread": l.rootThread(), "agent": l.ag.Identity(), "environment": row.ID,
			}})
			if err != nil {
				return err
			}
		}
		// Commands get their own evidence row, but advance the revision and
		// lease of the working copy. A late receipt cannot reopen one that is gone.
		syncCopy := func() error {
			draftID := workerTaskID(wid, remote)
			ref := eref{Kind: vocabulary.KindLLMTask, ID: draftID}
			draft, e := t.loadRow(ref, false)
			if e != nil || draft == nil || draft.DeletedAt != nil || propString(draft, "operation") != "workspace_open" || draftGone(draft) || intFrom(draft.Props["revision"]) > intFrom(props["revision"]) {
				return e
			}
			update := map[string]any{"revision": props["revision"]}
			if edited {
				update["phase"] = "edited"
			}
			if expires, ok := props["expiresAt"].(string); ok {
				update["expiresAt"] = expires
			}
			_, e = t.patch(ref, substrate.PatchInput{Properties: update})
			return e
		}
		if op == "workspace_exec" && remote != "" {
			if err = syncCopy(); err != nil {
				return err
			}
		}
		if unchecked {
			if err = t.uncheckDraft(workerTaskID(wid, remote), intFrom(props["revision"])); err != nil {
				return err
			}
		}
		if settling && statusResult["checkRunning"] != false {
			return nil
		}
		if settling {
			rev := intFrom(props["revision"])
			execKey := fmt.Sprintf("%s/exec/%d", remote, rev)
			execTID := workerTaskID(wid, execKey)
			execTask, err := t.loadRow(eref{Kind: vocabulary.KindLLMTask, ID: execTID}, false)
			if err != nil {
				return err
			}
			if execTask != nil && propString(execTask, "phase") == "checking" && intFrom(execTask.Props["revision"]) == rev {
				if err = syncCopy(); err != nil {
					return err
				}
				lastExec, _ := statusResult["lastExec"].(map[string]any)
				execResult := map[string]any{
					"revision": rev, "exitCode": lastExec["exitCode"],
					"output": lastExec["output"], "truncated": lastExec["truncated"],
				}
				execExit, execHasExit := execResult["exitCode"].(float64)
				execHasExit = execHasExit && float64(int(execExit)) == execExit
				execPhase := "interrupted"
				if execHasExit {
					execPhase = "failed"
					if execExit == 0 {
						execPhase = "completed"
					}
				}
				execProps := map[string]any{
					"thread": l.threadID, "agent": l.ag.Identity(), "workspace": wid,
					"phase": execPhase, "revision": rev,
				}
				cp, _ := statusResult["checkpoint"].(map[string]any)
				for _, k := range []string{"completed", "next", "evidence", "expiresAt"} {
					if v, ok := cp[k].(string); ok && v != "" {
						execProps[k] = v
					}
				}
				if execPhase != "interrupted" {
					output, _ := execResult["output"].(string)
					var code *int
					if execHasExit {
						status := int(execExit)
						code = &status
					}
					if err := t.putTaskArtifact(id, execTID, "workspace_exec", toolJSON(execResult), output, execResult["truncated"] == true, code); err != nil {
						return err
					}
					execProps["result"] = id
				}
				_, err = t.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: execTID, Properties: execProps})
				return err
			}
		}
		task, err := t.loadRow(eref{Kind: vocabulary.KindLLMTask, ID: tid}, false)
		if err != nil {
			return err
		}
		if settling && (task == nil || propString(task, "phase") != "checking" || intFrom(task.Props["revision"]) != intFrom(props["revision"])) {
			return nil
		}
		if task == nil {
			if goal == "" {
				goal = op
			}
			props["goal"] = goal
			props["operation"] = op
			if remote != "" {
				props["remoteId"] = remote
			}
		} else if intFrom(task.Props["revision"]) > intFrom(props["revision"]) && props["revision"] != nil {
			return nil
		}
		if op == "run_script" || op == "workspace_run" || ((op == "workspace_check" || op == "workspace_exec") && phase != "checking" && phase != "interrupted") || op == "workspace_publish" {
			output, _ := result["output"].(string)
			if op == "workspace_publish" {
				output = content
			}
			var code *int
			if hasExit {
				status := int(exit)
				code = &status
			}
			if err := t.putTaskArtifact(id, tid, op, content, output, result["truncated"] == true, code); err != nil {
				return err
			}
			props["result"] = id
		}
		_, err = t.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: tid, Properties: props})
		return err
	})
}

// uncheckDraft takes back that a draft passed its check, unless its record
// already tells of a later revision than the one that says so.
func (t *txn) uncheckDraft(id string, revision int) error {
	draft, err := t.loadRow(eref{Kind: vocabulary.KindLLMTask, ID: id}, false)
	if err != nil || draft == nil || draft.DeletedAt != nil || propString(draft, "operation") != "workspace_open" || intFrom(draft.Props["revision"]) > revision {
		return err
	}
	if phase := propString(draft, "phase"); phase != "checked" && phase != "verified" {
		return nil
	}
	_, err = t.patch(draft.ref(), substrate.PatchInput{Properties: map[string]any{"phase": "edited"}})
	return err
}

// uncheckDrafts takes the passed checks back from the open drafts of envs,
// whose commands or tools changed. Their machines do the same.
func (t *txn) uncheckDrafts(envs ...*erow) error {
	open, err := t.openDrafts(envs)
	if err != nil {
		return err
	}
	was := t.exempt
	t.exempt = exemptConversation
	defer func() { t.exempt = was }()
	return t.asActor(substrate.ActorSystem, func() error {
		for _, draft := range slices.Sorted(maps.Keys(open)) {
			if err := t.uncheckDraft(draft, math.MaxInt); err != nil {
				return err
			}
		}
		return nil
	})
}

// @ cannot start a record ID. Both MCP discovery and dispatch already
// restrict a nonempty selection to the matching sandbox, so no sandbox
// can match this selection. Never write the sentinel into a reference.
const noSandbox = "@none"

func threadEnvironment(row *erow) string {
	if row.Props["sandboxDisabled"] == true {
		return noSandbox
	}
	return propRefID(row.Props["environment"])
}

func pinEnvironment(props map[string]any, env string) {
	if env == noSandbox {
		props["sandboxDisabled"] = true
	} else if env != "" {
		props["environment"] = env
	}
}

// prop is what the record will hold: the written value, or the stored one.
func (sp *applySpec) prop(name string) any {
	if v, ok := sp.props[name]; ok {
		return v
	}
	if sp.existing != nil {
		return sp.existing.Props[name]
	}
	return nil
}

// Pin the destination, not the display label. A changed credential, target,
// checkout or model policy requires a new conversation. Tool grants remain
// live, so removing an operation takes effect without reopening a thread.
func sandboxDestination(env, server *erow, onMachine string) string {
	pin := []any{env.ID, propString(server, "grantBinding"), propString(env, "repository"), propString(env, "base"), propString(env, "directory"), propString(env, "runtime"), propString(env, "githubAccount"), env.Props["allowedModels"]}
	// Attaching a catalog profile to an identical worker and checkout
	// preserves existing threads. The sealed ref changes on token rotation,
	// and a saved secret is the same one whatever its value.
	if ref := propString(env, "checkoutToken"); ref != "" {
		pin = append(pin, propString(env, "checkoutBinding"), ref)
	}
	if from := env.Props["checkoutTokenFrom"]; from != nil {
		pin = append(pin, propString(env, "checkoutBinding"), "checkoutTokenFrom", from)
	}
	data, _ := json.Marshal(pin)
	binding := fmt.Sprintf("%x", sha256.Sum256(data))
	if onMachine != "" {
		// In parts, so that a refusal can say what changed.
		binding = strings.Join([]string{binding, onMachine, propString(env, "runtime"), propRefID(env.Props["environmentProvider"])}, ".")
	}
	return binding
}

// boundTo is what a sandboxDestination on a machine says apart: the machine's
// pin, the runtime and the record of the machine. A worker's says none of it.
func boundTo(binding string) (onMachine, runtime, provider string) {
	if parts := strings.SplitN(binding, ".", 4); len(parts) == 4 {
		return parts[1], parts[2], parts[3]
	}
	return "", "", ""
}

// errDestinationChanged ends a conversation for as long as its environment
// stays as it is.
var errDestinationChanged = fmt.Errorf("%w: sandbox destination changed", substrate.ErrForbidden)

var errEnvironmentRemoved = errors.New("the environment of this conversation was removed. Start a new conversation in another one")

// changedDestination says why a conversation bound to one destination cannot go
// on in its environment as it is now.
func changedDestination(bound string, env, provider *erow, onMachine string) error {
	name := rowLabel(env)
	pin, runtime, on := boundTo(bound)
	switch {
	case onMachine != "" && on != "" && on != propRefID(env.Props["environmentProvider"]):
		return fmt.Errorf("the environment %q moved to another machine, so this conversation cannot go on. Start a new conversation", name)
	case onMachine != "" && pin != onMachine && propString(provider, "connect") == connectSSH && sshText(machineSSH(provider.Props["ssh"]), "hostKey") == "":
		return fmt.Errorf("the machine %q has another address, and the owner has to confirm its key under Sandboxes. If it is the same machine with the same user, this conversation then goes on, and what was asked for can be proposed again. Otherwise start a new conversation", rowLabel(provider))
	case onMachine != "" && pin != onMachine && propString(env, "runtime") == string(machine.RuntimeAgentSubstrate):
		return fmt.Errorf("the machine of this conversation changed: %q has a new install command, address, host key, user or cluster since then. Start a new conversation. The draft's files stay where they are", rowLabel(provider))
	case onMachine != "" && pin != onMachine:
		return fmt.Errorf("the machine of this conversation changed: %q has a new install command, address, host key or user since then. Start a new conversation. The draft's files stay on the machine", rowLabel(provider))
	case onMachine != "" && runtime != propString(env, "runtime"):
		return fmt.Errorf("where commands of the environment %q run was changed, so this conversation cannot go on. Start a new conversation, or change it back and this one goes on", name)
	}
	return fmt.Errorf("the environment %q was changed since this conversation began: its repository, branch, directory, runtime, models, checkout token or GitHub account. Start a new conversation", name)
}

// sandboxRefusal says why a conversation's own sandbox gives it no tools, nil
// where that is not the environment's doing.
func (l *agentLoop) sandboxRefusal(ctx context.Context, serverID string) error {
	if serverID == "" || l.in.environment != serverID {
		return nil
	}
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: serverID})
	if err != nil {
		return err
	}
	server, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: serverID})
	if err != nil {
		return err
	}
	if env == nil || env.DeletedAt != nil || server == nil || server.DeletedAt != nil {
		return errEnvironmentRemoved
	}
	name := rowLabel(env)
	if env.Props["enabled"] != true {
		return fmt.Errorf("the environment %q is paused. The owner can resume it on its page under Sandboxes", name)
	}
	provider, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])})
	if err != nil {
		return err
	}
	if provider != nil && provider.DeletedAt == nil && provider.Props["enabled"] != true {
		return fmt.Errorf("%q, where the environment %q runs, is paused. The owner can resume it under Sandboxes", rowLabel(provider), name)
	}
	onMachine, err := l.ds.machinePin(ctx, env)
	if err != nil {
		return err
	}
	if bound := l.in.environmentBinding; bound != "" && bound != sandboxDestination(env, server, onMachine) {
		return changedDestination(bound, env, provider, onMachine)
	}
	if !matchesWorker(env, server) {
		return fmt.Errorf("the environment %q no longer matches its connection. The owner has to look at its checkout and its checkout token under Sandboxes", name)
	}
	return nil
}

// errSandboxAccess refuses an agent that the owner has not let into a sandbox.
var errSandboxAccess = errors.New("sandbox access revoked")

// namedRefusal says which environment refused and why. It is for the owner and
// for conversations that have the environment. An agent that only names one can
// guess, and learns nothing from what sandboxAdmission answers, nor does an app
// or a person that may not read environments.
func (ds *dataset) namedRefusal(ctx context.Context, in agentInvocation, ag *vocabulary.Agent, refused error) error {
	class := substrate.ErrForbidden
	switch {
	case errors.Is(refused, errDestinationChanged) || ctx.Err() != nil:
		return refused
	case errors.Is(refused, substrate.ErrValidation):
		class = substrate.ErrValidation
	case !errors.Is(refused, class):
		return refused
	}
	if ds.heldReads(ctx, vocabulary.KindLLMEnvironment) != nil {
		return refused
	}
	why := (&agentLoop{ds: ds, in: in}).sandboxRefusal(ctx, in.environment)
	if why == nil && errors.Is(refused, errSandboxAccess) {
		env, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: in.environment})
		if err != nil || env == nil {
			return refused
		}
		why = fmt.Errorf("the agent %s may not use the environment %q. The owner can allow it on the environment's page under Sandboxes", ag.Identity(), rowLabel(env))
	}
	if why == nil {
		return refused
	}
	return fmt.Errorf("%w: %w", class, why)
}

// rowLabel is what the owner calls a record of the sandbox catalog.
func rowLabel(row *erow) string { return cmp.Or(propString(row, "label"), row.ID) }

// Resolve the actual model before admitting any content, including a
// continuation, fallback model or helper using its own provider.
func (ds *dataset) sandboxAdmission(ctx context.Context, in agentInvocation, ag *vocabulary.Agent, provider, model string) (string, error) {
	id := in.environment
	if id == "" || id == noSandbox {
		return "", nil
	}
	env, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: id})
	if err != nil {
		return "", err
	}
	if in.environmentBinding != "" && (env == nil || env.DeletedAt != nil) {
		return "", fmt.Errorf("%w: %w", errDestinationChanged, errEnvironmentRemoved)
	}
	if env == nil || env.DeletedAt != nil || env.Props["enabled"] != true || propRefID(env.Props["provider"]) != id || propString(env, "lifecycle") != "ondemand" {
		return "", fmt.Errorf("%w: selected environment is unavailable", substrate.ErrValidation)
	}
	if _, err = ds.liveSandboxCatalog(ctx, env); err != nil {
		return "", err
	}
	if allowed := anyStrings(env.Props["allowedModels"]); len(allowed) > 0 && !slices.Contains(allowed, provider+":"+model) {
		return "", fmt.Errorf("%w: selected environment does not permit this model", substrate.ErrForbidden)
	}
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: id})
	if err != nil {
		return "", err
	}
	if server == nil || server.DeletedAt != nil || !mcpServerEnabled(server) || propString(server, "preset") != "sandbox" || propString(server, "status") != mcpStatusConnected {
		return "", fmt.Errorf("%w: sandbox connection unavailable", substrate.ErrValidation)
	}
	if err := reviewToken(env); err != nil {
		return "", fmt.Errorf("%w: %w", substrate.ErrForbidden, err)
	}
	if !matchesWorker(env, server) {
		return "", fmt.Errorf("%w: worker no longer matches this environment, review the checkout and credentials", substrate.ErrForbidden)
	}
	onMachine, err := ds.machinePin(ctx, env)
	if err != nil {
		return "", err
	}
	dest := sandboxDestination(env, server, onMachine)
	if in.environmentBinding != "" && in.environmentBinding != dest {
		provider, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])})
		if err != nil {
			return "", err
		}
		return "", fmt.Errorf("%w: %w", errDestinationChanged, changedDestination(in.environmentBinding, env, provider, onMachine))
	}
	// A helper can reason about the caller's input without a tool grant.
	// MCP resolves its own grants independently for every tool call.
	if in.parent == "" && in.mode != agentModeSubagent {
		grants, err := ds.liveRowsOf(ctx, vocabulary.KindLLMGrant)
		if err != nil {
			return "", err
		}
		binding := propString(server, "grantBinding")
		for _, grant := range grants {
			if binding != "" && propRefID(grant.Props["provider"]) == id && propRefID(grant.Props["agent"]) == ag.Identity() && propString(grant, "binding") == binding {
				return dest, nil
			}
		}
		return "", fmt.Errorf("%w: %w", substrate.ErrForbidden, errSandboxAccess)
	}
	return dest, nil
}
