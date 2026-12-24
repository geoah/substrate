package engine

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// machineTimes are how long the manager waits for what.
type machineTimes struct {
	// watch is how often it asks for an environment that is being prepared,
	// idle how often it looks at a machine where nothing happens, and detail
	// how often it writes what a preparation says.
	watch, idle, detail time.Duration
	// A machine that does not answer is tried again after retryMin, and then
	// after twice the last wait, up to retrySoon while it may only have started
	// again (until alert), and up to retryMax after that.
	retryMin, retrySoon, retryMax time.Duration
	// grace is how long a link may be away before the records say so, and
	// alert how long before it is a problem of its owner's.
	grace, alert time.Duration
	// seen is how old lastSeen gets while a machine is connected.
	seen time.Duration
	// ask bounds one question to an agent, dial the opening of a link with an
	// installation in it, and ping the proof that a link still works before
	// another may take its place.
	ask, dial, ping time.Duration
}

var defaultMachineTimes = machineTimes{
	watch: 3 * time.Second, idle: time.Minute, detail: 15 * time.Second,
	retryMin: 2 * time.Second, retrySoon: 30 * time.Second, retryMax: 5 * time.Minute,
	grace: 5 * time.Second, alert: 10 * time.Minute, seen: 5 * time.Minute,
	ask: 30 * time.Second, dial: 5 * time.Minute, ping: 5 * time.Second,
}

// nextWait is how long a machine that has been away for so long is left alone
// after a try that came after wait.
func (m machineTimes) nextWait(wait, away time.Duration) time.Duration {
	if away < m.alert {
		return min(2*wait, m.retrySoon)
	}
	return min(2*wait, m.retryMax)
}

// machineLinks keeps a repository's links to its machines: one worker for each
// machine that is enabled, from the first KeepMachines until the dataset
// closes.
type machineLinks struct {
	ds    *dataset
	times machineTimes
	// pass settles the workers and the alerts with the records.
	pass backgroundPass

	mu      sync.Mutex
	active  bool
	closed  bool
	workers map[string]*machineWorker
}

func newMachineLinks(ds *dataset) *machineLinks {
	return &machineLinks{ds: ds, times: defaultMachineTimes, workers: map[string]*machineWorker{}}
}

// changed settles the links with the records after a write to them.
func (m *machineLinks) changed() {
	if m == nil {
		return // a dataset that is only read or seeded
	}
	m.mu.Lock()
	active := m.active && !m.closed
	m.mu.Unlock()
	if active {
		m.pass.start(m.ds, "machines", m.settle)
	}
}

// KeepMachines keeps the links of the repository's machines up from now on,
// and settles them with the records.
func (ds *dataset) KeepMachines(context.Context) error {
	ds.machines.mu.Lock()
	ds.machines.active = true
	ds.machines.mu.Unlock()
	ds.machines.changed()
	return nil
}

func (m *machineLinks) settle(ctx context.Context) {
	rows, err := m.ds.liveRowsOf(ctx, vocabulary.KindLLMEnvironmentProvider)
	if err != nil {
		if ctx.Err() == nil {
			m.ds.svc.log.Warn("substrate: read the machines", "repository", m.ds.info.ID, "error", err)
		}
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	keep := map[string]bool{}
	for _, row := range rows {
		if !isMachine(row) || row.Props["enabled"] != true {
			continue
		}
		keep[row.ID] = true
		reach := machineReach(row)
		worker := m.workers[row.ID]
		if worker != nil && worker.reach == reach {
			worker.wake()
			continue
		}
		if worker != nil {
			worker.stop()
		}
		m.workers[row.ID] = m.start(row.ID, reach)
	}
	var ended []string
	for id := range m.workers {
		if !keep[id] {
			ended = append(ended, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ended {
		// A pass can be here before whoever removed the machine calls leave.
		row, err := m.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: id})
		switch {
		case err == nil && row != nil && row.DeletedAt != nil:
			m.leave(id, anyStrings(row.Props["removing"]))
		case err == nil && row != nil && !isMachine(row):
			// The record of a worker address does not say any more what the
			// machine still has to remove. Whoever changed it knows, and
			// calls leave.
		default:
			m.drop(id)
		}
	}
	if err := m.settleAlerts(ctx); err != nil && ctx.Err() == nil {
		m.ds.svc.log.Warn("substrate: settle the alerts of the machines", "repository", m.ds.info.ID, "error", err)
	}
}

func (m *machineLinks) close() {
	m.mu.Lock()
	m.closed = true
	workers := m.workers
	m.workers = map[string]*machineWorker{}
	m.mu.Unlock()
	m.pass.stop(m.ds, true, "machines")
	for _, worker := range workers {
		worker.stop()
	}
	if m.ds.svc.bg.stopping() {
		return // the service has waited for them already
	}
	for _, worker := range workers {
		select {
		case <-worker.done:
		case <-time.After(backgroundDrainTimeout):
			return
		}
	}
}

// workerFor is the worker that reaches row as it is now. One that is still to
// be made after a change is waited for a moment.
func (m *machineLinks) workerFor(ctx context.Context, row *erow) *machineWorker {
	for range 40 {
		if worker := m.worker(row.ID); worker != nil && worker.reach == machineReach(row) {
			return worker
		}
		m.changed()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

func (m *machineLinks) worker(id string) *machineWorker {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.workers[id]
}

// drop ends a machine's link at once. The next pass makes another worker for
// a machine that is still to be reached.
func (m *machineLinks) drop(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if worker := m.workers[id]; worker != nil {
		worker.stop()
		delete(m.workers, id)
	}
}

// leave ends the link to a machine whose own record is gone, once the
// environments that wait to be removed there are.
func (m *machineLinks) leave(id string, environments []string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if worker := m.workers[id]; worker != nil {
		worker.leaves.Store(&environments)
		worker.cancel()
		delete(m.workers, id)
	}
}

// machineReach names how a machine is reached. A worker ends when it changes.
func machineReach(row *erow) string {
	raw, _ := json.Marshal([]any{row.Props["connect"], row.Props["ssh"], row.Props["tokenHash"]})
	sum := sha256.Sum256(raw)
	return string(sum[:])
}

// machineWorker reaches one machine, for as long as the way to it stays the
// same.
type machineWorker struct {
	links  *machineLinks
	ds     *dataset
	id     string
	reach  string
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	woken   chan struct{}
	offered chan struct{}
	retries chan chan struct{}

	// server ends with the server's own work, and ctx with the worker's. A
	// worker that leaves its machine removes these environments between the two.
	server context.Context
	leaves atomic.Pointer[[]string]

	mu      sync.Mutex
	link    machine.Link
	waiting machine.Link // accepted, and not yet taken up
	away    time.Time    // since when there is no link, zero while there is one
	seen    time.Time    // when the machine answered last
	asked   map[string][]chan prepareAnswer

	// What only the worker's own goroutine uses.
	sent       map[string]string // what each environment was put as on this link
	discovered map[string]string // what each connection's tools were read for
	details    map[string]time.Time
	// other is why the last agent could not be used. It stays the reason until
	// one can, as the wait for its next connection is no news.
	other error
	// strangers says which environments on the machine have no record here.
	strangers string
}

func (m *machineLinks) start(id, reach string) *machineWorker {
	ctx, cancel := context.WithCancel(context.Background())
	w := &machineWorker{
		links: m, ds: m.ds, id: id, reach: reach, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		woken: make(chan struct{}, 1), offered: make(chan struct{}, 1), retries: make(chan chan struct{}),
		away: nowUTC(),
	}
	if !m.ds.spawn("machine", func(bg context.Context) {
		defer close(w.done)
		defer context.AfterFunc(bg, cancel)()
		defer w.closeLinks()
		defer cancel()
		w.server = bg
		w.run(ctx)
	}) {
		cancel()
		close(w.done)
	}
	return w
}

func signal(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

func (w *machineWorker) wake() { signal(w.woken) }

func (w *machineWorker) stop() {
	w.cancel()
	w.closeLinks()
}

func (w *machineWorker) closeLinks() {
	w.mu.Lock()
	link, waiting := w.link, w.waiting
	w.link, w.waiting = nil, nil
	w.mu.Unlock()
	for _, l := range []machine.Link{link, waiting} {
		if l != nil {
			_ = l.Close()
		}
	}
}

// held reports whether an agent answers on a link that this worker has.
func (w *machineWorker) held(ctx context.Context) bool {
	w.mu.Lock()
	link := cmp.Or(w.waiting, w.link)
	w.mu.Unlock()
	if link == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, w.links.times.ping)
	defer cancel()
	_, err := machine.Client{Link: link}.Info(ctx)
	var refused *machine.Error
	return err == nil || errors.As(err, &refused)
}

// offer hands over a link that the machine's agent opened. It takes the place
// of the one before, which CheckMachineToken found dead.
func (w *machineWorker) offer(link machine.Link) bool {
	w.mu.Lock()
	if w.ctx.Err() != nil {
		w.mu.Unlock()
		return false
	}
	before, current := w.waiting, w.link
	w.waiting = link
	w.mu.Unlock()
	signal(w.offered)
	for _, l := range []machine.Link{before, current} {
		if l != nil {
			_ = l.Close()
		}
	}
	return true
}

func (w *machineWorker) takeOffered() machine.Link {
	w.mu.Lock()
	defer w.mu.Unlock()
	link := w.waiting
	w.waiting = nil
	return link
}

// use makes link the one that calls go over, and answers false where the
// worker has ended.
func (w *machineWorker) use(link machine.Link) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() != nil {
		return false
	}
	w.link, w.away, w.seen = link, time.Time{}, nowUTC()
	return true
}

func (w *machineWorker) lost(link machine.Link) {
	w.mu.Lock()
	if w.link == link {
		w.link = nil
	}
	if w.away.IsZero() {
		w.away = nowUTC()
	}
	w.mu.Unlock()
	_ = link.Close()
}

func (w *machineWorker) current() (machine.Link, time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.link != nil {
		select {
		case <-w.link.Done():
			return nil, nowUTC()
		default:
		}
	}
	return w.link, w.away
}

func (w *machineWorker) wasUp() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.seen.IsZero()
}

func (w *machineWorker) answered() {
	w.mu.Lock()
	w.seen = nowUTC()
	w.mu.Unlock()
}

func (w *machineWorker) run(ctx context.Context) {
	wait := w.links.times.retryMin
	var asked []chan struct{}
	answer := func() {
		for _, c := range asked {
			close(c)
		}
		asked = nil
	}
	defer answer()
	w.noteStart(ctx)
	for ctx.Err() == nil {
		link, err := w.open(ctx, &asked)
		if ctx.Err() != nil {
			if link != nil {
				_ = link.Close()
			}
			return
		}
		if err == nil {
			began := nowUTC()
			err = w.serve(ctx, link, answer)
			if last := w.leaves.Load(); last != nil {
				w.clear(link, *last)
			}
			w.lost(link)
			if errors.As(err, &errOtherAgent{}) {
				w.other = err
			}
			if nowUTC().Sub(began) > 10*time.Second {
				wait = w.links.times.retryMin
			}
			if ctx.Err() != nil {
				return
			}
		}
		stop := w.noteAway(ctx, err, len(asked) > 0)
		answer()
		if w.agentConnects(ctx) {
			continue // the agent has its own wait before it connects again
		}
		timer := time.NewTimer(wait - rand.N(wait/4+1)) //nolint:gosec // a jitter
		again := timer.C
		if stop {
			again = nil
		}
		grace := time.NewTimer(w.links.times.grace)
	waiting:
		for {
			select {
			case <-ctx.Done():
				break waiting
			case <-again:
				_, away := w.current()
				wait = w.links.times.nextWait(wait, nowUTC().Sub(away))
				break waiting
			case c := <-w.retries:
				asked = append(asked, c)
				wait = w.links.times.retryMin
				break waiting
			case <-grace.C:
				w.noteAway(ctx, err, true)
			case <-w.woken:
			}
		}
		timer.Stop()
		grace.Stop()
	}
}

func (w *machineWorker) agentConnects(ctx context.Context) bool {
	row, err := w.ds.loadRowDB(ctx, w.ref())
	return err == nil && row != nil && propString(row, "connect") == connectAgent
}

func (w *machineWorker) ref() eref {
	return eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: w.id}
}

// open dials a machine that is reached over SSH, and waits for any other to
// connect.
func (w *machineWorker) open(ctx context.Context, asked *[]chan struct{}) (machine.Link, error) {
	row, err := w.ds.loadRowDB(ctx, w.ref())
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, errMachineAway
	}
	if propString(row, "connect") == connectSSH {
		// The record can name another machine by now, and its link would serve
		// under this one's name.
		if machineReach(row) != w.reach {
			return nil, errMachineAway
		}
		return w.dial(ctx, row)
	}
	grace := time.NewTimer(w.links.times.grace)
	defer grace.Stop()
	for {
		if link := w.takeOffered(); link != nil {
			return link, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-w.offered:
		case <-w.woken:
		case <-grace.C:
			w.noteAway(ctx, w.other, true)
		case c := <-w.retries:
			// Only the agent can open this link, so there is nothing to try.
			w.noteAway(ctx, w.other, true)
			close(c)
		}
	}
}

func (w *machineWorker) dial(ctx context.Context, row *erow) (machine.Link, error) {
	if w.ds.svc.machineDialer == nil {
		return nil, errors.New("this server cannot sign in to machines over SSH")
	}
	ssh := machineSSH(row.Props["ssh"])
	key, err := w.ds.openSavedSecret(ctx, w.ds.db, ssh["key"])
	if err != nil {
		if errors.Is(err, errSavedSecret) {
			return nil, errors.New("The SSH key's secret is gone or has no value. Choose another or enter its value again.") //nolint:revive,staticcheck // a sentence for the owner
		}
		return nil, errors.New("The SSH key's secret cannot be read now.") //nolint:revive,staticcheck // a sentence for the owner
	}
	// A try can take much longer than the record may be wrong.
	late := time.AfterFunc(w.links.times.grace, func() { w.noteAway(ctx, nil, false) })
	defer late.Stop()
	dctx, cancel := context.WithTimeout(ctx, w.links.times.dial)
	defer cancel()
	link, err := w.ds.svc.machineDialer(dctx, machine.SSH{
		Host: sshText(ssh, "host"), Port: sshPort(ssh), User: sshText(ssh, "user"), Key: key, HostKey: sshText(ssh, "hostKey"),
		Agent: machineAgentName(w.ds.info.ID, w.id),
	})
	if err != nil {
		var offered *machine.HostKeyError
		if errors.As(err, &offered) {
			return nil, err
		}
		return nil, errors.New(scrubSecretStrings(err.Error(), []string{key}))
	}
	return link, nil
}

// machineAgentName is the name of this provider's agent on its machine, which
// may serve other providers and servers too. Nothing that can change is in it,
// such as the server's address: the drafts are in the folder of that name.
func machineAgentName(repository, provider string) string {
	sum := sha256.Sum256([]byte(repository + "\x00" + provider))
	return fmt.Sprintf("sb-%x", sum[:8])
}

// errOtherAgent is an agent that does not speak this server's protocol.
type errOtherAgent struct{ protocol int }

func (e errOtherAgent) Error() string {
	if e.protocol < machine.Protocol {
		return "The machine's agent is older than this server understands. Update the agent on the machine."
	}
	return "The machine's agent is newer than this server understands. Update the server."
}

// serve keeps the machine what the records say, until its link is gone.
func (w *machineWorker) serve(ctx context.Context, link machine.Link, answer func()) error {
	client := machine.Client{Link: link}
	w.sent, w.discovered, w.details = map[string]string{}, map[string]string{}, map[string]time.Time{}
	var info machine.Info
	var informed time.Time
	var retries []chan struct{}
	defer func() {
		for _, c := range retries {
			close(c)
		}
		for _, waiting := range w.takeAsked() {
			answerAsked(waiting, machine.Status{}, errMachineAway)
		}
	}()
	for {
		if nowUTC().Sub(informed) >= w.links.times.idle || len(retries) > 0 {
			var err error
			if info, err = w.ask(ctx, client); err != nil {
				return err
			}
			if informed.IsZero() && !w.use(link) {
				return ctx.Err()
			}
			w.other = nil
			informed = nowUTC()
			if err = w.noteConnected(ctx, info); err != nil {
				return err
			}
		}
		w.answered()
		answer()
		watch, err := w.settleEnvironments(ctx, client, info)
		if err != nil {
			return err
		}
		for _, c := range retries {
			close(c)
		}
		retries = nil
		wait := w.links.times.idle
		if watch {
			wait = w.links.times.watch
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-link.Done():
			timer.Stop()
			return errMachineAway
		case c := <-w.retries:
			retries = append(retries, c)
		case <-w.woken:
		case <-timer.C:
		}
		timer.Stop()
	}
}

func (w *machineWorker) ask(ctx context.Context, client machine.Client) (machine.Info, error) {
	ctx, cancel := context.WithTimeout(ctx, w.links.times.ask)
	defer cancel()
	info, err := client.Info(ctx)
	if err != nil {
		return info, machineSaid("The machine's agent does not answer", err)
	}
	if info.Protocol != machine.Protocol {
		return info, errOtherAgent{info.Protocol}
	}
	return info, nil
}

// machineSaid is a failure in words for the owner. What failed below an agent's
// own answer names nothing that they know.
func machineSaid(what string, err error) error {
	var refused *machine.Error
	if errors.As(err, &refused) {
		return fmt.Errorf("%s: %w", what, err)
	}
	return errors.New(what + ".")
}

func machineReport(info machine.Info) map[string]any {
	runtimes := []any{}
	for _, name := range []machine.Runtime{machine.RuntimeDocker, machine.RuntimeHost, machine.RuntimeAgentSubstrate} {
		state, known := info.Runtimes[name]
		if !known {
			continue
		}
		item := map[string]any{"name": string(name), "available": state.Available}
		if state.Version != "" {
			item["version"] = ownersText(state.Version, 200)
		}
		if state.Detail != "" {
			item["detail"] = ownersText(state.Detail, 500)
		}
		runtimes = append(runtimes, item)
	}
	return map[string]any{
		"hostname": ownersText(info.Hostname, 253), "os": ownersText(info.OS, 100), "arch": ownersText(info.Arch, 100),
		"cpus": float64(info.CPUs), "memoryBytes": float64(info.MemoryBytes), "diskFreeBytes": float64(info.DiskFreeBytes),
		"agentVersion": ownersText(info.Version, 100), "runtimes": runtimes,
	}
}

// noteConnected writes what a machine reports, when it says something new or
// was not known to be connected.
func (w *machineWorker) noteConnected(ctx context.Context, info machine.Info) error {
	report := machineReport(info)
	return w.write(ctx, func(t *txn, row *erow) error {
		props := map[string]any{}
		old, _ := row.Props["machine"].(map[string]any)
		same := len(old) > 0
		for name, value := range report {
			// The free space moves all the time. A tenth of it is news.
			if name == "diskFreeBytes" {
				before, _ := anyFloat(old[name])
				now, _ := value.(float64)
				same = same && max(before, now)-min(before, now) <= max(before, now)/10
				continue
			}
			same = same && jsonEqual(old[name], value)
		}
		seen, _ := time.Parse(time.RFC3339Nano, propString(row, "lastSeen"))
		if same && propString(row, "status") == machineConnected && t.now.Sub(seen) < w.links.times.seen {
			return nil
		}
		props["status"], props["machine"], props["lastSeen"] = machineConnected, report, t.now.Format(time.RFC3339Nano)
		props["statusDetail"], props["offeredHostKey"] = textOrNil(w.strangers), nil
		_, err := t.patch(row.ref(), substrate.PatchInput{Properties: props})
		return err
	})
}

// noteAway writes why a machine is not connected. A link that was up a moment
// ago is given its grace first, unless now says that somebody asks. It reports
// whether trying again is of no use before the owner has done something.
func (w *machineWorker) noteAway(ctx context.Context, cause error, now bool) bool {
	var offered *machine.HostKeyError
	first := false
	_ = w.write(ctx, func(t *txn, row *erow) error {
		confirmed := sshText(machineSSH(row.Props["ssh"]), "hostKey")
		w.mu.Lock()
		away, seen := w.away, w.seen
		w.mu.Unlock()
		if away.IsZero() {
			return nil // it came back meanwhile
		}
		props := map[string]any{"status": machineError, "offeredHostKey": nil}
		switch {
		case errors.As(cause, &offered):
			first = confirmed == ""
			props["status"], props["offeredHostKey"] = machineConfirm, ownersText(offered.Offered, 8300)
			props["statusDetail"] = "Compare the machine's host key with its own, and confirm it: " + offered.Fingerprint()
			if !first {
				props["statusDetail"] = "The machine shows another host key than the one you confirmed. Confirm the new one only if you know why it changed: " + offered.Fingerprint()
			}
		case propString(row, "connect") == connectAgent && (cause == nil || errors.Is(cause, errMachineAway)):
			props["status"], props["statusDetail"] = machineWaiting, nil
		case cause == nil && propString(row, "status") != machineConnected:
			return nil // the last try said more than that another one takes long
		case cause == nil || errors.Is(cause, errMachineAway):
			props["statusDetail"] = "The connection to the machine was lost."
		default:
			props["statusDetail"] = ownersText(cause.Error(), 2000)
		}
		if propString(row, "status") == machineConnected && !now && t.now.Sub(away) < w.links.times.grace {
			return nil
		}
		if !seen.IsZero() {
			before, _ := time.Parse(time.RFC3339Nano, propString(row, "lastSeen"))
			if seen.Sub(before) >= time.Second {
				props["lastSeen"] = seen.Format(time.RFC3339Nano)
			}
		}
		if err := patchChanged(t, row, props); err != nil {
			return err
		}
		envs, err := t.machineEnvironments("environmentProvider", w.id)
		if err != nil {
			return err
		}
		for _, env := range envs {
			if status := propString(env, "status"); status == "" || status == environmentUnreachable {
				continue
			}
			if _, err := t.patch(env.ref(), substrate.PatchInput{Properties: map[string]any{
				"status": environmentUnreachable, "statusDetail": nil, "statusAt": t.now.Format(time.RFC3339Nano),
			}}); err != nil {
				return err
			}
		}
		return nil
	})
	return first
}

// noteStart takes back what an earlier run of the server left: no worker
// starts with a link.
func (w *machineWorker) noteStart(ctx context.Context) {
	_ = w.write(ctx, func(t *txn, row *erow) error {
		if propString(row, "status") != machineConnected {
			return nil
		}
		return patchChanged(t, row, map[string]any{
			"status": machineWaiting, "statusDetail": "The server was started again and has no connection to the machine yet.",
		})
	})
}

// patchChanged writes the properties that differ from the row's.
func patchChanged(t *txn, row *erow, props map[string]any) error {
	for name, value := range props {
		if old, ok := row.Props[name]; ok && jsonEqual(old, value) || !ok && value == nil {
			delete(props, name)
		}
	}
	if len(props) == 0 {
		return nil
	}
	_, err := t.patch(row.ref(), substrate.PatchInput{Properties: props})
	return err
}

// write runs fn on the machine's record, unless the machine is reached in
// another way by now or not at all: what this worker knows is then no news of
// it.
func (w *machineWorker) write(ctx context.Context, fn func(*txn, *erow) error) error {
	err := w.ds.runRecordTx(ctx, substrate.ActorSystem, exemptMachine, func(t *txn) error {
		row, err := t.loadRow(w.ref(), false)
		if err != nil || !isMachine(row) || row.Props["enabled"] != true || machineReach(row) != w.reach {
			return err
		}
		return fn(t, row)
	})
	if err != nil && ctx.Err() == nil {
		w.ds.svc.log.Warn("substrate: write how a machine stands", "repository", w.ds.info.ID, "machine", w.id, "error", err)
	}
	return err
}

// machineEnvironment is what a machine is asked to keep ready for env.
func machineEnvironment(provider, repo, env *erow) machine.Environment {
	cpus, _ := anyFloat(env.Props["cpus"])
	out := machine.Environment{
		Runtime:    machine.Runtime(propString(env, "runtime")),
		Repository: propString(env, "repository"), Base: propString(env, "base"), Directory: propString(env, "directory"),
		Image: propString(env, "image"), Packages: anyStrings(env.Props["packages"]),
		Network: env.Props["network"] == true, CPUs: cpus, MemoryGiB: intFrom(env.Props["memoryGiB"]),
	}
	if repo != nil {
		out.Setup, out.SetupInputs, out.SetupMinutes = propString(repo, "setupCommand"), anyStrings(repo.Props["setupInputs"]), intFrom(repo.Props["setupMinutes"])
		out.Start, out.Check = propString(repo, "startCommand"), propString(repo, "checkCommand")
		var guidance []string
		for _, name := range []string{"setup", "check"} {
			if text := strings.TrimSpace(propString(repo, name)); text != "" {
				guidance = append(guidance, text)
			}
		}
		out.Guidance, out.Instructions = strings.Join(guidance, "\n\n"), propString(repo, "instructions")
	}
	if out.Runtime == machine.RuntimeAgentSubstrate {
		out.AgentSubstrate = agentCluster(provider)
	}
	return out
}

// sameMachineAndRepository tells whether an environment that was read again is
// there, and still names the records that were read in between.
func sameMachineAndRepository(before, now *erow) bool {
	return now != nil && now.DeletedAt == nil && now.Props["enabled"] == true &&
		jsonEqual(now.Props["environmentProvider"], before.Props["environmentProvider"]) && jsonEqual(now.Props["codeRepository"], before.Props["codeRepository"])
}

// machineWork reads what an environment's commands are and run in, and only
// then the environment again. A request takes the secrets back in the write that
// changes a command, so the ones that the environment still has are for this
// work.
func (ds *dataset) machineWork(ctx context.Context, before *erow) (env *erow, work string, err error) {
	provider, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(before.Props["environmentProvider"])})
	if err != nil {
		return nil, "", err
	}
	repo, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMCodeRepository, ID: propRefID(before.Props["codeRepository"])})
	if err != nil {
		return nil, "", err
	}
	if env, err = ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: before.ID}); err != nil {
		return nil, "", err
	}
	if provider == nil || !sameMachineAndRepository(before, env) {
		return nil, "", errVariablesDestination
	}
	return env, machineEnvironment(provider, repo, env).Work(), nil
}

// agentCluster is the cluster that a machine's agent uses for Agent Substrate,
// nil where its owner said nothing of it.
func agentCluster(provider *erow) *machine.AgentSubstrate {
	as, ok := provider.Props["agentSubstrate"].(map[string]any)
	if !ok {
		return nil
	}
	return &machine.AgentSubstrate{Context: sshText(as, "context"), Space: sshText(as, "space"), Registry: sshText(as, "registry"), Workers: sshText(as, "workers")}
}

// settleEnvironments makes the machine's environments what the records say,
// and the records what the machine says of them. It reports whether something
// is being prepared.
func (w *machineWorker) settleEnvironments(ctx context.Context, client machine.Client, info machine.Info) (watch bool, err error) {
	// Taken before the records are read, so that each is prepared with what its
	// owner saved before.
	asked := w.takeAsked()
	defer func() {
		why := errMachineAway
		if err == nil {
			why = errEnvironmentMoved
		}
		for _, waiting := range asked {
			answerAsked(waiting, machine.Status{}, why)
		}
	}()
	provider, err := w.ds.loadRowDB(ctx, w.ref())
	if err != nil {
		return false, err
	}
	envs, err := w.ds.liveRowsOf(ctx, vocabulary.KindLLMEnvironment)
	if err != nil {
		return false, err
	}
	if !isMachine(provider) {
		<-ctx.Done() // Whoever removed the record ends this worker, by leave.
		return false, ctx.Err()
	}
	if machineReach(provider) != w.reach {
		return false, errMachineAway
	}
	have, err := w.environments(ctx, client)
	if err != nil {
		return false, err
	}
	kept := map[string]bool{}
	for _, env := range envs {
		if propRefID(env.Props["environmentProvider"]) != w.id {
			continue
		}
		kept[env.ID] = true
		// A paused one keeps what it has, and nothing is prepared for it.
		status, known := have[env.ID]
		if env.Props["enabled"] != true {
			if known {
				if err := w.noteEnvironment(ctx, env, status, nil); err != nil {
					return false, err
				}
			}
			continue
		}
		waiting := asked[env.ID]
		delete(asked, env.ID)
		again, err := w.settleEnvironment(ctx, client, info, provider, env, status, known, waiting)
		if err != nil {
			return false, err
		}
		watch = watch || again
	}
	// Read after the machine's list, so that everything this server took off it
	// is named here and is no stranger.
	if provider, err = w.ds.loadRowDB(ctx, w.ref()); err != nil || provider == nil {
		return false, err
	}
	// One that went after the records were read is in kept, and may have been put
	// there in this pass. It waits for the next.
	still := maps.Clone(kept)
	var strangers []string
	for _, id := range slices.Sorted(maps.Keys(have)) {
		if kept[id] {
			continue
		}
		if !slices.Contains(anyStrings(provider.Props["removing"]), id) {
			strangers = append(strangers, id)
			continue
		}
		if err := w.remove(ctx, client, id); err != nil {
			still[id] = true
			var refused *machine.Error
			if errors.As(err, &refused) {
				continue
			}
			if _, err := w.ask(ctx, client); err != nil {
				return false, err
			}
		}
	}
	if err := w.noteStrangers(ctx, strangers); err != nil {
		return false, err
	}
	return watch, w.noteRemoved(ctx, provider, still)
}

// noteStrangers names the environments that this server has no record of. They
// stay: a copy of the repository on another server reaches the same agent, and
// each of the two would remove the drafts of the other.
func (w *machineWorker) noteStrangers(ctx context.Context, ids []string) error {
	says := ""
	if len(ids) > 0 {
		names := make([]string, 0, 10)
		for _, id := range ids[:min(len(ids), 10)] {
			names = append(names, fmt.Sprintf("%q", ownersText(id, 80)))
		}
		if more := len(ids) - len(names); more > 0 {
			names = append(names, fmt.Sprintf("and %d more", more))
		}
		says = "This machine also keeps environments that this server has no record of: " + strings.Join(names, ", ") +
			". Another server may use them, so they stay. If none does, remove their folders on the machine."
	}
	if says == w.strangers {
		return nil
	}
	if says != "" {
		w.ds.svc.log.Warn("substrate: a machine keeps environments that this server has no record of", "repository", w.ds.info.ID, "machine", w.id, "environments", ids)
	}
	w.strangers = says
	return w.write(ctx, func(t *txn, row *erow) error {
		if propString(row, "status") != machineConnected {
			return nil
		}
		return patchChanged(t, row, map[string]any{"statusDetail": textOrNil(says)})
	})
}

func textOrNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}

// remove ends an environment on the machine that this server took off it.
func (w *machineWorker) remove(ctx context.Context, client machine.Client, id string) error {
	ctx, cancel := context.WithTimeout(ctx, w.links.times.dial)
	defer cancel()
	err := client.Delete(ctx, id)
	var refused *machine.Error
	if errors.As(err, &refused) && refused.Status == http.StatusNotFound {
		return nil
	}
	// What was cut off because the worker ended is asked again, by clear or by
	// the next worker.
	if err != nil && (!errors.Is(err, context.Canceled) || w.server.Err() != nil) {
		w.ds.svc.log.Warn("substrate: a machine kept an environment that was removed", "repository", w.ds.info.ID, "machine", w.id, "environment", id, "error", err)
	}
	return err
}

// noteRemoved takes from the machine's record what waited to be removed there
// when provider was read and is not on it still.
func (w *machineWorker) noteRemoved(ctx context.Context, provider *erow, still map[string]bool) error {
	gone := slices.DeleteFunc(anyStrings(provider.Props["removing"]), func(id string) bool { return still[id] })
	if len(gone) == 0 {
		return nil
	}
	return w.write(ctx, func(t *txn, row *erow) error {
		waits := slices.DeleteFunc(anyStrings(row.Props["removing"]), func(id string) bool { return slices.Contains(gone, id) })
		return patchChanged(t, row, map[string]any{"removing": listOrNil(waits)})
	})
}

// clear removes what waits to be removed on a machine whose own record is
// gone. Nothing keeps what fails here.
func (w *machineWorker) clear(link machine.Link, environments []string) {
	ctx, cancel := context.WithTimeout(w.server, w.links.times.dial)
	defer cancel()
	for _, id := range environments {
		_ = w.remove(ctx, machine.Client{Link: link}, id) // It says so itself.
	}
}

func (w *machineWorker) environments(ctx context.Context, client machine.Client) (map[string]machine.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, w.links.times.ask)
	defer cancel()
	list, err := client.Environments(ctx)
	if err != nil {
		return nil, machineSaid("The machine's agent does not answer", err)
	}
	have := make(map[string]machine.Status, len(list))
	for _, status := range list {
		have[status.ID] = status
	}
	return have, nil
}

// settleEnvironment does it for one, and prepares it anew for each of asked.
func (w *machineWorker) settleEnvironment(ctx context.Context, client machine.Client, info machine.Info, provider, env *erow, status machine.Status, known bool, asked []chan prepareAnswer) (bool, error) {
	became, why := machine.Status{}, errMachineAway
	defer func() { answerAsked(asked, became, why) }()
	listed := env
	repo, err := w.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMCodeRepository, ID: propRefID(env.Props["codeRepository"])})
	if err != nil {
		return false, err
	}
	// Read after its repository's commands: those that took its secrets back
	// must not get them.
	if env, err = w.ds.loadRowDB(ctx, env.ref()); err != nil {
		return false, err
	}
	if !sameMachineAndRepository(listed, env) {
		why = errEnvironmentMoved
		return false, nil // That write wakes this worker again.
	}
	headers, secrets, missing, err := w.ds.machineHeaders(ctx, env)
	withheld := err == nil && !info.CheckoutKey && machine.IsCheckoutKey(headers.Get(checkoutHeader))
	if withheld {
		headers.Del(checkoutHeader)
		headers.Del(checkoutPinHeader)
		missing = strings.TrimSpace(missing + " " + oldProgramFor(provider))
	}
	if err != nil {
		why = err
		return false, w.noteEnvironment(ctx, env, machine.Status{State: machine.StateFailed, Detail: err.Error()}, nil)
	}
	// The secrets were checked against the machine and cluster of now.
	at := propString(env, "runtime")
	if now, err := w.ds.loadRowDB(ctx, w.ref()); err != nil {
		return false, err
	} else if now == nil || pinOfMachine(now, at) != pinOfMachine(provider, at) {
		why = errEnvironmentMoved
		return false, nil // That write wakes this worker again as well.
	}
	want := machineEnvironment(provider, repo, env)
	revision := want.Revision()
	raw, _ := json.Marshal([]any{revision, headers})
	sum := sha256.Sum256(raw)
	// Once on every link as well, because an agent keeps no variable.
	if sent := string(sum[:]); !known || status.Revision != revision || w.sent[env.ID] != sent {
		// The agent first ends what runs in the environment and clears it.
		pctx, cancel := context.WithTimeout(ctx, w.links.times.dial)
		status, err = client.Put(pctx, env.ID, want, headers)
		cancel()
		if err != nil {
			delete(w.sent, env.ID)
			failed := machine.Status{State: machine.StateFailed}
			var refused *machine.Error
			if errors.As(err, &refused) {
				if failed.Detail, err = w.refusal(ctx, env, want, refused); err != nil {
					return false, err
				}
				why = fmt.Errorf("%w: %s", substrate.ErrValidation, scrubSecretStrings(failed.Detail, secrets))
			} else if _, err := w.ask(ctx, client); err != nil {
				return false, err
			} else {
				failed.Detail = "The machine did not take the settings of this environment in time, although it answers. The server tries again."
			}
			return false, w.noteEnvironment(ctx, env, failed, secrets)
		}
		w.sent[env.ID] = sent
	}
	if len(asked) > 0 {
		// The machine has the commands and the variables that were just read. An
		// agent uses a checkout token once, so it gets that again.
		again := headers.Clone()
		again.Del(machine.VariablesHeader)
		pctx, cancel := context.WithTimeout(ctx, w.links.times.ask)
		prepared, err := client.Prepare(pctx, env.ID, again)
		cancel()
		var refused *machine.Error
		switch {
		case err == nil:
			status, why = prepared, nil
		case errors.As(err, &refused) && refused.Status == http.StatusNotFound:
			why = fmt.Errorf("%w: the machine does not have this environment yet", substrate.ErrUnavailable)
		case refused != nil:
			why = fmt.Errorf("%w: %s", substrate.ErrValidation, scrubSecretStrings(refused.Message, secrets))
		}
	}
	if withheld && unreadByOldProgram(status) {
		status.Detail = ""
	}
	status.Detail = strings.TrimSpace(missing + " " + status.Detail)
	became = status
	became.Detail = scrubSecretStrings(status.Detail, secrets)
	if err := w.noteEnvironment(ctx, env, status, secrets); err != nil {
		return false, err
	}
	if status.State == machine.StateReady {
		w.discover(ctx, env, info.Version+" "+status.Revision+" "+status.Commit)
	}
	return status.State == machine.StatePreparing, nil
}

// refusal is what the agent says to an environment that it does not take, and
// where drafts keep another checkout there, what the owner can put back. The
// connection's tools still name that checkout, as the agent serves it on.
func (w *machineWorker) refusal(ctx context.Context, env *erow, want machine.Environment, refused *machine.Error) (string, error) {
	if refused.Status != http.StatusConflict {
		return refused.Message, nil
	}
	server, err := w.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil || server == nil {
		return refused.Message, err
	}
	had, _ := checkoutDescriptor(server)
	repository, base, directory := sshText(had, "repository"), sshText(had, "base"), sshText(had, "directory")
	if repository == "" || repository == want.Repository && base == want.Base && directory == want.Directory {
		return refused.Message, nil
	}
	return fmt.Sprintf("%s.\n\nThe machine still has %s, branch %q, directory %q. Put these back in the code repository's record to go on with the drafts, or remove the environment, which ends them.",
		strings.TrimRight(refused.Message, ". "), repository, base, directory), nil
}

// discover reads the tools of an environment's connection when they can have
// changed or are due.
func (w *machineWorker) discover(ctx context.Context, env *erow, of string) {
	server, err := w.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil || server == nil || server.DeletedAt != nil || !mcpServerEnabled(server) {
		return
	}
	at, _ := time.Parse(time.RFC3339Nano, propString(server, "discoveredAt"))
	if w.discovered[env.ID] == of && propString(server, "status") == mcpStatusConnected &&
		nowUTC().Sub(at) < time.Duration(mcpRefreshMinutes(server))*time.Minute {
		return
	}
	res, err := w.ds.refreshOneMCPServer(ctx, server)
	if err != nil {
		if ctx.Err() == nil {
			w.ds.svc.log.Warn("substrate: read the tools of an environment", "repository", w.ds.info.ID, "environment", env.ID, "error", err)
		}
		return
	}
	if res.Status == mcpStatusConnected {
		w.discovered[env.ID] = of
	}
}

// noteEnvironment writes where a preparation stands, when that is news.
func (w *machineWorker) noteEnvironment(ctx context.Context, env *erow, status machine.Status, secrets []string) error {
	switch status.State {
	case machine.StatePreparing, machine.StateReady, machine.StateFailed:
	default:
		// The record has no such state, and this is one environment's trouble,
		// not its machine's.
		status = machine.Status{State: machine.StateFailed, Detail: fmt.Sprintf("The machine's agent says that this environment is %q, which this server does not understand. Update the server and the agent.", ownersText(string(status.State), 40))}
	}
	detail := strings.TrimSpace(status.Detail)
	if status.State == machine.StateFailed && strings.TrimSpace(status.Log) != "" {
		detail = strings.TrimSpace(detail + "\n\n" + ownersText(strings.TrimSpace(status.Log), 4000))
	}
	detail = ownersText(scrubSecretStrings(detail, secrets), 6000)
	state := string(status.State)
	needs, err := w.ds.environmentNeeds(ctx, w.ds.db, env)
	if err != nil {
		return err
	}
	now := nowUTC()
	if jsonEqual(needs, env.Props["needs"]) && state == propString(env, "status") && (status.Commit == "" || status.Commit == propString(env, "commit")) && (detail == propString(env, "statusDetail") ||
		status.State == machine.StatePreparing && now.Sub(w.details[env.ID]) < w.links.times.detail) {
		return nil
	}
	if state == propString(env, "status") {
		// The first step after a change of the state does not wait.
		w.details[env.ID] = now
	}
	return w.write(ctx, func(t *txn, _ *erow) error {
		row, err := t.loadRow(env.ref(), false)
		if err != nil || row == nil || row.DeletedAt != nil || propRefID(row.Props["environmentProvider"]) != w.id {
			return err
		}
		props := map[string]any{"status": state, "statusDetail": nil, "needs": needs}
		if detail != "" {
			props["statusDetail"] = detail
		}
		if status.Commit != "" {
			props["commit"] = ownersText(status.Commit, 100)
		}
		if propString(row, "status") != state {
			props["statusAt"] = t.now.Format(time.RFC3339Nano)
		}
		return patchChanged(t, row, props)
	})
}

// machineHeaders are what the preparation of an environment needs and its
// settings may not hold: its variables and the key or token that reads its
// repository. The secrets are for scrubbing what comes back. What the owner has
// to do before all of it can be sent is in missing, for the environment's state:
// the machine then gets the rest, as reading and editing a draft need none of it.
func (ds *dataset) machineHeaders(ctx context.Context, env *erow) (headers http.Header, secrets []string, missing string, err error) {
	headers = http.Header{}
	var lacks []string
	variables, err := ds.environmentVariables(ctx, env)
	switch {
	case errors.Is(err, errVariablesReview):
		lacks = append(lacks, saveVariablesAgain)
	case errors.Is(err, errSavedSecret), errors.Is(err, errVariablesUnusable):
		lacks = append(lacks, "Its variables that are secrets were not sent: "+err.Error()+". Choose another secret or enter its value again.")
	case err != nil:
		return nil, nil, "", err
	}
	if err != nil {
		if variables = plainVariables(env); machine.CheckVariables(variables) != nil {
			variables = nil
		}
	}
	if len(variables) > 0 {
		value, err := machine.EncodeVariables(variables)
		if err != nil {
			return nil, nil, "", err
		}
		headers.Set(machine.VariablesHeader, value)
		for _, v := range variables {
			secrets = append(secrets, v.SecretTexts()...)
		}
	}
	if !holdsSecret(env, "checkoutToken") {
		return headers, secrets, strings.Join(lacks, " "), nil
	}
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: env.ID})
	if err != nil {
		return nil, nil, "", err
	}
	if server == nil || propString(env, "checkoutBinding") == "" || propString(env, "checkoutBinding") != propString(server, "grantBinding") {
		lacks = append(lacks, saveTokenAgain)
		return headers, secrets, strings.Join(lacks, " "), nil
	}
	token, err := ds.openSecretProp(ctx, env, "checkoutToken")
	if ctx.Err() != nil {
		return nil, nil, "", ctx.Err()
	}
	if err != nil {
		lacks = append(lacks, "The SSH key or token for its repository cannot be read. Choose or enter it again.")
		return headers, secrets, strings.Join(lacks, " "), nil
	}
	credential, texts, err := checkoutCredential(token)
	if err != nil {
		lacks = append(lacks, "What reads its repository cannot be used. Choose another SSH key or token.")
		return headers, secrets, strings.Join(lacks, " "), nil
	}
	setCheckoutHeaders(headers, env, credential)
	return headers, append(secrets, texts...), strings.Join(lacks, " "), nil
}

// machineLink is the link that serves the environment of a connection, or why
// there is none.
func (ds *dataset) machineLink(ctx context.Context, environment string) (machine.Link, error) {
	return ds.machineLinkOn(ctx, ds.db, environment)
}

// machineLinkOn is machineLink with the records read through q, the pool or the
// caller's transaction.
func (ds *dataset) machineLinkOn(ctx context.Context, q dbx, environment string) (machine.Link, error) {
	env, err := ds.loadRowOn(ctx, q, eref{Kind: vocabulary.KindLLMEnvironment, ID: environment})
	if err != nil {
		return nil, err
	}
	if env == nil || env.DeletedAt != nil {
		return nil, fmt.Errorf("%w: the environment of this connection was removed", substrate.ErrValidation)
	}
	provider, err := ds.loadRowOn(ctx, q, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: propRefID(env.Props["environmentProvider"])})
	if err != nil {
		return nil, err
	}
	if !isMachine(provider) {
		return nil, fmt.Errorf("%w: this environment runs on no machine", substrate.ErrValidation)
	}
	name := cmp.Or(propString(provider, "label"), provider.ID)
	if provider.Props["enabled"] != true {
		return nil, noLinkError{fmt.Sprintf("the machine %q is paused", name)}
	}
	if worker := ds.machines.worker(provider.ID); worker != nil && worker.reach == machineReach(provider) {
		link, away := worker.current()
		if link != nil {
			return link, nil
		}
		// Since when is known only of a link that this server had itself.
		if worker.wasUp() {
			return nil, noLinkError{fmt.Sprintf("the machine %q is not connected since %s", name, away.UTC().Format("2006-01-02 15:04 UTC"))}
		}
	}
	return nil, noLinkError{fmt.Sprintf("the machine %q is not connected", name)}
}

// machinePin names the machine that an environment is on, "" for a worker's.
func (ds *dataset) machinePin(ctx context.Context, env *erow) (string, error) {
	return ds.machinePinOn(ctx, ds.db, env)
}

// machinePinOn is machinePin read through q, the pool or the caller's
// transaction.
func (ds *dataset) machinePinOn(ctx context.Context, q dbx, env *erow) (string, error) {
	provider := propRefID(env.Props["environmentProvider"])
	if provider == "" {
		return "", nil
	}
	row, err := ds.loadRowOn(ctx, q, eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: provider})
	if err != nil || !isMachine(row) {
		return "", err
	}
	return pinOfMachine(row, propString(env, "runtime")), nil
}

// pinOfMachine says which machine a provider is, by what proves it: the user
// and the confirmed host key, or the token of its agent. It stays the same when
// the machine connects again. The address is not in it: another one takes the
// confirmation of the host key back. For Agent Substrate the cluster that the
// owner named is in it, as the commands run there.
func pinOfMachine(provider *erow, runtime string) string {
	ssh := machineSSH(provider.Props["ssh"])
	pin := []any{provider.ID, provider.Props["connect"], sshText(ssh, "user"), sshText(ssh, "hostKey"), provider.Props["tokenHash"]}
	if c := agentCluster(provider); runtime == string(machine.RuntimeAgentSubstrate) && c != nil && *c != (machine.AgentSubstrate{}) {
		pin = append(pin, c.Context, c.Space, c.Registry, c.Workers)
	}
	raw, _ := json.Marshal(pin)
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
