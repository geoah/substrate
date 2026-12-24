package agentgithub

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// printed is a job's log as GitHub keeps it: a byte order mark, and the time
// before each line.
func printed(blocks ...string) string {
	var b strings.Builder
	b.WriteString("\ufeff")
	for _, block := range blocks {
		for line := range strings.SplitSeq(block, "\n") {
			b.WriteString("2026-06-13T09:00:00.1234567Z " + line + "\r\n")
		}
	}
	return b.String()
}

// runs is what the runner writes before a step's command.
func runs(command string) string {
	return "##[group]Run " + command + "\n\x1b[36;1m" + command + "\x1b[0m\nshell: /usr/bin/bash -e {0}\nenv:\n  CI: true\n##[endgroup]"
}

func noise(lines int) string {
	var b strings.Builder
	for n := range lines {
		fmt.Fprintf(&b, "2026/06/13 09:00:00 INFO served a request number=%d\n", n)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func TestAJobsLogSaysWhyItFailed(t *testing.T) {
	const ended = "##[error]Process completed with exit code 1."
	const total = "--- FAIL: TestTotal (0.02s)\n    cart_test.go:41: total = 12, want 10"
	handled := "Error: refused as expected 0"
	for n := range 199 {
		handled += fmt.Sprintf("\nError: refused as expected %d", n+1)
	}
	for name, c := range map[string]struct {
		log  string
		says []string // in this order
		not  []string
	}{
		"a test between thousands of lines": {
			log: printed(runs("make test"), noise(4000), total, noise(6000), "FAIL\nFAIL\texample.com/shop/cart\t4.2s",
				strings.TrimSuffix(strings.Repeat("ok  \texample.com/shop/stock\t0.1s\n?   \texample.com/shop/api\t[no test files]\n", 40), "\n"), "FAIL", ended,
				"Post job cleanup.\nfatal: not a git repository"),
			says: []string{"Run make test\n", total, "[5984 lines left out]\n", "number=5999\nFAIL\nFAIL\texample.com/shop/cart\t4.2s\n[80 lines left out]\nFAIL\n" + ended},
			not:  []string{"shell:", "CI: true", "ok  ", "no test files", "Post job", "fatal", "number=100\n", "2026-06-13T"},
		},
		"a test that says why before its verdict": {
			log:  printed(runs("go test -v ./cart"), "=== RUN   TestTotal\n    cart_test.go:41: total = 12, want 10\n    error: no coupon\n--- FAIL: TestTotal (0.02s)", noise(100), ended),
			says: []string{"Run go test -v ./cart\n    cart_test.go:41: total = 12, want 10\n    error: no coupon\n--- FAIL: TestTotal (0.02s)\n", ended},
		},
		"a package among others": {
			log:  printed(runs("make test"), total, "FAIL\nFAIL\texample.com/shop/cart\t4.2s\nok  \texample.com/shop/stock\t0.1s", noise(100), ended),
			says: []string{"Run make test\n" + total + "\nFAIL\nFAIL\texample.com/shop/cart\t4.2s\n[", ended},
			not:  []string{"ok  "},
		},
		"a subtest": {
			log:  printed(runs("make test"), "--- FAIL: TestCart (0.03s)\n    --- FAIL: TestCart/empty (0.01s)\n        cart_test.go:52: panicked on an empty cart\n--- PASS: TestStock (0.01s)", noise(100), ended),
			says: []string{"--- FAIL: TestCart (0.03s)\n    --- FAIL: TestCart/empty (0.01s)\n        cart_test.go:52: panicked on an empty cart\n", ended},
			not:  []string{"TestStock"},
		},
		"a panic": {
			log:  printed(runs("make test"), "panic: runtime error: index out of range [3] with length 3\n\ngoroutine 7 [running]:\nexample.com/shop/cart.Total(...)\n\t/src/cart/cart.go:18 +0x1d", noise(100), ended),
			says: []string{"panic: runtime error: index out of range [3] with length 3\n\ngoroutine 7 [running]:\nexample.com/shop/cart.Total(...)\n\t/src/cart/cart.go:18 +0x1d\n", ended},
		},
		"a group with a step's title in the output": {
			log:  printed(runs("make test"), "--- FAIL: TestStock (0.01s)\n    stock_test.go:12: sold out\n##[group]Run the cart's tests\n"+total+"\n##[endgroup]\nshell: of an egg", noise(100), ended),
			says: []string{"Run make test\n--- FAIL: TestStock (0.01s)\n    stock_test.go:12: sold out\n[1 line left out]\n" + total + "\n", ended},
		},
		"a step that passed names a failure": {
			log:  printed(runs("make test-the-tests"), "--- FAIL: TestMeantToFail (0.00s)\nok", runs("make lint"), "cmd/shop/main.go:12:3: undefined: total (typecheck)", noise(100), ended),
			says: []string{"Run make lint\ncmd/shop/main.go:12:3: undefined: total (typecheck)\n", ended},
			not:  []string{"TestMeantToFail", "test-the-tests"},
		},
		"two steps": {
			log:  printed(runs("make lint"), "main.go:12:3: undefined: total", ended, runs("make test"), total, ended, runs("make report"), "sent"),
			says: []string{"Run make lint\nmain.go:12:3: undefined: total\n" + ended + "\n\nRun make test\n" + total + "\n" + ended},
			not:  []string{"make report", "sent"},
		},
		"a linter behind a task runner": {
			log:  printed(runs("mise run ci:lint"), "[lint] $ golangci-lint run ./...", noise(100), "[lint] cart/cart.go:12:3: ineffectual assignment to total (ineffassign)\n[lint] \ttotal := 3\n[lint] \t^\n[lint] 1 issues:", noise(100), "[lint] ERROR task failed", ended),
			says: []string{"[lint] cart/cart.go:12:3: ineffectual assignment to total (ineffassign)\n[lint] \ttotal := 3\n[lint] \t^\n[lint] 1 issues:\n", "[lint] ERROR task failed\n" + ended},
		},
		"a type checker": {
			log:  printed(runs("pnpm type-check"), "src/cart.ts(18,7): error TS2322: Type 'string' is not assignable to type 'number'.", noise(100), " ELIFECYCLE  Command failed with exit code 2.", ended),
			says: []string{"src/cart.ts(18,7): error TS2322: Type 'string' is not assignable to type 'number'.\n", " ELIFECYCLE  Command failed with exit code 2.\n" + ended},
		},
		"a JavaScript test": {
			log:  printed(runs("pnpm test"), " \x1b[32m✓\x1b[39m src/stock.test.ts (12 tests)", noise(100), "\x1b[31m⎯⎯⎯⎯ Failed Tests 1 ⎯⎯⎯⎯\x1b[39m\n\n\x1b[41m\x1b[1m FAIL \x1b[22m\x1b[49m src/cart.test.ts > adds up\nAssertionError: expected 12 to be 10 // Object.is equality\n\n- Expected\n+ Received", noise(100), ended),
			says: []string{" FAIL  src/cart.test.ts > adds up\nAssertionError: expected 12 to be 10 // Object.is equality\n\n- Expected\n+ Received\n", ended},
			not:  []string{"\x1b", "✓"},
		},
		"an error under a failed test": {
			log:  printed(runs("pnpm test"), handled, " FAIL  src/cart.test.ts > adds up\nTypeError: Cannot read properties of undefined (reading 'total')\n ❯ src/cart.ts:12:3", noise(100), ended),
			says: []string{"Run pnpm test\nError: refused as expected 0\n", " FAIL  src/cart.test.ts > adds up\nTypeError: Cannot read properties of undefined (reading 'total')\n ❯ src/cart.ts:12:3\n", ended},
		},
		"an assertion after errors that were handled": {
			log:  printed(runs("node --test"), handled, "AssertionError [ERR_ASSERTION]: 12 == 10", noise(100), ended),
			says: []string{"Run node --test\nError: refused as expected 0\n", "AssertionError [ERR_ASSERTION]: 12 == 10\n", ended},
			not:  []string{"expected 199\n"},
		},
		"a compiler that also warns": {
			log:  printed(runs("make"), strings.TrimSuffix(strings.Repeat("src/cart.c:12:3: warning: unused variable 'total'\n", 200), "\n"), "src/cart.c:99:1: error: expected ';' after expression", noise(100), ended),
			says: []string{"Run make\nsrc/cart.c:12:3: warning: unused variable 'total'\n", "src/cart.c:99:1: error: expected ';' after expression\n", ended},
		},
		"a Python script": {
			log:  printed(runs("python3 notes.py"), "Traceback (most recent call last):\n  File \"/src/notes.py\", line 72, in <module>\n    raise ValueError(\"no notes\")\nValueError: no notes", ended),
			says: []string{"Run python3 notes.py\nTraceback (most recent call last):\n  File \"/src/notes.py\", line 72, in <module>\n    raise ValueError(\"no notes\")\nValueError: no notes\n" + ended},
			not:  []string{"left out"},
		},
		"an action": {
			log:  printed("##[group]Run example/check-title@0123456789abcdef\nwith:\n  types: feat\n##[endgroup]", "##[error]No release type found in the title \"Update\"", "Post job cleanup."),
			says: []string{"Run example/check-title@0123456789abcdef\n##[error]No release type found in the title \"Update\""},
			not:  []string{"types: feat", "Post job"},
		},
		"nothing that looks like an error": {
			log:  printed(runs("./deploy"), noise(100), "The cluster refused the new version", ended),
			says: []string{"number=99\nThe cluster refused the new version\n" + ended},
			not:  []string{"number=80\n"},
		},
		"a runner that died": {
			log:  printed(runs("make lint"), "clean", runs("make test"), noise(100)),
			says: []string{"Run make test\n", "number=99"},
			not:  []string{"make lint", "clean", "number=79\n"},
		},
		"what a terminal would have written over": {
			log:  printed(runs("make fetch"), "fetched 10%\rfetched 100%\nerror: disk \xff full", ended),
			says: []string{"Run make fetch\nfetched 100%\nerror: disk \uFFFD full\n" + ended},
			not:  []string{"10%"},
		},
		"an empty log": {log: ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := whyFailed(strings.NewReader(c.log), 3<<10)
			if err != nil {
				t.Fatal(err)
			}
			rest := got
			for _, want := range c.says {
				_, after, found := strings.Cut(rest, want)
				if !found {
					t.Errorf("does not say %q in its place", want)
				}
				rest = after
			}
			if len(c.says) > 0 && rest != "" {
				t.Errorf("goes on with %q", rest)
			}
			for _, not := range c.not {
				if strings.Contains(got, not) {
					t.Errorf("says %q", not)
				}
			}
			if t.Failed() {
				t.Logf("it says:\n%s", got)
			}
		})
	}
}

// What a log says of a failure keeps to its room, however much there is, and
// both its first errors and its end are in it.
func TestAJobsLogKeepsToItsRoom(t *testing.T) {
	var failures, mixed strings.Builder
	for n := range 400 {
		failure := fmt.Sprintf("--- FAIL: TestNumber%d (0.00s)\n    a_test.go:%d: %s\nPASS\n", n, n, strings.Repeat("x", n%90))
		failures.WriteString(failure)
		fmt.Fprintf(&mixed, "%serror: %d\n%s\n", failure, n, noise(errorLines+2))
	}
	long := "main.go:1:1: " + strings.Repeat("é", 4000)
	const ended = "##[error]Process completed with exit code 1."
	for name, log := range map[string]string{
		"many failures":          printed(runs("make test"), failures.String(), ended),
		"many before a long end": printed(runs("make test"), failures.String(), strings.TrimSuffix(strings.Repeat(strings.Repeat("z", maxLogLine-1)+"\n", lastLines), "\n"), ended),
		"many of both kinds":     printed(runs("make test"), mixed.String(), ended),
		"many failed steps":      strings.Repeat(printed(runs("make test"), failures.String(), ended), 4),
		"long lines":             printed(runs("make "+long), long, long, long, ended),
		"one endless line":       printed(runs("make test")) + strings.Repeat("y", 1<<20) + "\n" + printed(ended),
	} {
		for _, limit := range []int{3 << 10, 12 << 10} {
			got, err := whyFailed(strings.NewReader(log), limit)
			if err != nil || len(got) > limit || !strings.HasPrefix(got, "Run make ") || !strings.HasSuffix(got, ended) {
				t.Errorf("%s in %d bytes: %d bytes, %v:\n%.200s … %s", name, limit, len(got), err, got, got[max(len(got)-200, 0):])
			}
			first := map[bool]string{true: "\n--- FAIL: TestNumber0 (", false: "\nmain.go:1:1: éé"}[strings.HasPrefix(name, "many")]
			if name != "one endless line" && !strings.Contains(got, first) {
				t.Errorf("%s in %d bytes leaves out the first:\n%s", name, limit, got)
			}
			if name == "one endless line" && strings.Count(got, "\nyy") != 1 || name == "many before a long end" && strings.Index(got, "\nzz") < limit/2 {
				t.Errorf("%s in %d bytes shows its end more than once, or only that:\n%s", name, limit, got)
			}
		}
	}
	// So does what is kept while the log is read.
	var kept logLines
	for n := range 1000 {
		kept.keep(logLine{n + 1, "error: again"}, 1<<10)
	}
	if kept.size > 1<<10+len("error: again\n") {
		t.Errorf("keeps %d bytes in %d lines", kept.size, len(kept.lines))
	}
	got, err := whyFailed(strings.NewReader(strings.Repeat(printed(runs("make "+long), long, ended, "##[error]And again."), 40)), 3<<10)
	if err != nil || strings.Count(got, "Run make ") != maxLogSteps || !strings.HasSuffix(got, "\n\n[36 later steps failed too]") || len(got) > 3<<10+40 {
		t.Errorf("40 failed steps in %d bytes, %v:\n%s", len(got), err, got)
	}
	if _, err := whyFailed(io.MultiReader(strings.NewReader(printed("a")), brokenOff{}), 100); err == nil {
		t.Error("a log that broke off was taken for whole")
	}
}

type brokenOff struct{}

func (brokenOff) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

// jobStorage is where GitHub keeps the logs of jobs, beside its API.
type jobStorage struct {
	*api
	t *testing.T
	// at is the signed address GitHub sends a reader to, "%s" for the job.
	at      string
	code    int
	log     func(job string) io.Reader
	hangs   bool
	reading sync.Mutex
	read    []string
}

const signedLog = "https://logs1.blob.core.windows.net/actions/%s?sig=SECRET%%2B1"

// keepsLogs makes GitHub keep a log for every job.
func (a *api) keepsLogs(c *Client) *jobStorage {
	s := &jobStorage{api: a, t: a.t, at: signedLog, code: http.StatusOK, log: func(job string) io.Reader {
		return strings.NewReader(printed(runs("make "+job), "error: broke in job "+job, "##[error]Process completed with exit code 1."))
	}}
	answers := a.fault
	a.fault = func(r *http.Request, key string) (int, any) {
		if strings.HasPrefix(key, "GET /actions/jobs/") && strings.HasSuffix(key, "/logs") {
			return http.StatusFound, nil
		}
		return answers(r, key)
	}
	c.http.Transport = s
	return s
}

func (s *jobStorage) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	if r.URL.Host == "api.github.com" {
		res, err := s.api.RoundTrip(r)
		if err == nil && res.StatusCode == http.StatusFound {
			job := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix+"/actions/jobs/"), "/logs")
			at := s.at
			if strings.Contains(at, "%s") {
				at = fmt.Sprintf(at, job)
			}
			res.Header.Set("Location", at)
		}
		return res, err
	}
	job := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	s.reading.Lock()
	s.read = append(s.read, job)
	s.reading.Unlock()
	if r.URL.String() != fmt.Sprintf(signedLog, job) || r.Method != http.MethodGet || r.Header.Get("Authorization") != "" {
		s.t.Errorf("the storage was asked %s %s with %v", r.Method, r.URL, r.Header)
	}
	if s.code == 0 {
		return nil, errors.New("connection refused")
	}
	if s.hangs {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	res := &http.Response{StatusCode: s.code, Header: http.Header{"Location": {"https://logs1.blob.core.windows.net/elsewhere"}}, Body: io.NopCloser(s.log(job)), Request: r}
	return res, nil
}

func failedJob(id int, name, ended string) map[string]any {
	run := passed(name)
	run["id"], run["conclusion"], run["completed_at"], run["app"] = id, "failure", ended, map[string]string{"slug": "github-actions"}
	run["output"] = map[string]any{"title": nil, "summary": nil, "annotations_count": 1}
	return run
}

func TestAFailedJobComesWithWhatItsLogSays(t *testing.T) {
	c, a := setup(t)
	p := openCIPull(a)
	logs := a.keepsLogs(c)
	fine, late, foreign := passed("build"), failedJob(4, "e2e", "2026-06-13T09:09:00Z"), failedJob(5, "coverage", "2026-06-13T09:01:00Z")
	fine["id"], fine["app"], late["conclusion"], foreign["app"] = 2, late["app"], "timed_out", map[string]string{"slug": "a-service"}
	stopped := failedJob(6, "deploy", "2026-06-13T09:01:00Z")
	stopped["conclusion"] = "cancel" + "led"
	p.runs = []map[string]any{fine, failedJob(3, "test", "2026-06-13T09:02:00Z"), late, foreign, stopped}

	read := func(detail Detail) map[string]any {
		t.Helper()
		got, err := c.ChecksDetailed(t.Context(), taskID, baseSHA, detail)
		if err != nil {
			t.Fatal(err)
		}
		return got.(map[string]any)
	}
	if got := read(Detail{Reviews: true}); len(logs.read) != 0 || got["checks"].([]checkRun)[1].Log != "" {
		t.Fatalf("read the logs of %v unasked", logs.read)
	}
	// The log of a finished job does not change, so it is read once.
	for range 2 {
		got := read(Detail{Logs: true})
		if got["logsUnread"] != nil {
			t.Errorf("left out %v", got["logsUnread"])
		}
		for i, run := range got["checks"].([]checkRun) {
			want := ""
			if i == 1 || i == 2 {
				want = fmt.Sprintf("Run make %d\nerror: broke in job %d\n##[error]Process completed with exit code 1.", run.ID, run.ID)
			}
			if run.Log != want || run.LogError != "" || run.Output != nil {
				t.Errorf("%s says %q, %q, %+v", run.Name, run.Log, run.LogError, run.Output)
			}
		}
		slices.Sort(logs.read)
		if !slices.Equal(logs.read, []string{"3", "4"}) {
			t.Errorf("read the logs of %v", logs.read)
		}
	}
	// A job over its time limit is one that was stopped.
	p.runs = []map[string]any{fine, stopped}
	if run := read(Detail{Logs: true})["checks"].([]checkRun)[1]; !strings.HasPrefix(run.Log, "Run make 6\n") {
		t.Errorf("%s says %q, %q", run.Name, run.Log, run.LogError)
	}
}

// A job that gathers the results of the others fails last, and says least.
func TestTheFirstJobsThatFailedAreRead(t *testing.T) {
	c, a := setup(t)
	p := openCIPull(a)
	logs := a.keepsLogs(c)
	logs.log = func(job string) io.Reader {
		return strings.NewReader(printed(runs("make "+job), strings.Repeat("error: "+strings.Repeat("x", 90)+"\n", 900), "##[error]Failed."))
	}
	for n := range 7 {
		p.runs = append(p.runs, failedJob(10+n, fmt.Sprintf("shard %d", n), fmt.Sprintf("2026-06-13T09:0%d:00Z", 9-n)))
	}
	got, err := c.ChecksDetailed(t.Context(), taskID, baseSHA, Detail{Logs: true})
	if err != nil {
		t.Fatal(err)
	}
	size := 0
	for n, run := range got.(map[string]any)["checks"].([]checkRun) {
		size += len(run.Log)
		if (run.Log != "") != (n >= 3) || run.LogError != "" {
			t.Errorf("%s says %.80q, %q", run.Name, run.Log, run.LogError)
		}
	}
	if left := got.(map[string]any)["logsUnread"]; left != 3 || size > logBytes || size < logBytes*3/4 || len(logs.read) != maxLogs {
		t.Errorf("%d bytes of %v, and %v left out", size, logs.read, left)
	}
	// The memory of what they said does not grow.
	for n := range int64(3 * keptLogs) {
		c.logs.put(logKey{100 + n, 1}, "said")
	}
	if text, known := c.logs.get(logKey{99 + 3*keptLogs, 1}); len(c.logs.texts) > keptLogs || !known || text != "said" {
		t.Errorf("keeps %d logs", len(c.logs.texts))
	}
}

func TestALogThatCannotBeReadSaysWhy(t *testing.T) {
	expired, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	const elsewhere, storage = "GitHub keeps the log at an unexpected address", "GitHub's log storage returned HTTP "
	for name, c := range map[string]struct {
		ctx    context.Context
		change func(a *api, s *jobStorage)
		want   string
		reads  int
	}{
		"no permission": {change: answersLog(403), want: "the GitHub account may not read the logs of GitHub Actions"},
		"expired":       {change: answersLog(410), want: "GitHub has no log of this job"},
		"unknown":       {change: answersLog(404), want: "GitHub has no log of this job"},
		"an outage":     {change: answersLog(502), want: "GitHub returned HTTP 502 for the log"},
		"no redirect":   {change: answersLog(200), want: "GitHub returned HTTP 200 for the log"},
		"no answer":     {change: answersLog(0), want: "GitHub request failed"},

		"another host":      {change: sentTo("https://logs.example/%s?sig=SECRET"), want: elsewhere},
		"a similar host":    {change: sentTo("https://xblob.core.windows.net/%s?sig=SECRET"), want: elsewhere},
		"a host in a path":  {change: sentTo("https://logs.example/a.blob.core.windows.net?sig=SECRET"), want: elsewhere},
		"without TLS":       {change: sentTo("http://logs1.blob.core.windows.net/%s?sig=SECRET"), want: elsewhere},
		"another port":      {change: sentTo("https://logs1.blob.core.windows.net:8443/%s?sig=SECRET"), want: elsewhere},
		"with a user":       {change: sentTo("https://a:b@logs1.blob.core.windows.net/%s?sig=SECRET"), want: elsewhere},
		"GitHub's own host": {change: sentTo("https://api.github.com/%s?sig=SECRET"), want: elsewhere},
		"no address":        {change: sentTo(""), want: elsewhere},
		"a broken address":  {change: sentTo("https://%%zz"), want: "GitHub request failed"},

		"it is away":        {change: func(_ *api, s *jobStorage) { s.code = 0 }, want: "GitHub's log storage did not answer", reads: 1},
		"it leads on":       {change: func(_ *api, s *jobStorage) { s.code = http.StatusFound }, want: storage + "302", reads: 1},
		"it is gone":        {change: func(_ *api, s *jobStorage) { s.code = http.StatusNotFound }, want: storage + "404", reads: 1},
		"it breaks off":     {change: func(_ *api, s *jobStorage) { s.log = func(string) io.Reader { return brokenOff{} } }, want: "the log broke off while it was read", reads: 1},
		"the time ran out":  {ctx: expired, want: "reading the log took too long"},
		"it can be reached": {reads: 1},
	} {
		t.Run(name, func(t *testing.T) {
			client, a := setup(t)
			p := openCIPull(a)
			p.runs = []map[string]any{failedJob(3, "test", "")}
			s := a.keepsLogs(client)
			if c.change != nil {
				c.change(a, s)
			}
			if c.ctx == nil {
				c.ctx = t.Context()
			}
			text, err := client.jobLog(c.ctx, 3, 1<<10)
			said := ""
			if err != nil {
				said = err.Error()
			}
			if said != c.want || (text != "") != (c.want == "") || len(s.read) != c.reads {
				t.Errorf("answered %q, %q after %d reads", text, said, len(s.read))
			}
			if c.ctx.Err() != nil {
				return
			}
			// The checks are there without it, and the next read tries again.
			for range 2 {
				got, err := client.ChecksDetailed(t.Context(), taskID, baseSHA, Detail{Logs: true})
				if err != nil {
					t.Fatal(err)
				}
				if run := got.(map[string]any)["checks"].([]checkRun)[0]; run.LogError != c.want || (run.Log != "") != (c.want == "") || run.Conclusion != "failure" {
					t.Errorf("the check says %+v", run)
				}
			}
			if asked := a.counts["GET /actions/jobs/3/logs"]; c.want != "" && asked != 3 {
				t.Errorf("asked %d times", asked)
			}
		})
	}
}

// Storage that hangs costs a call at most half of the time it has left, so the
// checks and the reviews still come.
func TestReadingLogsLeavesTimeForTheRest(t *testing.T) {
	for name, c := range map[string]struct{ has, takes time.Duration }{
		"no limit":    {takes: logPatience},
		"a long call": {has: time.Minute, takes: logPatience},
		"a short one": {has: 8 * time.Second, takes: 4 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				client, a := setup(t)
				p := openCIPull(a)
				p.runs = []map[string]any{failedJob(3, "test", ""), failedJob(4, "lint", "")}
				a.keepsLogs(client).hangs = true
				ctx := t.Context()
				if c.has > 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithTimeout(ctx, c.has)
					defer cancel()
				}
				began := time.Now()
				got, err := client.ChecksDetailed(ctx, taskID, baseSHA, Detail{Reviews: true, Logs: true})
				if err != nil {
					t.Fatal(err)
				}
				if took := time.Since(began); took != c.takes {
					t.Errorf("took %v, want %v", took, c.takes)
				}
				for _, run := range got.(map[string]any)["checks"].([]checkRun) {
					if run.Conclusion != "failure" || run.LogError != "reading the log took too long" {
						t.Errorf("%s says %q, %q", run.Name, run.Conclusion, run.LogError)
					}
				}
			})
		})
	}
}

// Its watch reads a pull request that has ended this once, so what its checks
// came to is in the answer, with its branch or without, and nothing about them
// keeps the end from being told.
func TestAnEndedPullRequestIsReadWithItsChecks(t *testing.T) {
	const unread = "GitHub GET returned HTTP 502"
	for name, tc := range map[string]struct {
		open    bool
		deleted bool
		fails   string // the request that GitHub does not answer
		hangs   bool   // so does the storage of the logs
		checks  int
		log     string
		failure string // of the log
		err     string // checksError, or the whole reading's of an open one
		takes   time.Duration
	}{
		"with its branch":      {checks: 3, log: "Run make 3\nerror: broke in job 3\n##[error]Process completed with exit code 1."},
		"without its branch":   {deleted: true, checks: 3, log: "Run make 3\nerror: broke in job 3\n##[error]Process completed with exit code 1."},
		"without the checks":   {deleted: true, fails: "/check-runs", err: unread},
		"without the statuses": {fails: "/status", err: "read the commit statuses: " + unread},
		"without the log":      {deleted: true, fails: "/logs", checks: 3, failure: "GitHub returned HTTP 502 for the log"},
		"a log that hangs":     {deleted: true, hangs: true, checks: 3, failure: "reading the log took too long", takes: 2 * time.Second},
		"open":                 {open: true, checks: 3},
		"open without checks":  {open: true, fails: "/check-runs", err: unread},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c, a := setup(t)
				p := openCIPull(a)
				p.deleted = tc.deleted
				if !tc.open {
					p.State, p.MergedAt = "closed", "2026-06-13T10:00:00Z"
				}
				running := passed("deploy")
				running["status"], running["conclusion"] = "in_progress", nil
				p.runs = []map[string]any{passed("build"), failedJob(3, "test", ""), running}
				p.comments = []map[string]any{written(1, "maintainer", "OWNER", "Thanks.")}
				a.keepsLogs(c).hangs = tc.hangs
				answers := a.fault
				a.fault = func(r *http.Request, key string) (int, any) {
					if tc.fails != "" && strings.HasSuffix(key, tc.fails) {
						return http.StatusBadGateway, nil
					}
					return answers(r, key)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
				defer cancel()
				began := time.Now()
				raw, err := c.ChecksDetailed(ctx, taskID, baseSHA, Detail{Reviews: true, LastLogs: true})
				if tc.open && tc.err != "" {
					if err == nil || err.Error() != tc.err {
						t.Fatalf("an open one without its checks: %v, %v", raw, err)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if took := time.Since(began); took != tc.takes {
					t.Errorf("took %v, want %v", took, tc.takes)
				}
				got := raw.(map[string]any)
				said, _ := got["checksError"].(string)
				checks := got["checks"].([]checkRun)
				if pr := got["pullRequest"].(PullRequest); pr.Merged == tc.open || len(got["comments"].([]prComment)) != 1 ||
					said != tc.err || len(checks) != tc.checks || got["total"] != tc.checks || got["partial"] != false {
					t.Fatalf("read %v", got)
				}
				if tc.checks > 0 && (checks[1].Log != tc.log || checks[1].LogError != tc.failure) {
					t.Errorf("the failed job says %q, %q", checks[1].Log, checks[1].LogError)
				}
			})
		})
	}
}

func TestLogsAreFollowedToGitHubsStorage(t *testing.T) {
	for _, at := range []string{
		"https://logs1.blob.core.windows.net/a?sig=1",
		"https://Logs1.Blob.Core.Windows.net/a?sig=1",
		"https://results.actions.githubusercontent.com/a?sig=1",
	} {
		if u, err := url.Parse(at); err != nil || !logStorage(u) {
			t.Errorf("does not follow %s, %v", at, err)
		}
	}
}

func answersLog(code int) func(*api, *jobStorage) {
	return func(a *api, _ *jobStorage) {
		answers := a.fault
		a.fault = func(r *http.Request, key string) (int, any) {
			if strings.HasPrefix(key, "GET /actions/") {
				return code, nil
			}
			return answers(r, key)
		}
	}
}

func sentTo(at string) func(*api, *jobStorage) {
	return func(_ *api, s *jobStorage) { s.at = at }
}

// A log without an end is read up to a bound, and says so.
func TestALogsLengthIsBounded(t *testing.T) {
	c, a := setup(t)
	openCIPull(a)
	s := a.keepsLogs(c)
	s.log = func(string) io.Reader {
		return io.MultiReader(strings.NewReader(printed(runs("make test"), "error: no space left")), endless{})
	}
	text, err := c.jobLog(t.Context(), 3, 1<<10)
	if err != nil || !strings.Contains(text, "\nerror: no space left\n") || !strings.HasSuffix(text, "\n[the log is longer than "+strconv.Itoa(maxLogBytes>>20)+" MiB, and its rest was not read]") {
		t.Fatalf("%v: %s", err, text)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		if p[i] = 'z'; i%100 == 99 {
			p[i] = '\n'
		}
	}
	return len(p), nil
}
