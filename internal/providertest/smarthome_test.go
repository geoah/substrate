package providertest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	environmentPackage = vocabulary.AuthorityPublisher + "/environment"
	smarthomePackage   = vocabulary.AuthorityPublisher + "/smarthome"

	homeKind       = smarthomePackage + "/home"
	roomKind       = smarthomePackage + "/room"
	deviceKind     = smarthomePackage + "/device"
	sceneKind      = smarthomePackage + "/scene"
	automationKind = smarthomePackage + "/automation"
	commandKind    = smarthomePackage + "/command"
)

// kathmandu is a clock no test machine runs on, so a time that was said by
// another one shows.
var kathmandu = time.FixedZone("Kathmandu", 5*3600+45*60)

// smartHouse is a repository with the smart home in it, and what its tools
// and its records say.
type smartHouse struct {
	t  *testing.T
	ds substrate.Dataset
	// retry is the clock a delivery that failed for now is tried again on, and
	// clock the one a schedule fires by.
	retry, clock *engine.TestClock
	syncs        int
}

func newSmartHouse(t *testing.T, packages ...string) *smartHouse {
	t.Helper()
	requirePython(t)
	t.Parallel()
	h := &smartHouse{t: t, retry: &engine.TestClock{}, clock: &engine.TestClock{}}
	_, h.ds = newCoreDataset(t, h.clocks()...)
	for _, id := range append([]string{environmentPackage, smarthomePackage}, packages...) {
		installShipped(t, h.ds, id)
	}
	return h
}

func (h *smartHouse) clocks() []engine.Option {
	return []engine.Option{engine.WithTestRetryClock(h.retry.Now), engine.WithTestScheduleClock(h.clock.Now)}
}

func (h *smartHouse) put(kind, id string, properties map[string]any) *substrate.Record {
	h.t.Helper()
	return mustPut(h.t, h.ds, substrate.PutInput{Kind: kind, ID: id, Properties: properties})
}

// patch changes a record as its owner and delivers what follows from it.
func (h *smartHouse) patch(kind, id string, properties map[string]any) {
	h.t.Helper()
	if _, err := h.ds.Patch(h.t.Context(), substrate.ActorPerson, kind, id, substrate.PatchInput{Properties: properties}); err != nil {
		h.t.Fatalf("patch %s/%s: %v", kind, id, err)
	}
	healthDrain(h.t, h.ds)
}

// remove deletes a record as its owner and delivers what follows from it.
func (h *smartHouse) remove(kind, id string) {
	h.t.Helper()
	if _, err := h.ds.Delete(h.t.Context(), substrate.ActorPerson, kind, id, substrate.DeleteInput{}); err != nil {
		h.t.Fatalf("delete %s/%s: %v", kind, id, err)
	}
	healthDrain(h.t, h.ds)
}

// disconnect deletes an account, drops the sign-in it holds and sweeps, which
// is what takes its rows with it.
func (h *smartHouse) disconnect(accountKind, id string) {
	h.t.Helper()
	h.remove(accountKind, id)
	for _, pass := range []func(context.Context) (int, error){h.ds.ProcessOAuthFinalizers, h.ds.RunGC} {
		if _, err := pass(h.t.Context()); err != nil {
			h.t.Fatal(err)
		}
	}
	healthDrain(h.t, h.ds)
}

// syncNow asks for a read as the console's Sync now does.
func (h *smartHouse) syncNow(accountKind, id string) {
	h.t.Helper()
	h.syncs++
	h.patch(accountKind, id, map[string]any{"syncRequestedAt": fmt.Sprintf("2026-04-01T00:00:%02dZ", h.syncs)})
}

// tick has the schedule read the accounts of one kind whose last read is an hour old.
func (h *smartHouse) tick(accountKind string, ids ...string) {
	h.t.Helper()
	authority, name, _ := vocabulary.SplitKindRef(accountKind)
	for _, id := range ids {
		if _, err := h.ds.Patch(h.t.Context(), substrate.FunctionActor(authority, name, name+"sync"), accountKind, id, substrate.PatchInput{
			Properties: map[string]any{"lastSyncedAt": ahead(-time.Hour)},
		}); err != nil {
			h.t.Fatal(err)
		}
	}
	h.clock.Advance(15 * time.Minute)
	healthDrain(h.t, h.ds)
}

// accountSays holds an account to how its last sign-in or read went.
func (h *smartHouse) accountSays(accountKind, id, state, message string) map[string]any {
	h.t.Helper()
	got := mustGet(h.t, h.ds, accountKind, id).Properties
	if got["syncState"] != state || !strings.Contains(fmt.Sprint(got["syncMessage"]), message) {
		h.t.Fatalf("the account is %v: %v, want %s: %s", got["syncState"], got["syncMessage"], state, message)
	}
	return got
}

// ask calls one of the smart home's functions, as an agent's tool call does,
// and leaves what it staged undelivered.
func (h *smartHouse) ask(name string, args map[string]any) map[string]any {
	h.t.Helper()
	out, _, err := h.ds.CallFunction(h.t.Context(), substrate.ActorPerson, smarthomePackage+"/"+name, args)
	if err != nil {
		h.t.Fatalf("%s %v: %v", name, args, err)
	}
	said, _ := out.(map[string]any)
	return said
}

// do is ask with everything that follows from it delivered.
func (h *smartHouse) do(name string, args map[string]any) map[string]any {
	h.t.Helper()
	said := h.ask(name, args)
	healthDrain(h.t, h.ds)
	return said
}

// refusal is why a function would not do what it was asked.
func (h *smartHouse) refusal(name string, args map[string]any) string {
	h.t.Helper()
	out, _, err := h.ds.CallFunction(h.t.Context(), substrate.ActorPerson, smarthomePackage+"/"+name, args)
	if err == nil {
		h.t.Fatalf("%s %v answered %v, want it refused", name, args, out)
	}
	return err.Error()
}

func (h *smartHouse) wantRefusal(name string, args map[string]any, want string) {
	h.t.Helper()
	if got := h.refusal(name, args); !strings.Contains(got, want) {
		h.t.Fatalf("%s %v was refused with %q, want %q in it", name, args, got, want)
	}
}

// named is the one live record of a kind that has this name.
func (h *smartHouse) named(kind, name string) *substrate.Record {
	h.t.Helper()
	var found, names []string
	var row *substrate.Record
	for _, rec := range listLive(h.t, h.ds, kind) {
		names = append(names, fmt.Sprint(rec.Properties["name"]))
		if rec.Properties["name"] == name {
			found, row = append(found, rec.ID), rec
		}
	}
	if len(found) != 1 {
		h.t.Fatalf("%d of the %s records are called %q, want one of %q", len(found), kind, name, names)
	}
	return row
}

func (h *smartHouse) device(name string) *substrate.Record {
	h.t.Helper()
	return h.named(deviceKind, name)
}

// says holds a record to what some of its properties read, a nil being one it
// does not have.
func (h *smartHouse) says(rec *substrate.Record, want map[string]any) {
	h.t.Helper()
	for _, name := range sortedKeys(want) {
		got := rec.Properties[name]
		if ref := storedRefPath(got); ref != "" && name != "name" {
			got = ref
		}
		if fmt.Sprint(got) != fmt.Sprint(want[name]) {
			h.t.Errorf("%s: %s = %v, want %v", rec.Properties["name"], name, got, want[name])
		}
	}
}

// reads is the details of a device as they are read, and "(set)" after what may be
// set.
func (h *smartHouse) reads(device string) map[string]string {
	h.t.Helper()
	out := map[string]string{}
	details, _ := h.device(device).Properties["details"].([]any)
	for _, one := range details {
		d := one.(map[string]any)
		said := fmt.Sprint(d["value"])
		if d["unit"] != nil {
			said += " " + fmt.Sprint(d["unit"])
		}
		if d["settable"] == true {
			said += " (set)"
		}
		out[fmt.Sprint(d["name"])] = said
	}
	return out
}

func (h *smartHouse) wantReads(device string, want map[string]string) {
	h.t.Helper()
	if got := h.reads(device); !maps.Equal(got, want) {
		h.t.Errorf("%s reads %v, want %v", device, got, want)
	}
}

// settled holds the one command a tool call asked for to how it ended.
func (h *smartHouse) settled(said map[string]any, status, trouble string) {
	h.t.Helper()
	ids, _ := said["commands"].([]any)
	if len(ids) != 1 {
		h.t.Fatalf("%v asked for %d commands, want one", said, len(ids))
	}
	got := mustGet(h.t, h.ds, commandKind, ids[0].(string)).Properties
	complaint, _ := got["error"].(string)
	if got["status"] != status || !strings.Contains(complaint, trouble) || (trouble == "") != (complaint == "") {
		h.t.Fatalf("the command %q is %v (%q), want %s and %q", got["summary"], got["status"], complaint, status, trouble)
	}
}

// retried moves the clock past a command's next try and holds it to how it
// ended.
func (h *smartHouse) retried(said map[string]any, status, trouble string) {
	h.t.Helper()
	id, _ := said["commands"].([]any)[0].(string)
	h.again(func() bool { return mustGet(h.t, h.ds, commandKind, id).Properties["status"] != "pending" })
	h.settled(said, status, trouble)
}

// again moves the clock past the next try of what failed for now, and delivers
// until that is done.
func (h *smartHouse) again(done func() bool) {
	h.t.Helper()
	h.retry.Advance(time.Hour)
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			h.t.Fatal("it was not tried again")
		}
		drainTriggers(h.t, h.ds)
	}
	drainTriggers(h.t, h.ds)
}

// versions is how often each live record of some kinds was written.
func (h *smartHouse) versions(kinds ...string) map[string]int64 {
	h.t.Helper()
	out := map[string]int64{}
	for _, kind := range kinds {
		for _, rec := range listLive(h.t, h.ds, kind) {
			out[kind+"/"+rec.ID] = rec.Version
		}
	}
	return out
}

// planned is the schedule of the trigger an automation runs by, nil where it
// has none.
func (h *smartHouse) planned(automation string) map[string]any {
	h.t.Helper()
	id := "smarthome-run-" + automation
	if !live(h.t, h.ds, typeTrigger, id) {
		return nil
	}
	source, _ := mustGet(h.t, h.ds, typeTrigger, id).Properties["source"].(map[string]any)
	schedule, _ := source["schedule"].(map[string]any)
	return schedule
}

func (h *smartHouse) instant(rec *substrate.Record, name string) time.Time {
	h.t.Helper()
	at, err := time.Parse(time.RFC3339, fmt.Sprint(rec.Properties[name]))
	if err != nil {
		h.t.Fatalf("%s of %v: %v", name, rec.Properties, err)
	}
	return at
}

// provider answers the paths of records that stand for one provider's own, one
// for each name asked for: `adopt` reads none of them. Two providers' are of
// two kinds.
func (h *smartHouse) provider(n int) func(name string) string {
	made := map[string]string{}
	return func(name string) string {
		h.t.Helper()
		if made[name] == "" {
			kind, named := vocabulary.CoreKind("contact"), "name"
			if n == 2 {
				kind, named = vocabulary.AuthorityPublisher+"/llm/memory", "text"
			}
			made[name] = kind + "/" + h.put(kind, "", map[string]any{named: name}).ID
		}
		return made[name]
	}
}

// TestSmarthomeSharesARoom: two providers' rooms of one name are one room, which
// keeps the name it has here, and one the owner merged into another takes what
// a provider says of it from then on.
func TestSmarthomeSharesARoom(t *testing.T) {
	h := newSmartHouse(t)
	one, two := h.provider(1), h.provider(2)
	says := func(row func(string) string, home, room, device string) {
		h.t.Helper()
		flat, inside := row("home"), row(strings.ToLower(room))
		h.do("adopt", map[string]any{
			"homes":   []any{map[string]any{"providerRecord": flat, "name": home, "only": true}},
			"rooms":   []any{map[string]any{"providerRecord": inside, "name": room, "home": flat}},
			"devices": []any{map[string]any{"providerRecord": row("a device"), "name": device, "room": inside}},
		})
	}
	holds := func(rooms map[string][]string) {
		h.t.Helper()
		got := map[string][]string{}
		for _, row := range listLive(t, h.ds, roomKind) {
			got[fmt.Sprint(row.Properties["name"])] = nil
		}
		for _, row := range listLive(t, h.ds, deviceKind) {
			room := fmt.Sprint(mustGet(t, h.ds, roomKind, refIDs(row, "room")[0]).Properties["name"])
			got[room] = append(got[room], fmt.Sprint(row.Properties["name"]))
			slices.Sort(got[room])
		}
		if fmt.Sprint(got) != fmt.Sprint(rooms) {
			h.t.Fatalf("the rooms hold %v, want %v", got, rooms)
		}
	}
	says(one, "Bridge", "Living room", "Lamp")
	says(two, "Flat", "living-ROOM", "Blind")
	holds(map[string][]string{"Living room": {"Blind", "Lamp"}})
	h.named(homeKind, "Bridge")
	if n := countLive(t, h.ds, homeKind); n != 1 {
		t.Fatalf("each provider has one home and there are %d here, want one", n)
	}

	lounge := h.named(roomKind, "Living room").ID
	h.patch(roomKind, lounge, map[string]any{"name": "Lounge"})
	says(two, "Flat", "living-ROOM", "Curtain")
	holds(map[string][]string{"Lounge": {"Curtain", "Lamp"}})

	says(two, "Flat", "Front room", "Curtain")
	holds(map[string][]string{"Lounge": {"Lamp"}, "Front room": {"Curtain"}})
	if _, err := h.ds.Merge(t.Context(), substrate.ActorPerson, substrate.MergeInput{
		Kind: roomKind, Winner: lounge, Loser: h.named(roomKind, "Front room").ID,
	}); err != nil {
		t.Fatal(err)
	}
	healthDrain(t, h.ds)
	holds(map[string][]string{"Lounge": {"Curtain", "Lamp"}})
	says(two, "Flat", "Front room", "Shade")
	holds(map[string][]string{"Lounge": {"Lamp", "Shade"}})

	// Two names without a letter in them are still two names.
	says(one, "Bridge", "🛋", "Lamp")
	says(two, "Flat", "🛏", "Shade")
	holds(map[string][]string{"Lounge": nil, "🛋": {"Lamp"}, "🛏": {"Shade"}})
}

// TestSmarthomeKeepsAProvidersOwnApart: two homes or two rooms of one provider
// are two here whatever they are called, and one it made again under another
// id is the one it was.
func TestSmarthomeKeepsAProvidersOwnApart(t *testing.T) {
	h := newSmartHouse(t)
	one, two := h.provider(1), h.provider(2)
	says := func(row func(string) string, homes []string, rooms ...string) {
		t.Helper()
		args := map[string]any{"homes": []any{}, "rooms": []any{}}
		for _, home := range homes {
			args["homes"] = append(args["homes"].([]any), map[string]any{"providerRecord": row(home), "name": "Home", "only": len(homes) == 1})
		}
		for _, room := range rooms {
			args["rooms"] = append(args["rooms"].([]any), map[string]any{"providerRecord": row(room), "name": "Bathroom", "home": row(homes[0])})
		}
		h.do("adopt", args)
	}
	counts := func(homes, rooms int) {
		t.Helper()
		if h, r := countLive(t, h.ds, homeKind), countLive(t, h.ds, roomKind); h != homes || r != rooms {
			t.Fatalf("there are %d homes and %d rooms, want %d and %d", h, r, homes, rooms)
		}
	}
	says(one, []string{"flat"}, "upstairs", "downstairs")
	counts(1, 2)
	says(one, []string{"cottage"}, "by the garden")
	counts(2, 3)
	// Which of the two homes it is, another provider's does not say.
	says(two, []string{"a", "b"}, "bath")
	counts(2, 3)

	// The room is made again, which its provider says as one gone and one new.
	upstairs := one("upstairs")
	h.do("adopt", map[string]any{"gone": []any{upstairs}})
	h.remove(vocabulary.CoreKind("contact"), upstairs[strings.LastIndex(upstairs, "/")+1:])
	says(one, []string{"flat"}, "upstairs again", "downstairs")
	counts(2, 3)
}

// TestSmarthomePlansAnAutomation: one that runs by the clock or the sun is one
// schedule trigger, written, moved and deleted with it, and one that cannot
// run says what to change.
func TestSmarthomePlansAnAutomation(t *testing.T) {
	h := newSmartHouse(t)
	lamp := h.provider(1)("lamp")
	h.do("adopt", map[string]any{"devices": []any{map[string]any{"providerRecord": lamp, "name": "Lamp", "controls": []any{"on"}}}})
	scene := sceneKind + "/" + h.put(sceneKind, "", map[string]any{"name": "Evening"}).ID
	id := h.put(automationKind, "", map[string]any{
		"name": "Wake up", "starts": "time", "time": "07:00", "days": []any{"tue", "mon"}, "scene": scene,
	}).ID
	healthDrain(t, h.ds)
	wants := func(problem string, schedule map[string]any) *substrate.Record {
		t.Helper()
		row := mustGet(t, h.ds, automationKind, id)
		said, _ := row.Properties["problem"].(string)
		if !strings.Contains(said, problem) || (problem == "") != (said == "") {
			t.Fatalf("the automation says %q, want %q", said, problem)
		}
		got := h.planned(id)
		if fmt.Sprint(got) != fmt.Sprint(schedule) {
			t.Fatalf("its trigger fires on %v, want %v", got, schedule)
		}
		if _, runs := row.Properties["nextRunAt"]; runs != (schedule != nil) {
			t.Fatalf("nextRunAt = %v beside the schedule %v", row.Properties["nextRunAt"], schedule)
		}
		return row
	}
	wants("Its scene sets nothing. Add devices to the scene first.", nil)
	h.patch(sceneKind, strings.TrimPrefix(scene, sceneKind+"/"), map[string]any{
		"devices": []any{map[string]any{"ref": deviceKind + "/" + h.device("Lamp").ID, "on": true}},
	})
	wants("Add a home and set its time zone", nil)

	home := h.put(homeKind, "", map[string]any{"name": "Flat"}).ID
	healthDrain(t, h.ds)
	wants("Set the time zone of Flat", nil)
	h.patch(homeKind, home, map[string]any{"timezone": "Asia/Kathmandu"})
	weekly := map[string]any{"recurrence": "FREQ=WEEKLY;BYDAY=MO,TU", "timezone": "Asia/Kathmandu", "startsAt": "2026-01-05T01:15:00Z"}
	next := h.instant(wants("", weekly), "nextRunAt").In(kathmandu)
	if day := next.Weekday(); next.Format("15:04") != "07:00" || (day != time.Monday && day != time.Tuesday) || time.Until(next) < 0 {
		t.Fatalf("it runs next at %s, want 07:00 on a Monday or a Tuesday", next)
	}
	// An agent reads the time there, and not UTC's.
	told := func(want string) {
		t.Helper()
		if got := fmt.Sprint(h.do("homestatus", nil)["automations"]); got != "["+want+"]" {
			t.Fatalf("an agent is told %s, want %s", got, want)
		}
	}
	told("Wake up: next on " + next.Format("Monday 2 January") + " at 07:00, Asia/Kathmandu")

	// The same plan again writes nothing.
	before := h.versions(automationKind, typeTrigger)
	h.patch(homeKind, home, map[string]any{"address": "1 Example Street"})
	if after := h.versions(automationKind, typeTrigger); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("planning again wrote %v, was %v", after, before)
	}

	h.patch(automationKind, id, map[string]any{"enabled": false})
	wants("", nil)
	told("Wake up: turned off")
	h.patch(automationKind, id, map[string]any{"enabled": true, "days": nil, "time": "21:30"})
	wants("", map[string]any{"recurrence": "FREQ=DAILY", "timezone": "Asia/Kathmandu", "startsAt": "2026-01-05T15:45:00Z"})

	// The sun needs a position, and its trigger is for the next one alone.
	h.patch(automationKind, id, map[string]any{"starts": "sunset", "offset": -30})
	wants("Set the latitude and longitude of Flat, so sunset there can be worked out.", nil)
	h.patch(homeKind, home, map[string]any{"latitude": 27.7, "longitude": 85.3})
	next = h.instant(mustGet(t, h.ds, automationKind, id), "nextRunAt")
	wants("", map[string]any{"recurrence": "FREQ=DAILY", "timezone": "Asia/Kathmandu", "startsAt": next.UTC().Format(time.RFC3339)})
	// Kathmandu's sunset is between 17:05 and 19:05 its own time all year.
	if at := next.In(kathmandu); time.Until(next) < 0 || time.Until(next) > 25*time.Hour || at.Hour() < 16 || at.Hour() > 18 {
		t.Fatalf("half an hour before sunset is %s", at)
	}

	// A second home is a question only the owner can answer.
	other := h.put(homeKind, "", map[string]any{"name": "Cottage", "timezone": "Europe/London"}).ID
	healthDrain(t, h.ds)
	wants("There are 2 homes. Pick the one it is for.", nil)
	h.patch(automationKind, id, map[string]any{"home": homeKind + "/" + other, "starts": "time"})
	wants("", map[string]any{"recurrence": "FREQ=DAILY", "timezone": "Europe/London", "startsAt": "2026-01-05T21:30:00Z"})
	if got := fmt.Sprint(h.do("homestatus", nil)["automations"]); !strings.HasSuffix(got, " at 21:30, Europe/London]") {
		t.Fatalf("an agent is told %s, want 21:30 in London", got)
	}

	h.remove(sceneKind, strings.TrimPrefix(scene, sceneKind+"/"))
	wants("Its scene is gone. Pick another.", nil)
	h.patch(automationKind, id, map[string]any{"scene": nil})
	wants("It sets nothing. Give it a scene or some devices.", nil)

	h.remove(automationKind, id)
	if h.planned(id) != nil {
		t.Fatal("the automation is deleted and its trigger is not")
	}
}

// TestSmarthomeRunsAnAutomation: its trigger's fire sets what it names at the
// provider, once where it is for once, and never long after its time.
func TestSmarthomeRunsAnAutomation(t *testing.T) {
	h, f, _ := switchbotHome(t, "control")
	h.put(homeKind, "", map[string]any{"name": "Flat", "timezone": "Europe/London", "latitude": 51.5, "longitude": -0.12})
	set := func(name string, settings map[string]any) map[string]any {
		settings["ref"] = deviceKind + "/" + h.device(name).ID
		return settings
	}
	scene := h.put(sceneKind, "", map[string]any{"name": "Evening", "devices": []any{
		set("Bulb", map[string]any{"brightness": 30}), set("Thermometer", map[string]any{"on": true}),
	}}).ID
	id := h.put(automationKind, "", map[string]any{
		"name": "At sunset", "starts": "sunset", "scene": sceneKind + "/" + scene,
		"devices": []any{set("Curtain", map[string]any{"position": 0})},
	}).ID
	healthDrain(t, h.ds)
	first := h.planned(id)
	if first == nil {
		t.Fatalf("it is not planned: %v", mustGet(t, h.ds, automationKind, id).Properties)
	}
	if healthDrain(t, h.ds); len(listLive(t, h.ds, commandKind)) != 0 {
		t.Fatal("it ran before its time")
	}
	h.clock.Advance(25 * time.Hour)
	healthDrain(t, h.ds)
	f.wantSent(t, "B1 turnOn default", "B1 setBrightness 30", "C1 setPosition 0,ff,100")
	ran := listLive(t, h.ds, commandKind)
	if len(ran) != 1 || ran[0].Properties["status"] != "done" || refIDs(ran[0], "automation")[0] != id {
		t.Fatalf("the run asked for %v, want one command that is done", ran)
	}
	row := mustGet(t, h.ds, automationKind, id)
	if row.Properties["lastRunAt"] == nil || row.Properties["nextRunAt"] == nil {
		t.Fatalf("after its run the automation says %v", row.Properties)
	}

	h.clock.Advance(-25 * time.Hour)

	// A scene SwitchBot keeps is one command and the curtain another. Both are
	// carried out, and the curtain has the last word.
	h.patch(automationKind, id, map[string]any{"scene": sceneKind + "/" + h.named(sceneKind, "Good night").ID})
	both, _ := h.do("runautomation", map[string]any{"automation": id})["commands"].([]any)
	if len(both) != 2 {
		t.Fatalf("a scene and a curtain are the commands %v, want two", both)
	}
	for _, command := range both {
		h.settled(map[string]any{"commands": []any{command}}, "done", "")
	}
	if f.sent[0] != "scene S1" {
		t.Fatalf("SwitchBot was sent %q, want the scene first", f.sent)
	}
	f.wantSent(t, "scene S1", "C1 setPosition 0,ff,100")

	// Asked for by hand it runs whatever the clock says, and one for once turns
	// itself off with its trigger.
	h.patch(automationKind, id, map[string]any{"once": true, "scene": nil})
	said := h.do("runautomation", map[string]any{"automation": id})
	h.settled(said, "done", "")
	f.wantSent(t, "C1 setPosition 0,ff,100")
	if got := mustGet(t, h.ds, automationKind, id).Properties; got["enabled"] != false || h.planned(id) != nil {
		t.Fatalf("after its one run it is %v and its trigger fires on %v", got["enabled"], h.planned(id))
	}

	// A fire that comes hours late, as one does after the server was off, is let
	// go and the next is planned.
	h.patch(automationKind, id, map[string]any{"once": nil, "enabled": true})
	planner := substrate.FunctionActor(vocabulary.SplitKindRef(smarthomePackage + "/planautomations"))
	if _, err := h.ds.Patch(t.Context(), planner, automationKind, id, substrate.PatchInput{
		Properties: map[string]any{"nextRunAt": ago(3 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	late := newStepper(t, h.ds, smarthomePackage+"/runautomation", nil)
	late.s.SetArgs(map[string]any{"automation": id})
	late.setEnvelope(map[string]any{"fire": map[string]any{"id": "late", "at": ago(3 * time.Hour)}})
	effects, _, _ := late.step(nil)
	if len(effects) != 1 || effects[0].Kind != automationKind {
		t.Fatalf("a late fire staged %v, want the past run taken off the automation alone", effects)
	}
	late.apply()
	healthDrain(t, h.ds)
	if next := h.instant(mustGet(t, h.ds, automationKind, id), "nextRunAt"); time.Until(next) < 0 {
		t.Fatalf("after a late fire it runs next at %s", next)
	}
	f.wantSent(t)
}

// TestSmarthomeFollowsADevice: an automation starts when a reading crosses
// into where it starts it, once for each crossing.
func TestSmarthomeFollowsADevice(t *testing.T) {
	h, f, account := switchbotHome(t, "control")
	warm := h.put(automationKind, "", map[string]any{
		"name": "Cool down", "starts": "device", "device": deviceKind + "/" + h.device("Thermometer").ID, "reading": "temperature",
		"devices": []any{map[string]any{"ref": deviceKind + "/" + h.device("Desk lamp").ID, "on": false}},
	}).ID
	shut := h.put(automationKind, "", map[string]any{
		"name": "Front door shut", "starts": "device", "device": deviceKind + "/" + h.device("Front door").ID,
		"reading": "open", "becomes": false,
		"devices": []any{map[string]any{"ref": deviceKind + "/" + h.device("Hall 1").ID, "on": false}},
	}).ID
	healthDrain(t, h.ds)
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{
		"problem": "Say which temperature starts it: fill in Rises above or Falls below.",
	})
	h.patch(automationKind, warm, map[string]any{"above": 25})
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"problem": nil, "met": false})
	h.says(mustGet(t, h.ds, automationKind, shut), map[string]any{"problem": nil, "met": false})

	reads := func(temperature float64, door string) {
		t.Helper()
		f.edit(func() {
			f.status["M1"]["temperature"] = temperature
			f.status["D1"]["openState"] = door
		})
		h.syncNow(switchbotAccountKind, account)
	}
	reads(25, "open")
	f.wantSent(t)
	reads(25.5, "close")
	f.wantSent(t, "P1 turnOff default", "R1 turnOff 1")
	reads(28, "close")
	f.wantSent(t)
	reads(24, "timeOutNotClose")
	f.wantSent(t)
	reads(26, "open")
	f.wantSent(t, "P1 turnOff default")

	// The days are those of its home, which is fourteen hours ahead. A reading
	// that crosses on another day does not start it, and does not later either.
	reads(24, "open")
	there := time.Now().In(time.FixedZone("", 14*3600))
	day := func(ahead int) string {
		return strings.ToLower(there.AddDate(0, 0, ahead).Weekday().String()[:3])
	}
	h.patch(automationKind, warm, map[string]any{"days": []any{day(2), day(3), day(4), day(5)}})
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"problem": "Add a home and set its time zone, so it knows what time it is there."})
	h.put(homeKind, "", map[string]any{"name": "Atoll", "timezone": "Pacific/Kiritimati"})
	healthDrain(t, h.ds)
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"problem": nil, "met": false})
	reads(27, "open")
	f.wantSent(t)
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"met": true})
	h.patch(automationKind, warm, map[string]any{"days": []any{day(0), day(1)}})
	reads(28, "open")
	f.wantSent(t)
	reads(24, "open")
	reads(29, "open")
	f.wantSent(t, "P1 turnOff default")

	// The device it watches is gone from SwitchBot, and then it is back.
	was := f.devices
	f.edit(func() { f.devices = f.devices[:7] })
	h.syncNow(switchbotAccountKind, account)
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"problem": "Its watched device is gone. Pick another."})
	f.edit(func() { f.devices = was })
	h.syncNow(switchbotAccountKind, account)
	h.says(mustGet(t, h.ds, automationKind, warm), map[string]any{"problem": nil})
	reads(20, "open")
	reads(30, "open")
	f.wantSent(t, "P1 turnOff default")
}

// TestSmarthomeStartsNothingAtOnce: an automation whose reading is where it starts it as it
// is made or changed waits for the next time, and one that asks for what is no setting says
// so and keeps no other on the same device from running.
func TestSmarthomeStartsNothingAtOnce(t *testing.T) {
	h := newSmartHouse(t, switchbotPackage)
	row := h.provider(1)
	account := switchbotAccountKind + "/" + h.put(switchbotAccountKind, "", map[string]any{"access": "control", "syncFrequency": "off"}).ID
	reads := func(celsius string) {
		t.Helper()
		h.ask("adopt", map[string]any{"account": account, "devices": []any{
			map[string]any{"providerRecord": row("sensor"), "name": "Thermometer", "temperature": map[string]any{"value": celsius, "unit": "Cel"}},
			map[string]any{"providerRecord": row("fan"), "name": "Fan", "controls": []any{"on", "fanspeed"}, "on": false},
		}})
	}
	reads("27")
	healthDrain(t, h.ds)
	fan := deviceKind + "/" + h.device("Fan").ID
	watch := func(name string, above int, speed any) string {
		return h.put(automationKind, "", map[string]any{
			"name": name, "starts": "device", "device": deviceKind + "/" + h.device("Thermometer").ID, "reading": "temperature", "above": above,
			"settings": []any{map[string]any{"device": fan, "name": "fanSpeed", "value": speed}},
		}).ID
	}
	wants := func(id string, met any, ran bool, problem any) {
		t.Helper()
		healthDrain(t, h.ds)
		rec := mustGet(t, h.ds, automationKind, id)
		if h.says(rec, map[string]any{"met": met, "problem": problem}); (rec.Properties["lastRunAt"] != nil) != ran {
			t.Fatalf("%s last ran at %v, want that it ran: %v", rec.Properties["name"], rec.Properties["lastRunAt"], ran)
		}
	}
	change := func(id string, properties map[string]any) {
		t.Helper()
		if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, automationKind, id, substrate.PatchInput{Properties: properties}); err != nil {
			t.Fatal(err)
		}
	}

	// The reading moves on before anybody looked at the automation, or at what of it
	// changed.
	id := watch("Fan when warm", 25, "40")
	reads("27.4")
	wants(id, true, false, nil)
	change(id, map[string]any{"above": 30})
	wants(id, false, false, nil)
	change(id, map[string]any{"above": 25})
	change(id, map[string]any{"name": "Fan when it is warm"})
	wants(id, true, false, nil)
	reads("27.8")
	wants(id, true, false, nil)

	const high = "Nothing it sets can be set. Fan: fanSpeed is a percentage from 0 to 100, not high."
	first, good, last := watch("First", 28, "high"), watch("Good", 28, "40%"), watch("Last", 28, "high")
	wants(first, nil, false, high)
	wants(last, nil, false, high)
	wants(good, false, false, nil)
	reads("20")
	wants(id, false, false, nil)
	reads("29")
	wants(good, true, true, nil)
	wants(id, true, true, nil)
}

// TestSmarthomeSaysWhatCannotBeSet: an automation whose devices take no
// settings says why and is not run, by itself or through a scene, and is
// planned once they do.
func TestSmarthomeSaysWhatCannotBeSet(t *testing.T) {
	h, f, account := switchbotHome(t, "read")
	h.put(homeKind, "", map[string]any{"name": "Flat", "timezone": "Europe/London"})
	blind := []any{map[string]any{"ref": deviceKind + "/" + h.device("Kitchen blind").ID, "position": 0}}
	scene := h.put(sceneKind, "", map[string]any{"name": "Night", "devices": blind}).ID
	var plans []string
	for _, sets := range []map[string]any{{"devices": blind}, {"scene": sceneKind + "/" + scene}} {
		sets["name"], sets["starts"], sets["time"], sets["once"] = "Blind down", "time", "22:00", true
		plans = append(plans, h.put(automationKind, "", sets).ID)
	}
	healthDrain(t, h.ds)
	for _, id := range plans {
		if said := fmt.Sprint(mustGet(t, h.ds, automationKind, id).Properties["problem"]); h.planned(id) != nil ||
			!strings.Contains(said, "Nothing it sets can be set. Kitchen blind: it takes no settings.") ||
			!strings.Contains(said, "set Access to Read and control on "+switchbotAccountKind+"/"+account) {
			t.Fatalf("on an account that is only read it says %q and fires on %v", said, h.planned(id))
		}
		// Its one run is not spent on nothing.
		h.do("runautomation", map[string]any{"automation": id})
		h.says(mustGet(t, h.ds, automationKind, id), map[string]any{"enabled": true})
	}
	// Of many devices it names three, and says how many more there are.
	var all []any
	for _, name := range []string{"Bulb", "Curtain", "Desk lamp", "Hall 1", "Hall 2"} {
		all = append(all, map[string]any{"ref": deviceKind + "/" + h.device(name).ID, "on": false})
	}
	off := h.put(automationKind, "", map[string]any{"name": "All off", "starts": "time", "time": "23:00", "devices": all}).ID
	healthDrain(t, h.ds)
	if said := fmt.Sprint(mustGet(t, h.ds, automationKind, off).Properties["problem"]); !strings.HasSuffix(said, "; and 2 more.") {
		t.Fatalf("of five devices that cannot be set it says %q", said)
	}
	h.patch(switchbotAccountKind, account, map[string]any{"access": "control"})
	for _, id := range plans {
		if h.says(mustGet(t, h.ds, automationKind, id), map[string]any{"problem": nil}); h.planned(id) == nil {
			t.Fatal("its blind can be set now and it is still not planned")
		}
	}

	// What is no color is refused as it is written, not on the evening it is for.
	bulb := deviceKind + "/" + h.device("Bulb").ID
	for kind, says := range map[string]map[string]any{
		sceneKind:      {"name": "Party"},
		automationKind: {"name": "Party", "starts": "time", "time": "22:00"},
		commandKind:    {"account": switchbotAccountKind + "/" + account},
	} {
		says["devices"] = []any{map[string]any{"ref": bulb, "color": "orange"}}
		if _, err := h.ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: kind, Properties: says}); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s takes orange for a color: %v", kind, err)
		}
	}
	f.wantSent(t)
}

// sinceWhen is when a yes or no last turned, as the summary says it.
var sinceWhen = regexp.MustCompile(` since [A-Z][a-z]{2} \d+ [A-Z][a-z]{2} \d\d:\d\d`)

// TestSmarthomeTellsHowItStands: the summary an agent reads, by room, by floor
// and by sort, and what a name that fits two things or none is answered.
func TestSmarthomeTellsHowItStands(t *testing.T) {
	h, f, _ := switchbotHome(t, "control")
	home := homeKind + "/" + h.put(homeKind, "", map[string]any{"name": "Flat", "timezone": "Asia/Kathmandu"}).ID
	study := h.put(roomKind, "", map[string]any{"name": "Study", "floor": "Upstairs", "home": home}).ID
	bedroom := h.put(roomKind, "", map[string]any{"name": "Bedroom", "floor": "Upstairs", "home": home}).ID
	for name, room := range map[string]string{"Desk lamp": study, "Bulb": study, "Curtain": bedroom, "Thermometer": bedroom} {
		h.patch(deviceKind, h.device(name).ID, map[string]any{"room": roomKind + "/" + room})
	}
	states := func(args map[string]any) map[string]string {
		t.Helper()
		out := map[string]string{}
		rooms, _ := h.do("homestatus", args)["rooms"].([]any)
		for _, room := range rooms {
			said, _ := room.(map[string]any)
			for _, device := range said["devices"].([]any) {
				d, _ := device.(map[string]any)
				// What it takes is spelled as control_devices takes it.
				state := sinceWhen.ReplaceAllString(fmt.Sprint(d["state"]), "")
				if takes, ok := d["takes"]; ok {
					state = fmt.Sprint(state, " ", takes)
				}
				out[fmt.Sprintf("%s / %s", said["room"], d["name"])] = state
			}
		}
		return out
	}
	if got, want := states(map[string]any{"rooms": []any{"upstairs"}}), map[string]string{
		"Study, Upstairs, Flat / Desk lamp":     "on, 12 W [on]",
		"Study, Upstairs, Flat / Bulb":          "off [on brightness colorTemperature color]",
		"Bedroom, Upstairs, Flat / Curtain":     "closed, battery at 80% [position]",
		"Bedroom, Upstairs, Flat / Thermometer": "21.5 °C, 48% humidity, battery at 90%",
	}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("upstairs is %v, want %v", got, want)
	}
	if got := states(map[string]any{"category": "switch"}); len(got) != 2 || got["In no room / Hall 1"] != "on, 8 W [on]" {
		t.Fatalf("the switches are %v", got)
	}

	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Hall"}, "on": true}, "2 devices could be “Hall”. Name one by its id: Hall 1 (id ")
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Lava lamp"}, "on": true}, "There is no device called “Lava lamp”. There are: ")
	h.wantRefusal("controldevices", map[string]any{"rooms": []any{"Attic"}, "on": true}, "There is no room called “Attic”.")
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Curtain"}, "on": true}, "Curtain in Bedroom: it only takes how far open.")
	h.wantRefusal("controldevices", map[string]any{"rooms": []any{"Study"}, "brightness": 140}, "brightness is a percentage from 1 to 100, not 140.")
	h.wantRefusal("runscene", map[string]any{"scene": "Good night", "room": "Study"}, "There is no scene called “Good night”.")
	said := h.do("controldevices", map[string]any{"rooms": []any{"Upstairs"}, "category": "light", "brightness": 55})
	if got := fmt.Sprint(said["sent"]); got != "[Bulb in Study: on at 55%]" {
		t.Fatalf("sent = %v", got)
	}
	// A bulb in the Kids bedroom is no Bedroom bulb.
	kids := h.put(roomKind, "", map[string]any{"name": "Kids bedroom", "home": home}).ID
	h.patch(deviceKind, h.device("Bulb").ID, map[string]any{"room": roomKind + "/" + kids})
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Bedroom bulb"}, "on": true}, "There is no device called “Bedroom bulb”.")
	if got := fmt.Sprint(h.do("controldevices", map[string]any{"devices": []any{"Kids bulb"}, "on": true})["sent"]); got != "[Bulb in Kids bedroom: on]" {
		t.Fatalf("sent = %v", got)
	}

	f.edit(func() { f.code["P1"] = 161 })
	said = h.do("controldevices", map[string]any{"devices": []any{"Desk lamp"}, "on": false})
	h.settled(said, "failed", "Desk lamp: SwitchBot cannot reach it.")
	ended := h.instant(mustGet(t, h.ds, commandKind, said["commands"].([]any)[0].(string)), "settledAt").In(kathmandu)
	want := "[Desk lamp off (" + ended.Format("Monday 2 January at 15:04") + ", Asia/Kathmandu): Desk lamp: SwitchBot cannot reach it.]"
	if got := fmt.Sprint(h.do("homestatus", nil)["problems"]); got != want {
		t.Fatalf("an agent is told of %s, want %s", got, want)
	}
}
