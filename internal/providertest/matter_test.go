package providertest

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	matterPackage = providersAuthority + "/matter"

	matterAccountKind = matterPackage + "/account"
	matterRoomKind    = matterPackage + "/room"
	matterDeviceKind  = matterPackage + "/device"
)

// matterHome is a repository with one Matter account, which has an address and waits
// for the code of a device.
type matterHome struct {
	*smartHouse
	account string
}

func newMatterHome(t *testing.T, f *matterNode, access string) *matterHome {
	t.Helper()
	requireUV(t)
	h := &matterHome{smartHouse: newSmartHouse(t, matterPackage)}
	h.account = h.put(matterAccountKind, "", map[string]any{"address": "::1", "port": int(f.at.Port()), "access": access}).ID
	healthDrain(t, h.ds)
	h.said("throttled", "Turn pairing mode on for the device in an app that has it, such as Apple Home, and type the digits it shows")
	return h
}

func (h *matterHome) said(state, message string) map[string]any {
	h.t.Helper()
	return h.accountSays(matterAccountKind, h.account, state, message)
}

func (h *matterHome) edit(properties map[string]any) {
	h.t.Helper()
	h.patch(matterAccountKind, h.account, properties)
}

// pairs types a code that a device shows, which says so on a screen or in an app.
func (h *matterHome) pairs(f *matterNode) {
	h.t.Helper()
	f.edit(func() { f.open = true })
	h.edit(map[string]any{"pairingCode": matterCode})
	h.said("ok", "Read 9 devices and 2 rooms.")
}

// TestMatter runs beside no other test, as TestHomekitInAThreadNetwork does and for its
// reason: a device is spoken to over UDP, which a body that is held to loopback has no
// socket for.
func TestMatter(t *testing.T) {
	runner.Shared.ConfineBodyEgress()
	t.Cleanup(func() { runner.Shared.ConfineBodyEgress(loopback...) })
	t.Run("pairs", matterPairs)
	t.Run("reads a bridge", matterReadsABridge)
	t.Run("sets a bridge", matterSetsABridge)
}

// matterPairs: the code that another app shows pairs the device, a wrong one is tried
// once, one that finds nobody is tried again, one whose end nobody hears of holds, and a
// device that forgot the account, or was told to, is paired anew.
func matterPairs(t *testing.T) {
	f := newMatterNode(t)
	h := newMatterHome(t, f, "read")
	refused := func(code, why string) {
		t.Helper()
		h.edit(map[string]any{"pairingCode": code})
		if got := h.said("erroring", why); got["pairingCode"] != nil {
			t.Fatalf("%s is still on the account, to be tried again", code)
		}
	}
	refused("12", "A pairing code has eleven digits, such as 3497-011-2332.")
	refused(matterCode, "What answers there takes no other app now. Check the address, turn pairing mode on")
	f.edit(func() { f.open = true })
	refused("3497-011-2342", "That is not the code of the device there.")
	f.edit(func() { f.room = 0 })
	refused(matterCode, "The device has as many apps as it takes.")

	// Nobody answers. The code waits for the next try, which finds the device.
	f.unplug()
	if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, matterAccountKind, h.account, substrate.PatchInput{
		Properties: map[string]any{"pairingCode": matterCode},
	}); err != nil {
		t.Fatal(err)
	}
	drainTriggers(t, h.ds)
	got := mustGet(t, h.ds, matterAccountKind, h.account).Properties
	if got["syncState"] != "erroring" || got["pairingCode"] == nil ||
		!strings.Contains(fmt.Sprint(got["syncError"]), "only while its pairing mode is on") {
		t.Fatalf("while nobody answers the account holds %v", got)
	}
	f.plug()
	f.edit(func() { f.room, f.late, f.lose = 5, true, 1 })
	h.again(func() bool { return mustGet(t, h.ds, matterAccountKind, h.account).Properties["pairingCode"] == nil })
	got = h.said("ok", "Read 9 devices and 2 rooms.")
	if got["pairingCode"] != nil || got["fabricKey"] != engine.Redacted || len(fmt.Sprint(got["deviceKey"])) != 130 {
		t.Fatalf("once paired the account holds %v", got)
	}
	if got := f.label(); got != "Substrate" {
		t.Fatalf("the device has the apps %q", got)
	}

	// It is paired anew where it is paired still, which leaves the device no second one.
	h.pairs(f)
	if got := f.label(); got != "Substrate" {
		t.Fatalf("the device that was paired twice has the apps %q", got)
	}
	f.edit(func() { f.fabrics = nil })
	h.syncNow(matterAccountKind, h.account)
	h.said("erroring", "The device no longer knows this account. Type a new pairing code to pair with it again.")
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": false})
	f.edit(func() { f.cut = true })
	h.pairs(f)
	f.edit(func() { f.cut = false })
	h.says(h.device("Kettle"), map[string]any{"online": true})
	if n := countLive(t, h.ds, matterDeviceKind); n != 9 {
		t.Fatalf("the bridge paired again is %d rows, want 9", n)
	}

	h.edit(map[string]any{"unpair": "now"})
	got = h.said("throttled", "Unpaired. The other apps still have the device.")
	if f.label() != "" || got["fabricKey"] != nil || got["deviceKey"] != nil || got["unpair"] != nil {
		t.Fatalf("once unpaired the device has the apps %q and the account holds %v", f.label(), got)
	}
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": false})
	// One that has forgotten the account says what any other device there would.
	h.pairs(f)
	f.edit(func() { f.fabrics = nil })
	h.edit(map[string]any{"unpair": "now"})
	got = h.said("erroring", "What answers there does not know this account, so the account keeps its keys. Check the address")
	if got["fabricKey"] != engine.Redacted || got["unpair"] != nil {
		t.Fatalf("the account that something else answered holds %v", got)
	}

	h.pairs(f)
	h.edit(map[string]any{"address": "fd00::1", "port": nil})
	h.said("erroring", "The server's operator must add its address to SUBSTRATE_SANDBOX_EGRESS_ALLOW.")
}

// matterReadsABridge: each device behind a bridge is one of the smart home, in the room
// the bridge has it in, and says what it measures.
func matterReadsABridge(t *testing.T) {
	f := newMatterNode(t)
	h := newMatterHome(t, f, "read")
	f.edit(func() { f.says[matterPlace{5, 0x39, 0x11}] = false })
	h.pairs(f)
	living, hall := h.named(roomKind, "Living room"), h.named(roomKind, "Hall")
	if n, homes := countLive(t, h.ds, roomKind), countLive(t, h.ds, homeKind); n != 2 || homes != 1 {
		t.Fatalf("there are %d rooms in %d homes, want 2 in one", n, homes)
	}
	degrees := func(value string) map[string]any { return map[string]any{"unit": "Cel", "value": value} }
	for name, want := range map[string]map[string]any{
		"Hall hub": {"category": "hub", "manufacturer": "Example Makers", "model": "EX-HUB", "online": true, "controls": nil},
		"Reading lamp": {
			"category": "light", "on": true, "brightness": 50, "colorTemperature": 2700, "color": nil, "controls": nil,
			"room": roomKind + "/" + living.ID, "account": matterAccountKind + "/" + h.account, "model": "EX-BULB",
		},
		"Kettle":        {"category": "outlet", "on": false, "power": map[string]any{"unit": "W", "value": "1.23"}, "room": roomKind + "/" + living.ID},
		"Bedroom blind": {"category": "blind", "position": 75, "room": nil},
		"Back door":     {"category": "sensor", "online": false, "open": false, "battery": 75},
		"Landing":       {"category": "sensor", "temperature": degrees("-2.5"), "humidity": 48, "motion": true, "room": roomKind + "/" + hall.ID},
		"Radiator":      {"category": "heating", "temperature": degrees("19.8"), "room": roomKind + "/" + hall.ID},
		"Front door":    {"category": "lock"},
		"Robot":         {"category": "vacuum", "on": false},
	} {
		h.says(h.device(name), want)
	}
	h.wantReads("Kettle", map[string]string{"Voltage": "230.1 V", "Current": "0.01 A", "Energy used": "12.35 kWh"})
	h.wantReads("Bedroom blind", map[string]string{"Slats open": "100 %"})
	h.wantReads("Radiator", map[string]string{"Mode": "heat", "Set to": "20.5 °C", "Doing": "heating"})
	h.wantReads("Front door", map[string]string{"Lock": "locked"})
	h.wantReads("Robot", map[string]string{"Run mode": "Idle", "Cleaning mode": "Vacuum", "Doing": "docked"})

	all := []string{deviceKind, roomKind, matterDeviceKind, matterRoomKind}
	before := h.versions(all...)
	// The landing gets hardly warmer, which is no news.
	f.edit(func() { f.says[matterPlace{7, 0x0402, 0}] = -240 })
	h.syncNow(matterAccountKind, h.account)
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("the same bridge read again wrote %v, was %v", after, before)
	}

	// One comes within reach, one goes out of it, which has its bridge say nothing of it,
	// one says a word of its maker's, one is taken to another room, and one is taken off
	// the bridge.
	f.edit(func() {
		f.says[matterPlace{5, 0x39, 0x11}], f.says[matterPlace{5, 0x45, 0}] = true, false
		f.says[matterPlace{10, 0x39, 0x11}], f.says[matterPlace{10, 0x0201, 0}] = false, nil
		delete(f.says, matterPlace{10, 0x0201, 0x12})
		f.says[matterPlace{12, 0x61, 4}] = 128
		lists := f.says[matterPlace{1, 0x25, 1}].([]any)
		lists[0].(matterFields)[3], lists[1].(matterFields)[3] = []any{3}, []any{2, 6, 10}
		maps.DeleteFunc(f.says, func(at matterPlace, _ any) bool { return at.endpoint == 4 })
	})
	h.syncNow(matterAccountKind, h.account)
	h.said("ok", "Read 8 devices and 2 rooms.")
	h.says(h.device("Back door"), map[string]any{"online": true, "open": true})
	h.says(h.device("Reading lamp"), map[string]any{"room": roomKind + "/" + hall.ID})
	h.says(h.device("Radiator"), map[string]any{"online": false, "temperature": degrees("19.8")})
	h.wantReads("Radiator", map[string]string{"Mode": "heat", "Set to": "20.5 °C", "Doing": "heating"})
	h.wantReads("Robot", map[string]string{"Run mode": "Idle", "Cleaning mode": "Vacuum", "Doing": "Washing its mop"})

	f.unplug()
	h.tick(matterAccountKind, h.account)
	h.said("erroring", "could not be reached: Connection refused.")
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": false})
	f.plug()
	h.tick(matterAccountKind, h.account)
	h.said("ok", "Read 8 devices and 2 rooms.")
	h.says(h.device("Kettle"), map[string]any{"online": true})

	h.disconnect(matterAccountKind, h.account)
	for kind, want := range map[string]int{homeKind: 1, roomKind: 2, deviceKind: 0, matterRoomKind: 0, matterDeviceKind: 0} {
		if n := countLive(t, h.ds, kind); n != want {
			t.Errorf("the account is deleted and %d %s are left, want %d", n, kind, want)
		}
	}
	h.says(h.named(roomKind, "Hall"), map[string]any{"providerRecords": nil})
}

// matterSetsABridge: what is asked of several is one session, each is set to what it
// takes, and nothing lets anybody in.
func matterSetsABridge(t *testing.T) {
	f := newMatterNode(t)
	h := newMatterHome(t, f, "control")
	h.pairs(f)
	h.says(h.device("Reading lamp"), map[string]any{"controls": "[on brightness colortemperature color]"})
	h.says(h.device("Front door"), map[string]any{"controls": nil})
	f.edit(func() { f.late, f.lose = true, 1 })
	for _, one := range []struct {
		asked   map[string]any
		sent    []string
		trouble string
	}{
		{map[string]any{"devices": []any{"Reading lamp"}, "color": "#0000ff"}, []string{"2 6/1", "2 300/7 8880 2615 0 1 1"}, ""},
		{map[string]any{"devices": []any{"Reading lamp"}, "colorTemperature": 9000, "brightness": 1}, []string{"2 6/1", "2 8/0 3 0 1 1", "2 300/A 153 0 1 1"}, ""},
		{map[string]any{"devices": []any{"Kettle"}, "on": true}, []string{"3 6/1"}, ""},
		{map[string]any{"devices": []any{"Bedroom blind"}, "position": 30}, []string{"4 102/5 7000"}, ""},
		{map[string]any{"devices": []any{"Radiator"}, "settings": map[string]any{"set to": "19.3"}}, []string{"10 201.12=1930"}, ""},
		{map[string]any{"devices": []any{"Radiator"}, "settings": map[string]any{"mode": "off"}}, []string{"10 201.1C=0"}, ""},
		{map[string]any{"devices": []any{"Robot"}, "on": true}, []string{"12 54/0 1"}, ""},
		{map[string]any{"devices": []any{"Robot"}, "settings": map[string]any{"cleaning mode": "Mop"}}, []string{"12 55/0 2"}, ""},
	} {
		h.settled(h.do("controldevices", one.asked), "done", one.trouble)
		f.wantSent(t, one.sent...)
	}
	h.says(h.device("Reading lamp"), map[string]any{"color": nil, "brightness": 1, "colorTemperature": 6540})
	h.says(h.device("Kettle"), map[string]any{"on": true})
	// It is on its way, and is said to be where it goes.
	h.says(h.device("Bedroom blind"), map[string]any{"position": 30})
	h.says(h.device("Robot"), map[string]any{"on": true})
	h.wantReads("Radiator", map[string]string{"Mode": "off (set)", "Set to": "19.3 °C (set)", "Doing": "heating"})
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Front door"}, "on": true}, "takes")

	// One is out of the bridge's reach, one is stuck, and the lamp is set all the same.
	f.edit(func() {
		f.says[matterPlace{3, 0x39, 0x11}] = false
		f.says[matterPlace{12, 0x61, 5}] = matterFields{0: 77}
	})
	said := h.do("controldevices", map[string]any{"devices": []any{"Kettle", "Robot", "Reading lamp"}, "on": false})
	h.settled(said, "done", "Kettle: Its bridge got no answer from it.")
	h.settled(said, "done", "Robot: The brush is jammed")
	f.wantSent(t, "12 54/0 0", "2 6/0")

	f.unplug()
	said = h.ask("controldevices", map[string]any{"devices": []any{"Reading lamp"}, "on": true})
	drainTriggers(t, h.ds)
	f.plug()
	h.retried(said, "done", "")
	f.wantSent(t, "2 6/1")
}
