package providertest

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// kept is every point of one metric, oldest first: whose it is, when by UTC and
// what it says, a day's trace after the other.
func (h *smartHouse) kept(metric string) []string {
	h.t.Helper()
	var traces []*substrate.Record
	for _, rec := range listLive(h.t, h.ds, obsTrace) {
		if refIDs(rec, "metric")[0] == metric {
			traces = append(traces, rec)
		}
	}
	about := func(rec *substrate.Record) string {
		kind, id, _ := vocabulary.SplitRecordPath(storedRefPath(rec.Properties["about"]))
		return fmt.Sprint(mustGet(h.t, h.ds, kind, id).Properties["name"])
	}
	slices.SortFunc(traces, func(a, b *substrate.Record) int {
		return strings.Compare(about(a)+fmt.Sprint(a.Properties["at"]), about(b)+fmt.Sprint(b.Properties["at"]))
	})
	var out []string
	for _, rec := range traces {
		start := h.instant(rec, "at")
		if end := h.instant(rec, "endsAt"); end.Sub(start) != 24*time.Hour || !start.Equal(start.Truncate(24*time.Hour)) {
			h.t.Errorf("a trace covers %s to %s, want one day of UTC", start, end)
		}
		values, _ := rec.Properties["values"].([]any)
		codes, _ := rec.Properties["codes"].([]any)
		for n, offset := range rec.Properties["offsets"].([]any) {
			at := start.Add(time.Duration(offset.(float64)) * time.Millisecond)
			out = append(out, fmt.Sprintf("%s %s %v", about(rec), at.UTC().Format("02 15:04:05"), append(values, codes...)[n]))
		}
	}
	return out
}

func (h *smartHouse) wantKept(metric string, want ...string) {
	h.t.Helper()
	if got := h.kept(metric); !slices.Equal(got, want) {
		h.t.Fatalf("%s holds\n%s\nwant\n%s", metric, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestSmarthomeKeepsWhatDevicesRead: a reading is a point of its day where it
// changed, about the room it is of, and a device that is out of reach, moved or
// gone ends it.
func TestSmarthomeKeepsWhatDevicesRead(t *testing.T) {
	h := newSmartHouse(t)
	row := h.provider(1)
	reads := func(at string, says map[string]any) {
		t.Helper()
		given := map[string]any{
			"providerRecord": row("sensor"), "name": "Sensor", "room": row("bedroom"), "category": "sensor", "online": true,
			"temperature": map[string]any{"value": "21.5", "unit": "Cel"}, "humidity": 48, "motion": false, "open": false,
			"battery": 90, "manufacturer": "Example", "model": "S1", "readAt": "2026-03-" + at + ":00Z",
		}
		for name, value := range says {
			if given[name] = value; value == nil {
				delete(given, name)
			}
		}
		h.do("adopt", map[string]any{
			"rooms":   []any{map[string]any{"providerRecord": row("bedroom"), "name": "Bedroom"}},
			"devices": []any{given},
		})
	}
	celsius := func(value string) map[string]any { return map[string]any{"value": value, "unit": "Cel"} }

	reads("01T23:40", nil)
	h.wantKept("environment/air_temperature", "Bedroom 01 23:40:00 21.5")
	h.wantKept("smarthome/motion", "Bedroom 01 23:40:00 clear")
	h.wantKept("smarthome/opening", "Sensor 01 23:40:00 closed")
	h.wantKept("smarthome/battery", "Sensor 01 23:40:00 90")
	h.wantKept("smarthome/connection", "Sensor 01 23:40:00 connected")
	sensor := h.device("Sensor")
	h.says(sensor, map[string]any{"since": map[string]any{
		"motion": "2026-03-01T23:40:00Z", "online": "2026-03-01T23:40:00Z", "open": "2026-03-01T23:40:00Z",
	}})
	source := mustGet(t, h.ds, obsSource, refIDs(sensor, "source")[0])
	h.says(source, map[string]any{
		"name": "Sensor", "manufacturer": "Example", "hardwareModel": "S1", "about": roomKind + "/" + h.named(roomKind, "Bedroom").ID,
	})

	// What did not change is no point, and nothing is written for it.
	before := h.versions(deviceKind, obsTrace, obsSource)
	reads("01T23:45", nil)
	if after := h.versions(deviceKind, obsTrace, obsSource); fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("the same reading wrote %v, was %v", after, before)
	}

	// The next day is a trace of its own. A door says when it opened, which was
	// before midnight, and one that opened and shut between two reads is seen too.
	reads("01T23:50", map[string]any{"temperature": celsius("22")})
	reads("02T00:05", map[string]any{"temperature": celsius("22.4"), "open": true, "at": map[string]any{"open": "2026-03-01T23:58:30Z"}})
	h.wantKept("environment/air_temperature", "Bedroom 01 23:40:00 21.5", "Bedroom 01 23:50:00 22", "Bedroom 02 00:05:00 22.4")
	h.wantKept("smarthome/opening", "Sensor 01 23:40:00 closed", "Sensor 01 23:58:30 open")
	reads("02T00:10", map[string]any{"open": true, "at": map[string]any{"open": "2026-03-02T00:07:00Z"}})
	h.wantKept(
		"smarthome/opening",
		"Sensor 01 23:40:00 closed", "Sensor 01 23:58:30 open", "Sensor 02 00:06:59 closed", "Sensor 02 00:07:00 open",
	)
	h.says(h.device("Sensor"), map[string]any{"since": map[string]any{
		"motion": "2026-03-01T23:40:00Z", "online": "2026-03-01T23:40:00Z", "open": "2026-03-02T00:07:00Z",
	}})

	// Out of reach nothing is known, whatever its provider still says it read.
	reads("02T01:00", map[string]any{"online": false, "open": true})
	reads("02T02:00", map[string]any{"open": true})
	h.wantKept(
		"environment/air_temperature",
		"Bedroom 01 23:40:00 21.5", "Bedroom 01 23:50:00 22", "Bedroom 02 00:05:00 22.4", "Bedroom 02 00:10:00 21.5",
		"Bedroom 02 01:00:00 <nil>", "Bedroom 02 02:00:00 21.5",
	)
	h.wantKept(
		"smarthome/connection",
		"Sensor 01 23:40:00 connected", "Sensor 02 01:00:00 disconnected", "Sensor 02 02:00:00 connected",
	)

	// The owner moves it. The room it left hears no more of it.
	office := h.put(roomKind, "", map[string]any{"name": "Office"}).ID
	h.patch(deviceKind, h.device("Sensor").ID, map[string]any{"room": roomKind + "/" + office})
	reads("02T03:00", map[string]any{"open": true, "motion": true})
	h.wantKept(
		"smarthome/motion",
		"Bedroom 01 23:40:00 clear", "Bedroom 02 01:00:00 <nil>", "Bedroom 02 02:00:00 clear", "Bedroom 02 03:00:00 <nil>",
		"Office 02 03:00:00 detected",
	)

	// An event is a point in time and never stands, so two that are alike are two.
	reads("02T03:30", map[string]any{"open": true, "motion": true, "event": "press", "eventAt": "2026-03-02T03:20:00Z"})
	reads("02T03:40", map[string]any{"open": true, "motion": true, "event": "press", "eventAt": "2026-03-02T03:35:00Z"})
	reads("02T03:45", map[string]any{"open": true, "motion": true, "event": "press", "eventAt": "2026-03-02T03:35:00Z"})
	h.wantKept("smarthome/event", "Sensor 02 03:20:00 press", "Sensor 02 03:35:00 press")

	// What only some devices read is kept where its provider names a metric.
	reads("02T04:00", map[string]any{"open": true, "motion": true, "details": []any{
		map[string]any{"key": "pressure", "name": "Air pressure", "value": "1013.2", "unit": "hPa", "metric": obsMetric + "/environment/atmospheric_pressure"},
		map[string]any{"key": "filterLife", "name": "Filter left", "value": "80", "unit": "%"},
	}})
	h.wantKept("environment/atmospheric_pressure", "Sensor 02 04:00:00 1013.2")

	// What its owner deleted the metric of is not kept, and the rest is.
	h.remove(obsMetric, "smarthome/brightness")
	reads("02T05:00", map[string]any{"open": false, "motion": true, "battery": 80, "brightness": 40})
	h.wantKept("smarthome/brightness")
	h.wantKept("smarthome/battery", "Sensor 01 23:40:00 90", "Sensor 02 01:00:00 <nil>", "Sensor 02 02:00:00 90", "Sensor 02 05:00:00 80")

	h.wantHeldTime("smarthome/opening", "open", "02T00:00", "02T06:00", 3*time.Hour+59*time.Minute+59*time.Second)

	// Its provider lists it no longer. What it read stays, and ends.
	h.do("adopt", map[string]any{"gone": []any{row("sensor")}})
	if n := countLive(t, h.ds, deviceKind); n != 0 {
		t.Fatalf("%d devices are left of one that is gone", n)
	}
	if door := h.kept("smarthome/opening"); len(door) != 8 || !strings.HasSuffix(door[7], " <nil>") {
		t.Fatalf("after it is gone its door says\n%s", strings.Join(door, "\n"))
	}
}

// TestSmarthomeKeepsWhenAReadingTurned: a door that opened once by a clock that runs ahead
// opened once, and what a reading says that is back after a while is known from then on.
func TestSmarthomeKeepsWhenAReadingTurned(t *testing.T) {
	h := newSmartHouse(t)
	row := h.provider(1)
	reads := func(at string, says, turned map[string]any) {
		t.Helper()
		given := map[string]any{"providerRecord": row("door"), "name": "Door", "at": turned}
		if at != "" {
			given["readAt"] = "2026-03-" + at + ":00Z"
		}
		maps.Copy(given, says)
		h.do("adopt", map[string]any{"devices": []any{given}})
	}
	shut, open := map[string]any{"open": "2026-03-01T08:00:00Z"}, map[string]any{"open": "2026-03-01T10:00:01.5Z"}
	reads("01T09:00", map[string]any{"open": false}, shut)
	reads("01T10:00", map[string]any{"open": true}, open)
	reads("01T10:05", map[string]any{"open": true, "battery": 80}, open)
	h.wantKept("smarthome/opening", "Door 01 08:00:00 closed", "Door 01 10:00:00 open")
	h.says(h.device("Door"), map[string]any{"since": open})

	// Its motion is not watched for a day.
	quiet := map[string]any{"motion": "2026-03-01T07:00:00Z", "open": open["open"]}
	reads("01T11:00", map[string]any{"open": true, "motion": false}, quiet)
	reads("02T10:00", map[string]any{"open": true}, open)
	reads("03T08:00", map[string]any{"open": true, "motion": false}, quiet)
	reads("03T08:05", map[string]any{"open": true, "motion": false, "battery": 79}, quiet)
	h.wantKept("smarthome/motion", "Door 01 11:00:00 clear", "Door 02 10:00:00 <nil>", "Door 03 08:00:00 clear")

	// Its provider lists it no longer, and lists it again.
	h.do("adopt", map[string]any{"gone": []any{row("door")}})
	reads("", map[string]any{"open": true}, open)
	h.says(h.device("Door"), map[string]any{"open": true})
	if door := h.kept("smarthome/opening"); len(door) != 4 || !strings.HasSuffix(door[2], " <nil>") || !strings.HasSuffix(door[3], " open") {
		t.Fatalf("once it is back its door says\n%s", strings.Join(door, "\n"))
	}
}

// wantHeldTime holds how long a reading stood at one word within a span to what
// the aggregate read answers, which carries a point over from one day's trace to
// the next.
func (h *smartHouse) wantHeldTime(metric, code, from, to string, want time.Duration) {
	h.t.Helper()
	res := haRead(h.t, h.ds, map[string]any{
		"metric":   map[string]any{"ref": obsMetric + "/" + metric},
		"reducers": []any{map[string]any{"timeInState": []any{code}}},
		"range":    map[string]any{"gte": "2026-03-" + from + ":00Z", "lt": "2026-03-" + to + ":00Z"},
	}, obsTrace)
	if len(res.Rows) != 1 || len(res.Rows[0].Values) != 1 {
		h.t.Fatalf("%s from %s to %s is %+v, want one value", metric, from, to, res.Rows)
	}
	if got := fmt.Sprint(*res.Rows[0].Values[0].Value); got != fmt.Sprint(want.Seconds()) {
		h.t.Fatalf("%s was %s for %s seconds, want %v", metric, code, got, want.Seconds())
	}
}

// TestSmarthomeFindsTheRoom: a device of a provider that has no rooms is in the
// one its name holds, whichever of the two came first, until its owner puts it in
// another or its provider names one.
func TestSmarthomeFindsTheRoom(t *testing.T) {
	h := newSmartHouse(t)
	row := h.provider(1)
	for _, name := range []string{"Room", "Dining room", "Back door", "Garden", "garden"} {
		h.put(roomKind, "", map[string]any{"name": name})
	}
	in := func(device, want string) {
		t.Helper()
		got := "none"
		if ids := refIDs(h.device(device), "room"); len(ids) > 0 {
			got = fmt.Sprint(mustGet(t, h.ds, roomKind, ids[0]).Properties["name"])
		}
		if got != want {
			t.Errorf("%s is in %s, want %s", device, got, want)
		}
	}
	found := map[string]string{
		"Dining Room camera": "Dining room", "The back-door light": "Back door", "Roomba": "none",
		"Shed heater": "none", "Shed lamp": "none", "Garden tap": "none", "Loft window": "none",
	}
	for device, want := range found {
		h.do("adopt", map[string]any{"devices": []any{map[string]any{"providerRecord": row(device), "name": device}}})
		in(device, want)
	}

	// A room that comes later, and one that is given its name later.
	h.patch(deviceKind, h.device("Dining Room camera").ID, map[string]any{"room": roomKind + "/" + h.named(roomKind, "Garden").ID})
	h.put(roomKind, "", map[string]any{"name": "Outhouse"})
	healthDrain(t, h.ds)
	in("Shed heater", "none")
	h.patch(roomKind, h.named(roomKind, "Outhouse").ID, map[string]any{"name": "Shed"})
	healthDrain(t, h.ds)
	in("Shed heater", "Shed")
	in("Shed lamp", "Shed")
	in("Roomba", "none")
	in("Dining Room camera", "Garden")
	// One that is changed before anybody looked at it holds what is named after it too.
	h.put(roomKind, h.put(roomKind, "", map[string]any{"name": "Loft"}).ID, map[string]any{"floor": "Top"})
	healthDrain(t, h.ds)
	in("Loft window", "Loft")

	// A room its provider names takes the place of the guess and not of the owner's.
	says := func(rooms map[string]any) {
		t.Helper()
		var devices []any
		for _, name := range sortedKeys(rooms) {
			devices = append(devices, map[string]any{"providerRecord": row(name), "name": name, "room": rooms[name]})
		}
		h.do("adopt", map[string]any{
			"rooms": []any{map[string]any{"providerRecord": row("attic"), "name": "Attic"}}, "devices": devices,
		})
	}
	attic := row("attic")
	says(map[string]any{"Shed lamp": attic, "Dining Room camera": attic, "Garden tap": attic})
	in("Shed heater", "Shed")
	in("Shed lamp", "Attic")
	in("Dining Room camera", "Garden")
	in("Garden tap", "Attic")

	// The owner's word stays where it is what the name says as well, and a provider that
	// names no room takes back the one it named itself and no other.
	h.patch(deviceKind, h.device("Shed lamp").ID, map[string]any{"room": roomKind + "/" + h.named(roomKind, "Shed").ID})
	says(map[string]any{"Shed lamp": attic, "Shed heater": nil, "Dining Room camera": nil, "Garden tap": nil})
	in("Shed lamp", "Shed")
	in("Shed heater", "Shed")
	in("Dining Room camera", "Garden")
	in("Garden tap", "none")
}

// TestSmarthomeFollowsARoom: what was in a room that its owner merged into another is in
// that one for every tool, and what was in one that is deleted is in none until there is a
// room of its name again.
func TestSmarthomeFollowsARoom(t *testing.T) {
	h := newSmartHouse(t, switchbotPackage)
	one, two := h.provider(1), h.provider(2)
	account := switchbotAccountKind + "/" + h.put(switchbotAccountKind, "", map[string]any{"access": "control", "syncFrequency": "off"}).ID
	says := func(row func(string) string, room string, given map[string]any) {
		t.Helper()
		given["account"], given["rooms"] = account, []any{map[string]any{"providerRecord": row("room"), "name": room}}
		h.do("adopt", given)
	}
	says(one, "Living room", map[string]any{"devices": []any{
		map[string]any{"providerRecord": one("lamp"), "name": "Lamp", "room": one("room"), "controls": []any{"on"}},
	}})
	says(two, "Lounge", map[string]any{
		"devices": []any{
			map[string]any{"providerRecord": two("curtain"), "name": "Curtain", "room": two("room"), "controls": []any{"position"}},
			map[string]any{"providerRecord": two("fan"), "name": "Lounge fan", "controls": []any{"on"}},
		},
		"scenes": []any{map[string]any{"providerRecord": two("relax"), "name": "Relax", "room": two("room")}},
	})
	holds := func(want ...string) {
		t.Helper()
		var got []string
		rooms, _ := h.do("homestatus", nil)["rooms"].([]any)
		for _, v := range rooms {
			room, _ := v.(map[string]any)
			for _, device := range room["devices"].([]any) {
				got = append(got, fmt.Sprintf("%v: %v", room["room"], device.(map[string]any)["name"]))
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("the home holds %q, want %q", got, want)
		}
	}
	holds("Living room: Lamp", "Lounge: Curtain", "Lounge: Lounge fan")
	if _, err := h.ds.Merge(t.Context(), substrate.ActorPerson, substrate.MergeInput{
		Kind: roomKind, Winner: h.named(roomKind, "Living room").ID, Loser: h.named(roomKind, "Lounge").ID,
	}); err != nil {
		t.Fatal(err)
	}
	healthDrain(t, h.ds)
	holds("Living room: Curtain", "Living room: Lamp", "Living room: Lounge fan")
	sent, _ := h.do("controldevices", map[string]any{"rooms": []any{"living room"}, "on": false})["sent"].([]any)
	if len(sent) != 2 || !slices.Contains(sent, any("Lounge fan in Living room: off")) {
		t.Fatalf("all that is on in the Living room is %q, want its lamp and its fan", sent)
	}
	if got := h.do("runscene", map[string]any{"scene": "Relax", "room": "Living room"})["scene"]; got != "Relax in Living room" {
		t.Fatalf("the scene that ran is %v", got)
	}

	reads := func(at, celsius string) {
		t.Helper()
		h.do("adopt", map[string]any{"devices": []any{map[string]any{
			"providerRecord": one("shed"), "name": "Shed sensor", "readAt": "2026-03-01T" + at + ":00Z",
			"temperature": map[string]any{"value": celsius, "unit": "Cel"},
		}}})
	}
	shed := h.put(roomKind, "", map[string]any{"name": "Shed"}).ID
	reads("08:00", "10")
	h.remove(roomKind, shed)
	reads("09:00", "12")
	h.put(roomKind, "", map[string]any{"name": "shed"})
	healthDrain(t, h.ds)
	reads("10:00", "14")
	h.wantKept(
		"environment/air_temperature",
		"Shed sensor 01 09:00:00 12", "Shed sensor 01 10:00:00 <nil>",
		"Shed 01 08:00:00 10", "Shed 01 09:00:00 <nil>", "shed 01 10:00:00 14",
	)
}

// TestSmarthomeSetsWhatOnlySomeDevicesTake: a setting no other maker has goes the
// whole way: to the tool, a scene and an automation by its name, to the command by its key,
// and one a device does not take is said and not sent.
func TestSmarthomeSetsWhatOnlySomeDevicesTake(t *testing.T) {
	h := newSmartHouse(t, switchbotPackage)
	row := h.provider(1)
	account := switchbotAccountKind + "/" + h.put(switchbotAccountKind, "", map[string]any{"access": "control", "syncFrequency": "off"}).ID
	stands := func(mode, filter string, settable bool) {
		t.Helper()
		h.do("adopt", map[string]any{"account": account, "devices": []any{
			map[string]any{"providerRecord": row("purifier"), "name": "Purifier", "category": "purifier", "controls": []any{"on"}, "on": true, "details": []any{
				map[string]any{"key": "mode", "name": "Mode", "value": mode, "choices": []any{"manual", "automatic"}, "settable": settable},
				map[string]any{"key": "timer", "name": "Timer", "value": "0", "unit": "min", "min": 0, "max": 120, "settable": settable},
				map[string]any{"key": "filterLife", "name": "Filter left", "value": filter, "unit": "%"},
			}},
			map[string]any{"providerRecord": row("lamp"), "name": "Lamp", "category": "light", "controls": []any{"on", "brightness"}, "on": false},
		}})
	}
	stands("manual", "80", true)
	purifier, lamp := deviceKind+"/"+h.device("Purifier").ID, deviceKind+"/"+h.device("Lamp").ID
	h.says(h.device("Purifier"), map[string]any{"controls": []any{"on", "other"}})
	asked := func(said map[string]any) string {
		t.Helper()
		ids, _ := said["commands"].([]any)
		if len(ids) != 1 {
			t.Fatalf("%v is not one command", said)
		}
		p := mustGet(t, h.ds, commandKind, ids[0].(string)).Properties
		out := []string{fmt.Sprint(p["summary"], ":")}
		links, _ := p["devices"].([]any)
		for _, v := range links {
			link := v.(map[string]any)
			for _, name := range sortedKeys(link) {
				if name != "ref" {
					out = append(out, fmt.Sprintf("%s=%v", name, link[name]))
				}
			}
		}
		settings, _ := p["settings"].([]any)
		for _, v := range settings {
			setting := v.(map[string]any)
			if storedRefPath(setting["device"]) != purifier {
				t.Errorf("%v is set on another device", setting)
			}
			out = append(out, fmt.Sprintf("%s=%v", setting["key"], setting["value"]))
		}
		return strings.Join(out, " ")
	}
	set := func(devices []any, settings map[string]any, on any) map[string]any {
		args := map[string]any{"devices": devices, "settings": settings}
		if on != nil {
			args["on"] = on
		}
		return h.do("controldevices", args)
	}
	if got, want := asked(set([]any{"Purifier"}, map[string]any{"mode": "Automatic", "Timer": 30}, nil)),
		"Purifier timer: 30, mode: automatic: timer=30 mode=automatic"; got != want {
		t.Errorf("the command is %q, want %q", got, want)
	}
	// What any device may take is a setting like the others by whichever name it came.
	if got, want := asked(set([]any{"Purifier"}, map[string]any{"mode": "manual", "on": "yes"}, nil)),
		"Purifier on, mode: manual: on=true mode=manual"; got != want {
		t.Errorf("the command is %q, want %q", got, want)
	}
	said := set([]any{"Purifier", "Lamp"}, map[string]any{"mode": "manual"}, true)
	if got := fmt.Sprint(said["notSent"]); got != "[Lamp: without mode, since it only takes on and off, brightness]" {
		t.Errorf("of the lamp it says %s", got)
	}
	for _, settings := range []map[string]any{{"mode": "turbo"}, {"timer": 121}, {"timer": "long"}, {"filterLife": 100}, {"scent": "rose"}} {
		h.wantRefusal("controldevices", map[string]any{"devices": []any{"Purifier"}, "settings": settings},
			"Purifier: it only takes on and off, Mode: manual or automatic, Timer: 0 to 120.")
	}
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Purifier"}, "settings": []any{"mode"}}, "settings names each setting and what it is to be")

	// The status says what else a device reads and takes.
	status := fmt.Sprint(h.do("homestatus", map[string]any{"category": "purifier"})["rooms"])
	for _, want := range []string{"Mode: manual, Timer: 0 min, Filter left: 80 %", "[on Mode: manual or automatic Timer: 0 to 120]"} {
		if !strings.Contains(status, want) {
			t.Errorf("the status is %s, want %q in it", status, want)
		}
	}

	// A scene names it beside what every purifier takes.
	scene := h.put(sceneKind, "", map[string]any{
		"name": "Night", "devices": []any{map[string]any{"ref": purifier, "on": true}, map[string]any{"ref": lamp, "on": false}},
		"settings": []any{map[string]any{"device": purifier, "name": "mode", "value": "automatic"}},
	}).ID
	if got, want := asked(h.do("runscene", map[string]any{"scene": "Night"})),
		"Purifier on, mode: automatic; Lamp off: on=true on=false mode=automatic"; got != want {
		t.Errorf("the scene asks for %q, want %q", got, want)
	}

	// An automation watches one by its name, a number or a word, and sets one.
	h.put(homeKind, "", map[string]any{"name": "Flat", "timezone": "Europe/London"})
	watch := func(says map[string]any) string {
		id := h.put(automationKind, "", func() map[string]any {
			says["name"], says["starts"], says["device"], says["reading"] = "Filter", "device", purifier, "other"
			says["settings"] = []any{map[string]any{"device": purifier, "name": "mode", "value": "manual"}}
			return says
		}()).ID
		healthDrain(t, h.ds)
		return id
	}
	trouble := func(id string) string {
		problem, _ := mustGet(t, h.ds, automationKind, id).Properties["problem"].(string)
		return problem
	}
	for want, says := range map[string]map[string]any{
		"Name which other reading of Purifier starts it. It has Mode, Timer, Filter left.":       {},
		"Say which Filter left starts it: fill in Becomes the word, Rises above or Falls below.": {"detail": "Filter left"},
	} {
		if got := trouble(watch(says)); got != want {
			t.Errorf("the automation says %q, want %q", got, want)
		}
	}
	low, auto := watch(map[string]any{"detail": "filterLife", "below": 10}), watch(map[string]any{"detail": "mode", "equals": "Automatic"})
	ran := func(id string) bool { return mustGet(t, h.ds, automationKind, id).Properties["lastRunAt"] != nil }
	if trouble(low) != "" || trouble(auto) != "" || ran(low) || ran(auto) {
		t.Fatalf("the automations say %q and %q before anything changed", trouble(low), trouble(auto))
	}
	stands("manual", "9", true)
	if !ran(low) || ran(auto) {
		t.Fatalf("with 9%% of the filter left, ran is %v and %v", ran(low), ran(auto))
	}
	stands("automatic", "9", true)
	if !ran(auto) {
		t.Fatal("its mode is automatic and the automation that waits for it did not run")
	}

	// Once its account is only read, what sets one says so, a scene's too.
	byScene := h.put(automationKind, "", map[string]any{"name": "By the scene", "starts": "time", "time": "22:00", "scene": sceneKind + "/" + scene}).ID
	healthDrain(t, h.ds)
	stands("automatic", "9", false)
	h.says(h.device("Purifier"), map[string]any{"controls": []any{"on"}})
	if got := trouble(auto); got != "Nothing it sets can be set. Purifier: it only takes on and off." || trouble(byScene) != "" {
		t.Errorf("they say %q and %q", got, trouble(byScene))
	}
}
