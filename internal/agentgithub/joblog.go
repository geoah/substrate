package agentgithub

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

// How much of the logs of failed jobs one read answers with, and how much of
// them it looks through.
const (
	maxLogs     = 4
	logBytes    = 12 << 10
	maxLogBytes = 64 << 20
	logPatience = 10 * time.Second
	keptLogs    = 32
)

// logMemory keeps what the last logs said. The log of a finished job does not
// change, and a worker with a token of its own reads the same failures at every
// poll of a watch.
type logMemory struct {
	mu    sync.Mutex
	texts map[logKey]string
}

type logKey struct {
	job   int64
	limit int
}

func (m *logMemory) get(key logKey) (text string, known bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	text, known = m.texts[key]
	return text, known
}

func (m *logMemory) put(key logKey, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.texts == nil || len(m.texts) >= keptLogs {
		m.texts = map[logKey]string{}
	}
	m.texts[key] = text
}

// readLogs gives each failed job of GitHub Actions what its log says of why it
// failed. A job that only gathers what the others came to ends last, so the
// first to end are read first. A job over its time limit ends like one that
// somebody stopped, so those are read where nothing else failed. It answers how
// many it left out.
func (c *Client) readLogs(ctx context.Context, checks []checkRun) (unread int) {
	var failed, stopped []*checkRun
	for i := range checks {
		r := &checks[i]
		switch {
		case !r.job || r.ID <= 0:
		case r.Conclusion == "failure" || r.Conclusion == "timed_out":
			failed = append(failed, r)
		case r.Conclusion == "cancel"+"led":
			stopped = append(stopped, r)
		}
	}
	if len(failed) == 0 {
		failed = stopped
	}
	slices.SortStableFunc(failed, func(a, b *checkRun) int { return strings.Compare(a.CompletedAt, b.CompletedAt) })
	if len(failed) > maxLogs {
		unread, failed = len(failed)-maxLogs, failed[:maxLogs]
	}
	// What is read after the logs needs time as well.
	patience := logPatience
	if end, ok := ctx.Deadline(); ok {
		patience = min(patience, time.Until(end)/2)
	}
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	var wg sync.WaitGroup
	for _, r := range failed {
		key := logKey{r.ID, logBytes / len(failed)}
		var known bool
		if r.Log, known = c.logs.get(key); known {
			continue
		}
		wg.Go(func() {
			text, err := c.jobLog(ctx, key.job, key.limit)
			if err != nil {
				r.LogError = err.Error()
				return
			}
			c.logs.put(key, text)
			r.Log = text
		})
	}
	wg.Wait()
	return unread
}

// jobLog reads what a job printed. GitHub answers with a signed address in the
// storage where it keeps logs. That address is the one the client follows,
// without the credential, and it leads no further.
func (c *Client) jobLog(ctx context.Context, id int64, limit int) (string, error) {
	res, err := c.do(ctx, http.MethodGet, "/actions/jobs/"+strconv.FormatInt(id, 10)+"/logs", nil)
	if err != nil {
		return "", logFailure(ctx, err)
	}
	_ = res.Body.Close()
	switch res.StatusCode {
	case http.StatusFound:
	case http.StatusForbidden:
		return "", errors.New("the GitHub account may not read the logs of GitHub Actions")
	case http.StatusNotFound, http.StatusGone:
		return "", errors.New("GitHub has no log of this job")
	default:
		return "", fmt.Errorf("GitHub returned HTTP %d for the log", res.StatusCode)
	}
	at, err := res.Location()
	if err != nil || !logStorage(at) {
		return "", errors.New("GitHub keeps the log at an unexpected address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return "", errors.New("GitHub keeps the log at an unexpected address")
	}
	// A log takes longer than an answer of the API.
	storage := &http.Client{Transport: c.http.Transport, CheckRedirect: egress.RefuseRedirects}
	if res, err = storage.Do(req); err != nil {
		return "", logFailure(ctx, errors.New("GitHub's log storage did not answer"))
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub's log storage returned HTTP %d", res.StatusCode)
	}
	body := &io.LimitedReader{R: res.Body, N: maxLogBytes}
	text, err := whyFailed(body, limit)
	if err != nil {
		return "", logFailure(ctx, errors.New("the log broke off while it was read"))
	}
	if body.N <= 0 {
		text += fmt.Sprintf("\n[the log is longer than %d MiB, and its rest was not read]", maxLogBytes>>20)
	}
	return text, nil
}

// logFailure says that the time ran out where that is why err came.
func logFailure(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("reading the log took too long")
	}
	return err
}

// logStorage reports whether GitHub keeps logs at an address
// (https://docs.github.com/actions, the hosts a runner needs for logs).
func logStorage(at *url.URL) bool {
	host := strings.ToLower(at.Hostname())
	return at.Scheme == "https" && at.User == nil && at.Port() == "" &&
		(strings.HasSuffix(host, ".blob.core.windows.net") || strings.HasSuffix(host, ".actions.githubusercontent.com"))
}

// whyFailed picks what a job's log says of its failure, in about limit bytes: of
// every step that failed the lines that name an error with what follows them,
// and the step's last ones. A log can be megabytes of lines about what went
// well.
func whyFailed(log io.Reader, limit int) (string, error) {
	var failed []*logStep
	step, group, header, number, more := &logStep{}, "", false, 0, 0
	err := eachLine(log, func(line string) {
		number++
		// The runner opens a step with a group of this title. So can a script in
		// the middle of its output, but only the runner names an action or a shell.
		title, opens := strings.CutPrefix(line, "##[group]Run ")
		if opens {
			group = title
		}
		switch {
		case line == "##[endgroup]":
			group, header = "", false
		case header:
		case group != "" && (opens && usesAction.MatchString(group) || strings.HasPrefix(line, "shell: ")):
			step, header = &logStep{title: clampUTF8(group, maxLogTitle)}, true
		default:
			step.read(logLine{number, clampUTF8(strings.TrimPrefix(line, "##[group]"), maxLogLine)}, limit)
			switch {
			case step.failed || !strings.HasPrefix(line, "##[error]"):
				return
			case len(failed) < maxLogSteps:
				failed = append(failed, step)
			default:
				more++
			}
			step.failed = true
		}
	})
	if err != nil {
		return "", err
	}
	if len(failed) == 0 {
		// A runner that died says nothing.
		step.end = step.last
		failed = append(failed, step)
	}
	said := make([]string, 0, len(failed))
	for _, step := range failed {
		said = append(said, step.excerpt(limit/len(failed)))
	}
	if more > 0 {
		said = append(said, fmt.Sprintf("[%d later steps failed too]", more))
	}
	return strings.Join(said, "\n\n"), nil
}

const (
	maxLogSteps = 4
	maxLogTitle = 200
	maxLogLine  = 500
	lastLines   = 20
	testLines   = 24 // of what a failed Go test logged
	errorLines  = 8  // after another line that names an error
)

type logLine struct {
	number int
	text   string
}

const leftOut = "[%d line%s left out]\n"

// size is the room a line takes after line number before, with the note of what
// is left out between the two.
func (l logLine) size(before int) int {
	n := len(l.text) + 1
	if before > 0 && l.number > before+1 {
		n += len(leftOut)
	}
	return n
}

type logStep struct {
	title  string
	failed bool
	errors [2]logLines // the lines that name an error, with what follows them: the sure ones first
	last   []logLine   // the newest lines
	end    []logLine   // last, as it was at the step's newest ##[error]

	kind   int // of the newest error
	follow int // how many more lines belong to it
	inside int // how far they are indented at least
}

type logLines struct {
	lines []logLine
	size  int
}

// usesAction is the title of a step that runs an action.
var usesAction = regexp.MustCompile(`^(?:[\w.-]+/[\w./-]+@\S+|\./\S*|docker://\S+)$`)

// The start of a line that names an error, as the usual tools spell it. Test
// runners and interpreters print the sure ones only when something failed. A
// program that handles an error may log it like the others.
var (
	sureError = regexp.MustCompile(`^(?:(?:---|===) FAIL: |(?:FAIL|FAILED|FAILURE|not ok)(?:[\s:]|$)|[✗✘×] |` +
		`(?:panic|fatal error|AssertionError)(?: ?\[\w+\])?: |Traceback \(|WARNING: DATA RACE|E   \S|\d+:\d+\s+error\s)`)
	otherError = regexp.MustCompile(`^(?:fatal|error|Error|ERROR|[\w.]*(?:Error|Exception))(?: ?\[\w+\])?: `)
)

// placeLine is a line that starts with a file and a line in it, as compilers and
// linters print it, and mildPlace one that does not break a build by itself.
var (
	placeLine = regexp.MustCompile(`^[^\s:()]+\.\w{1,6}(?::\d+(?::\d+)?|\(\d+,\d+\)):? \S`)
	mildPlace = regexp.MustCompile(`^\S+ (?:- )?(?:warning|note|info)\b`)
)

// wentWell is a line about a Go package that passed or has no tests. The failed
// one can stand far above the last of them.
var wentWell = regexp.MustCompile(`^(?:ok  \t|\?   \t|\t\S+\t+coverage: 0\.0% )`)

// taskPrefix is what a task runner puts before each line of a task's output.
var taskPrefix = regexp.MustCompile(`^\[[\w:./-]+\] `)

func (s *logStep) read(line logLine, limit int) {
	text := strings.TrimPrefix(line.text, taskPrefix.FindString(line.text))
	bare := strings.TrimLeft(text, " \t")
	indent := len(text) - len(bare)
	place, belongs := placeLine.MatchString(text), s.follow > 0 && (indent >= s.inside || bare == "")
	switch {
	case sureError.MatchString(bare) || place && !mildPlace.MatchString(text):
		s.kind, s.follow, s.inside = 0, errorLines, 0
		switch {
		case bare == "FAIL" || strings.HasPrefix(bare, "FAIL\t"): // the sum of a Go package
			s.follow = 0
		case strings.HasPrefix(bare, "WARNING: DATA RACE"):
			s.follow = testLines
		case strings.HasPrefix(bare, "--- FAIL: "):
			s.follow, s.inside = testLines, indent+1
			// With -v a test's words come before its verdict.
			from := len(s.last)
			for from > 0 && len(s.last)-from < errorLines && strings.HasPrefix(s.last[from-1].text, "    ") {
				from--
			}
			for _, before := range s.last[from:] {
				s.errors[0].keep(before, limit)
			}
		}
		s.errors[0].keep(line, limit)
	case (place || otherError.MatchString(bare)) && !(belongs && s.kind == 0):
		s.kind, s.follow, s.inside = 1, errorLines, 0
		s.errors[1].keep(line, limit)
	case belongs:
		s.follow--
		s.errors[s.kind].keep(line, limit)
	default:
		s.follow = 0
	}
	if wentWell.MatchString(text) {
		return
	}
	if len(s.last) == lastLines {
		s.last = s.last[1:]
	}
	s.last = append(s.last, line)
	if strings.HasPrefix(line.text, "##[error]") {
		s.end = slices.Clone(s.last)
	}
}

// keep adds a line, while there is room for it.
func (l *logLines) keep(line logLine, limit int) {
	before := 0
	if len(l.lines) > 0 {
		before = l.lines[len(l.lines)-1].number
	}
	if l.size >= limit || before >= line.number {
		return
	}
	l.lines = append(l.lines, line)
	l.size += line.size(before)
}

// excerpt puts together what the step said, in its order. The errors get at
// least three fifths of limit where they need that, the sure ones before the
// others, and its end gets the rest.
func (s *logStep) excerpt(limit int) string {
	title := ""
	if s.title != "" {
		title = "Run " + s.title + "\n"
	}
	// Each of the lists begins behind a note that no line of its own counts.
	limit -= len(title) + (len(s.errors)+1)*len(leftOut)
	room, used, from := limit-min(s.errors[0].size+s.errors[1].size, limit*3/5), 0, len(s.end)
	for ; from > 0; from-- {
		before := 0
		if from > 1 {
			before = s.end[from-2].number
		}
		size := s.end[from-1].size(before)
		if used+size > room {
			break
		}
		used += size
	}
	end := s.end[from:]
	room = limit - used
	shown := slices.Clone(end)
	for _, kind := range s.errors {
		before := 0
		for _, line := range kind.lines {
			if len(end) > 0 && line.number >= end[0].number {
				break
			}
			if room -= line.size(before); room < 0 {
				break
			}
			shown, before = append(shown, line), line.number
		}
	}
	slices.SortStableFunc(shown, func(a, b logLine) int { return a.number - b.number })
	shown = slices.CompactFunc(shown, func(a, b logLine) bool { return a.number == b.number })

	var b strings.Builder
	b.WriteString(title)
	before := 0
	for _, line := range shown {
		if gap := line.number - before - 1; before > 0 && gap > 0 {
			fmt.Fprintf(&b, leftOut, gap, map[bool]string{true: "s"}[gap > 1])
		}
		before = line.number
		b.WriteString(line.text + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

var (
	// logTime is what the runner puts before every line.
	logTime = regexp.MustCompile(`^\x{FEFF}?\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+Z ?`)
	// logStyle is what a terminal acts on and does not show.
	logStyle = regexp.MustCompile(`\x1b(?:\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\^_])`)
)

// eachLine calls f with every line of a job's log, as a person reads it there.
func eachLine(log io.Reader, f func(line string)) error {
	in := bufio.NewReaderSize(log, 16<<10)
	for {
		raw, more, err := in.ReadLine()
		if errors.Is(err, io.EOF) {
			return nil
		}
		line := string(raw)
		for more && err == nil {
			_, more, err = in.ReadLine()
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		line = logStyle.ReplaceAllString(logTime.ReplaceAllString(line, ""), "")
		// Of a line that was written over, the last text.
		line = strings.TrimRight(line, "\r")
		line = line[strings.LastIndexByte(line, '\r')+1:]
		f(strings.TrimRight(strings.ToValidUTF8(line, "\uFFFD"), " \t"))
	}
}
