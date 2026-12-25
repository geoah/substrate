package providertest

import (
	"encoding/hex"
	"maps"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
)

const (
	homekitPackage = providersAuthority + "/homekit"

	homekitAccountKind   = homekitPackage + "/account"
	homekitAccessoryKind = homekitPackage + "/accessory"
)

// homekitHome is a repository with one HomeKit account, which has an address and
// waits for the accessory's setup code.
type homekitHome struct {
	*smartHouse
	account string
}

func newHomekitHome(t *testing.T, address string, port int, access string) *homekitHome {
	t.Helper()
	requireUV(t)
	h := &homekitHome{smartHouse: newSmartHouse(t, homekitPackage)}
	h.account = h.put(homekitAccountKind, "", map[string]any{"address": address, "port": port, "access": access}).ID
	healthDrain(t, h.ds)
	h.said("throttled", "Type the eight digits printed on the accessory into Setup code on this account.")
	return h
}

func (h *homekitHome) said(state, message string) map[string]any {
	h.t.Helper()
	return h.accountSays(homekitAccountKind, h.account, state, message)
}

func (h *homekitHome) edit(properties map[string]any) {
	h.t.Helper()
	h.patch(homekitAccountKind, h.account, properties)
}

// ---- in a Thread network ----------------------------------------------------------------

// TestHomekitInAThreadNetwork runs beside no other test. An accessory there is
// spoken to over UDP, and a body that is held to loopback gets no datagram socket,
// so these cases run their bodies as a server does: they reach loopback, and the
// internet too, where these have no address to go to.
func TestHomekitInAThreadNetwork(t *testing.T) {
	runner.Shared.ConfineBodyEgress()
	t.Cleanup(func() { runner.Shared.ConfineBodyEgress(loopback...) })
	t.Run("pairs", homekitPairs)
	t.Run("reads a purifier", homekitReadsAPurifier)
	t.Run("sets a purifier", homekitSetsAPurifier)
}

// homekitPairs: the code its owner types pairs the accessory, a wrong one is tried
// once, one that was reset is paired anew, and one that is given up can be taken by
// another app.
func homekitPairs(t *testing.T) {
	f := newHomekitPurifier(t)
	h := newHomekitHome(t, "::1", int(f.at.Port()), "read")
	typed := func(code string) {
		t.Helper()
		h.edit(map[string]any{"setupCode": code})
	}
	typed("12")
	if got := h.said("erroring", "A setup code has eight digits, such as 123-45-678."); got["setupCode"] != nil {
		t.Fatal("a code that is none is still on the account")
	}
	typed("482-15-907")
	if got := h.said("erroring", "The accessory says that is not its setup code."); got["setupCode"] != nil {
		t.Fatal("the wrong code is still on the account, to be tried again")
	}

	// Another app has it. The code waits for that app to let go.
	f.edit(func() { f.owner = "another app" })
	typed("48215906")
	h.said("erroring", "The accessory is paired with another app. Remove it from that app, without resetting it, and press Sync now.")
	f.edit(func() { f.owner, f.late, f.lose = "", true, 1 })
	h.syncNow(homekitAccountKind, h.account)
	got := h.said("ok", "Read Purifier 1A2B.")
	if got["setupCode"] != nil || got["controllerKey"] != engine.Redacted || got["accessoryId"] != "1A:2B:3C:4D:5E:6F" {
		t.Fatalf("once paired the account holds %v", got)
	}

	f.edit(func() { f.owner = "" })
	h.syncNow(homekitAccountKind, h.account)
	h.said("erroring", "The accessory no longer knows this account. Type its setup code to pair with it again.")
	f.reset()
	h.syncNow(homekitAccountKind, h.account)
	h.said("erroring", "What answers there does not prove that it is the accessory this account was paired with.")
	typed(homekitCode)
	h.said("ok", "Read Purifier 1A2B.")
	if n := countLive(t, h.ds, homekitAccessoryKind); n != 1 {
		t.Fatalf("the accessory paired twice is %d rows, want one", n)
	}

	h.edit(map[string]any{"unpair": "now"})
	got = h.said("throttled", "Unpaired. Another app can pair with the accessory now.")
	if f.edit(func() {}); f.owner != "" || got["controllerKey"] != nil || got["accessoryId"] != nil || got["unpair"] != nil {
		t.Fatalf("once unpaired the accessory is %q's and the account holds %v", f.owner, got)
	}
	h.says(h.device("Purifier 1A2B"), map[string]any{"online": false, "on": true})

	typed(homekitCode)
	h.said("ok", "Read Purifier 1A2B.")
	h.says(h.device("Purifier 1A2B"), map[string]any{"online": true})
	h.edit(map[string]any{"address": "fd00::1", "port": nil})
	h.said("erroring", "The server's operator must add its address to SUBSTRATE_SANDBOX_EGRESS_ALLOW.")
}

// homekitReadsAPurifier: the purifier is one device of the smart home, which says when
// it cannot be reached.
func homekitReadsAPurifier(t *testing.T) {
	f := newHomekitPurifier(t)
	h := newHomekitHome(t, "::1", int(f.at.Port()), "read")
	h.edit(map[string]any{"setupCode": homekitCode})
	h.said("ok", "Read Purifier 1A2B.")
	dust := map[string]any{"unit": "ug/m3", "value": "12.3"}
	h.says(h.named(homekitAccessoryKind, "Purifier 1A2B"), map[string]any{
		"aid": "1", "manufacturer": "Example Makers", "model": "EX-PURE", "firmware": "1.2.3", "reachable": true, "controllable": false,
	})
	h.says(h.device("Purifier 1A2B"), map[string]any{
		"category": "purifier", "manufacturer": "Example Makers", "model": "EX-PURE", "online": true, "on": true, "fanSpeed": 40,
		"pm25": dust, "controls": nil, "account": homekitAccountKind + "/" + h.account,
	})
	h.wantReads("Purifier 1A2B", map[string]string{
		"Mode": "automatic", "Sleep mode": "off", "Doing": "purifying", "Buttons locked": "off", "Filter left": "80.6 %",
		"Filter due": "no", "Air quality": "good",
	})
	before := h.versions(deviceKind, homekitAccessoryKind)
	// The dust hardly moves, which is no news.
	f.edit(func() { f.values[42] = packedFloat(12.9) })
	h.syncNow(homekitAccountKind, h.account)
	if after := h.versions(deviceKind, homekitAccessoryKind); !maps.Equal(before, after) {
		t.Fatalf("the same purifier read again wrote %v, was %v", after, before)
	}

	f.unplug()
	h.tick(homekitAccountKind, h.account)
	h.said("erroring", "could not be reached: Connection refused.")
	h.says(h.device("Purifier 1A2B"), map[string]any{"online": false, "on": true, "pm25": dust})
	f.plug()
	h.tick(homekitAccountKind, h.account)
	h.said("ok", "Read Purifier 1A2B.")
	h.says(h.device("Purifier 1A2B"), map[string]any{"online": true})

	h.disconnect(homekitAccountKind, h.account)
	if n := countLive(t, h.ds, deviceKind); n != 0 {
		t.Fatalf("the account is deleted and %d devices are left", n)
	}
}

// homekitSetsAPurifier: a command switches it and sets a speed it has, once however
// often it has to be sent, and waits for one that is away.
func homekitSetsAPurifier(t *testing.T) {
	f := newHomekitPurifier(t)
	h := newHomekitHome(t, "::1", int(f.at.Port()), "control")
	h.edit(map[string]any{"setupCode": homekitCode})
	h.said("ok", "Read Purifier 1A2B.")
	h.says(h.device("Purifier 1A2B"), map[string]any{"controls": "[on fanspeed other]"})
	set := func(args map[string]any, sent ...string) {
		t.Helper()
		h.settled(h.do("controldevices", args), "done", "")
		f.wantSent(t, sent...)
	}
	set(map[string]any{"category": "purifier", "on": false}, "B0 00")
	h.says(h.device("Purifier 1A2B"), map[string]any{"on": false})
	if got := h.reads("Purifier 1A2B")["Doing"]; got != "nothing" {
		t.Fatalf("a purifier that is off is doing %q", got)
	}
	// It has a speed every twenty, and one ends the automatic mode.
	f.edit(func() { f.lose, f.late = 1, true })
	set(map[string]any{"devices": []any{"Purifier"}, "fanSpeed": 63}, "B0 01", "A8 00", "29 "+hex.EncodeToString(packedFloat(60)))
	h.says(h.device("Purifier 1A2B"), map[string]any{"on": true, "fanSpeed": 60})
	if got := h.reads("Purifier 1A2B")["Mode"]; got != "manual (set)" {
		t.Fatalf("a purifier with a speed of its own is %q", got)
	}
	set(map[string]any{"devices": []any{"Purifier"}, "fanSpeed": 0}, "B0 00")
	set(map[string]any{"devices": []any{"Purifier"}, "settings": map[string]any{"mode": "automatic"}}, "A8 01")
	set(map[string]any{"devices": []any{"Purifier"}, "settings": map[string]any{"sleep mode": "on"}}, "00000006-5E50-11EC-B400-0A80FF2603DE 01")

	f.unplug()
	said := h.ask("controldevices", map[string]any{"devices": []any{"Purifier"}, "on": true})
	drainTriggers(t, h.ds)
	f.plug()
	h.retried(said, "done", "")
	f.wantSent(t, "B0 01")

	h.edit(map[string]any{"access": "read"})
	h.says(h.device("Purifier 1A2B"), map[string]any{"controls": nil})
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Purifier"}, "on": false}, "set Access to Read and control")
}

// ---- on Wi-Fi ------------------------------------------------------------------------------

// TestHomekitKeepsThePairing: a try to pair that is cut off at its last step costs the
// accessory nothing, nor does a code that is typed once more, and an account gives its
// key up only once the accessory has forgotten it.
func TestHomekitKeepsThePairing(t *testing.T) {
	f := newHomekitBridge(t)
	h := newHomekitHome(t, "127.0.0.1", f.at, "read")
	f.edit(func() { f.hangsUp = true })
	h.edit(map[string]any{"setupCode": homekitCode})
	got := h.said("erroring", "That was the last step of pairing with it. Press Sync now to try again.")
	if f.edit(func() { f.hangsUp = false }); f.owner == "" || got["pairingKey"] != engine.Redacted || got["controllerKey"] != nil {
		t.Fatalf("the accessory is %q's, and the account that was not told holds %v", f.owner, got)
	}
	h.syncNow(homekitAccountKind, h.account)
	got = h.said("ok", "Read 11 devices.")
	if got["pairingKey"] != nil || got["setupCode"] != nil || got["controllerKey"] != engine.Redacted {
		t.Fatalf("once paired the account holds %v", got)
	}

	key := f.ownerKey
	h.edit(map[string]any{"setupCode": homekitCode})
	if got = h.said("ok", "Read 11 devices."); got["setupCode"] != nil || !key.Equal(f.ownerKey) {
		t.Fatal("the code typed once more is still there, or paired the two again")
	}

	// It fails in the middle of it, which does not say that it has let go.
	unpair := func() map[string]any {
		t.Helper()
		if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, homekitAccountKind, h.account, substrate.PatchInput{
			Properties: map[string]any{"unpair": "now"},
		}); err != nil {
			t.Fatal(err)
		}
		drainTriggers(t, h.ds)
		return mustGet(t, h.ds, homekitAccountKind, h.account).Properties
	}
	for _, path := range []string{"/pair-verify", "/pairings"} {
		f.edit(func() { f.fails = path })
		if got = unpair(); f.owner == "" || got["controllerKey"] != engine.Redacted || got["unpair"] != "now" {
			t.Fatalf("an accessory that fails at %s is %q's, and the account holds %v", path, f.owner, got)
		}
	}
	f.edit(func() { f.fails = "" })
	h.again(func() bool { return mustGet(t, h.ds, homekitAccountKind, h.account).Properties["unpair"] == nil })
	h.said("throttled", "Unpaired. Another app can pair with the accessory now.")
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": true})

	// Another one answers, which may be the same after a reset.
	h.edit(map[string]any{"setupCode": homekitCode})
	h.said("ok", "Read 11 devices.")
	f.reset()
	h.edit(map[string]any{"unpair": "now"})
	got = h.said("erroring", "What answers there does not prove that it is the accessory this account was paired with, so the account keeps its key.")
	if got["controllerKey"] != engine.Redacted || got["unpair"] != nil {
		t.Fatalf("the account that another accessory answered holds %v", got)
	}
	h.edit(map[string]any{"setupCode": homekitCode})
	h.said("ok", "Read 11 devices.")
	// One that proves who it is has forgotten the account.
	f.edit(func() { f.owner = "" })
	h.edit(map[string]any{"unpair": "now"})
	if got = h.said("throttled", "Unpaired."); got["controllerKey"] != nil {
		t.Fatal("the account that was forgotten holds its key")
	}
}

// TestHomekitReadsABridge: each accessory behind a bridge is a device, or two where
// it is two things, and says what it measures.
func TestHomekitReadsABridge(t *testing.T) {
	f := newHomekitBridge(t)
	h := newHomekitHome(t, "127.0.0.1", f.at, "control")
	f.edit(func() { f.away["10"] = -70402 })
	h.edit(map[string]any{"setupCode": "48215906"})
	h.said("ok", "Read 11 devices.")
	for name, want := range map[string]map[string]any{
		"Hall bridge": {"category": "hub", "model": "EX-BRIDGE", "online": true, "controls": nil},
		"Reading lamp": {
			"category": "light", "on": true, "brightness": 40, "color": "#ff9933", "colorTemperature": 2700,
			"controls": "[on brightness colortemperature color]",
		},
		"Kettle":            {"category": "outlet", "on": true, "power": map[string]any{"unit": "W", "value": "1840.26"}, "controls": "[on]"},
		"Shade":             {"category": "blind", "position": 100, "battery": 81, "controls": "[position]"},
		"Radiator":          {"category": "heating", "temperature": map[string]any{"unit": "Cel", "value": "20.4"}, "controls": "[other]"},
		"Front door":        {"category": "lock", "controls": nil},
		"Garage":            {"category": "door", "open": false, "controls": nil},
		"Ceiling fan Fan":   {"category": "fan", "on": true, "fanSpeed": 50, "controls": "[on fanspeed other]"},
		"Ceiling fan Light": {"category": "light", "on": false, "brightness": 100, "controls": "[on brightness]"},
		"Attic window":      {"category": "sensor", "online": false, "controls": nil},
		"Remote":            {"category": "button", "battery": 70, "controls": nil},
		"Landing": {
			"category": "sensor", "temperature": map[string]any{"unit": "Cel", "value": "19.26"}, "humidity": 48, "motion": true,
			"illuminance": map[string]any{"unit": "lx", "value": "120.5"}, "battery": 9, "controls": nil,
		},
	} {
		h.says(h.device(name), want)
	}
	h.wantReads("Radiator", map[string]string{"Mode": "heat (set)", "Set to": "21 °C (set)", "Doing": "heating"})
	h.wantReads("Kettle", map[string]string{"In use": "yes", "Energy used": "12.5 kWh"})
	h.wantReads("Front door", map[string]string{"Lock": "locked"})
	h.wantReads("Garage", map[string]string{"Door": "closed", "Something in the way": "no"})

	before := h.versions(deviceKind, homekitAccessoryKind)
	h.syncNow(homekitAccountKind, h.account)
	if after := h.versions(deviceKind, homekitAccessoryKind); !maps.Equal(before, after) {
		t.Fatalf("the same bridge read again wrote %v, was %v", after, before)
	}

	// One comes within reach, one goes out of it and keeps how it stood, one does not
	// say all in time, and one is taken off the bridge.
	f.edit(func() {
		f.away = map[string]int{"2": -70402, "8 10": -70408}
		delete(f.things, 11)
		f.the(8, "22").value, f.the(7, "E").value = false, 2
	})
	h.syncNow(homekitAccountKind, h.account)
	h.said("ok", "Read 10 devices.")
	h.says(h.device("Attic window"), map[string]any{"online": true, "category": "sensor", "open": true, "battery": 64})
	h.says(h.device("Reading lamp"), map[string]any{"online": false, "on": true, "brightness": 40})
	h.says(h.device("Landing"), map[string]any{"online": false, "motion": false, "humidity": 48})
	h.says(h.device("Garage"), map[string]any{"open": true})
	if n := countLive(t, h.ds, deviceKind); n != 11 {
		t.Fatalf("there are %d devices, want 11 without the remote", n)
	}

	// One that is starting lists nothing, one that is off says nothing, and one that
	// has forgotten the account tells it nothing: all is still there.
	things, owner := f.things, f.owner
	f.edit(func() { f.things = nil })
	h.tick(homekitAccountKind, h.account)
	h.said("erroring", "The accessory said nothing of itself.")
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": true})
	f.unplug()
	h.tick(homekitAccountKind, h.account)
	h.said("erroring", "could not be reached: Connection refused.")
	f.edit(func() { f.things = things })
	f.plug()
	h.tick(homekitAccountKind, h.account)
	h.says(h.device("Kettle"), map[string]any{"online": true})
	f.edit(func() { f.owner = "" })
	h.tick(homekitAccountKind, h.account)
	h.said("erroring", "The accessory no longer knows this account.")
	h.says(h.device("Kettle"), map[string]any{"online": false, "on": true})
	f.edit(func() { f.owner = owner })
	h.tick(homekitAccountKind, h.account)
	h.said("ok", "Read 10 devices.")
	h.says(h.device("Kettle"), map[string]any{"online": true})
}

// TestHomekitSetsABridge: what is asked of several is one session, each is set to
// what it takes, and nothing lets anybody in.
func TestHomekitSetsABridge(t *testing.T) {
	f := newHomekitBridge(t)
	h := newHomekitHome(t, "127.0.0.1", f.at, "control")
	h.edit(map[string]any{"setupCode": homekitCode})
	h.said("ok", "Read 11 devices.")
	for _, one := range []struct {
		asked   map[string]any
		sent    []string
		trouble string
	}{
		{map[string]any{"devices": []any{"Reading lamp"}, "color": "#0000ff"}, []string{"2 25 true", "2 13 240", "2 2F 100"}, ""},
		{map[string]any{"devices": []any{"Reading lamp"}, "colorTemperature": 9000, "brightness": 75}, []string{"2 25 true", "2 8 75", "2 CE 153"}, ""},
		{map[string]any{"devices": []any{"Kettle"}, "on": false}, []string{"3 25 false"}, ""},
		{map[string]any{"devices": []any{"Shade"}, "position": 35}, []string{"4 7C 35"}, ""},
		{map[string]any{"devices": []any{"Radiator"}, "settings": map[string]any{"set to": "19.3"}}, []string{"5 35 19.5"}, ""},
		{map[string]any{"devices": []any{"Radiator"}, "settings": map[string]any{"mode": "off"}}, []string{"5 33 0"}, ""},
		{map[string]any{"devices": []any{"Ceiling fan Fan"}, "fanSpeed": 10}, []string{"9 B0 1", "9 BF 0", "9 29 25"}, ""},
		{map[string]any{"devices": []any{"Ceiling fan Light"}, "on": true}, []string{"9 25 true"}, ""},
	} {
		h.settled(h.do("controldevices", one.asked), "done", one.trouble)
		f.wantSent(t, one.sent...)
	}
	h.says(h.device("Reading lamp"), map[string]any{"color": "#0000ff", "brightness": 75, "colorTemperature": 6540})
	h.says(h.device("Kettle"), map[string]any{"on": false})
	// It is on its way, and is said to be where it goes.
	h.says(h.device("Shade"), map[string]any{"position": 35})
	h.says(h.device("Ceiling fan Fan"), map[string]any{"on": true, "fanSpeed": 25})
	h.wantReads("Radiator", map[string]string{"Mode": "off (set)", "Set to": "19.5 °C (set)", "Doing": "heating"})

	for name, want := range map[string]string{"Front door": "takes", "Garage": "takes"} {
		if got := h.refusal("controldevices", map[string]any{"devices": []any{name}, "on": true}); !strings.Contains(got, want) {
			t.Errorf("%s is refused with %q", name, got)
		}
	}

	f.edit(func() { f.away["3"] = -70403 })
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Kettle", "Reading lamp"}, "on": true}), "done",
		"Kettle: It could not be reached.")
	f.wantSent(t, "2 25 true")
}
