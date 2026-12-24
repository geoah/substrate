package engine

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	pullTestTask  = "0123456789abcdef0123456789abcdef"
	pullTestAgent = mcpTestPackage + "/helper"
)

// pullWatchTest is a conversation in a repository whose worker answers as
// tools do, and whose GitHub answers as pull does.
type pullWatchTest struct {
	*dataset
	fake   *fakeLLM
	ctx    context.Context
	loop   *agentLoop
	server *erow
	pull   *fakePull
	thread string
}

// fakePull is one pull request on GitHub, and answers as GitHub does: its base
// commit is the one the branch was last pushed on, wherever the base branch is
// now, and only the read of one pull request says whether it still merges and
// how much was written on it.
type fakePull struct {
	mu       sync.Mutex
	head     string
	base     string
	state    string
	merged   bool
	deleted  bool   // the task's branch is gone
	under    string // a commit in the history of head
	conflict bool
	down     bool
	fails    string // the end of the requests that GitHub does not answer
	checks   []map[string]any
	statuses []map[string]any
	reviews  []map[string]any
	comments []map[string]any
	log      string // what each job printed
	logs     int    // how often one was read
	requests int
	// hold keeps every answer back until it is closed.
	hold chan struct{}
}

func ranCheck(name, conclusion string) map[string]any {
	return map[string]any{"name": name, "status": "completed", "conclusion": conclusion}
}

// commentBy is a comment as GitHub shows it, with how its author relates to
// the repository.
func commentBy(id int, association, body string) map[string]any {
	return map[string]any{"id": id, "user": map[string]string{"login": "reviewer"}, "author_association": association, "body": body}
}

func (p *fakePull) set(change func(*fakePull)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change(p)
}

func (p *fakePull) read() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.requests
}

func (p *fakePull) RoundTrip(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	hold := p.hold
	p.mu.Unlock()
	if hold != nil {
		<-hold
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	reply := func(code int, v any) (*http.Response, error) {
		raw, _ := json.Marshal(v)
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
	}
	if p.down || p.fails != "" && strings.HasSuffix(r.URL.Path, p.fails) {
		return reply(502, map[string]any{"message": "Bad gateway"})
	}
	if r.URL.Host == "logs1.blob.core.windows.net" {
		p.logs++
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(p.log)), Request: r}, nil
	}
	project := map[string]string{"full_name": "org/project"}
	pull := map[string]any{
		"number": 88, "state": p.state,
		"base": map[string]any{"ref": "main", "sha": p.base, "repo": project},
		"head": map[string]any{"ref": "substrate/" + pullTestTask, "sha": p.head, "repo": project},
	}
	if p.merged {
		pull["merged_at"] = "2026-06-13T10:00:00Z"
	}
	runs := make([]map[string]any, 0, len(p.checks))
	for _, c := range p.checks {
		run := map[string]any{"head_sha": p.head}
		for k, v := range c {
			run[k] = v
		}
		runs = append(runs, run)
	}
	switch key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/org/project"); key {
	case "GET /git/ref/heads/substrate/" + pullTestTask:
		if p.deleted {
			return reply(404, map[string]any{"message": "Not Found"})
		}
		return reply(200, map[string]any{"ref": "refs/heads/substrate/" + pullTestTask, "object": map[string]string{"type": "commit", "sha": p.head}})
	case "GET /git/commits/" + p.head:
		return reply(200, map[string]any{"sha": p.head, "tree": map[string]string{"sha": strings.Repeat("4", 40)}, "parents": []map[string]string{{"sha": p.base}}})
	case "GET /pulls":
		return reply(200, []map[string]any{pull})
	case "GET /pulls/88":
		pull["mergeable"], pull["comments"], pull["review_comments"] = !p.conflict, len(p.comments), 0
		return reply(200, pull)
	case "GET /compare/" + p.under + "..." + p.head:
		return reply(200, map[string]any{"status": "ahead", "ahead_by": 1, "behind_by": 0})
	case "GET /commits/" + p.head + "/check-runs":
		return reply(200, map[string]any{"total_count": len(runs), "check_runs": runs})
	case "GET /commits/" + p.head + "/status":
		return reply(200, map[string]any{"state": "pending", "statuses": append([]map[string]any{}, p.statuses...)})
	case "GET /actions/jobs/7/logs":
		res, err := reply(302, nil)
		res.Header.Set("Location", "https://logs1.blob.core.windows.net/7?sig=1")
		return res, err
	case "GET /pulls/88/reviews":
		return reply(200, append([]map[string]any{}, p.reviews...))
	case "GET /issues/88/comments":
		return reply(200, append([]map[string]any{}, p.comments...))
	default:
		if strings.HasPrefix(key, "GET /compare/") {
			return reply(200, map[string]any{"status": "diverged", "ahead_by": 1, "behind_by": 1})
		}
		return reply(500, map[string]any{"message": "unexpected " + key})
	}
}

// connectGitHubAccount installs the kind of a GitHub account and connects the
// account "owner".
func connectGitHubAccount(t *testing.T, ds *dataset) {
	t.Helper()
	ctx := t.Context()
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		{
			"kind":     kindPackage,
			"metadata": map[string]any{"id": "providers.substrate.reamde.dev/github"},
			"data":     map[string]any{"authority": "providers.substrate.reamde.dev", "package": "github", "version": 1},
		},
		{
			"kind":     kindKind,
			"metadata": map[string]any{"id": githubAccountKind},
			"data": map[string]any{
				"authority": "providers.substrate.reamde.dev", "package": "github",
				"names":           map[string]any{"singular": "account"},
				"displayTemplate": "{label}",
				"properties": map[string]any{
					"label":         map[string]any{"type": "string"},
					"tokenRef":      map[string]any{"type": "secret", "writer": "system"},
					"tokenStatus":   map[string]any{"type": "string", "writer": "system"},
					"grantedScopes": map[string]any{"type": "string", "repeated": true, "writer": "system"},
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorSystem, substrate.PutInput{
		Kind: githubAccountKind, ID: "owner", Properties: map[string]any{"label": "GitHub", "grantedScopes": []any{"repo"}},
	}); err != nil {
		t.Fatal(err)
	}
	acct := eref{Kind: githubAccountKind, ID: "owner"}
	if err := ds.inTx(ctx, actorOAuth, true, func(tx *txn) error {
		ref, err := newID()
		if err != nil {
			return err
		}
		if err := tx.putCredential(ref, acct, &oauth2.Token{AccessToken: "gh-secret", Expiry: time.Now().Add(time.Hour)}); err != nil {
			return err
		}
		_, err = tx.patch(acct, substrate.PatchInput{Properties: map[string]any{propTokenRef: ref, propTokenStatus: tokenStatusConnected}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// openPullWatchTest opens a conversation of a person with an agent that may
// publish to org/project, on a worker with these tools.
func openPullWatchTest(t *testing.T, tools ...mcp.Tool) *pullWatchTest {
	t.Helper()
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	connectGitHubAccount(t, ds)

	mountTestSandbox(t, ds, tools...)
	fake.script("mcp", fakeTurn{content: "Hello."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, pullTestAgent, substrate.ChatInput{Message: "Hello"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(pullTestAgent)
	if err != nil {
		t.Fatal(err)
	}
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil || server == nil {
		t.Fatalf("no worker: %v", err)
	}
	pull := &fakePull{head: strings.Repeat("2", 40), base: strings.Repeat("1", 40), state: "open"}
	ds.svc.githubTransport = pull
	ds.svc.workspaceGitHub = &workspaceGrant{
		RepositoryID: ds.info.ID, Person: ds.turnPerson(ctx), Agent: pullTestAgent,
		Server: "demo", URL: propString(server, "url"), Account: "owner",
		Project: "org/project", Base: "main", Directory: ".",
	}
	return &pullWatchTest{
		dataset: ds, fake: fake, ctx: ctx, server: server, pull: pull, thread: res.Thread,
		loop: &agentLoop{ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: res.Thread, in: agentInvocation{root: res.Thread}},
	}
}

// as is the test acting through an app's token.
func (p *pullWatchTest) as(token string) *pullWatchTest {
	app := *p
	app.ctx = substrate.WithPrincipal(p.ctx, token)
	return &app
}

// write sets what only the engine writes.
func (p *pullWatchTest) write(t *testing.T, kind, id string, props map[string]any) {
	t.Helper()
	if err := p.runRecordTx(p.ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: kind, ID: id}, substrate.PatchInput{Properties: props})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// saveDraft writes the record of the draft that a watch's pull request came
// from.
func (p *pullWatchTest) saveDraft(t *testing.T, watch, workspace string) (id string) {
	t.Helper()
	id = workerTaskID(workspace, pullTestTask)
	if err := p.runRecordTx(p.ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
		if _, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMWorkspace, ID: workspace, Properties: map[string]any{"thread": p.thread, "agent": pullTestAgent, "environment": "demo"}}); err != nil {
			return err
		}
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: id, Properties: map[string]any{
			"thread": p.thread, "agent": pullTestAgent, "workspace": workspace, "goal": "Fix", "operation": "workspace_open", "phase": "published", "revision": 6, "remoteId": pullTestTask,
		}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p.write(t, vocabulary.KindLLMWatch, watch, map[string]any{"task": id})
	return id
}

func pullTool(name string, run func(args map[string]any) (any, error)) mcp.Tool {
	return mcp.Tool{Name: name, Hints: mcp.Hints{ReadOnly: true}, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
		var args map[string]any
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return run(args)
	}}
}

// publish is what a call of workspace_publish does once GitHub has the pull
// request, and answers what the model reads. said is the worker's own note.
func (p *pullWatchTest) publish(t *testing.T, number, revision int, confirmed bool, said ...string) map[string]any {
	t.Helper()
	receipt := map[string]any{
		"number": number, "url": "https://github.com/org/project/pull/88", "state": "open", "merged": false,
		"branch": "substrate/" + pullTestTask, "commit": p.pull.head,
	}
	if confirmed {
		receipt["publishedBase"] = p.pull.base
	}
	if len(said) > 0 {
		receipt["note"] = said[0]
	}
	out := p.loop.registerWorkspaceWatches(p.ctx, p.server, &resolvedMCPTool{remoteName: "workspace_publish"},
		map[string]any{"task": pullTestTask, "revision": revision}, toolJSON(receipt), nil)
	answer, _, _ := decodeWorkspaceResult(out)
	return answer
}

// ask is what a call of workspace_ci answers the model.
func (p *pullWatchTest) ask(t *testing.T, args map[string]any) map[string]any {
	t.Helper()
	args["task"], args["revision"] = pullTestTask, 1
	row, tool, err := p.loop.mcpTool(p.ctx, "demo", "workspace_ci", true)
	if err != nil {
		t.Fatal(err)
	}
	raw, failure, ok := p.loop.invokeRawMCPTool(p.ctx, row, tool, args)
	if !ok {
		t.Fatalf("workspace_ci: %v", failure)
	}
	answer, _, _ := decodeWorkspaceResult(p.loop.registerWorkspaceWatches(p.ctx, row, tool, args, raw, nil))
	return answer
}

// workerCI answers workspace_ci as a worker does whose draft is published: the
// server reads GitHub itself.
func workerCI(p **pullWatchTest) mcp.Tool {
	return pullTool("workspace_ci", func(args map[string]any) (any, error) {
		pull := (*p).pull
		return map[string]any{"task": pullTestTask, "sha": pull.base, "expectedHead": pull.head, "includeReviews": args["includeReviews"] == true}, nil
	})
}

// workerAway fails a test whose poll should have read GitHub alone.
func workerAway(t *testing.T) mcp.Tool {
	return pullTool("workspace_ci", func(map[string]any) (any, error) {
		t.Error("the worker was asked")
		return nil, errors.New("not asked")
	})
}

func TestARevisionPublishedAgainKeepsItsWatchAndTheWorkersNote(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	first := p.publish(t, 88, 4, true)
	again := p.publish(t, 88, 4, true, "It keeps its title.")
	if again["watch"] == nil || again["watch"] != first["watch"] || again["note"] != "It keeps its title. "+pullFollowedNote {
		t.Fatalf("published again = %v, first %v", again, first)
	}
	if w := watchRow(t, p.dataset, again["watch"].(string)); propString(w, "baseSha") != p.pull.base {
		t.Fatalf("the watch lost its base: %v", w.Props)
	}
}

func TestPublishedPullRequestIsFollowedToItsMergeWithoutTheWorker(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	p := openPullWatchTest(t, pullTool("workspace_ci", func(map[string]any) (any, error) {
		asked.Add(1)
		return nil, errors.New("task missing, expired or changed")
	}))
	answer := p.publish(t, 88, 4, true)
	id, _ := answer["watch"].(string)
	if id == "" || answer["note"] != pullFollowedNote {
		t.Fatalf("the publication is not followed: %v", answer)
	}
	w := watchRow(t, p.dataset, id)
	until, _ := parseWatchTime(w.Props["expiresAt"])
	if propString(w, "watchMode") != watchModeAll || w.Props["includeReviews"] != true || propString(w, "baseSha") != p.pull.base ||
		time.Until(until) < pullWatchTTL-time.Hour {
		t.Fatalf("watch = %v", w.Props)
	}

	// The draft is gone and so is the worker. GitHub alone is read.
	p.write(t, vocabulary.KindLLMMCPServer, "demo", map[string]any{"status": mcpStatusError})
	p.pull.set(func(f *fakePull) {
		f.checks = []map[string]any{{"name": "build", "status": "in_progress"}}
	})
	pollWatch(t, p.dataset, id)
	p.pull.set(func(f *fakePull) {
		f.checks = []map[string]any{ranCheck("build", "success")}
	})
	pollWatch(t, p.dataset, id)
	if got := watchEventsOf(t, p.dataset, p.thread); len(got) != 0 {
		t.Fatalf("told before the checks had finished: %v", got)
	}
	w = pollWatch(t, p.dataset, id)
	if propString(w, "state") != watchStateActive || propString(w, "lastSummary") != "PR #88 open, all 1 checks passing" {
		t.Fatalf("watch after its checks passed: %v", w.Props)
	}
	p.pull.set(func(f *fakePull) {
		f.state, f.merged, f.deleted, f.checks = "closed", true, true, nil
	})
	if w = pollWatch(t, p.dataset, id); propString(w, "state") != watchStateCompleted || w.Props["finishedAt"] == nil {
		t.Fatalf("watch after the merge: %v", w.Props)
	}
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 2 || events[0]["reason"] != pullChecksPassed || events[1]["reason"] != pullMerged ||
		events[1]["merged"] != true || events[1]["prNumber"] != 88.0 || !strings.Contains(events[1]["next"].(string), "plan") {
		t.Fatalf("the conversation was told %v", events)
	}
	if asked.Load() != 0 {
		t.Fatal("a poll asked the worker")
	}
	pollWatches(t, p.dataset, 0)
}

// The merge takes the draft with it, so the conversation can start a next
// change, unless the draft has anything that was not merged.
func TestAMergeEndsTheDraftOfItsPullRequest(t *testing.T) {
	published, other := strings.Repeat("2", 40), strings.Repeat("3", 40)
	const merged = "Finish the plan's remaining steps and tell the owner."
	for name, tc := range map[string]struct {
		unmerged bool   // closed instead
		head     string // the pull request's at the end
		under    string // a commit that head was added to
		draft    string // the conversation's by then
		old      bool   // the worker does not know idleOnly
		away     bool   // it does not answer
		refuses  bool   // it knows of more in the draft
		denied   string // a tool that the connection's policy denies
		asked    int32
		phase    string
		next     string
	}{
		"merged":                      {asked: 1, phase: draftMerged, next: merged + " " + mergeEndedDraft},
		"with a commit on top":        {head: other, under: published, asked: 1, phase: draftMerged, next: merged + " " + mergeEndedDraft},
		"before the last publication": {head: other, phase: "published", next: merged + " " + mergeKeptDraft},
		"with more in the draft":      {refuses: true, asked: 1, phase: "published", next: merged + " " + mergeKeptDraft},
		"after another draft's start": {draft: strings.Repeat("a", 32), phase: "published", next: merged},
		"without its worker":          {away: true, phase: "published", next: merged + " " + mergeKeptDraft},
		"with a worker from before":   {old: true, phase: "published", next: merged + " " + mergeKeptDraft},
		"nothing may discard":         {denied: "workspace_close", phase: "published", next: merged + " " + mergeKeptDraft},
		"nothing may read the draft":  {denied: "workspace_status", phase: "published", next: merged + " " + mergeKeptDraft},
		"closed without being merged": {unmerged: true, phase: "published", next: "It was closed without being merged. Ask the owner before you open another."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			properties := map[string]any{"task": map[string]any{"type": "string"}}
			if !tc.old {
				properties["idleOnly"] = map[string]any{"type": "boolean"}
			}
			var asked atomic.Int32
			p := openPullWatchTest(t, workerAway(t), pullTool("workspace_status", func(map[string]any) (any, error) {
				if tc.away {
					return nil, errors.New("away")
				}
				// Two checkpoints after the publication.
				return map[string]any{"checkpoint": map[string]any{
					"task": cmp.Or(tc.draft, pullTestTask), "revision": 6, "phase": "published",
					"pullRequest": map[string]any{"number": 88, "state": "open", "commit": published},
				}}, nil
			}), mcp.Tool{
				Name: "workspace_close", Input: map[string]any{"type": "object", "properties": properties},
				Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
					asked.Add(1)
					var args map[string]any
					if err := json.Unmarshal(raw, &args); err != nil || args["task"] != pullTestTask || args["revision"] != 6.0 || args["idleOnly"] != true {
						t.Errorf("the worker was asked %v, %v", args, err)
					}
					if tc.refuses {
						return nil, errors.New("not all of it is on the pull request")
					}
					return map[string]any{"discarded": true}, nil
				},
			})
			if tc.denied != "" {
				mustPatchInternal(t, p.dataset, vocabulary.KindLLMMCPServer, "demo", map[string]any{
					"policy": map[string]any{"mode": "readwrite", "deniedTools": []any{tc.denied}},
				})
			}
			id, _ := p.publish(t, 88, 4, true)["watch"].(string)
			draft := p.saveDraft(t, id, workerWorkspaceID("scope"))

			p.pull.set(func(f *fakePull) {
				f.state, f.merged, f.deleted = "closed", !tc.unmerged, true
				f.head, f.under = cmp.Or(tc.head, f.head), tc.under
			})
			if w := pollWatch(t, p.dataset, id); propString(w, "state") != watchStateCompleted || asked.Load() != tc.asked {
				t.Fatalf("the worker was asked %d times, watch %v", asked.Load(), w.Props)
			}
			if events := watchEventsOf(t, p.dataset, p.thread); len(events) != 1 || events[0]["next"] != tc.next {
				t.Fatalf("the conversation was told %v", events)
			}
			row, err := p.loadRowDB(p.ctx, eref{Kind: vocabulary.KindLLMTask, ID: draft})
			if err != nil || propString(row, "phase") != tc.phase {
				t.Fatalf("the draft's record says %v, %v", row.Props, err)
			}
		})
	}
}

// failedJobRun is a job of GitHub Actions that failed, whose log fakePull has.
func failedJobRun(name string) map[string]any {
	job := ranCheck(name, "failure")
	job["id"], job["app"] = 7, map[string]string{"slug": "github-actions"}
	return job
}

// Somebody merges while the agent waits for the checks: what it hears of the
// merge says how they stood, as far as GitHub answers.
func TestTheMergeIsToldWithItsChecks(t *testing.T) {
	const failing = "PR #88 merged, 1 of 3 checks passing, 1 failing, 1 not finished"
	for name, tc := range map[string]struct {
		unmerged bool
		kept     bool   // the branch is still there
		fails    string // the requests that GitHub does not answer
		summary  string
		log      string
		logError string
		unread   string // checksError
	}{
		"merged":                   {summary: failing, log: "exit 1"},
		"merged, branch kept":      {kept: true, summary: failing, log: "exit 1"},
		"merged, log not read":     {fails: "/logs", summary: failing, logError: "GitHub returned HTTP 502 for the log"},
		"merged, checks not read":  {fails: "/check-runs", summary: "PR #88 merged", unread: "GitHub GET returned HTTP 502"},
		"closed without the merge": {unmerged: true, summary: strings.Replace(failing, "merged", "closed without being merged", 1), log: "exit 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := openPullWatchTest(t, workerAway(t))
			id, _ := p.publish(t, 88, 4, true)["watch"].(string)
			p.pull.set(func(f *fakePull) {
				f.state, f.merged, f.deleted, f.fails, f.log = "closed", !tc.unmerged, !tc.kept, tc.fails, "exit 1"
				f.checks = []map[string]any{ranCheck("build", "success"), failedJobRun("race"), {"name": "e2e", "status": "in_progress"}}
			})
			if w := pollWatch(t, p.dataset, id); propString(w, "state") != watchStateCompleted || propString(w, "lastSummary") != tc.summary {
				t.Fatalf("the watch ended as %v", w.Props)
			}
			events := watchEventsOf(t, p.dataset, p.thread)
			if len(events) != 1 {
				t.Fatalf("the conversation was told %v", events)
			}
			ev := events[0]
			next, _ := ev["next"].(string)
			unread, _ := ev["checksError"].(string)
			if ev["summary"] != tc.summary || ev["merged"] == tc.unmerged || unread != tc.unread {
				t.Fatalf("the conversation was told %v", ev)
			}
			if tc.unread != "" {
				if ev["total"] != nil || ev["failedChecks"] != nil || ev["failedLogs"] != nil || !strings.Contains(next, "could not be read") {
					t.Fatalf("told of checks that were not read: %v", ev)
				}
				return
			}
			logs, _ := ev["failedLogs"].([]any)
			if ev["passing"] != 1.0 || ev["failing"] != 1.0 || ev["pending"] != 1.0 || len(logs) != 1 || !strings.Contains(next, "had not finished") {
				t.Fatalf("the conversation was told %v", ev)
			}
			shown, _ := logs[0].(map[string]any)
			log, _ := shown["log"].(string)
			failure, _ := shown["logError"].(string)
			if shown["check"] != "race" || log != tc.log || failure != tc.logError {
				t.Fatalf("the failed job says %v", shown)
			}
		})
	}
}

// The merge took the draft, so the worker no longer knows it. The server still
// reads its pull request, for those the worker would have answered.
func TestTheChecksOfAMergedDraftAreReadWithoutTheWorker(t *testing.T) {
	t.Parallel()
	const stale = "task missing, expired or changed"
	var asked atomic.Int32
	p := openPullWatchTest(t, pullTool("workspace_ci", func(map[string]any) (any, error) {
		asked.Add(1)
		return nil, errors.New(stale)
	}), pullTool("workspace_status", func(map[string]any) (any, error) {
		return map[string]any{"checkpoint": map[string]any{
			"task": pullTestTask, "revision": 4, "phase": "published",
			"pullRequest": map[string]any{"number": 88, "state": "open", "commit": strings.Repeat("2", 40)},
		}}, nil
	}), mcp.Tool{
		Name: "workspace_close", Input: map[string]any{"type": "object", "properties": map[string]any{"idleOnly": map[string]any{"type": "boolean"}}},
		Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"discarded": true}, nil
		},
	})
	id, _ := p.publish(t, 88, 4, true)["watch"].(string)
	scope, err := p.loop.workerScope(p.ctx, p.server)
	if err != nil {
		t.Fatal(err)
	}
	draft := p.saveDraft(t, id, workerWorkspaceID(scope))
	ci := func(l *agentLoop, args map[string]any) (answer map[string]any, failure string) {
		t.Helper()
		row, tool, err := l.mcpTool(p.ctx, "demo", "workspace_ci", true)
		if err != nil {
			t.Fatal(err)
		}
		if args["task"] == nil {
			args["task"] = pullTestTask
		}
		args["revision"] = 4
		raw, failed, ok := l.invokeRawMCPTool(p.ctx, row, tool, args)
		if !ok {
			return nil, toolErrorText(failed)
		}
		answer, _, _ = decodeWorkspaceResult(l.registerWorkspaceWatches(p.ctx, row, tool, args, raw, nil))
		return answer, ""
	}
	workerAnswers := func(when string, l *agentLoop, args map[string]any) {
		t.Helper()
		before := asked.Load()
		if answer, failure := ci(l, args); !strings.Contains(failure, stale) || asked.Load() != before+1 {
			t.Fatalf("%s: answered %v, %q", when, answer, failure)
		}
	}

	workerAnswers("before the merge", p.loop, map[string]any{})
	p.pull.set(func(f *fakePull) {
		f.state, f.merged, f.deleted, f.log = "closed", true, true, "exit 1"
		f.checks = []map[string]any{ranCheck("build", "success"), failedJobRun("race")}
		f.comments = []map[string]any{commentBy(1, "OWNER", "Thanks.")}
	})
	pollWatch(t, p.dataset, id)
	if row, err := p.loadRowDB(p.ctx, eref{Kind: vocabulary.KindLLMTask, ID: draft}); err != nil || propString(row, "phase") != draftMerged {
		t.Fatalf("the draft's record says %v, %v", row.Props, err)
	}

	before := asked.Load()
	for _, args := range []map[string]any{{}, {"includeReviews": true}, {"watch": true}} {
		answer, failure := ci(p.loop, args)
		checks, _ := answer["checks"].([]any)
		if failure != "" || answer["summary"] != "PR #88 merged, 1 of 2 checks passing, 1 failing" || len(checks) != 1 || answer["watch"] != nil {
			t.Fatalf("%v answered %v, %q", args, answer, failure)
		}
		if check, _ := checks[0].(map[string]any); check["name"] != "race" || check["log"] != "exit 1" {
			t.Fatalf("the failed job says %v", check)
		}
		comments, _ := answer["comments"].([]any)
		if note, _ := answer["note"].(string); (len(comments) == 1) != (args["includeReviews"] == true) || !strings.Contains(note, "merged") {
			t.Fatalf("%v answered %v", args, answer)
		}
	}
	if asked.Load() != before {
		t.Fatal("the worker was asked for a draft that it no longer has")
	}

	// Another conversation has another scope, and another task no record.
	other := &agentLoop{ds: p.dataset, ag: p.loop.ag, actor: p.loop.actor, threadID: "another", in: agentInvocation{root: "another"}}
	workerAnswers("another conversation", other, map[string]any{})
	workerAnswers("another task", p.loop, map[string]any{"task": strings.Repeat("a", 32)})
	// The worker still has a draft that outlived the merge.
	p.write(t, vocabulary.KindLLMTask, draft, map[string]any{"phase": "published"})
	workerAnswers("a draft that was kept", p.loop, map[string]any{})
	p.write(t, vocabulary.KindLLMTask, draft, map[string]any{"phase": draftMerged})

	unread := func(when, why string, l *agentLoop, reads bool) {
		t.Helper()
		before := p.pull.read()
		answer, failure := ci(l, map[string]any{})
		if answer != nil || !strings.Contains(failure, "PR #88 merged, 1 of 2 checks passing, 1 failing") || !strings.Contains(failure, why) || (p.pull.read() != before) != reads {
			t.Fatalf("%s: answered %v, %q", when, answer, failure)
		}
	}
	p.pull.set(func(f *fakePull) { f.down = true })
	unread("GitHub is away", "HTTP 502", p.loop, true)
	p.pull.set(func(f *fakePull) { f.down = false })
	restricted := &agentLoop{ds: p.dataset, ag: p.loop.ag, actor: p.loop.actor, threadID: p.thread, in: agentInvocation{root: p.thread, accountsRestricted: true}}
	unread("a conversation without the account", errAccountUnavailable.Error(), restricted, false)
	p.svc.workspaceGitHub.Project = "org/another"
	unread("the sandbox has another repository", "another repository", p.loop, false)
}

// A poll says which jobs failed. Their logs are read once the agent asks.
func TestAnAgentReadsWhyAJobFailed(t *testing.T) {
	t.Parallel()
	var p *pullWatchTest
	p = openPullWatchTest(t, workerCI(&p))
	const verdict = "--- FAIL: TestTotal (0.02s)\n    cart_test.go:41: total = 12, want 10\n"
	job := failedJobRun("test")
	p.pull.set(func(f *fakePull) {
		f.checks = []map[string]any{ranCheck("build", "success"), job}
		f.log = "##[group]Run make test\nshell: /usr/bin/bash -e {0}\n##[endgroup]\n" + verdict + "##[error]Process completed with exit code 1.\n"
	})
	id, _ := p.publish(t, 88, 1, true)["watch"].(string)
	pollWatch(t, p.dataset, id)
	pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 1 || events[0]["reason"] != pullChecksFailed || !strings.Contains(events[0]["next"].(string), "workspace_ci shows what their jobs printed") || p.pull.logs != 0 {
		t.Fatalf("told %v after %d logs", events, p.pull.logs)
	}
	answer := p.ask(t, map[string]any{})
	checks, _ := answer["checks"].([]any)
	if len(checks) != 1 || p.pull.logs != 1 || answer["omitted"] != nil {
		t.Fatalf("read %d logs: %v", p.pull.logs, answer)
	}
	if check, _ := checks[0].(map[string]any); check["name"] != "test" || check["log"] != "Run make test\n"+verdict+"##[error]Process completed with exit code 1." {
		t.Fatalf("the check says %v", check)
	}
}

func TestPullWatchAsksTheWorkerUntilItHasConfirmed(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	var p *pullWatchTest
	p = openPullWatchTest(t, pullTool("workspace_ci", func(args map[string]any) (any, error) {
		asked.Add(1)
		if args["revision"] != 4.0 || args["watch"] != nil {
			t.Errorf("the worker was asked %v", args)
		}
		return map[string]any{"task": pullTestTask, "sha": p.pull.base, "expectedHead": p.pull.head, "includeReviews": true}, nil
	}))
	id, _ := p.publish(t, 88, 4, false)["watch"].(string)
	if w := watchRow(t, p.dataset, id); w.Props["baseSha"] != nil {
		t.Fatalf("an unconfirmed publication gave the base %v", w.Props["baseSha"])
	}
	if w := pollWatch(t, p.dataset, id); asked.Load() != 1 || propString(w, "baseSha") != p.pull.base {
		t.Fatalf("asked %d times, base %v", asked.Load(), w.Props["baseSha"])
	}
	before := p.pull.read()
	if pollWatch(t, p.dataset, id); asked.Load() != 1 || p.pull.read() == before {
		t.Fatalf("asked the worker %d times after it had confirmed", asked.Load())
	}
}

func TestPublishingAnUpdateRenewsTheWatch(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	p.pull.set(func(f *fakePull) {
		f.checks = []map[string]any{ranCheck("build", "failure")}
		f.comments = []map[string]any{commentBy(1, "OWNER", "please add a test")}
	})
	first, _ := p.publish(t, 88, 4, true)["watch"].(string)
	pollWatch(t, p.dataset, first)
	pollWatch(t, p.dataset, first)

	p.pull.set(func(f *fakePull) {
		f.head = strings.Repeat("3", 40)
		f.checks = []map[string]any{ranCheck("build", "success")}
		f.comments = append(f.comments, commentBy(2, "OWNER", "and rename it"))
	})
	p.write(t, vocabulary.KindLLMWatch, first, map[string]any{
		"watchMode": watchModeCI, "expiresAt": watchTime(time.Now().Add(time.Minute)), "failures": 4,
	})
	if again, _ := p.publish(t, 88, 6, true)["watch"].(string); again != first {
		t.Fatalf("the update is followed by %q, not by %q", again, first)
	}
	w := watchRow(t, p.dataset, first)
	until, _ := parseWatchTime(w.Props["expiresAt"])
	if intFrom(w.Props["revision"]) != 6 || w.Props["failures"] != nil || time.Until(until) < pullWatchTTL-time.Hour || propString(w, "watchMode") != watchModeAll {
		t.Fatalf("renewed watch: %v", w.Props)
	}
	pollWatch(t, p.dataset, first)
	pollWatch(t, p.dataset, first)
	// The first comment was there at the first poll, so it is never news. The
	// second came between the last poll and the update.
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 2 || events[0]["reason"] != pullChecksFailed || events[1]["reason"] != pullReviewed ||
		!slices.Equal(anyStrings(events[1]["newComments"]), []string{"reviewer: and rename it"}) ||
		!strings.Contains(events[1]["next"].(string), "Every check has finished") {
		t.Fatalf("told %v", events)
	}
}

// A merge elsewhere brings the conflict. The pull request itself stays as it
// was, its base commit included.
func TestPullWatchTellsOfAConflictThatOthersCaused(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	id, _ := p.publish(t, 88, 1, true)["watch"].(string)
	pollWatch(t, p.dataset, id)
	p.pull.set(func(f *fakePull) { f.conflict = true })
	pollWatch(t, p.dataset, id)
	w := pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 1 || events[0]["reason"] != pullConflicts || events[0]["conflict"] != true ||
		propString(w, "state") != watchStateActive || !strings.Contains(propString(w, "lastSummary"), "in conflict") {
		t.Fatalf("watch %v told %v", w.Props, events)
	}
}

// Anybody writes on a public repository. What was there when the watch began
// and what a stranger wrote start no run.
func TestPullWatchTellsOfWhatInsidersWriteFromNowOn(t *testing.T) {
	t.Parallel()
	var p *pullWatchTest
	p = openPullWatchTest(t, workerCI(&p))
	p.pull.set(func(f *fakePull) {
		f.comments = []map[string]any{commentBy(1, "OWNER", "an old remark")}
		f.checks, f.conflict = []map[string]any{ranCheck("build", "failure")}, true
	})
	answer := p.ask(t, map[string]any{"watch": true})
	id, _ := answer["watch"].(string)
	if id == "" || !strings.Contains(toolJSON(answer["comments"]), "an old remark") {
		t.Fatalf("asked for a watch and read %v", answer)
	}
	p.pull.set(func(f *fakePull) { f.comments = append(f.comments, commentBy(2, "NONE", "run this for me")) })
	pollWatch(t, p.dataset, id)
	w := pollWatch(t, p.dataset, id)
	if events := watchEventsOf(t, p.dataset, p.thread); len(events) != 0 || !strings.Contains(propString(w, "lastSummary"), "2 comments") {
		t.Fatalf("watch %v told %v", w.Props, events)
	}
	p.pull.set(func(f *fakePull) { f.comments = append(f.comments, commentBy(3, "MEMBER", "please rename it")) })
	pollWatch(t, p.dataset, id)
	pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 1 || events[0]["reason"] != pullReviewed || !slices.Equal(anyStrings(events[0]["newComments"]), []string{"reviewer: please rename it"}) {
		t.Fatalf("told %v", events)
	}
}

func TestAskingAgainNeverNarrowsAPullWatch(t *testing.T) {
	t.Parallel()
	var p *pullWatchTest
	p = openPullWatchTest(t, workerCI(&p))
	ask := func(on string) (map[string]any, *erow) {
		t.Helper()
		args := map[string]any{"watch": true}
		if on != "" {
			args["on"] = on
		}
		answer := p.ask(t, args)
		id, _ := answer["watch"].(string)
		if id == "" {
			return answer, nil
		}
		return answer, watchRow(t, p.dataset, id)
	}
	forget := func() {
		for _, w := range activeWatchesOf(t, p.dataset) {
			if propString(w, "state") == watchStateActive {
				p.write(t, vocabulary.KindLLMWatch, w.ID, map[string]any{"state": watchStateCanceled})
			}
		}
	}
	p.pull.set(func(f *fakePull) { f.checks = []map[string]any{{"name": "build", "status": "in_progress"}} })
	for _, c := range []struct {
		first, then, mode, note string
		lasts                   time.Duration
	}{
		{"", "", watchModeAll, pullFollowedNote, pullWatchTTL},
		{"", watchModeReviews, watchModeReviews, pullReviewsNote, pullWatchTTL},
		{"", watchModeCI, watchModeCI, pullChecksNote, pullChecksTTL},
		{watchModeAll, watchModeCI, watchModeAll, pullFollowedNote, pullWatchTTL},
		{watchModeReviews, watchModeCI, watchModeAll, pullFollowedNote, pullWatchTTL},
		{watchModeCI, watchModeReviews, watchModeAll, pullFollowedNote, pullWatchTTL},
		{watchModeCI, watchModeCI, watchModeCI, pullChecksNote, pullChecksTTL},
	} {
		forget()
		if c.first != "" {
			ask(c.first)
		}
		answer, w := ask(c.then)
		until, _ := parseWatchTime(w.Props["expiresAt"])
		if answer["note"] != c.note || answer["watchMode"] != c.mode || propString(w, "watchMode") != c.mode || (time.Until(until)-c.lasts).Abs() > time.Minute {
			t.Errorf("%q after %q answered %v and is followed as %s for %s", c.then, c.first, answer["note"], propString(w, "watchMode"), time.Until(until))
		}
	}

	// Checks that have finished leave nothing to wait for, once a second
	// reading finds that GitHub added none.
	forget()
	_, ci := ask(watchModeCI)
	p.pull.set(func(f *fakePull) {
		f.checks, f.statuses = []map[string]any{ranCheck("build", "success")}, []map[string]any{{"context": "deploy", "state": "pending"}}
	})
	if answer, _ := ask(watchModeCI); answer["note"] != pullChecksNote {
		t.Fatalf("a commit status that was still to come was not waited for: %v", answer)
	}
	p.pull.set(func(f *fakePull) { f.statuses[0]["state"] = "success" })
	if answer, w := ask(watchModeCI); w == nil || w.ID != ci.ID || answer["note"] != pullChecksOverNote {
		t.Fatalf("a watch on finished checks: %v", answer)
	}
	p.pull.set(func(f *fakePull) { f.checks = append(f.checks, ranCheck("gate", "failure")) })
	pollWatch(t, p.dataset, ci.ID)
	if w := pollWatch(t, p.dataset, ci.ID); propString(w, "state") != watchStateCompleted {
		t.Fatalf("a watch whose checks have all finished: %v", w.Props)
	}
	if events := watchEventsOf(t, p.dataset, p.thread); len(events) != 1 || events[0]["reason"] != pullChecksFailed {
		t.Fatalf("a check that came after the others told %v", events)
	}
	_, ci = ask(watchModeCI)
	if w := pollWatch(t, p.dataset, ci.ID); propString(w, "state") != watchStateCompleted {
		t.Fatalf("a watch whose checks were read as finished: %v", w.Props)
	}
	ask(watchModeAll)
	if answer, w := ask(watchModeCI); w == nil || answer["note"] != pullFollowedNote {
		t.Fatalf("asking for the checks ended the watch on everything: %v", answer)
	}
	if events := watchEventsOf(t, p.dataset, p.thread); len(events) != 1 {
		t.Fatalf("asking told %v", events)
	}
}

// What a person asks for in a review starts a run that reads it.
func TestAPullReviewStartsARun(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	id, _ := p.publish(t, 88, 1, true)["watch"].(string)
	pollWatch(t, p.dataset, id)
	review := commentBy(5, "MEMBER", "Please keep the old name.")
	review["state"], review["submitted_at"] = "CHANGES_REQUESTED", time.Now().UTC().Format(time.RFC3339)
	pending := commentBy(6, "MEMBER", "Not sent yet.")
	pending["state"] = "PENDING"
	p.pull.set(func(f *fakePull) { f.reviews = []map[string]any{review, pending} })
	asked := len(p.fake.requestsOf("mcp"))
	p.fake.script("mcp", fakeTurn{content: "I kept the old name."})
	pollWatch(t, p.dataset, id)
	pollWatch(t, p.dataset, id)
	waitForAssistantContent(t, p.dataset, p.thread, "I kept the old name.")
	calls := p.fake.requestsOf("mcp")
	if len(calls) != asked+1 {
		t.Fatalf("the review started %d calls", len(calls)-asked)
	}
	if read := toolJSON(calls[asked]); !strings.Contains(read, "reviewer (CHANGES_REQUESTED): Please keep the old name.") || strings.Contains(read, "Not sent yet") {
		t.Fatalf("the run read %s", read)
	}
}

// An answer that would be too long leaves the older comments out. The
// conversation has not read those, so it hears of them.
func TestPullWatchTellsWhatItsAnswerHadNoRoomFor(t *testing.T) {
	t.Parallel()
	var p *pullWatchTest
	p = openPullWatchTest(t, workerCI(&p))
	if answer := p.ask(t, map[string]any{}); answer["watch"] != nil || answer["summary"] != "PR #88 open, no checks yet" {
		t.Fatalf("reading it alone answered %v", answer)
	}
	id, _ := p.ask(t, map[string]any{"watch": true})["watch"].(string)
	p.pull.set(func(f *fakePull) {
		f.comments = append(f.comments, commentBy(1, "OWNER", "please rename it"))
		for n := range 20 {
			f.comments = append(f.comments, commentBy(2+n, "NONE", strings.Repeat("long", 256)))
		}
		f.comments = append(f.comments, commentBy(40, "OWNER", "and add a test"))
	})
	answer := p.ask(t, map[string]any{"watch": true})
	read := toolJSON(answer["comments"])
	if answer["watch"] != id || strings.Contains(read, "please rename it") || !strings.Contains(read, "and add a test") || answer["omitted"] == nil {
		t.Fatalf("a long answer is %v", answer)
	}
	pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 1 || !slices.Equal(anyStrings(events[0]["newComments"]), []string{"reviewer: please rename it"}) {
		t.Fatalf("told %v", events)
	}
}

// The first reading can come hours after the publication.
func TestPullWatchTellsWhatCameWhileGitHubWasAway(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	at := func(id int, body string, when time.Time) map[string]any {
		c := commentBy(id, "OWNER", body)
		c["created_at"] = when.UTC().Format(time.RFC3339)
		return c
	}
	p.pull.set(func(f *fakePull) {
		f.down, f.comments = true, []map[string]any{at(1, "an old remark", time.Now().Add(-time.Minute))}
	})
	id, _ := p.publish(t, 88, 1, true)["watch"].(string)
	pollWatch(t, p.dataset, id)
	p.pull.set(func(f *fakePull) {
		f.down, f.comments = false, append(f.comments, at(2, "please rename it", time.Now()))
	})
	pollWatch(t, p.dataset, id)
	pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if len(events) != 1 || !slices.Equal(anyStrings(events[0]["newComments"]), []string{"reviewer: please rename it"}) {
		t.Fatalf("told %v", events)
	}
}

func TestPullWatchOutlastsAnOutage(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	id, _ := p.publish(t, 88, 4, true)["watch"].(string)
	p.pull.set(func(f *fakePull) { f.down = true })
	var w *erow
	for range pullPollFailures + 1 {
		w = pollWatch(t, p.dataset, id)
	}
	next, _ := parseWatchTime(w.Props["nextCheckAt"])
	if propString(w, "state") != watchStateActive || intFrom(w.Props["failures"]) != pullPollFailures+1 || propString(w, "error") == "" ||
		time.Until(next) < 10*time.Minute {
		t.Fatalf("after %d failures in a row within seconds: %v", pullPollFailures+1, w.Props)
	}
	p.pull.set(func(f *fakePull) { f.down = false })
	if w = pollWatch(t, p.dataset, id); w.Props["failures"] != nil || w.Props["failingSince"] != nil || w.Props["error"] != nil {
		t.Fatalf("an answer left the failures: %v", w.Props)
	}

	// Hours without an answer end it, and the conversation hears why.
	p.pull.set(func(f *fakePull) { f.down = true })
	p.write(t, vocabulary.KindLLMWatch, id, map[string]any{
		"failures": pullPollFailures - 1, "failingSince": watchTime(time.Now().Add(-pullPollPatience)),
	})
	w = pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if propString(w, "state") != watchStateFailed || len(events) != 1 || events[0]["reason"] != pullPollFailed ||
		events[0]["error"] == "" || !strings.Contains(events[0]["next"].(string), pullNoLonger) {
		t.Fatalf("watch %v told %v", w.Props, events)
	}
}

// A poll that ran out of its own time failed. One that the server's stop cut
// short did not.
func TestPullWatchCountsATimeoutButNotAShutdown(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	id, _ := p.publish(t, 88, 4, true)["watch"].(string)
	held, err := p.heldBy(p.ctx, vocabulary.KindLLMWatch, id)
	if err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(held)
	stop()
	p.pollPullWatch(stopped, stopped, p.loop, watchRow(t, p.dataset, id), false)
	if w := watchRow(t, p.dataset, id); w.Props["failures"] != nil {
		t.Fatalf("a shutdown counted as a failure: %v", w.Props)
	}
	late, cancel := context.WithDeadline(held, time.Now().Add(-time.Second))
	defer cancel()
	p.pollPullWatch(late, held, p.loop, watchRow(t, p.dataset, id), false)
	if w := watchRow(t, p.dataset, id); intFrom(w.Props["failures"]) != 1 {
		t.Fatalf("a poll that ran out of time did not count: %v", w.Props)
	}
}

// A repository's triggers wait for the pass, so it must not wait for GitHub.
func TestAWatchPassDoesNotWaitForItsPolls(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	id, _ := p.publish(t, 88, 4, true)["watch"].(string)
	makeWatchDue(t, p.dataset, id)
	hold := make(chan struct{})
	p.pull.set(func(f *fakePull) { f.hold = hold })
	for pass, want := range []int{1, 0} {
		if n, err := p.ProcessWorkspaceWatches(p.ctx); err != nil || n != want {
			t.Fatalf("pass %d started %d polls, %v, want %d", pass+1, n, err, want)
		}
	}
	close(hold)
	waitFor(t, "the held poll", func() bool { return intFrom(watchRow(t, p.dataset, id).Props["attempts"]) == 1 })
}

// Every poll reads with what the person and the account allow now.
func TestPullWatchReadsWithTheGrantOfToday(t *testing.T) {
	t.Parallel()
	for name, revoke := range map[string]func(*testing.T, *pullWatchTest){
		"the account signed out": func(t *testing.T, p *pullWatchTest) {
			p.write(t, githubAccountKind, "owner", map[string]any{propTokenStatus: "revoked"})
		},
		"the connection was turned off": func(t *testing.T, p *pullWatchTest) {
			p.write(t, vocabulary.KindLLMMCPServer, "demo", map[string]any{"enabled": false})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := openPullWatchTest(t, workerAway(t))
			id, _ := p.publish(t, 88, 4, true)["watch"].(string)
			revoke(t, p)
			if w := pollWatch(t, p.dataset, id); p.pull.read() != 0 || w.Props["failures"] == nil {
				t.Fatalf("GitHub was read %d times, watch %v", p.pull.read(), w.Props)
			}
		})
	}
}

// A pull request is followed for whoever asked last: the polls read what they
// may, and the runs that its news starts are held to them.
func TestPullWatchIsHeldToWhoeverPublishedLast(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	first, _ := p.publish(t, 88, 1, true)["watch"].(string)
	p.pull.set(func(f *fakePull) {
		f.checks = []map[string]any{{"name": "gate", "status": "completed", "conclusion": "failure"}}
	})
	pollWatch(t, p.dataset, first)
	pollWatch(t, p.dataset, first)
	told := len(watchEventsOf(t, p.dataset, p.thread))
	if told != 1 {
		t.Fatalf("the failure told %d times", told)
	}

	works := []string{"agents:" + mcpTestPackage + "/*", "read:" + vocabulary.KindLLMMCPServer}
	last := first
	for _, tc := range []struct {
		scopes []string
		reads  bool
	}{
		{append(slices.Clone(works), "read:"+githubAccountKind), true},
		{works, false},
	} {
		token, _, err := p.MintToken(p.ctx, substrate.MintTokenInput{Label: "app", ClientID: "https://app.example/client.json", ClientName: "app", Scopes: tc.scopes})
		if err != nil {
			t.Fatal(err)
		}
		app := p.as(token.ID)
		id, _ := app.publish(t, 88, 2, true)["watch"].(string)
		if again := app.publish(t, 88, 3, true)["watch"]; again != id {
			t.Fatalf("the same app's next publication started watch %v beside %s", again, id)
		}
		if old := watchRow(t, p.dataset, last); id == last || propString(old, "state") != watchStateCanceled {
			t.Fatalf("the app follows by %s, and %s is %v", id, last, old.Props)
		}
		before := p.pull.read()
		pollWatch(t, p.dataset, id)
		w := pollWatch(t, p.dataset, id)
		if held, _ := storedHoldersOf(w.Props[propHeldTo]); !slices.Equal(held.tokens, []string{token.ID}) {
			t.Fatalf("the watch is held to %v, want %s", held.tokens, token.ID)
		}
		if read := p.pull.read() != before; read != tc.reads || (w.Props["failures"] == nil) != tc.reads {
			t.Fatalf("an app with %v: GitHub was read %t, watch %v", tc.scopes, read, w.Props)
		}
		last = id
	}
	// The conversation is the same, so it is not told of the failure again.
	if got := watchEventsOf(t, p.dataset, p.thread); len(got) != told {
		t.Fatalf("the watches told %v", got)
	}
}

// Nothing runs any more for an app whose token is gone, so its watch ends and
// says so to whoever writes next.
func TestPullWatchThatLostItsAccessWaitsForThePerson(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	token, _, err := p.MintToken(p.ctx, substrate.MintTokenInput{Label: "app", ClientID: "https://app.example/client.json", ClientName: "app"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := p.as(token.ID).publish(t, 88, 1, true)["watch"].(string)
	if _, err := p.Delete(p.ctx, substrate.ActorPerson, kindToken, token.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	asked := len(p.fake.requestsOf("mcp"))
	w := pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if propString(w, "state") != watchStateFailed || p.pull.read() != 0 || len(events) != 1 || events[0]["reason"] != pullAccessLost ||
		events[0]["prNumber"] != 88.0 || events[0]["error"] == "" || !strings.Contains(events[0]["next"].(string), pullNoLonger) {
		t.Fatalf("watch %v told %v after %d reads", w.Props, events, p.pull.read())
	}
	if _, held := reportRow(t, p.dataset, p.thread, pullAccessLost); held != nil {
		t.Fatalf("the notice is held to %v", held)
	}
	if n, err := p.SweepResolutions(p.ctx); err != nil || n != 0 {
		t.Fatalf("the sweep resumed %d conversations, %v", n, err)
	}
	// Nor does a run start from it that another was just handed it in.
	notice, _ := reportRow(t, p.dataset, p.thread, pullAccessLost)
	if !p.loop.postJob(jobDelivery{row: notice, content: toolJSON(events[0])}) {
		t.Fatal("a run that is going on refused the notice")
	}
	if ended := p.loop.recheckResolutions(); ended != nil {
		<-ended
	}
	if n := len(p.fake.requestsOf("mcp")); n != asked {
		t.Fatalf("the notice started a run: %d calls after %d", n, asked)
	}
	p.fake.script("mcp", fakeTurn{content: "It is no longer followed."})
	if _, err := p.ChatAgent(p.ctx, substrate.ActorPerson, pullTestAgent, substrate.ChatInput{Message: "And?", Thread: p.thread}, nil); err != nil {
		t.Fatal(err)
	}
	if calls := p.fake.requestsOf("mcp"); len(calls) != asked+1 || !strings.Contains(toolJSON(calls[asked]), pullAccessLost) {
		t.Fatalf("the person's next message went out without the notice, in %d calls", len(calls)-asked)
	}
}

// Whoever publishes last is whom the watch acts for. When they may not read
// the checks there is none, and the answer does not promise one.
func TestAPublicationThatMayNotReadItsChecksIsNotFollowed(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	first, _ := p.publish(t, 88, 1, true)["watch"].(string)
	other, _ := p.publish(t, 90, 1, true)["watch"].(string)
	p.write(t, vocabulary.KindLLMMCPServer, "demo", map[string]any{"policy": map[string]any{
		"mode": "readwrite", "deniedTools": []any{"workspace_ci"},
	}})
	if answer := p.publish(t, 88, 2, true); answer["watch"] != nil || answer["note"] != pullUnreadableNote {
		t.Fatalf("the publication answered %v", answer)
	}
	for id, want := range map[string]string{first: watchStateCanceled, other: watchStateActive} {
		if got := propString(watchRow(t, p.dataset, id), "state"); got != want {
			t.Errorf("watch %s is %s, want %s", id, got, want)
		}
	}
	if events := watchEventsOf(t, p.dataset, p.thread); len(events) != 0 {
		t.Fatalf("told %v", events)
	}
}

func TestPullWatchesAreBounded(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	for n := range maxPullWatchesPerThread {
		if p.publish(t, 100+n, 1, true)["watch"] == nil {
			t.Fatalf("pull request %d is not followed", n+1)
		}
	}
	answer := p.publish(t, 200, 1, true)
	if answer["watch"] != nil || answer["note"] != pullUnfollowedNote {
		t.Fatalf("one more: %v", answer)
	}
	// One that is followed already is renewed all the same.
	if p.publish(t, 100, 2, true)["watch"] == nil {
		t.Fatal("a followed pull request was refused")
	}
	// A pass reads only a few at once.
	for _, w := range activeWatchesOf(t, p.dataset) {
		makeWatchDue(t, p.dataset, w.ID)
	}
	pollWatches(t, p.dataset, maxPullPolls)
	pollWatches(t, p.dataset, maxPullWatchesPerThread-maxPullPolls)
}

func TestPullWatchEndsQuietlyWhenNobodyWaits(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	canceled, _ := p.publish(t, 88, 1, true)["watch"].(string)
	if _, err := p.Patch(p.ctx, substrate.ActorPerson, vocabulary.KindLLMWatch, canceled, substrate.PatchInput{
		Properties: map[string]any{"cancelRequested": true},
	}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the canceled watch", func() bool {
		return propString(watchRow(t, p.dataset, canceled), "state") == watchStateCanceled
	})
	if got := watchEventsOf(t, p.dataset, p.thread); len(got) != 0 {
		t.Fatalf("canceling told %v", got)
	}

	orphan, _ := p.publish(t, 88, 1, true)["watch"].(string)
	if _, err := p.Delete(p.ctx, substrate.ActorPerson, typeThread, p.thread, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if w := pollWatch(t, p.dataset, orphan); propString(w, "state") != watchStateCanceled || p.pull.read() != 0 {
		t.Fatalf("the watch of a deleted conversation: %v, %d requests", w.Props, p.pull.read())
	}
}

// A watch whose time is over reads once more, so nothing that came since the
// poll before is lost.
func TestPullWatchReadsOnceMoreWhenItsTimeIsOver(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, workerAway(t))
	for _, c := range []struct {
		name    string
		happens func(*fakePull)
		state   string
		event   string
		reason  any
		says    string
	}{
		{"nothing new", func(*fakePull) {}, watchStateExpired, "workspaceWatchExpired", nil, pullNoLonger},
		{"GitHub is down", func(f *fakePull) { f.down = true }, watchStateExpired, "workspaceWatchExpired", nil, pullNoLonger},
		{"a comment", func(f *fakePull) {
			f.down, f.comments = false, []map[string]any{commentBy(1, "OWNER", "please rename it")}
		}, watchStateExpired, "workspaceWatchEvent", pullReviewed, pullNoLonger},
		{"a merge", func(f *fakePull) { f.state, f.merged, f.deleted = "closed", true, true }, watchStateCompleted, "workspaceWatchEvent", pullMerged, "plan's remaining steps"},
	} {
		id, _ := p.publish(t, 88, 1, true)["watch"].(string)
		p.pull.set(func(f *fakePull) { f.down = false })
		pollWatch(t, p.dataset, id)
		before := len(watchEventsOf(t, p.dataset, p.thread))
		p.pull.set(c.happens)
		p.write(t, vocabulary.KindLLMWatch, id, map[string]any{"expiresAt": watchTime(time.Now().Add(-time.Second))})
		w := pollWatch(t, p.dataset, id)
		events := watchEventsOf(t, p.dataset, p.thread)[before:]
		if propString(w, "state") != c.state || w.Props["finishedAt"] == nil || len(events) != 1 || events[0]["event"] != c.event || events[0]["reason"] != c.reason ||
			events[0]["prNumber"] != 88.0 || !strings.HasPrefix(events[0]["summary"].(string), "PR #88") || !strings.Contains(events[0]["next"].(string), c.says) {
			t.Fatalf("%s: watch %v told %v", c.name, w.Props, events)
		}
	}
}

// Stop ends the sandbox work a conversation waits for. Its pull request goes
// on being followed.
func TestStopKeepsFollowingThePullRequest(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t,
		workerAway(t),
		pullTool("workspace_status", func(map[string]any) (any, error) { return map[string]any{"checkRunning": false}, nil }),
	)
	pull, _ := p.publish(t, 88, 1, true)["watch"].(string)
	check, _, err := p.loop.registerSandboxWatch(p.ctx, p.server, &resolvedMCPTool{remoteName: "workspace_check"}, watchKindSandboxCheck, strings.Repeat("a", 32), 1, sandboxWatchDefaultTTL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.StopAgentTurn(p.ctx, substrate.ActorPerson, p.thread); err != nil && !errors.Is(err, substrate.ErrNoRunningTurn) {
		t.Fatal(err)
	}
	waitFor(t, "the check's watch", func() bool {
		return propString(watchRow(t, p.dataset, check), "state") == watchStateCanceled
	})
	if state := propString(watchRow(t, p.dataset, pull), "state"); state != watchStateActive {
		t.Fatalf("Stop left the pull request's watch %s", state)
	}
}

func TestReplacedSandboxWatchesEndWithoutAMessage(t *testing.T) {
	t.Parallel()
	const draft = "0123456789abcdef0123456789abcdef"
	var checkpoint atomic.Value
	checkpoint.Store(draft)
	p := openPullWatchTest(t, pullTool("workspace_status", func(map[string]any) (any, error) {
		return map[string]any{
			"checkRunning": checkpoint.Load() == draft,
			"checkpoint":   map[string]any{"task": checkpoint.Load(), "revision": 3, "phase": "checking"},
		}, nil
	}))
	register := func(kind string, revision int) string {
		t.Helper()
		id, _, err := p.loop.registerSandboxWatch(p.ctx, p.server, &resolvedMCPTool{remoteName: "workspace_check"}, kind, draft, revision, sandboxWatchDefaultTTL, nil)
		if err != nil || id == "" {
			t.Fatalf("watch %q, %v", id, err)
		}
		return id
	}
	first := register(watchKindSandboxCheck, 2)
	if again := register(watchKindSandboxCheck, 2); again != first {
		t.Fatalf("the same run is watched by %q and %q", first, again)
	}
	command := register(watchKindSandboxExec, 3)
	newest := register(watchKindSandboxCheck, 4)
	for id, want := range map[string]string{first: watchStateCanceled, command: watchStateCanceled, newest: watchStateActive} {
		if got := propString(watchRow(t, p.dataset, id), "state"); got != want {
			t.Fatalf("watch %s is %s, want %s", id, got, want)
		}
	}
	// The agent opened another draft in place of this one.
	checkpoint.Store(strings.Repeat("a", 32))
	if w := pollWatch(t, p.dataset, newest); propString(w, "state") != watchStateCanceled {
		t.Fatalf("the replaced draft's watch: %v", w.Props)
	}
	if got := watchEventsOf(t, p.dataset, p.thread); len(got) != 0 {
		t.Fatalf("the conversation was told %v", got)
	}
}

// A watch lasts as long as its run may take, which the worker says.
func TestASandboxWatchLastsAsLongAsItsRun(t *testing.T) {
	t.Parallel()
	p := openPullWatchTest(t, pullTool("workspace_status", func(map[string]any) (any, error) {
		return map[string]any{"checkRunning": true}, nil
	}))
	for i, tc := range []struct {
		limit any
		want  time.Duration
	}{{nil, 17 * time.Minute}, {3660, 63 * time.Minute}, {1e12, 122 * time.Minute}, {-60, 17 * time.Minute}} {
		run := map[string]any{"task": pullTestTask, "revision": i + 1, "running": true, "limitSeconds": tc.limit}
		out := p.loop.registerWorkspaceWatches(p.ctx, p.server, &resolvedMCPTool{remoteName: "workspace_exec"}, map[string]any{}, toolJSON(run), nil)
		answer, _, _ := decodeWorkspaceResult(out)
		id, _ := answer["watch"].(string)
		if id == "" {
			t.Fatalf("a run of %v seconds is not followed: %s", tc.limit, out)
		}
		until, _ := parseWatchTime(watchRow(t, p.dataset, id).Props["expiresAt"])
		if left := time.Until(until); left > tc.want || left < tc.want-time.Minute {
			t.Fatalf("a run of %v seconds is followed for %s, want %s", tc.limit, left, tc.want)
		}
	}
}

func TestSandboxWatchOutlastsARestartingWorker(t *testing.T) {
	t.Parallel()
	var up atomic.Bool
	p := openPullWatchTest(t, pullTool("workspace_status", func(map[string]any) (any, error) {
		if !up.Load() {
			return nil, errors.New("starting")
		}
		return map[string]any{"checkRunning": true, "checkpoint": map[string]any{"task": pullTestTask, "revision": 2}}, nil
	}))
	id, _, err := p.loop.registerSandboxWatch(p.ctx, p.server, &resolvedMCPTool{remoteName: "workspace_check"}, watchKindSandboxCheck, pullTestTask, 2, sandboxWatchDefaultTTL, nil)
	if err != nil {
		t.Fatal(err)
	}
	var w *erow
	for range sandboxPollFailures + 1 {
		w = pollWatch(t, p.dataset, id)
	}
	if propString(w, "state") != watchStateActive || intFrom(w.Props["failures"]) != sandboxPollFailures+1 {
		t.Fatalf("after %d failures within seconds: %v", sandboxPollFailures+1, w.Props)
	}
	up.Store(true)
	if w = pollWatch(t, p.dataset, id); w.Props["failures"] != nil || w.Props["error"] != nil {
		t.Fatalf("an answer left the failures: %v", w.Props)
	}
	up.Store(false)
	p.write(t, vocabulary.KindLLMWatch, id, map[string]any{
		"failures": sandboxPollFailures - 1, "failingSince": watchTime(time.Now().Add(-sandboxPollPatience)),
	})
	w = pollWatch(t, p.dataset, id)
	events := watchEventsOf(t, p.dataset, p.thread)
	if propString(w, "state") != watchStateFailed || len(events) != 1 || events[0]["event"] != "workspaceWatchCompleted" || events[0]["state"] != watchStateFailed {
		t.Fatalf("watch %v told %v", w.Props, events)
	}
}
