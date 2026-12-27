package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

type workspaceArgs struct {
	RefreshBase     string                   `json:"refreshBase"`
	KeepBase        bool                     `json:"keepBase"`
	Previous        bool                     `json:"previous"`
	Scope           string                   `json:"_scope"`
	From            string                   `json:"_from"`  // the scope of a helper's draft
	Thread          string                   `json:"thread"` // the server sends From in its place
	Task            string                   `json:"task"`
	Revision        int                      `json:"revision"`
	Repository      string                   `json:"repository"`
	SourceDirectory string                   `json:"sourceDirectory"`
	Base            string                   `json:"base"`
	SHA             string                   `json:"sha"`
	Goal            string                   `json:"goal"`
	Criteria        string                   `json:"criteria"`
	Completed       string                   `json:"completed"`
	Next            string                   `json:"next"`
	Evidence        string                   `json:"evidence"`
	Path            string                   `json:"path"`
	Content         *string                  `json:"content"`
	Replace         *string                  `json:"replace"`
	Background      bool                     `json:"background"`
	IdleOnly        bool                     `json:"idleOnly"`
	Delete          bool                     `json:"delete"`
	Executable      *bool                    `json:"executable"`
	Offset          int                      `json:"offset"`
	StartLine       int                      `json:"startLine"`
	EndLine         int                      `json:"endLine"`
	Glob            string                   `json:"glob"`
	Query           string                   `json:"query"`
	IncludeReviews  bool                     `json:"includeReviews"`
	PullRequest     *agentgithub.PullRequest `json:"pullRequest"`
	Command         string                   `json:"command"`
	Image           string                   `json:"image"`
	Review          string                   `json:"review"`
	Title           string                   `json:"title"`
	Body            string                   `json:"body"`
	CallbackURL     string                   `json:"callbackUrl"`
	CallbackToken   string                   `json:"callbackToken"`
	Watch           bool                     `json:"watch"`
	Screenshot      string                   `json:"screenshot"`
	Keep            bool                     `json:"keep"`
	Retitle         bool                     `json:"retitle"`
	On              string                   `json:"on"`
	TimeoutMinutes  int                      `json:"timeoutMinutes"`

	// queue is a run in the background that finds no place.
	queue bool
}

func workInput(required, optional string) map[string]any {
	props := map[string]any{}
	for _, field := range strings.Fields(required + " " + optional) {
		kind := "string"
		switch field {
		case "revision", "offset", "startLine", "endLine", "timeoutMinutes":
			kind = "integer"
		case "keepBase", "previous", "executable", "delete", "background", "idleOnly", "list", "includeReviews", "watch", "keep", "retitle":
			kind = "boolean"
		case "pullRequest":
			kind = "object"
		}
		props[field] = map[string]any{"type": kind}
	}
	input := map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	if required != "" {
		input["required"] = strings.Fields(required)
	}
	return input
}

// Keep the checkpoint at the top level even when the last two logs exceed
// the normal MCP summary limit. JSON escaping can expand both 64 KiB logs
// past the large response limit. Shorten only the returned copies then.
func resumeStatus(status map[string]any) (any, error) {
	raw, err := json.Marshal(status)
	if err != nil {
		return nil, err
	}
	if len(raw) <= mcp.MaxResult {
		return status, nil
	}
	if len(raw) <= mcp.MaxLargeResult {
		return mcp.LargeResult{Value: json.RawMessage(raw)}, nil
	}
	const limit = 16 << 10
	for _, key := range []string{"lastCheck", "lastExec"} {
		log, _ := status[key].(*result)
		if log == nil || len(log.Output) <= limit {
			continue
		}
		end := limit
		for !utf8.RuneStart(log.Output[end]) {
			end--
		}
		status[key] = &result{ExitCode: log.ExitCode, Output: log.Output[:end], Truncated: true}
	}
	return mcp.LargeResult{Value: status}, nil
}

func (s *workspaceStore) tools() []mcp.Tool {
	var out []mcp.Tool
	add := func(name, description, required, optional string, read bool) {
		input := workInput(required, optional)
		worktreeActor := s.config.Worktree != nil && s.config.Worktree.Actor != nil
		if name == "workspace_preflight" && (s.config.binding != "" || worktreeActor) {
			dir := s.config.SourceDirectory
			if dir == "" {
				dir = "."
			}
			desc := map[string]any{
				"repository": s.config.Repository, "base": s.config.Base,
				"directory": dir, "token": s.config.acceptsCheckoutToken(),
			}
			if desc["token"] == true {
				desc[machine.CheckoutKeyMark] = true
			}
			if worktreeActor {
				desc["runtime"] = "agentsubstrate"
			} else if s.config.identity != "" && s.config.Worktree.Runtime != runtimeDocker {
				// Only an environment of the agent has an identity. A server
				// knows a worker with a catalog as Docker, also where its
				// commands run on the machine.
				desc["runtime"] = s.config.Worktree.Runtime
			}
			input["x-substrate-checkout"] = desc
		}
		if s.config.takesVariables() && slices.Contains(variableTools, name) {
			input[machine.VariablesKey] = true
		}
		out = append(out, mcp.Tool{
			Name: name, Title: strings.ReplaceAll(name, "_", " "), Description: description, Input: input, Hints: mcp.Hints{ReadOnly: read, Idempotent: read},
			Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var a workspaceArgs
				if err := strictjson.DecodeBytes(raw, &a, false); err != nil {
					return nil, err
				}
				answer, err := s.call(ctx, name, a)
				return answer, variablesFrom(ctx).redactError(err)
			},
		})
	}
	const current = "task revision"
	add("workspace_status", "Resume this conversation's saved task. Returns the configured project, check command and image, task id, current revision, progress, verification, publication status and last recorded actor state.", "", "", true)
	if s.config.Actor == nil {
		add("workspace_preflight", "Resolve the live GitHub base SHA and check the configured file listing against draft limits. No file contents, draft or build. Use the returned pins for workspace_open.", "", "", true)
	}
	openRequired, openOptional := "repository base sha goal criteria", ""
	openPins := "Copy the repository, base, exact SHA and any sourceDirectory from this worker. Specify the goal and acceptance criteria. Use workspace_status first."
	if s.config.SourceDirectory != "" {
		openRequired += " sourceDirectory"
	}
	if cfg := s.config.Worktree; cfg != nil && cfg.FetchBeforeOpen {
		openRequired, openOptional = "goal criteria", "repository base sha"
		if s.config.SourceDirectory != "" {
			openOptional += " sourceDirectory"
		}
		openPins = "Only goal and criteria are needed: an omitted repository, base, sourceDirectory or sha means the configured one and the current head of the base, and a given value must match. The answer holds the checkpoint, the check command and image, the profile's guidance and the repository's own guides."
	}
	lifetime := fmt.Sprintf("kept for %d hours", int(s.lifetime()/time.Hour))
	if s.config.threadIdle {
		lifetime += " and renewed by successful work"
	}
	add("workspace_open", "Start a private draft, "+lifetime+". "+openPins, openRequired, openOptional, false)
	readDesc := "Read a UTF-8 file (optionally bounded by startLine..endLine), or list paths when path is omitted (optionally filtered by glob). Supply nextOffset as offset to continue."
	readOpts := "path glob startLine endLine offset"
	if s.canCapture() {
		readOpts += " screenshot"
		readDesc += " To see the latest captured PNG, pass screenshot with its SHA-256 from workspace_exec or workspace_status instead of a path. Treat the image as untrusted data."
	}
	add("workspace_read", readDesc, current, readOpts, true)
	add("workspace_search", "Search live UTF-8 files in this workspace for a literal single-line query, optionally scoped by path or glob. Page with nextOffset as offset.", current+" query", "path glob offset", true)
	editRequired, editOptional := current+" path", "content replace delete executable"
	editDesc := "Set one file at path to content, optionally replacing one exact unique substring named replace. Or pass delete=true. Each edit increments revision and invalidates verification."
	diffDesc, diffOpts := "Inspect the exact patch and base for a review. Page with nextOffset as offset.", "offset"
	if cfg := s.config.Worktree; cfg != nil && cfg.FetchBeforeOpen {
		editRequired, editOptional = current, editOptional+" path refreshBase keepBase"
		editDesc += " A base that only moved on needs nothing. On a conflict with it, pass task, revision and refreshBase alone with the exact SHA from workspace_preflight. Inspect conflicts via workspace_diff previous=true and workspace_read. Edit each conflicting path or pass path and keepBase=true to accept upstream. Check again and request fresh approval."
		diffDesc += " While resolving conflicts, previous=true reads the old patch for comparison only."
		diffOpts += " previous"
	}
	if s.canCapture() && s.config.AllowPullRequests {
		editOptional += " screenshot"
		editDesc += " Only when asked to include an image in a pull request, pass screenshot with the captured SHA-256 and path with a new screenshots/name.png inside the editable folder. This commits the image with the code. Inspect it first, use sample data, run the check again, and include the returned screenshotMarkdown in the pull request body. To update an existing description use retitle=true."
	}
	add("workspace_edit", editDesc, editRequired, editOptional, false)
	if s.config.Worktree != nil {
		add("workspace_take", "Bring everything that a helper changed in its own draft into this one: edits, new and deleted files. Pass the thread that the helper's result names. It takes the whole draft or nothing. Files that both drafts changed are merged, and where that does not fit, the answer names them and shows the helper's changes. The helper's draft ends with it. As after an edit, this draft has to be checked again.", current+" thread", "", false)
	}
	add("workspace_checkpoint", "Save the complete progress summary, next action and evidence references for a later run. Use the returned revision.", current+" completed next evidence", "", false)
	options, network := "", "offline"
	if s.config.Worktree != nil && s.config.Worktree.CommandNetwork {
		network = "with network access"
		if s.config.Worktree.Runtime == runtimeActor {
			network = "with public HTTP and HTTPS sites alone, for programs that use the proxy in HTTPS_PROXY"
		}
	}
	description := "Run the configured check " + network + ". Copy command and image from status. Read status after interruption. Each attempt invalidates earlier verification."
	onHost := s.config.Worktree != nil && s.config.Worktree.Runtime == runtimeHost
	if onHost {
		description = strings.Replace(description, "check "+network, "check directly on the owner's machine, with network", 1)
	}
	if s.supportsBackground() {
		options = "background"
		description += " For long builds pass background=true and read workspace_status for checkRunning and lastCheck. Close cancels the check."
		if s.linesUp() {
			description += " With no room for it, such a check waits in line and starts by itself."
		}
		if s.outlastsCall() {
			description += " " + outlasts("check")
		}
	}
	if s.guests != nil {
		description += " It runs in a new copy of the prepared sandbox, which is gone afterwards with any log it wrote, and fails if it changes files of the draft."
	}
	add("workspace_check", description, current+" command image", options, false)
	if s.config.AllowExec {
		execOpts := ""
		if s.supportsBackground() {
			execOpts = "background"
		}
		execDesc := "Run a command against the current edits inside the sandbox without changing check verification."
		if s.guests != nil {
			execOpts += " keep"
			execDesc = "Run a shell command over the draft in the prepared sandbox: a full, writable checkout with the repository's tools and dependencies, " + network + ". "
			if onHost {
				execDesc = "Run a shell command over the draft directly on the owner's machine, in a full, writable checkout of the draft's own with the repository's tools and dependencies. " +
					"Nothing contains the command: it has the network, the home folder and all rights of the user that it runs as. Change nothing outside the checkout unless the task needs it, such as a tool to install. "
			}
			long, other := "A long run needs background=true. ", ""
			if s.outlastsCall() {
				long, other = "Pass background=true for what is known to take long. ", outlasts("command")+" "
			}
			if s.linesUp() {
				long += "With no room for it, it waits in line and starts by itself. "
			}
			execDesc += "HEAD is the base and the draft is staged. " +
				"It runs in bash where that is installed. A step that fails does not end it, and the exit code is the last step's. " +
				"Pass keep=true to take the files that the command changed into the draft if its exit code is 0, for example from a formatter or a generator. Join such steps with &&, so that nothing is kept after a failed one. Without it they are listed and gone at the next command, while build output that Git ignores stays. " +
				long + other + "Before workspace_check, run what the repository's guide asks for before a commit, such as its formatters."
		}
		if s.canCapture() {
			execOpts += " screenshot"
			execDesc += " To inspect a UI with sample data, write a new non-ignored PNG under the editable folder and pass its repository-relative path as screenshot, without keep. No secret variables. Up to 360 KiB, 2560 pixels per side and 4 megapixels. Read its digest with workspace_read. Only the latest capture stays in the draft."
		}
		add("workspace_exec", execDesc, current+" command", execOpts, false)
	}
	add("workspace_cancel", "Cancel a running background check or command on this task without discarding draft edits.", current, "", false)
	add("workspace_diff", diffDesc, current, diffOpts, true)
	if s.config.AllowPullRequests {
		add("workspace_ci", "Read GitHub check runs (and reviews/comments with includeReviews=true) for this task's published branch and commit. A failed job of GitHub Actions comes with what its log says of why. Do not poll it: the answer of workspace_publish says whether the pull request is followed for you until it is merged or closed. Pass watch=true to follow it again, with on=all (the default), reviews, or ci to wait for the checks alone. A base that only moved on needs nothing. A conflict does.", current, "includeReviews watch on timeoutMinutes", true)
		add("workspace_publish", "Open or update the task pull request. Run workspace_check first. A draft whose check has not passed goes out only if the owner asks for that, and its body says what was not tested. Give the title the form that the repository's guide or latest commits have. On an open pull request, a new revision becomes a commit with the title as its message. Pass retitle=true to give the pull request itself this title and body too, also where it has the revision already. The server attaches the exact diff to the approval. Call it again to finish a publication that was cut off, in the same words or others. Nothing is made twice, and a pull request that the first try opened gets this title and body.", current+" title body", "retitle", false)
		add("workspace_confirm", "Internal: record confirmed pull request commit after broker publication.", current+" pullRequest", "", false)
	}
	add("workspace_close", "Discard this task's private workspace, progress and artifacts. The remote pull request remains. Pass idleOnly=true to refuse while a command runs, and for a draft that was published if the pull request lacks anything of it.", current, "idleOnly", false)
	return out
}

// exact tells whether a call has to name the present revision: the one that a
// person reviews and that is published, the run to cancel, or the state of the
// draft to throw away. The server reads the review with workspace_diff. Where an
// actor holds the draft, a call that is repeated after its answer was lost must
// not run again.
func (s *workspaceStore) exact(name string) bool {
	switch name {
	case "workspace_diff", "workspace_publish", "workspace_confirm", "workspace_cancel", "workspace_close":
		return true
	}
	return s.config.Actor != nil
}

func outlasts(what string) string {
	return "Any other " + what + " that takes longer than a call can wait goes on in the background by itself, and the answer says so."
}

func (s *workspaceStore) call(ctx context.Context, name string, a workspaceArgs) (any, error) {
	if !scopePattern.MatchString(a.Scope) {
		return nil, errors.New("missing worker scope")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if name == "workspace_preflight" {
		if s.config.Worktree != nil {
			return s.worktreePreflight(ctx)
		}
		if s.github != nil {
			info, err := s.github.Preflight(ctx, s.config.editableDirectory())
			if err != nil {
				return nil, err
			}
			return map[string]any{
				"repository": s.config.Repository, "base": s.config.Base, "sourceDirectory": s.config.SourceDirectory,
				"sha": info.SHA, "files": info.Files, "bytes": info.Bytes,
			}, nil
		}
	}
	if name == "workspace_check" || name == "workspace_exec" {
		if err := s.guests.reachable(ctx); err != nil {
			return nil, err
		}
	}
	runs, allow := s.needsPlace(name), allowance{}
	if runs {
		allow = s.allowed(ctx)
	}
	readOnly := name == "workspace_status" || name == "workspace_read" || name == "workspace_search" || name == "workspace_diff"
	if !readOnly {
		s.guests.makeSpace(ctx)
	}
	s.mu.Lock()
	locked := true
	unlock := func() {
		if locked {
			locked = false
			s.mu.Unlock()
		}
	}
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	// Only a check waits for a place within its call, without reserving the
	// draft. The current revision is loaded and validated after it. A run in the
	// background gets in line after that.
	if runs && !s.inFlight[a.Scope] {
		inLine := a.Background && s.linesUp()
		taken, err := s.takePlaceLocked(ctx, a.Scope, allow, name == "workspace_check" && !inLine)
		if inLine {
			if _, a.queue = errors.AsType[noPlaceError](err); a.queue {
				err = nil
			}
		}
		if err != nil {
			return nil, err
		}
		if !taken && !a.queue && !s.running(a.Scope) {
			// The end of an earlier call can take the mark of a later one away.
			return nil, errors.New("workspace operation already in progress for this conversation")
		}
		if taken {
			defer func() {
				if !locked {
					s.mu.Lock()
					locked = true
				}
				// A background run leaves its place when it ends.
				if !s.running(a.Scope) {
					s.leavePlaceLocked(a.Scope)
				}
			}()
		}
	}
	if !readOnly {
		if s.inFlight[a.Scope] || (name == "workspace_close" && a.IdleOnly && s.running(a.Scope)) {
			return nil, errors.New("workspace operation already in progress for this conversation")
		}
		s.setInFlight(a.Scope, true)
		defer func() {
			if !locked {
				s.mu.Lock()
				locked = true
			}
			s.setInFlight(a.Scope, false)
		}()
	}
	w, expiredScope, err := s.loadUnlockedCheck(a.Scope)
	if err != nil {
		return nil, err
	}
	if expiredScope && !s.inFlight[a.Scope] {
		// Expired actor cleanup can call kubectl-ate; reconcile outside mu.
		if readOnly {
			s.setInFlight(a.Scope, true)
			defer func() {
				if !locked {
					s.mu.Lock()
					locked = true
				}
				s.setInFlight(a.Scope, false)
			}()
		}
		unlock()
		_ = s.reconcileScope(a.Scope)
		s.mu.Lock()
		locked = true
	}
	if w != nil && w.Phase == cleanupPending && name != "workspace_close" && name != "workspace_status" {
		return nil, errors.New("workspace cleanup pending. Retry workspace_close")
	}
	if s.running(a.Scope) {
		if name == "workspace_open" || name == "workspace_check" || name == "workspace_exec" ||
			name == "workspace_edit" || name == "workspace_take" || name == "workspace_checkpoint" || name == "workspace_publish" {
			return nil, errors.New("check in progress. Wait for it, or stop it with workspace_cancel")
		}
	}
	// Nobody has the line of a program that stopped.
	if w != nil && !s.running(a.Scope) {
		w.notStarted(cmp.Or(s.unsaid[a.Scope], lineRestarted))
	}
	// The dispatch receipt is saved before the subprocess starts. Missing
	// in-memory ownership after a restart cannot imply success. Preserve
	// the revision, charged attempt and edits for explicit recovery.
	if w != nil && s.config.Worktree != nil && !s.running(a.Scope) && (!readOnly || !s.inFlight[a.Scope]) &&
		(w.Phase == "checking" || w.Phase == "check interrupted or in progress") {
		w.Phase = "interrupted"
		w.invalidate()
	}
	if w != nil && w.retired != nil {
		switch name {
		case "workspace_status", "workspace_read", "workspace_search", "workspace_diff", "workspace_ci", "workspace_cancel", "workspace_close":
		default:
			return nil, errors.New("this task uses a retired template. Inspect its checks or request a new workspace in another conversation")
		}
	}
	switch name {
	case "workspace_status":
		status := map[string]any{"repository": s.config.Repository, "base": s.config.Base, "command": s.config.Check, "image": s.image, "artifactPath": s.config.ArtifactPath, "publishing": s.config.AllowPullRequests, "allowExec": s.config.AllowExec}
		if s.threadIdle(w) {
			status["threadIdle"] = true
		}
		if profile := s.config.Profile; profile != nil {
			status["instructions"] = profile.Instructions
			status["setup"] = profile.Setup
			if profile.MaxExecutions > 0 {
				status["maxExecutions"] = profile.MaxExecutions
			}
			status["review"] = profile.Review
		}
		if len(s.config.AllowedExecPrefixes) > 0 {
			status["allowedExecPrefixes"] = s.config.AllowedExecPrefixes
		}
		if cfg := s.config.Actor; cfg != nil {
			status["sha"] = cfg.SHA
			status["directory"] = cfg.Directory
			status["runtime"] = "agent-substrate"
			status["stateful"] = cfg.Stateful
		} else {
			status["runtime"] = "docker"
			if s.config.Worktree != nil {
				if s.config.Worktree.Actor != nil || s.config.Worktree.Runtime == runtimeActor {
					status["runtime"] = "agent-substrate"
				} else if s.config.Worktree.Runtime == runtimeHost {
					status["runtime"] = runtimeHost
				}
				status["mode"] = "worktree"
				status["backgroundCheckSeconds"] = s.config.Worktree.backgroundTimeout()
				status["checkRunning"] = s.running(a.Scope)
				if waiting := s.waitingLocked(a.Scope); waiting != "" {
					status["waiting"] = waiting
				}
			}
			if dir := s.config.SourceDirectory; dir != "" {
				status["sourceDirectory"] = dir
			}
		}
		if s.guests != nil {
			base := ""
			if w != nil {
				base = w.SHA
			} else if base, err = s.resolveMirrorBaseSHA(ctx); err != nil {
				base = ""
			}
			if base != "" {
				status["prepared"] = s.guests.status(ctx, base)
			}
		}
		if w != nil {
			if w.retired != nil {
				status["image"] = w.retired.Image
				status["sha"] = w.retired.SHA
				status["stateful"] = w.retired.Stateful
				status["readOnly"] = true
				status["publishing"] = false
			}
			status["checkpoint"] = w.checkpoint
			if s.config.Worktree != nil {
				if guide := s.rootGuideName(ctx, w.SHA); guide != "" {
					status["guide"] = guide
				}
			}
			status["lastCheck"] = w.LastCheck
			if len(w.Screenshot) > 0 {
				status["screenshot"] = digest(w.Screenshot)
			}
			if w.LastExec != nil {
				status["lastExec"] = w.LastExec
			}
			if w.NotRun != nil {
				last, answer := w.NotRun.answer()
				status[last] = answer
			}
			if w.PublishedHead != "" {
				status["publishedHead"] = w.PublishedHead
			}
		}
		if status["stateful"] == true {
			actorTask := w
			if w != nil && w.Phase == cleanupPending {
				actorTask = nil
			}
			status["actorState"] = s.actorState(a.Scope, actorTask)
			status["backgroundCheckSeconds"] = int(agentguest.BackgroundTimeout.Seconds())
			status["checkRunning"] = s.running(a.Scope)
			if s.running(a.Scope) {
				status["actorState"] = "running"
			}
		}
		return resumeStatus(status)
	case "workspace_open":
		return s.openLocked(ctx, a, w, &locked)
	}
	if w == nil || a.Task != w.Task || a.Revision != w.Revision && (s.exact(name) || !w.sameSince(a.Revision)) {
		return nil, staleError(w, a.Task, a.Revision)
	}
	switch name {
	case "workspace_read":
		if a.Screenshot != "" {
			return s.readScreenshot(w, a)
		}
		if s.config.Worktree != nil {
			out, err := s.worktreeRead(ctx, w.slot(a.Scope), a)
			return s.lookedAt(ctx, w, a, a.Path, out, err)
		}
		if a.Path == "" {
			if a.StartLine != 0 || a.EndLine != 0 {
				return nil, errors.New("startLine and endLine require a file path")
			}
			names := slices.Sorted(maps.Keys(w.Files))
			if a.Glob != "" {
				filtered := names[:0]
				for _, n := range names {
					ok, err := matchWorkspaceGlob(n, a.Glob)
					if err != nil {
						return nil, err
					}
					if ok {
						filtered = append(filtered, n)
					}
				}
				names = filtered
			}
			return page(strings.Join(names, "\n"), a.Offset)
		}
		if a.Glob != "" {
			return nil, errors.New("glob applies only when path is omitted")
		}
		file, ok := w.Files[a.Path]
		if !ok || !agentgithub.TextFile(file.Data) {
			return nil, errors.New("file missing or not UTF-8 text")
		}
		if a.StartLine != 0 || a.EndLine != 0 {
			if a.Offset != 0 {
				return nil, errors.New("cannot combine offset with line numbers")
			}
			return pageLineRange(string(file.Data), a.StartLine, a.EndLine)
		}
		return page(string(file.Data), a.Offset)
	case "workspace_search":
		if s.config.Worktree != nil {
			// The path of a search may be a folder, whose own guide counts.
			below := path.Join(cmp.Or(a.Path, s.config.editableDirectory()), "file")
			out, err := s.worktreeSearch(ctx, w.slot(a.Scope), a)
			return s.lookedAt(ctx, w, a, below, out, err)
		}
		if !bounded(a.Query, 512) || strings.ContainsAny(a.Query, "\r\n") || (a.Path != "" && !agentgithub.ValidPath(a.Path)) {
			return nil, errors.New("supply a single-line literal query up to 512 bytes")
		}
		var matches []string
		for _, n := range slices.Sorted(maps.Keys(w.Files)) {
			if a.Path != "" && n != a.Path && !strings.HasPrefix(n, a.Path+"/") {
				continue
			}
			if a.Glob != "" {
				ok, err := matchWorkspaceGlob(n, a.Glob)
				if err != nil {
					return nil, err
				}
				if !ok {
					continue
				}
			}
			file := w.Files[n]
			if !agentgithub.TextFile(file.Data) {
				continue
			}
			lines := strings.Split(strings.TrimSuffix(string(file.Data), "\n"), "\n")
			if len(file.Data) == 0 {
				continue
			}
			for i, line := range lines {
				if strings.Contains(line, a.Query) {
					matches = append(matches, fmt.Sprintf("%s:%d:%s", n, i+1, line))
				}
			}
		}
		return page(strings.Join(matches, "\n"), a.Offset)
	case "workspace_diff":
		if a.Previous {
			if w.PreviousReview == "" {
				return nil, errors.New("no previous patch with unresolved conflicts")
			}
			return page(w.PreviousReview, a.Offset)
		}
		var review string
		var err error
		if s.config.Worktree != nil {
			var delta agentgithub.Delta
			delta, err = s.worktreeDelta(ctx, a.Scope, w)
			if err == nil {
				review, err = delta.Review()
			}
		} else {
			review, err = s.review(w)
		}
		if err != nil {
			return nil, err
		}
		out, err := page(review, a.Offset)
		if err == nil && s.running(a.Scope) {
			out["running"] = true // Its outcome changes what the review says.
		}
		return out, err
	case "workspace_cancel":
		return s.cancelLocked(ctx, a.Scope, w, &locked)
	case "workspace_close":
		if a.IdleOnly && (w.retired != nil || w.publicationStarted() && !w.allPublished()) {
			return nil, errors.New("idleOnly does not discard a draft whose pull request lacks something of it or is not confirmed")
		}
		if job := s.jobs[a.Scope]; job != nil && job.waiting {
			s.forgetLocked(job)
			w.notStarted(lineClosed)
		}
		if a.IdleOnly || w.Phase == cleanupPending || (s.config.Worktree != nil && !s.running(a.Scope)) {
			if err := s.closeDraft(a.Scope, w, &locked); err != nil {
				return nil, err
			}
			return map[string]bool{"discarded": true}, nil
		}
		needReconcile, err := s.discardLocked(a.Scope)
		if err != nil {
			return nil, err
		}
		if needReconcile {
			unlock()
			_ = s.reconcileScope(a.Scope)
			s.mu.Lock()
			locked = true
		}
		out := map[string]bool{"discarded": true}
		if s.config.Actor != nil && (s.running(a.Scope) || s.actorState(a.Scope, nil) != "unassigned") {
			out["actorCleanupPending"] = true
		}
		return out, nil
	case "workspace_ci":
		if (w.PublishIntent == "" && w.PR == nil) || (!s.brokerPublish() && s.github == nil) {
			return nil, errors.New("no publication to check")
		}
		if s.brokerPublish() {
			res := map[string]any{"task": w.Task, "sha": w.publishedBase()}
			if a.IncludeReviews {
				res["includeReviews"] = true
			}
			// Older pending attempts have no frozen digest. Keep CI
			// inspection available, with no permission to confirm them.
			if w.PublishIntent != "" && (w.PendingDigest == "" || w.retired != nil) {
				return res, nil
			}
			if w.PublishedHead != "" {
				res["expectedHead"] = w.PublishedHead
			}
			if w.PublishIntent != "" {
				var d agentgithub.Delta
				var derr error
				if s.config.Worktree != nil {
					d, derr = s.worktreeDelta(ctx, a.Scope, w)
				} else {
					d, derr = s.patch(w).Delta(s.config.editableDirectory())
				}
				frozen, marshalErr := json.Marshal(d)
				if derr != nil || marshalErr != nil || w.PublishRevision != w.Revision || digest(frozen) != w.PendingDigest {
					return nil, errors.New("cannot verify the pending publication against its frozen patch")
				}
				res["githubDelta"] = d
				return mcp.LargeResult{Value: res}, nil
			}
			return res, nil
		}
		task, sha, includeReviews := w.Task, w.publishedBase(), a.IncludeReviews
		unlock()
		checks, err := s.github.ChecksDetailed(ctx, task, sha, agentgithub.Detail{Reviews: includeReviews, Logs: true})
		if err != nil {
			return nil, err
		}
		return mcp.LargeResult{Value: checks}, nil
	case "workspace_publish":
		return s.publishLocked(ctx, a, w, &locked)
	case "workspace_confirm":
		if !s.config.AllowPullRequests || a.PullRequest == nil || a.PullRequest.Number <= 0 ||
			a.PullRequest.Branch != "substrate/"+w.Task || !commitPattern.MatchString(a.PullRequest.Commit) ||
			(a.PullRequest.State != "open" && a.PullRequest.State != "closed") ||
			(w.PR != nil && a.PullRequest.Number != w.PR.Number) ||
			(w.PublishIntent == "" && w.PR == nil) {
			return nil, errors.New("invalid pull request confirmation")
		}
		if w.PublishIntent != "" {
			if w.Revision != w.PublishRevision {
				return nil, errors.New("invalid pull request confirmation")
			}
			if w.PublishedHead != "" && a.PullRequest.Commit == w.PublishedHead {
				if w.PR != nil && a.PullRequest.State != w.PR.State {
					w.PR.State = a.PullRequest.State
					if err := s.save(a.Scope, w); err != nil {
						return nil, err
					}
				}
				return w.checkpoint, nil
			}
			pr := *a.PullRequest
			w.ConfirmedIntent = w.PublishIntent
			w.BaseUpdate = nil
			w.PR = &pr
			w.PublishedHead = pr.Commit
			w.PublishedRevision = w.PublishRevision
			w.PublishIntent = ""
			w.PendingDigest = ""
			w.PublishRevision = 0
			w.Phase = "published"
			s.renewDraft(w)
			return w.checkpoint, s.save(a.Scope, w)
		}
		if w.PR != nil && a.PullRequest.Number == w.PR.Number && a.PullRequest.State != w.PR.State {
			w.PR.State = a.PullRequest.State
			if err := s.save(a.Scope, w); err != nil {
				return nil, err
			}
		}
		return w.checkpoint, nil
	}
	if w.PublishIntent != "" {
		return nil, errors.New("publication started. This patch is frozen")
	}
	switch name {
	case "workspace_edit":
		if a.Screenshot != "" {
			if err := s.checkAttachment(w, a); err != nil {
				return nil, err
			}
		}
		if s.config.Worktree != nil {
			if a.RefreshBase != "" {
				return s.refreshLocked(ctx, a, w, &locked)
			}
			if a.KeepBase {
				if !slices.Contains(w.Conflicts, a.Path) || hasEdit(a) || w.Edits >= maxEdits {
					return nil, errors.New("keepBase requires a conflicting path alone and an available edit")
				}
				w.Edits++
				w.Revision++
				w.invalidate()
				w.Phase = "edited"
			} else if err := s.worktreeEdit(ctx, a.Scope, w, a); err != nil {
				return nil, err
			}
			w.Conflicts = slices.DeleteFunc(w.Conflicts, func(name string) bool { return name == a.Path })
			if len(w.Conflicts) == 0 {
				w.PreviousReview = ""
			} else {
				w.Phase = "conflicts"
			}
			if err := s.save(a.Scope, w); err != nil {
				return nil, err
			}
			return s.edited(ctx, w, a), nil
		}
		if dir := s.config.editableDirectory(); dir != "" && !strings.HasPrefix(a.Path, dir+"/") {
			return nil, errors.New("edit outside configured directory")
		}
		if err := w.edit(a); err != nil {
			return nil, err
		}
	case "workspace_take":
		if s.config.Worktree == nil {
			return nil, errors.New("unknown workspace operation")
		}
		return s.takeLocked(ctx, a, w, &locked)
	case "workspace_checkpoint":
		if !bounded(a.Completed, 1536) || !bounded(a.Next, 1024) || !bounded(a.Evidence, 1024) {
			return nil, errors.New("provide bounded completed, next and evidence text")
		}
		if w.Completed != a.Completed || w.Next != a.Next || w.Evidence != a.Evidence {
			s.renewDraft(w)
		}
		w.Completed, w.Next, w.Evidence = a.Completed, a.Next, a.Evidence
		w.step()
		return w.checkpoint, s.save(a.Scope, w)
	case "workspace_check":
		return s.checkLocked(ctx, a, w, &locked)
	case "workspace_exec":
		return s.execLocked(ctx, a, w, &locked)
	default:
		return nil, errors.New("unknown workspace operation")
	}
	w.Revision++
	return w.checkpoint, s.save(a.Scope, w)
}

func matchWorkspaceGlob(name, pattern string) (bool, error) {
	if matched, err := path.Match(pattern, name); err != nil {
		return false, errors.New("invalid glob pattern")
	} else if matched {
		return true, nil
	}
	if matched, err := path.Match(pattern, path.Base(name)); err != nil {
		return false, errors.New("invalid glob pattern")
	} else if matched {
		return true, nil
	}
	return !strings.ContainsAny(pattern, "*?[") && strings.HasPrefix(name, pattern), nil
}

func pageLineRange(text string, startLine, endLine int) (map[string]any, error) {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(text) == 0 {
		lines = nil
	}
	if startLine <= 0 {
		startLine = 1
	}
	if endLine <= 0 || endLine > len(lines) {
		endLine = len(lines)
	}
	if startLine > len(lines) && len(lines) > 0 {
		return nil, errors.New("startLine beyond end of file")
	}
	if len(lines) > 0 && startLine > endLine {
		return nil, errors.New("startLine must not exceed endLine")
	}
	var b strings.Builder
	const limit = 16 << 10
	emittedEnd := startLine - 1
	truncated := false
	for i := startLine; i <= endLine && i <= len(lines); i++ {
		line := fmt.Sprintf("%d: %s\n", i, lines[i-1])
		if b.Len()+len(line) > limit {
			truncated = true
			break
		}
		b.WriteString(line)
		emittedEnd = i
	}
	out := map[string]any{
		"chunk": b.String(), "startLine": startLine, "endLine": emittedEnd,
		"totalLines": len(lines), "truncated": truncated,
	}
	return out, nil
}

func (w *workspace) edit(a workspaceArgs) error {
	if w.Edits >= maxEdits || !agentgithub.ValidEditablePath(a.Path) {
		return errors.New("edit limit reached or invalid relative file path")
	}
	f, exists := w.Files[a.Path]
	if exists && !agentgithub.TextFile(f.Data) {
		return errors.New("only UTF-8 text can be changed")
	}
	if a.Delete {
		if !exists || a.Content != nil || a.Replace != nil || a.Executable != nil {
			return errors.New("delete requires an existing path alone")
		}
		if len(w.Files) <= 1 {
			return errors.New("cannot delete the last file in the workspace")
		}
		delete(w.Files, a.Path)
	} else {
		if a.Content == nil || len(*a.Content) > maxScript || !agentgithub.TextFile([]byte(*a.Content)) {
			return errors.New("supply up to 64 KiB of text")
		}
		next := []byte(*a.Content)
		if a.Replace != nil {
			old := []byte(*a.Replace)
			if len(old) == 0 || !bytes.Contains(f.Data, old) || bytes.Index(f.Data, old) != bytes.LastIndex(f.Data, old) {
				return errors.New("replace must occur exactly once")
			}
			next = bytes.Replace(f.Data, old, next, 1)
		}
		f.Data = next
		if a.Executable != nil {
			f.Executable = *a.Executable
		}
		w.Files[a.Path] = f
	}
	if err := agentgithub.Validate(w.Files); err != nil {
		return err
	}
	w.Edits++
	w.Phase = "edited"
	w.invalidate()
	return nil
}

func page(text string, offset int) (map[string]any, error) {
	if offset < 0 || offset > len(text) {
		return nil, errors.New("invalid byte offset")
	}
	rest := text[offset:]
	if len(rest) > 0 && !utf8.RuneStart(rest[0]) {
		return nil, errors.New("offset must start a UTF-8 character")
	}
	size := min(len(rest), 8192)
	for size < len(rest) && !utf8.RuneStart(rest[size]) {
		size--
	}
	out := map[string]any{"chunk": rest[:size], "bytes": len(text)}
	if size < len(rest) {
		out["nextOffset"] = offset + size
	}
	return out, nil
}

func (s *workspaceStore) patch(w *workspace) agentgithub.Patch {
	return agentgithub.Patch{Repository: s.config.Repository, Base: s.config.Base, SHA: w.SHA, Task: w.Task, Revision: w.Revision, Verified: w.Verified, OutputDigest: w.OutputDigest, OriginalTreeSHA: w.RootTreeSHA, Original: w.Original, Files: w.Files}
}

func (s *workspaceStore) review(w *workspace) (string, error) {
	return s.patch(w).Review()
}
