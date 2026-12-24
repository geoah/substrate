package engine

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// heldLink keeps the requests that holds names until the caller gives up.
type heldLink struct {
	*testLink
	holds func(*http.Request) bool
}

func (l *heldLink) RoundTrip(r *http.Request) (*http.Response, error) {
	if l.holds(r) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	return l.testLink.RoundTrip(r)
}

func onBuilder(change map[string]any) map[string]any {
	out := map[string]any{
		"label": "Pantry", "enabled": true, "lifecycle": "ondemand",
		"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "builder"),
		"codeRepository":      vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "recipes"),
	}
	for name, value := range change {
		out[name] = value
	}
	return out
}

// putDraft keeps a draft on env as a run records one.
func putDraft(t *testing.T, ds *dataset, id, env string, props map[string]any) {
	t.Helper()
	err := ds.runRecordTx(t.Context(), substrate.ActorSystem, exemptConversation, func(tx *txn) error {
		if _, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMWorkspace, ID: "ws-" + id, Properties: map[string]any{
			"thread": "soup", "agent": mcpTestPackage + "/helper", "environment": env,
		}}); err != nil {
			return err
		}
		all := map[string]any{
			"thread": "soup", "agent": mcpTestPackage + "/helper", "workspace": "ws-" + id, "goal": "Season it", "operation": "workspace_open",
			"phase": "opened", "revision": 1, "expiresAt": nowUTC().Add(time.Hour).Format(time.RFC3339Nano),
		}
		for name, value := range props {
			all[name] = value
		}
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: id, Properties: all})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func patchAs(t *testing.T, ds *dataset, kind, id string, props map[string]any) error {
	t.Helper()
	_, err := ds.Patch(t.Context(), substrate.ActorPerson, kind, id, substrate.PatchInput{Properties: props})
	return err
}

func deleteAs(t *testing.T, ds *dataset, kind, id string) error {
	t.Helper()
	_, err := ds.Delete(t.Context(), substrate.ActorPerson, kind, id, substrate.DeleteInput{})
	return err
}

// A draft stands on its checkout, so nobody changes that under it. What is no
// draft any more holds nobody up, and removing the environment always works.
func TestAnOpenDraftKeepsItsCheckout(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "menus", Properties: map[string]any{
		"label": "Menus", "repository": "example/menus", "base": "main", "directory": ".",
	}})
	for _, id := range []string{"kitchen", "pantry"} {
		mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: id, Properties: onBuilder(map[string]any{"label": "The " + id})})
	}
	repository := func(props map[string]any) error {
		return patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", props)
	}

	past := nowUTC().Add(-time.Minute).Format(time.RFC3339Nano)
	putDraft(t, ds, "expired", "kitchen", map[string]any{"expiresAt": past})
	putDraft(t, ds, "endless", "kitchen", map[string]any{"expiresAt": nil})
	putDraft(t, ds, "closed", "kitchen", map[string]any{"phase": draftClosed})
	putDraft(t, ds, "merged", "kitchen", map[string]any{"phase": draftMerged})
	putDraft(t, ds, "elsewhere", "cellar", nil)
	putDraft(t, ds, "command", "kitchen", map[string]any{"operation": "workspace_exec"})
	if err := repository(map[string]any{"base": "next"}); err != nil {
		t.Fatalf("drafts that are gone hold the owner up: %v", err)
	}

	putDraft(t, ds, "open", "kitchen", map[string]any{"phase": "published"})
	for name, props := range map[string]map[string]any{
		"repository": {"repository": "example/soups"}, "branch": {"base": "main"}, "directory": {"directory": "soups"},
	} {
		err := repository(props)
		if !errors.Is(err, substrate.ErrGuard) || !strings.Contains(err.Error(), `"The kitchen"`) || strings.Contains(err.Error(), "pantry") || !strings.Contains(err.Error(), "remove the environment") {
			t.Errorf("another %s under an open draft: %v", name, err)
		}
	}
	if err := repository(map[string]any{"setupCommand": "make tools", "label": "All recipes"}); err != nil {
		t.Errorf("what no draft stands on: %v", err)
	}
	menus := map[string]any{"codeRepository": vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, "menus")}
	if err := patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", menus); !errors.Is(err, substrate.ErrGuard) {
		t.Errorf("another repository for the environment: %v", err)
	}
	if err := patchAs(t, ds, vocabulary.KindLLMEnvironment, "pantry", menus); err != nil {
		t.Errorf("an environment without a draft: %v", err)
	}
	if row := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); propString(row, "base") != "next" {
		t.Errorf("a refused change was kept: %v", row.Props)
	}

	// The way out of a machine that never comes back, with the same id again.
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	if got := propString(machineRow(t, ds, vocabulary.KindLLMTask, "open"), "phase"); got != draftClosed {
		t.Errorf("the draft of a removed environment is %q", got)
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	if err := repository(map[string]any{"base": "main"}); err != nil {
		t.Errorf("after the environment was removed: %v", err)
	}
}

// Where only the agent knows of a draft, its environment says what to put
// back.
func TestARefusedCheckoutSaysWhatToPutBack(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	m.set(func() { m.refusal = "1 draft is open. Publish or close it" })
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": "next"})
	detail := propString(waitEnvironment(t, ds, "failed"), "statusDetail")
	for _, want := range []string{"1 draft is open. Publish or close it.", "example/recipes", `branch "main"`, `directory "."`, "remove the environment"} {
		if !strings.Contains(detail, want) {
			t.Errorf("the environment does not say %q: %q", want, detail)
		}
	}
	// With the old branch again, a refusal is about something else.
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": "main", "setupCommand": "make tools"})
	waitFor(t, "the plain words", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), "statusDetail") == "1 draft is open. Publish or close it"
	})
	m.set(func() { m.refusal = "" })
	waitEnvironment(t, ds, "ready")
}

// A draft can be recorded after its checkout was changed. What the machine still
// has can be put back all the same, and nothing else.
func TestARefusedCheckoutCanBePutBack(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "menus", Properties: map[string]any{
		"label": "Menus", "repository": "example/menus", "base": "main", "directory": ".",
	}})
	m.set(func() { m.refusal = "1 draft is open. Publish or close it" })
	recipes := func(base string) error {
		return patchAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"base": base})
	}
	repository := func(id string) error {
		return patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"codeRepository": vocabulary.RecordPath(vocabulary.KindLLMCodeRepository, id)})
	}

	if err := recipes("next"); err != nil {
		t.Fatal(err)
	}
	waitEnvironment(t, ds, "failed")
	putDraft(t, ds, "late", "kitchen", nil)
	if err := recipes("other"); !errors.Is(err, substrate.ErrGuard) {
		t.Errorf("a third branch under an open draft: %v", err)
	}
	if err := recipes("main"); err != nil {
		t.Errorf("the branch that the machine has: %v", err)
	}
	if err := recipes("next"); !errors.Is(err, substrate.ErrGuard) {
		t.Errorf("away from it again: %v", err)
	}

	// The same through the environment's own record.
	putDraft(t, ds, "late", "kitchen", map[string]any{"phase": draftClosed})
	if err := repository("menus"); err != nil {
		t.Fatal(err)
	}
	putDraft(t, ds, "later", "kitchen", nil)
	if err := repository("recipes"); err != nil {
		t.Errorf("the repository that the machine has: %v", err)
	}
	if err := repository("menus"); !errors.Is(err, substrate.ErrGuard) {
		t.Errorf("away from it again: %v", err)
	}
	m.set(func() { m.refusal = "" })
	waitEnvironment(t, ds, "ready")
}

// One environment that takes its time or says something odd costs the others
// nothing.
func TestOneEnvironmentsTroubleStaysItsOwn(t *testing.T) {
	t.Parallel()
	m := startTestMachine(t)
	var dials atomic.Int32
	var holds atomic.Value
	holds.Store("")
	ds := openInternalDataset(t, WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) {
		dials.Add(1)
		return &heldLink{testLink: m.link(), holds: func(r *http.Request) bool {
			return r.Method+" "+r.URL.Path == holds.Load().(string)
		}}, nil
	}))
	quickMachines(ds)
	// What may take long has the time of an installation, not of a question.
	ds.machines.times.ask, ds.machines.times.dial = time.Minute, 200*time.Millisecond
	putMachineRecords(t, ds)
	overSSH(t, ds, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "attic", Properties: onBuilder(map[string]any{"label": "Attic"})})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	holds.Store("PUT /v1/environments/attic")
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	attic := func() *erow { return machineRow(t, ds, vocabulary.KindLLMEnvironment, "attic") }
	waitEnvironment(t, ds, "ready")
	waitFor(t, "the slow one's words", func() bool { return strings.Contains(propString(attic(), "statusDetail"), "in time") })
	if status := propString(attic(), "status"); status != "failed" {
		t.Errorf("the slow one is %q", status)
	}
	holds.Store("")
	waitFor(t, "the slow one", func() bool { return propString(attic(), "status") == "ready" })

	m.set(func() { m.states = map[string]machine.State{"attic": "warming"} })
	waitFor(t, "the odd state", func() bool {
		return propString(attic(), "status") == "failed" && strings.Contains(propString(attic(), "statusDetail"), `"warming"`)
	})
	m.set(func() { m.states = nil })
	waitFor(t, "a state that is known", func() bool { return propString(attic(), "status") == "ready" })

	holds.Store("DELETE /v1/environments/attic")
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "attic"); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": "make tools"})
	waitFor(t, "the other's change", func() bool { put, _ := m.has("kitchen"); return put.Setup == "make tools" })
	time.Sleep(3 * ds.machines.times.dial)
	removing := func() []string {
		return anyStrings(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Props["removing"])
	}
	if got := removing(); len(got) != 1 || got[0] != "attic" {
		t.Errorf("the machine still has the attic, and its record says %v", got)
	}
	holds.Store("")
	waitFor(t, "the attic to go", func() bool { _, ok := m.has("attic"); return !ok && len(removing()) == 0 })
	if n := dials.Load(); n != 1 {
		t.Errorf("the link was opened %d times", n)
	}
	if status := propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"), "status"); status != "ready" {
		t.Errorf("the other environment is %q", status)
	}
}

func TestTheConnectionOfAMachinesEnvironmentStays(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(map[string]any{"label": "Kitchen"})})
	if err := deleteAs(t, ds, vocabulary.KindLLMMCPServer, "kitchen"); !errors.Is(err, substrate.ErrForbidden) || !strings.Contains(err.Error(), `"Kitchen"`) {
		t.Errorf("removed the connection alone: %v", err)
	}
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	if server := machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen"); server.ID != "" && server.DeletedAt == nil {
		t.Error("the connection outlived its environment")
	}
}

// The reason why an installed agent cannot be used stays until one can.
func TestAnOldAgentStaysTheReason(t *testing.T) {
	t.Parallel()
	m := startTestMachine(t)
	ds := openInternalDataset(t)
	quickMachines(ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "builder", Properties: map[string]any{
		"label": "Builder", "runtime": "host", "connect": "agent", "enabled": true,
	}})
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	token, err := ds.NewMachineToken(t.Context(), substrate.ActorPerson, "builder")
	if err != nil {
		t.Fatal(err)
	}
	m.set(func() { m.protocol = machine.Protocol - 1 })
	if err := ds.AcceptMachine(t.Context(), token, m.link()); err != nil {
		t.Fatal(err)
	}
	const says = "Update the agent"
	if row := waitMachine(t, ds, machineError); !strings.Contains(propString(row, "statusDetail"), says) {
		t.Fatalf("an old agent: %v", row.Props)
	}
	time.Sleep(4 * ds.machines.times.grace)
	got, err := ds.ConnectMachine(t.Context(), substrate.ActorPerson, "builder")
	if err != nil || got.Status != machineError || !strings.Contains(got.StatusDetail, says) {
		t.Fatalf("after another try: %+v, %v", got, err)
	}
	m.set(func() { m.protocol = machine.Protocol })
	link := m.link()
	if err := ds.AcceptMachine(t.Context(), token, link); err != nil {
		t.Fatal(err)
	}
	waitMachine(t, ds, machineConnected)
	_ = link.Close()
	if row := waitMachine(t, ds, machineWaiting); propString(row, "statusDetail") != "" {
		t.Errorf("an agent that worked and left: %v", row.Props)
	}
}

// What a machine still has of removed environments is on its record until it
// is gone, and goes with the machine where that can be reached.
func TestAMachineKeepsNothingOfWhatWasRemoved(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "second", Properties: map[string]any{
		"label": "Second", "runtime": "host", "connect": "agent", "enabled": true,
	}})
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "pantry", Properties: onBuilder(nil)})
	waitFor(t, "the pantry", func() bool {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironment, "pantry"), "status") == "ready"
	})
	removing := func() string {
		return strings.Join(anyStrings(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Props["removing"]), " ")
	}
	power := func(on bool) {
		t.Helper()
		mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"enabled": on})
	}

	power(false)
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "pantry", map[string]any{"environmentProvider": vocabulary.RecordPath(vocabulary.KindLLMEnvironmentProvider, "second")})
	if got := removing(); got != "kitchen pantry" {
		t.Errorf("a paused machine has to remove %q", got)
	}
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(map[string]any{"enabled": false})})
	if got := removing(); got != "pantry" {
		t.Errorf("with the kitchen back it has to remove %q", got)
	}
	power(true)
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"enabled": true})
	waitFor(t, "the pantry to go", func() bool { _, ok := m.has("pantry"); return !ok && removing() == "" })
	waitEnvironment(t, ds, "ready")

	// What no record here ever named can be another server's, also when the
	// machine goes.
	m.set(func() { m.envs["cellar"] = machine.Environment{Repository: "example/cellar"} })
	detail := func() string {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), "statusDetail")
	}
	waitFor(t, "the stranger's name", func() bool { return strings.Contains(detail(), `"cellar"`) })
	if row := waitMachine(t, ds, machineConnected); strings.Contains(detail(), "kitchen") {
		t.Errorf("the machine says %v", row.Props)
	}

	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the kitchen to go", func() bool { _, ok := m.has("kitchen"); return !ok && removing() == "" })
	if _, ok := m.has("cellar"); !ok {
		t.Error("an environment of nobody knows whom was removed")
	}
}

// A pass that sees first that the machine is gone clears it too.
func TestAPassClearsAMachineThatIsGone(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	if err := ds.inTx(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, false, func(tx *txn) error {
		for _, ref := range []eref{{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen"}, {Kind: vocabulary.KindLLMEnvironmentProvider, ID: "builder"}} {
			if _, err := tx.softDelete(ref); err != nil {
				return err
			}
		}
		tx.afterCommit = nil // whoever removes it has not come to leave yet
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ds.machines.settle(t.Context())
	waitFor(t, "the kitchen to go", func() bool { _, ok := m.has("kitchen"); return !ok })
	if ds.machines.worker("builder") != nil {
		t.Error("the machine is still looked after")
	}
}

// A pass that sees first that a machine became a worker's address leaves its
// link to whoever changed it, who knows what is still to be removed there.
func TestAPassLeavesAMachineThatBecameAWorker(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMMCPServer, ID: "worker", Properties: map[string]any{
		"label": "Worker", "url": "https://worker.example.test/mcp", "preset": "sandbox", "enabled": true,
	}})
	var hooks []func()
	if err := ds.inTx(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, false, func(tx *txn) error {
		if _, err := tx.softDelete(eref{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen"}); err != nil {
			return err
		}
		if _, err := tx.patch(eref{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "builder"}, substrate.PatchInput{Properties: map[string]any{
			"connect": connectWorker, "ssh": nil, "runtime": "docker", "connections": []any{"worker"},
		}}); err != nil {
			return err
		}
		hooks, tx.afterCommit = tx.afterCommit, nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ds.machines.settle(t.Context())
	for _, hook := range hooks {
		hook()
	}
	waitFor(t, "the kitchen to go", func() bool { _, ok := m.has("kitchen"); return !ok })
	if ds.machines.worker("builder") != nil {
		t.Error("the machine is still looked after")
	}
}

// An environment and its machine, one right after the other: the link lives
// until the machine has removed what it was told to.
func TestAMachineThatGoesIsCleared(t *testing.T) {
	t.Parallel()
	m := startTestMachine(t)
	asked := make(chan struct{})
	var once atomic.Bool
	var logs syncBuffer
	ds := openInternalDataset(t, WithLogger(slog.New(slog.NewTextHandler(&logs, nil))), WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) {
		return &heldLink{testLink: m.link(), holds: func(r *http.Request) bool {
			if r.Method != http.MethodDelete || !once.CompareAndSwap(false, true) {
				return false
			}
			close(asked)
			return true
		}}, nil
	}))
	quickMachines(ds)
	putMachineRecords(t, ds)
	overSSH(t, ds, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	m.set(func() { m.envs["cellar"] = machine.Environment{Repository: "example/cellar"} })
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitEnvironment(t, ds, "ready")
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-asked:
	case <-time.After(30 * time.Second):
		t.Fatalf("nobody asked the machine to remove the kitchen: %v", machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Props)
	}
	if err := deleteAs(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the kitchen to go", func() bool { _, ok := m.has("kitchen"); return !ok })
	if _, ok := m.has("cellar"); !ok {
		t.Error("an environment of nobody knows whom was removed")
	}
	// The call that ended with the link was made again, so nothing was kept.
	if said := logs.String(); strings.Contains(said, "kept an environment") {
		t.Errorf("the server said of a removal that worked: %s", said)
	}
}

// A copy of a repository on another server reaches the same agent. It removes
// there what its own owner removes in it, and nothing that only the first
// server knows.
func TestACopyLeavesTheOthersEnvironmentsAlone(t *testing.T) {
	t.Parallel()
	first, _, m := connectedKitchen(t, nil)
	mustPutInternal(t, first, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "pantry", Properties: onBuilder(nil)})
	waitFor(t, "the pantry", func() bool { _, ok := m.has("pantry"); return ok })

	second := openInternalDataset(t, WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) { return m.link(), nil }))
	quickMachines(second)
	putMachineRecords(t, second)
	overSSH(t, second, nil)
	mustPutInternal(t, second, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	if err := second.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitEnvironment(t, second, "ready")
	says := func(ds *dataset) string {
		return propString(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), "statusDetail")
	}
	waitFor(t, "the pantry's name", func() bool { return strings.Contains(says(second), `"pantry"`) })
	waitMachine(t, second, machineConnected)
	if got := says(first); got != "" {
		t.Errorf("the first server says %q", got)
	}
	time.Sleep(5 * second.machines.times.idle)
	if _, ok := m.has("pantry"); !ok {
		t.Fatal("the copy removed what it does not know")
	}

	// The first one removes it, and the copy has nothing more to say.
	if err := deleteAs(t, first, vocabulary.KindLLMEnvironment, "pantry"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pantry to go", func() bool { _, ok := m.has("pantry"); return !ok && says(second) == "" })
	if _, ok := m.has("kitchen"); !ok {
		t.Error("the kitchen went too")
	}
}

func TestAnEnvironmentOutlivesItsRepositorysRecord(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	if err := deleteAs(t, ds, vocabulary.KindLLMCodeRepository, "recipes"); err != nil {
		t.Fatal(err)
	}
	if err := patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"label": "Big kitchen", "base": "elsewhere"}); err != nil {
		t.Fatalf("renamed: %v", err)
	}
	if row := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); propString(row, "label") != "Big kitchen" || propString(row, "repository") != "example/recipes" || propString(row, "base") != "main" || propString(row, "directory") != "." {
		t.Errorf("the environment has %v", row.Props)
	}
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "pantry", Properties: onBuilder(nil)}); !errors.Is(err, substrate.ErrValidation) {
		t.Errorf("a new environment of a repository that is gone: %v", err)
	}
}

// Between a change of how a machine is reached and the end of its old worker,
// that worker serves no call and writes no news.
func TestAnOldWorkerHasNoSay(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]map[string]any{
		"another address": {"ssh": map[string]any{"host": "elsewhere.example.test", "user": "agent", "key": secretPath("builder-key"), "hostKey": testHostKey("k")}},
		"paused":          {"enabled": false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, _, _ := connectedKitchen(t, nil)
			if _, err := ds.machineLink(t.Context(), "kitchen"); err != nil {
				t.Fatal(err)
			}
			ds.machines.mu.Lock()
			ds.machines.active = false // The worker stays.
			ds.machines.mu.Unlock()
			worker := ds.machines.worker("builder")
			mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", change)
			if _, err := ds.machineLink(t.Context(), "kitchen"); !errors.Is(err, substrate.ErrUnavailable) {
				t.Errorf("a call goes over the old link: %v", err)
			}
			if err := worker.noteConnected(t.Context(), machine.Info{Hostname: "old"}); err != nil {
				t.Fatal(err)
			}
			if row := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"); propString(row, "status") != machineWaiting {
				t.Errorf("the old worker wrote %v", row.Props)
			}
		})
	}
}

func TestATokenEndsWithTheWayItWasMadeFor(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	putMachineRecords(t, ds)
	ssh := machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder").Props["ssh"]
	byAgent := map[string]any{"connect": "agent", "ssh": nil}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", byAgent)
	token, err := ds.NewMachineToken(t.Context(), substrate.ActorPerson, "builder")
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.CheckMachineToken(t.Context(), token); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", map[string]any{"connect": "ssh", "ssh": ssh})
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder", byAgent)
	if err := ds.CheckMachineToken(t.Context(), token); !errors.Is(err, substrate.ErrAuth) {
		t.Errorf("the token came back with the way: %v", err)
	}
}

func TestAPausedEnvironmentIsNotPrepared(t *testing.T) {
	t.Parallel()
	ds, _, m := connectedKitchen(t, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "pantry", Properties: onBuilder(nil)})
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"enabled": false})
	// The second change comes after a pass over all of them that saw the first.
	for _, command := range []string{"make one", "make two"} {
		mustPatchInternal(t, ds, vocabulary.KindLLMCodeRepository, "recipes", map[string]any{"setupCommand": command})
		waitFor(t, command, func() bool { put, _ := m.has("pantry"); return put.Setup == command })
	}
	if put, ok := m.has("kitchen"); !ok || put.Setup != "make deps" {
		t.Errorf("a paused environment was sent %+v, %v", put, ok)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"enabled": true})
	waitFor(t, "the resumed one", func() bool { put, _ := m.has("kitchen"); return put.Setup == "make two" })
}

// The address in a connection is checked again where a call uses it.
func TestAMachinesAddressServesItsEnvironmentAlone(t *testing.T) {
	t.Parallel()
	ds, _, _ := connectedKitchen(t, nil)
	row := machineRow(t, ds, vocabulary.KindLLMMCPServer, "kitchen")
	if _, _, err := ds.buildMCPClientConfig(t.Context(), row, nil); err != nil {
		t.Fatal(err)
	}
	row.Props["url"] = machine.URL("pantry")
	if _, _, err := ds.buildMCPClientConfig(t.Context(), row, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Errorf("the kitchen's connection took the pantry's address: %v", err)
	}
}

// lastSeen is written now and then, so after a start of the server it is no
// answer to since when a machine is gone.
func TestAMachineIsGoneSinceTheServerSawIt(t *testing.T) {
	t.Parallel()
	m := startTestMachine(t)
	var up atomic.Bool
	var current atomic.Pointer[testLink]
	up.Store(true)
	ds := openInternalDataset(t, WithMachineDialer(func(context.Context, machine.SSH) (machine.Link, error) {
		if !up.Load() {
			return nil, errors.New("no route to the machine")
		}
		link := m.link()
		current.Store(link)
		return link, nil
	}))
	quickMachines(ds)
	putMachineRecords(t, ds)
	overSSH(t, ds, nil)
	mustPutInternal(t, ds, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "kitchen", Properties: onBuilder(nil)})
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitEnvironment(t, ds, "ready")
	up.Store(false)
	_ = current.Load().Close()
	waitMachine(t, ds, machineError)
	if _, err := ds.machineLink(t.Context(), "kitchen"); err == nil || !strings.Contains(err.Error(), "is not connected since") {
		t.Errorf("a machine that went: %v", err)
	}

	// A worker of its own is all that a start of the server leaves.
	ds.machines.drop("builder")
	if err := ds.KeepMachines(t.Context()); err != nil {
		t.Fatal(err)
	}
	if seen := propString(machineRow(t, ds, vocabulary.KindLLMEnvironmentProvider, "builder"), "lastSeen"); seen == "" {
		t.Fatal("the machine was never seen")
	}
	if _, err := ds.machineLink(t.Context(), "kitchen"); !errors.Is(err, substrate.ErrUnavailable) || !strings.Contains(err.Error(), "is not connected") || strings.Contains(err.Error(), "since") {
		t.Errorf("after a start of the server: %v", err)
	}
}

// Work without a question was allowed in a container. Only the owner's own hand
// takes that along to the machine itself.
func TestAProposalTakesNoFreeHandToTheMachine(t *testing.T) {
	t.Parallel()
	ds, _, _ := connectedKitchen(t, map[string]any{"runtime": "docker"})
	free := []any{"run_script", "workspace_open", "workspace_check", "workspace_exec"}
	grantKitchen(t, ds, append([]any{"workspace_status"}, free...), free)
	automatic := func() []string {
		return anyStrings(machineRow(t, ds, vocabulary.KindLLMGrant, "cook").Props["automatic"])
	}
	propose := func(id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(t.Context(), substrate.AgentActor("bundles.example.com", "demo", "helper"), substrate.PutInput{Kind: vocabulary.KindRecordPatchRequest, ID: id, Properties: map[string]any{
			"target": vocabulary.RecordPath(vocabulary.KindLLMEnvironment, "kitchen"), "diff": map[string]any{"properties": props},
		}}); err != nil {
			t.Fatal(err)
		}
		request := rowNow(t, ds, vocabulary.KindRecordPatchRequest, id)
		if _, err := ds.Patch(t.Context(), substrate.ActorPerson, vocabulary.KindRecordPatchRequest, id, substrate.PatchInput{Properties: map[string]any{"decision": "accepted"}, IfVersion: &request.Version}); err != nil {
			t.Fatal(err)
		}
	}

	propose("name", map[string]any{"label": "Big kitchen"})
	if err := patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"runtime": "host"}); err != nil {
		t.Fatal(err)
	}
	if got := automatic(); len(got) != len(free) {
		t.Fatalf("the owner's own change left %v", got)
	}
	propose("again", map[string]any{"runtime": "host", "label": "Kitchen"})
	if got := automatic(); len(got) != len(free) {
		t.Fatalf("a proposal for an environment that is on the machine left %v", got)
	}
	if err := patchAs(t, ds, vocabulary.KindLLMEnvironment, "kitchen", map[string]any{"runtime": "docker"}); err != nil {
		t.Fatal(err)
	}
	before := machineRow(t, ds, vocabulary.KindLLMGrant, "cook")
	propose("host", map[string]any{"runtime": "host"})
	if row := machineRow(t, ds, vocabulary.KindLLMEnvironment, "kitchen"); propString(row, "runtime") != "host" {
		t.Fatalf("the proposal did not land: %v", row.Props)
	}
	if got := automatic(); len(got) != 1 || got[0] != "run_script" {
		t.Errorf("an accepted proposal left %v", got)
	}
	if after := machineRow(t, ds, vocabulary.KindLLMGrant, "cook"); after.Props["binding"] != before.Props["binding"] || len(anyStrings(after.Props["tools"])) != 5 {
		t.Errorf("the grant became %v", after.Props)
	}
}
