package providertest

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
)

const (
	unifiPackage     = providersAuthority + "/unifi"
	unifiAccountKind = unifiPackage + "/account"
	unifiDeviceKind  = unifiPackage + "/protectdevice"
)

// unifiConsole is a loopback UniFi console with Protect on it. It answers one API
// key, turns away what is over ten requests a second as a console does, and does to
// its devices what it is asked. Every name and id in it is made up.
type unifiConsole struct {
	*httptest.Server
	mu  sync.Mutex
	key string
	// lists is what Protect answers under each name. A name that is not here is a
	// 404, as it is of a version that does not have it.
	lists map[string][]map[string]any
	// without is a console that Protect is not installed on.
	without bool
	sent    []string
	asked   []time.Time
}

func newUnifiConsole(t *testing.T) *unifiConsole {
	t.Helper()
	f := &unifiConsole{key: "unifi-key-1", lists: map[string][]map[string]any{}}
	add := func(list, id, name, model string, more map[string]any) {
		device := map[string]any{
			"id": id, "modelKey": strings.TrimSuffix(list, "s"), "name": name, "type": model, "state": "CONNECTED",
			"mac": "MAC-" + id, "guid": "guid-" + id,
		}
		maps.Copy(device, more)
		f.lists[list] = append(f.lists[list], device)
	}
	reads := func(value any) map[string]any { return map[string]any{"value": value, "status": "neutral"} }
	has := func(names ...string) map[string]any {
		out := map[string]any{}
		for _, name := range names {
			out[name] = map[string]any{"channelCount": 1}
		}
		return out
	}
	sensor := func(id, name, model string, battery int, more map[string]any) {
		said := map[string]any{
			"mountType": "none", "isOpened": nil, "openStatusChangedAt": nil, "isMotionDetected": false, "motionDetectedAt": nil,
			"stats":              map[string]any{"light": reads(nil), "humidity": reads(nil), "temperature": reads(nil)},
			"motionSettings":     map[string]any{"isEnabled": false, "sensitivity": 100},
			"glassBreakSettings": map[string]any{"isEnabled": false, "sensitivity": 50},
			"alarmSettings":      map[string]any{"isEnabled": false}, "alarmTriggeredAt": nil,
			"leakSettings":   map[string]any{"isInternalEnabled": true, "isExternalEnabled": false},
			"leakDetectedAt": nil, "externalLeakDetectedAt": nil, "tamperingDetectedAt": nil,
			"wirelessConnectionState": map[string]any{
				"signalState": map[string]any{"signalStrength": -40}, "batteryStatus": map[string]any{"percentage": battery, "isLow": false},
			},
		}
		maps.Copy(said, more)
		add("sensors", id, name, model, said)
	}
	sensor("s-hall", "Hall sensor", "EX-SENSE", 97, map[string]any{
		"featureFlags":     has("temperature", "humidity", "light", "motion", "open", "tamper", "smoke", "waterLeak"),
		"stats":            map[string]any{"light": reads(68), "humidity": reads(41), "temperature": reads(21.17)},
		"isMotionDetected": false, "motionDetectedAt": 1775030400000, "motionSettings": map[string]any{"isEnabled": true, "sensitivity": 80},
	})
	sensor("s-door", "Back door sensor", "EX-ENTRY", 93, map[string]any{
		"featureFlags": has("open", "tamper"), "mountType": "door", "isOpened": true, "openStatusChangedAt": 1775028600250,
		"tamperingDetectedAt": 1775028600000,
	})
	sensor("s-glass", "Glass sensor", "EX-GLASS", 53, map[string]any{
		"featureFlags": has("motion", "tamper"), "alarmTriggeredAt": 1775025000000,
		"glassBreakSettings": map[string]any{"isEnabled": true, "sensitivity": 34},
	})
	sensor("s-cellar", "Cellar sensor", "EX-SENSE", 12, map[string]any{
		"featureFlags": has("waterLeak"), "mountType": "leak", "alarmSettings": map[string]any{"isEnabled": true}, "state": "DISCONNECTED",
	})
	add("cameras", "c-porch", "Porch doorbell", "EX Doorbell", map[string]any{
		"isMicEnabled": true, "micVolume": 100, "hdrType": "auto", "videoMode": "default", "ledSettings": map[string]any{"isEnabled": true},
		"lcdMessage":   map[string]any{"type": "CUSTOM_MESSAGE", "text": "Back soon", "resetAt": nil},
		"featureFlags": map[string]any{"hasMic": true, "hasHdr": true, "hasLedStatus": true, "videoModes": []any{"default", "slowShutter"}},
	})
	add("cameras", "c-yard", "Yard camera", "EX Bullet", map[string]any{
		"isMicEnabled": false, "micVolume": 0, "hdrType": "auto", "videoMode": "default", "ledSettings": map[string]any{"isEnabled": true},
		"featureFlags": map[string]any{"hasMic": false, "hasHdr": false, "hasLedStatus": false, "videoModes": []any{"default"}},
	})
	add("lights", "l-yard", "Yard light", "EX FloodLight", map[string]any{
		"isLightOn": true, "isDark": true, "isPirMotionDetected": true, "lastMotion": 1775030400000,
		"lightModeSettings":   map[string]any{"mode": "motion", "enableAt": "dark"},
		"lightDeviceSettings": map[string]any{"isIndicatorEnabled": false, "pirDuration": 15000, "pirSensitivity": 80, "ledLevel": 3},
	})
	ring := func(camera string) map[string]any {
		return map[string]any{"cameraId": camera, "volume": 100, "ringtoneId": "r-1", "repeatTimes": 2}
	}
	add("chimes", "ch-hall", "Hall chime", "EX Chime", map[string]any{"ringSettings": []any{ring("c-porch"), ring("c-other")}})
	add("sirens", "si-roof", "Roof siren", "EX Siren", map[string]any{"volume": 60, "sirenStatus": map[string]any{"isActive": false}})
	output := func(id int, name, sort any, state string) map[string]any {
		return map[string]any{"id": id, "name": name, "type": sort, "state": state}
	}
	add("relays", "r-shed", "Shed relay", "EX Relay", map[string]any{
		"outputs": []any{
			output(0, "Pump", "custom", "off"), output(1, nil, "custom", "on"), output(2, "Main gate", "gate", "off"),
			// What it is nobody told Protect, and it is a word of a later version.
			output(3, "Garage", nil, "off"), output(4, "Side door", "doorLock", "off"),
		},
		"inputs": []any{map[string]any{"id": 0, "name": "Float", "state": "on"}},
	})
	hub := map[string]any{"mac": "MAC-hub"}
	add("bridges", "b-hub", "Alarm hub", "EX Hub", hub)
	add("alarm-hubs", "a-hub", "Alarm hub", "EX Hub", hub)

	f.Server = httptest.NewUnstartedServer(http.HandlerFunc(f.answer))
	f.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}}
	f.StartTLS()
	t.Cleanup(f.Close)
	return f
}

func (f *unifiConsole) answer(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	refuse := func(status int, why string) {
		w.WriteHeader(status)
		writeJSON(w, map[string]any{"error": why})
	}
	second := time.Now().Add(-time.Second)
	f.asked = append(slices.DeleteFunc(f.asked, second.After), time.Now())
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/proxy/protect/integration/v1/"), "/")
	switch {
	case len(f.asked) > 10:
		refuse(http.StatusTooManyRequests, "Too Many Requests")
		return
	case r.Header.Get("X-API-KEY") != f.key:
		refuse(http.StatusUnauthorized, "Unauthorized")
		return
	case f.without:
		refuse(http.StatusNotFound, "Not Found")
		return
	case r.Method == http.MethodGet && r.URL.Path == "/proxy/protect/integration/v1/meta/info":
		writeJSON(w, map[string]any{"applicationVersion": "0.0.0"})
		return
	case r.Method == http.MethodGet && len(parts) == 1 && f.lists[parts[0]] != nil:
		writeJSON(w, f.lists[parts[0]])
		return
	}
	var body map[string]any
	device := f.device(parts)
	if device == nil || json.NewDecoder(r.Body).Decode(&body) != nil {
		refuse(http.StatusNotFound, "Not Found")
		return
	}
	said, _ := json.Marshal(body)
	f.sent = append(f.sent, fmt.Sprintf("%s %s %s", r.Method, strings.Join(parts, "/"), said))
	switch {
	case r.Method == http.MethodPatch && len(parts) == 2:
		merge(device, body)
		if on, ok := body["isLightForceEnabled"].(bool); ok {
			// The answer comes before the lamp does.
			defer func() { device["isLightOn"] = on }()
		}
		writeJSON(w, device)
	case r.Method == http.MethodPost && len(parts) == 5 && parts[4] == "activate":
		for _, output := range device["outputs"].([]any) {
			if output := output.(map[string]any); fmt.Sprint(output["id"]) == parts[3] {
				output["state"] = body["state"]
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		refuse(http.StatusNotFound, "Not Found")
	}
}

// device is what a path of Protect's names, nil for none.
func (f *unifiConsole) device(parts []string) map[string]any {
	if len(parts) < 2 {
		return nil
	}
	for _, device := range f.lists[parts[0]] {
		if device["id"] == parts[1] {
			return device
		}
	}
	return nil
}

// merge writes a change into what is held, an object inside it key by key.
func merge(held, change map[string]any) {
	for name, value := range change {
		inner, ok := value.(map[string]any)
		if within, both := held[name].(map[string]any); ok && both {
			merge(within, inner)
		} else {
			held[name] = value
		}
	}
}

func (f *unifiConsole) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *unifiConsole) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.sent)
	slices.Sort(want)
	if !slices.Equal(f.sent, want) {
		t.Fatalf("the console was sent %q, want %q", f.sent, want)
	}
	f.sent = nil
}

const unifiRead = "Read 4 sensors, 2 cameras, 1 light, 1 chime, 1 siren, 1 relay, 1 bridge and 1 alarm hub."

// unifiHome is a repository with one UniFi console that was read.
func unifiHome(t *testing.T, access string) (*smartHouse, *unifiConsole, string) {
	t.Helper()
	h, f := newSmartHouse(t, unifiPackage), newUnifiConsole(t)
	account := h.put(unifiAccountKind, "", map[string]any{"address": f.URL, "apiKey": " " + f.key + "\n", "access": access}).ID
	healthDrain(t, h.ds)
	h.accountSays(unifiAccountKind, account, "ok", unifiRead)
	return h, f, account
}

// TestUnifiConnects: an account speaks to the console it met first, and says what to
// do when the console will not answer it.
func TestUnifiConnects(t *testing.T) {
	h, f, account := unifiHome(t, "read")
	held := mustGet(t, h.ds, unifiAccountKind, account).Properties
	if held["apiKey"] != engine.Redacted || len(fmt.Sprint(held["certificate"])) != 64 {
		t.Fatalf("the account holds %v and %v", held["apiKey"], held["certificate"])
	}
	rows := h.versions(unifiDeviceKind)
	for _, trouble := range []struct {
		change func()
		says   string
	}{
		{func() { f.key = "another" }, "The UniFi console does not accept the API key. Make another under Settings, Control Plane, Integrations"},
		{func() { f.key, f.without = "unifi-key-1", true }, "UniFi Protect does not answer on this console."},
	} {
		f.edit(trouble.change)
		h.syncNow(unifiAccountKind, account)
		h.accountSays(unifiAccountKind, account, "erroring", trouble.says)
	}
	f.edit(func() { f.without = false })
	other := newUnifiConsole(t)
	h.patch(unifiAccountKind, account, map[string]any{"address": other.URL})
	h.accountSays(unifiAccountKind, account, "erroring", "What answers there is not the UniFi console this account was connected to")
	if len(other.asked) != 0 {
		t.Fatalf("a console with another certificate was asked %d times", len(other.asked))
	}
	h.patch(unifiAccountKind, account, map[string]any{"address": f.URL})
	h.accountSays(unifiAccountKind, account, "ok", unifiRead)
	if after := h.versions(unifiDeviceKind); !maps.Equal(rows, after) {
		t.Fatalf("what went wrong left the rows at %v, want %v", after, rows)
	}

	// The console it met first is the one it knows, though that had no Protect to read.
	f.edit(func() { f.without = true })
	account = h.put(unifiAccountKind, "", map[string]any{"address": f.URL, "apiKey": f.key}).ID
	healthDrain(t, h.ds)
	h.accountSays(unifiAccountKind, account, "erroring", "UniFi Protect does not answer on this console.")
	h.patch(unifiAccountKind, account, map[string]any{"address": other.URL})
	h.accountSays(unifiAccountKind, account, "erroring", "What answers there is not the UniFi console this account was connected to")
	if len(other.asked) != 0 {
		t.Fatal("the API key went to a console with another certificate")
	}
}

// TestUnifiReadsAHome: each sort of device is one of the smart home's, says what only
// it has, and is in the room its name says.
func TestUnifiReadsAHome(t *testing.T) {
	h, f, account := unifiHome(t, "read")
	word := func(key, name, value string, choices ...any) map[string]any {
		return map[string]any{"key": key, "name": name, "value": value, "choices": choices}
	}
	says := func(key, name, value string) map[string]any {
		return map[string]any{"key": key, "name": name, "value": value}
	}
	level := func(key, name, value, unit string) map[string]any {
		return map[string]any{"key": key, "name": name, "value": value, "unit": unit}
	}
	hall := h.put(roomKind, "", map[string]any{"name": "Hall"}).ID
	healthDrain(t, h.ds)
	for name, want := range map[string]map[string]any{
		"Hall sensor": {
			"category": "sensor", "online": true, "battery": 97, "humidity": 41, "motion": false, "open": nil, "leak": nil, "smoke": nil,
			"temperature": map[string]any{"unit": "Cel", "value": "21.17"}, "illuminance": map[string]any{"unit": "lx", "value": "68"},
			"room": roomKind + "/" + hall, "manufacturer": "Ubiquiti", "model": "EX-SENSE", "account": unifiAccountKind + "/" + account,
			"event": nil,
			"details": []any{
				says("tampered", "Tampered with", "no"), word("motionDetection", "Watches for motion", "on", "off", "on"),
				level("motionSensitivity", "Motion sensitivity", "80", "%"),
			},
		},
		"Back door sensor": {
			"category": "sensor", "open": true, "motion": nil, "temperature": nil, "battery": 93, "room": nil,
			"details": []any{says("tampered", "Tampered with", "yes")},
		},
		"Glass sensor": {
			"motion": nil, "event": "glass break", "eventAt": "2026-04-01T06:30:00Z",
			"details": []any{
				says("glassBreak", "Glass breaking", "no"), says("tampered", "Tampered with", "no"),
				word("motionDetection", "Watches for motion", "off", "off", "on"), level("glassBreakSensitivity", "Glass break sensitivity", "34", "%"),
			},
		},
		"Cellar sensor": {"online": false, "leak": false, "smoke": false, "battery": 12, "details": nil},
		"Porch doorbell": {"category": "camera", "online": true, "controls": nil, "details": []any{
			says("microphone", "Microphone on", "yes"), level("microphoneVolume", "Microphone level", "100", "%"),
			word("statusLight", "Status light", "on", "off", "on"), word("hdr", "HDR", "auto", "auto", "on", "off"),
			word("videoMode", "Video mode", "default", "default", "slow shutter"), says("message", "Message on its screen", "Back soon"),
		}},
		"Yard camera": {"category": "camera", "details": []any{word("videoMode", "Video mode", "default", "default")}},
		"Yard light": {"category": "light", "on": true, "brightness": 50, "motion": true, "details": []any{
			says("dark", "Dark outside", "yes"), word("comesOn", "Comes on by itself", "motion", "always", "motion", "off"),
			word("comesOnWhen", "May come on by itself", "in the dark", "at any time", "in the dark"),
			level("motionSensitivity", "Motion sensitivity", "80", "%"), level("staysOn", "Stays on after motion", "15", "s"),
			word("statusLight", "Status light", "off", "off", "on"),
		}},
		"Hall chime":           {"category": "other", "room": roomKind + "/" + hall, "details": []any{level("volume", "Volume", "100", "%"), level("rings", "Rings", "2", "times")}},
		"Roof siren":           {"category": "other", "on": false, "details": []any{level("volume", "Volume", "60", "%")}},
		"Shed relay Pump":      {"category": "switch", "on": false, "part": "0", "details": []any{says("input0", "Float", "yes")}},
		"Shed relay 1":         {"category": "switch", "on": true, "part": "1"},
		"Shed relay Main gate": {"category": "door", "on": false, "part": "2"},
		"Shed relay Garage":    {"category": "other", "on": false, "part": "3"},
		"Alarm hub":            {"category": "hub", "online": true},
	} {
		h.says(h.device(name), want)
	}
	if n := countLive(t, h.ds, deviceKind); n != 15 {
		t.Fatalf("there are %d devices, want 15", n)
	}
	for name, want := range map[string]string{"Hall sensor": "motion 2026-04-01T08:00:00Z", "Back door sensor": "open 2026-04-01T07:30:00.25Z"} {
		reading, at, _ := strings.Cut(want, " ")
		if since, _ := h.device(name).Properties["since"].(map[string]any); since[reading] != at {
			t.Errorf("%s turned at %v by its own clock, want %s", name, since, want)
		}
	}

	// The same again, or hardly another thing, writes nothing. A list this version
	// does not have, or that is not all, takes nothing away.
	all := []string{deviceKind, unifiDeviceKind}
	before := h.versions(all...)
	stats := f.device([]string{"sensors", "s-hall"})["stats"].(map[string]any)
	f.edit(func() {
		stats["temperature"].(map[string]any)["value"] = 21.3
		stats["light"].(map[string]any)["value"] = 72
		delete(f.lists, "lights")
	})
	h.syncNow(unifiAccountKind, account)
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("the same home read again wrote %v, was %v", after, before)
	}
	f.edit(func() {
		stats["temperature"].(map[string]any)["value"] = 22
		f.lists["lights"], f.lists["sirens"] = []map[string]any{}, nil
		f.device([]string{"sensors", "s-door"})["name"] = "Porch sensor"
	})
	h.syncNow(unifiAccountKind, account)
	h.says(h.device("Hall sensor"), map[string]any{"temperature": map[string]any{"unit": "Cel", "value": "22"}})
	h.device("Porch sensor")
	if n := countLive(t, h.ds, deviceKind); n != 13 {
		t.Fatalf("without its light and its siren there are %d devices, want 13", n)
	}
	h.disconnect(unifiAccountKind, account)
	if n := countLive(t, h.ds, deviceKind) + countLive(t, h.ds, unifiDeviceKind); n != 0 {
		t.Errorf("without the account there are %d devices", n)
	}
}

// TestUnifiReadsAnOlderProtect: a version that says neither a device's mac nor which senses
// a sensor has is read as far as it goes.
func TestUnifiReadsAnOlderProtect(t *testing.T) {
	h, f, account := unifiHome(t, "read")
	f.edit(func() {
		for _, list := range f.lists {
			for _, device := range list {
				delete(device, "mac")
			}
		}
		for _, one := range f.lists["sensors"] {
			delete(one, "featureFlags")
		}
		maps.Copy(f.device([]string{"sensors", "s-hall"}), map[string]any{"isMotionDetected": true, "motionDetectedAt": 1775031400000})
	})
	h.syncNow(unifiAccountKind, account)
	h.accountSays(unifiAccountKind, account, "ok", unifiRead)
	// Without a mac nothing says that the alarm hub is the bridge of that name.
	if n := countLive(t, h.ds, deviceKind); n != 16 {
		t.Fatalf("there are %d devices, want 16", n)
	}
	h.says(h.device("Hall sensor"), map[string]any{"motion": true, "temperature": map[string]any{"unit": "Cel", "value": "21.17"}})
	h.wantReads("Back door sensor", map[string]string{"Tampered with": "yes", "Watches for motion": "off"})
}

// TestUnifiIsSetFromTheSmartHome: a device is sent what is asked of it and no more,
// and what holds a gate or raises an alarm is sent nothing.
func TestUnifiIsSetFromTheSmartHome(t *testing.T) {
	h, f, account := unifiHome(t, "control")
	h.says(h.device("Yard light"), map[string]any{"controls": "[on brightness other]"})
	h.says(h.device("Hall chime"), map[string]any{"controls": "[other]"})
	set := func(args map[string]any, sent ...string) {
		t.Helper()
		h.settled(h.do("controldevices", args), "done", "")
		f.wantSent(t, sent...)
	}
	on := func(device string, settings map[string]any) map[string]any {
		return map[string]any{"devices": []any{device}, "settings": settings}
	}
	set(map[string]any{"devices": []any{"Yard light"}, "on": false}, `PATCH lights/l-yard {"isLightForceEnabled":false}`)
	h.says(h.device("Yard light"), map[string]any{"on": false, "brightness": 50})
	set(map[string]any{"devices": []any{"Yard light"}, "brightness": 100}, `PATCH lights/l-yard {"isLightForceEnabled":true,"lightDeviceSettings":{"ledLevel":6}}`)
	set(on("Yard light", map[string]any{"Comes on by itself": "always", "comesOnWhen": "at any time", "staysOn": 60}),
		`PATCH lights/l-yard {"lightDeviceSettings":{"pirDuration":60000},"lightModeSettings":{"enableAt":"fulltime","mode":"always"}}`)
	set(on("Porch doorbell", map[string]any{"video mode": "slow shutter", "hdr": "off", "Status light": false, "message": "Ring twice", "microphoneVolume": 40}),
		`PATCH cameras/c-porch {"hdrType":"off","lcdMessage":{"resetAt":null,"text":"Ring twice","type":"CUSTOM_MESSAGE"},"ledSettings":{"isEnabled":false},"micVolume":40,"videoMode":"slowShutter"}`)
	set(on("Hall chime", map[string]any{"volume": 30}),
		`PATCH chimes/ch-hall {"ringSettings":[{"cameraId":"c-porch","repeatTimes":2,"ringtoneId":"r-1","volume":30},{"cameraId":"c-other","repeatTimes":2,"ringtoneId":"r-1","volume":30}]}`)
	set(on("Glass sensor", map[string]any{"glassBreakSensitivity": 60, "motionDetection": "on"}),
		`PATCH sensors/s-glass {"glassBreakSettings":{"sensitivity":60},"motionSettings":{"isEnabled":true}}`)
	h.says(h.device("Glass sensor"), map[string]any{"motion": false})
	set(map[string]any{"devices": []any{"Shed relay Pump", "Shed relay 1"}, "on": true},
		`POST relays/r-shed/outputs/0/activate {"state":"on"}`, `POST relays/r-shed/outputs/1/activate {"state":"on"}`)
	h.says(h.device("Shed relay Pump"), map[string]any{"on": true})
	for _, guarded := range []string{
		"Shed relay Main gate", "Shed relay Garage", "Shed relay Side door", "Roof siren", "Back door sensor",
	} {
		h.wantRefusal("controldevices", map[string]any{"devices": []any{guarded}, "on": true}, "it takes no settings. It only reports")
	}

	// What was written for the devices is what the console says next.
	before := h.versions(deviceKind, unifiDeviceKind)
	h.syncNow(unifiAccountKind, account)
	if after := h.versions(deviceKind, unifiDeviceKind); !maps.Equal(before, after) {
		t.Fatalf("a read after the commands wrote %v, was %v", after, before)
	}
	f.edit(func() { f.lists["chimes"], f.lists["relays"] = nil, nil })
	h.settled(h.do("controldevices", on("Hall chime", map[string]any{"volume": 10})), "failed", "Hall chime: UniFi Protect no longer has it.")
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Shed relay Pump"}, "on": false}),
		"failed", "Shed relay Pump: UniFi Protect no longer has it.")
	h.says(h.device("Shed relay Pump"), map[string]any{"on": true})
}
