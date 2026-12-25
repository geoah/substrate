package providertest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	switchbotPackage = providersAuthority + "/switchbot"

	switchbotConfigKind  = switchbotPackage + "/config"
	switchbotAccountKind = switchbotPackage + "/account"
	switchbotDeviceKind  = switchbotPackage + "/device"
	switchbotSceneKind   = switchbotPackage + "/scene"

	switchbotSecret = "example-secret"
)

// switchbotCloud is a loopback SwitchBot, which answers a request only when it
// is signed as SwitchBot's documentation says, and does to its devices what a
// command asks. Every name and id in it is made up.
type switchbotCloud struct {
	*httptest.Server
	mu      sync.Mutex
	devices []map[string]any
	remotes []map[string]any
	scenes  []map[string]any
	status  map[string]map[string]any
	// code is the statusCode a device answers with instead of doing as asked, a
	// 503 being no answer at all, and down answers everything with that.
	code map[string]int
	down bool
	sent []string
}

func newSwitchbotCloud(t *testing.T) *switchbotCloud {
	t.Helper()
	thing := func(id, name, kind string) map[string]any {
		return map[string]any{
			"deviceId": id, "deviceName": name, "deviceType": kind,
			"enableCloudService": true, "hubDeviceId": "H1",
		}
	}
	f := &switchbotCloud{
		devices: []map[string]any{
			thing("H1", "Hub", "Hub Mini"), thing("C1", "Curtain", "Curtain3"), thing("C2", "Curtain right", "Curtain3"),
			thing("T1", "Kitchen blind", "Blind Tilt"), thing("P1", "Desk lamp", "Plug Mini (EU)"),
			thing("B1", "Bulb", "Color Bulb"), thing("R1", "Hall", "Relay Switch 2PM"),
			thing("M1", "Thermometer", "MeterPlus"), thing("D1", "Front door", "Contact Sensor"),
			thing("L1", "Door lock", "Smart Lock Pro"),
		},
		remotes: []map[string]any{{"deviceId": "I1", "deviceName": "Television", "remoteType": "TV", "hubDeviceId": "H1"}},
		scenes:  []map[string]any{{"sceneId": "S1", "sceneName": "Good night"}},
		status: map[string]map[string]any{
			"C1": {"slidePosition": 100, "battery": 80, "calibrate": true, "moving": false},
			"C2": {"slidePosition": 100, "battery": 81},
			"T1": {"slidePosition": 50, "direction": "up", "battery": 70},
			"P1": {"power": "on", "voltage": 236.4, "weight": 12.4, "electricCurrent": 53.1},
			"B1": {"power": "off", "brightness": 40, "color": "255:136:0", "colorTemperature": 2700},
			"R1": {"switch1Status": 1, "switch2Status": 0, "switch1Power": 8.4, "switch2Power": 0, "online": true},
			"M1": {"temperature": 21.5, "humidity": 48, "battery": 90},
			"D1": {"openState": "open", "moveDetected": false, "brightness": "dim", "battery": 60},
			"L1": {"lockState": "locked", "doorState": "closed", "battery": 55},
		},
		code: map[string]int{},
	}
	f.devices[0]["enableCloudService"] = false
	f.devices[1]["group"], f.devices[1]["master"] = true, true
	f.devices[2]["group"], f.devices[2]["master"] = true, false
	f.Server = httptest.NewServer(http.HandlerFunc(f.answer))
	t.Cleanup(f.Close)
	return f
}

// signed is the check SwitchBot's documentation gives: the secret signs the
// token, the time in milliseconds and the nonce.
func (f *switchbotCloud) signed(r *http.Request) bool {
	token, moment, nonce := r.Header.Get("Authorization"), r.Header.Get("t"), r.Header.Get("nonce")
	mac := hmac.New(sha256.New, []byte(switchbotSecret))
	mac.Write([]byte(token + moment + nonce))
	millis, err := strconv.ParseInt(moment, 10, 64)
	return err == nil && token == fakeToken && nonce != "" &&
		time.Since(time.UnixMilli(millis)).Abs() < time.Minute &&
		r.Header.Get("sign") == base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (f *switchbotCloud) answer(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1.1/"), "/")
	switch {
	case f.down, len(parts) > 1 && f.code[parts[1]] == http.StatusServiceUnavailable:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case !f.signed(r):
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]any{"message": "Unauthorized"})
		return
	}
	say := func(code int, body any) {
		writeJSON(w, map[string]any{"statusCode": code, "message": "said", "body": body})
	}
	switch request := r.Method + " " + parts[0]; {
	case request == "GET devices" && len(parts) == 1:
		body := map[string]any{"infraredRemoteList": f.remotes}
		if f.devices != nil {
			body["deviceList"] = f.devices
		}
		say(100, body)
	case request == "GET devices" && f.code[parts[1]] != 0:
		say(f.code[parts[1]], map[string]any{})
	case request == "GET devices":
		status := maps.Clone(f.status[parts[1]])
		status["deviceId"], status["hubDeviceId"] = parts[1], "H1"
		say(100, status)
	case request == "GET scenes":
		say(100, f.scenes)
	case request == "POST scenes":
		f.sent = append(f.sent, "scene "+parts[1])
		f.status["B1"]["power"] = "off"
		f.status["P1"]["power"] = "off"
		say(100, map[string]any{})
	case request == "POST devices":
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["commandType"] != "command" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if code := f.code[parts[1]]; code != 0 {
			say(code, map[string]any{})
			return
		}
		f.sent = append(f.sent, fmt.Sprintf("%s %v %v", parts[1], body["command"], body["parameter"]))
		f.obey(parts[1], fmt.Sprint(body["command"]), body["parameter"])
		say(100, map[string]any{})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// obey moves a device the way a command does, so what the provider wrote for
// it can be held to what the next read says.
func (f *switchbotCloud) obey(id, command string, asked any) {
	status, parameter := f.status[id], fmt.Sprint(asked)
	switch command {
	case "turnOn", "turnOff":
		if _, relay := status["switch1Status"]; relay {
			status["switch"+parameter+"Status"] = map[string]int{"turnOn": 1, "turnOff": 0}[command]
		} else if status != nil {
			status["power"] = strings.ToLower(strings.TrimPrefix(command, "turn"))
		}
	case "setBrightness":
		status["brightness"], _ = strconv.Atoi(parameter)
	case "setColorTemperature":
		status["colorTemperature"], _ = strconv.Atoi(parameter)
	case "setColor":
		status["color"] = parameter
	case "setMode":
		status["mode"] = asked
		if several, ok := asked.(map[string]any); ok {
			status["mode"] = several["mode"]
		}
	case "setChildLock":
		status["childLock"], _ = strconv.Atoi(parameter)
	case "setNightLightMode":
		status["nightStatus"] = parameter
	case "setOscillation":
		status["oscillation"] = parameter
	case "setManualModeTemperature":
		// It says nothing of what it is set to.
	case "setPosition":
		if way, at, tilts := strings.Cut(parameter, ";"); tilts {
			percent, _ := strconv.Atoi(at)
			status["slidePosition"] = map[string]int{"up": 100 - percent/2, "down": percent / 2}[way]
		} else {
			status["slidePosition"], _ = strconv.Atoi(parameter[strings.LastIndex(parameter, ",")+1:])
		}
	}
}

// edit changes what SwitchBot answers from the next request on.
func (f *switchbotCloud) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// wantSent holds the commands SwitchBot was sent since the last look to these,
// whatever their order.
func (f *switchbotCloud) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.sent)
	slices.Sort(want)
	if !slices.Equal(f.sent, want) {
		t.Fatalf("SwitchBot was sent %q, want %q", f.sent, want)
	}
	f.sent = nil
}

// switchbotHome is a repository with one connected SwitchBot account, read
// once.
func switchbotHome(t *testing.T, access string) (*smartHouse, *switchbotCloud, string) {
	t.Helper()
	h := newSmartHouse(t, switchbotPackage)
	f := newSwitchbotCloud(t)
	h.put(switchbotConfigKind, "default", map[string]any{
		"token": fakeToken, "secret": switchbotSecret, "apiBase": f.URL,
	})
	account := h.put(switchbotAccountKind, "", map[string]any{"access": access}).ID
	healthDrain(t, h.ds)
	if got := mustGet(t, h.ds, switchbotAccountKind, account).Properties; got["syncState"] != "ok" {
		t.Fatalf("the account's first read ended %v: %v", got["syncState"], got["syncMessage"])
	}
	return h, f, account
}

// TestSwitchbotReadsAHome: what each device is and how it stands, that a
// second read writes nothing, and that what is gone at SwitchBot goes here.
func TestSwitchbotReadsAHome(t *testing.T) {
	h, f, account := switchbotHome(t, "read")
	owner := switchbotAccountKind + "/" + account
	for name, want := range map[string]map[string]any{
		"Curtain":       {"category": "blind", "position": 0, "battery": 80, "online": true, "controls": nil, "model": "Curtain3", "manufacturer": "SwitchBot", "account": owner},
		"Kitchen blind": {"category": "blind", "position": 100},
		"Desk lamp":     {"category": "outlet", "on": true, "power": map[string]any{"unit": "W", "value": "12"}},
		"Bulb":          {"category": "light", "on": false, "brightness": 40, "color": "#ff8800", "colorTemperature": 2700},
		"Hall 1":        {"category": "switch", "on": true, "part": "1", "power": map[string]any{"unit": "W", "value": "8"}},
		"Hall 2":        {"category": "switch", "on": false, "part": "2"},
		"Thermometer":   {"category": "sensor", "temperature": map[string]any{"unit": "Cel", "value": "21.5"}, "humidity": 48, "on": nil},
		"Front door":    {"category": "sensor", "open": true, "motion": false, "brightness": nil},
		"Door lock":     {"category": "lock", "open": false},
		"Hub":           {"category": "hub", "online": nil},
		"Television":    {"category": "media", "manufacturer": nil, "online": nil, "on": nil},
	} {
		h.says(h.device(name), want)
	}
	// The other curtain of the pair moves with the first and is not a device.
	if got := countLive(t, h.ds, deviceKind); got != 11 {
		t.Fatalf("the home has %d devices, want 11", got)
	}
	h.says(h.named(sceneKind, "Good night"), map[string]any{"account": owner})

	// A row names the hub it is reached through, and the hub's own names none.
	row := func(name string) *substrate.Record {
		t.Helper()
		_, id, _ := strings.Cut(storedRefPath(h.device(name).Properties["providerRecord"]), switchbotDeviceKind+"/")
		return mustGet(t, h.ds, switchbotDeviceKind, id)
	}
	hub := switchbotDeviceKind + "/" + row("Hub").ID
	for name, want := range map[string]any{"Curtain": hub, "Television": hub, "Hub": nil} {
		h.says(row(name), map[string]any{"hub": want})
	}

	before := h.versions(deviceKind, sceneKind, switchbotDeviceKind, switchbotSceneKind)
	h.syncNow(switchbotAccountKind, account)
	if after := h.versions(deviceKind, sceneKind, switchbotDeviceKind, switchbotSceneKind); !maps.Equal(before, after) {
		t.Fatalf("the same home read again wrote %v, was %v", after, before)
	}

	// What the owner calls a device and where it is are theirs, and a device
	// that gives no answer keeps how it stood.
	room := h.put(roomKind, "", map[string]any{"name": "Study"})
	lamp := h.device("Desk lamp").ID
	h.patch(deviceKind, lamp, map[string]any{"name": "Reading lamp", "category": "light", "room": roomKind + "/" + room.ID})
	f.edit(func() {
		f.devices[4]["deviceName"] = "Plug"
		f.status["P1"]["power"] = "off"
		f.code["M1"], f.code["D1"], f.code["B1"] = 171, 190, http.StatusServiceUnavailable
		f.devices = slices.Delete(f.devices, 9, 10)
		f.scenes = []map[string]any{}
		// What says nothing of how a device stands changes nothing: the relay
		// is still two switches.
		f.status["R1"] = map[string]any{}
	})
	h.syncNow(switchbotAccountKind, account)
	h.says(h.device("Reading lamp"), map[string]any{"category": "light", "on": false, "room": roomKind + "/" + room.ID})
	h.says(h.device("Thermometer"), map[string]any{"online": false, "humidity": 48})
	h.says(h.device("Front door"), map[string]any{"online": nil, "open": true})
	h.says(h.device("Hall 1"), map[string]any{"on": true, "online": true})
	h.says(h.device("Bulb"), map[string]any{"online": true, "brightness": 40})
	h.says(mustGet(t, h.ds, switchbotAccountKind, account), map[string]any{
		"syncState": "ok", "syncMessage": "Read 10 devices and 0 scenes. No answer for Bulb, so what was last known is kept.",
	})
	if countLive(t, h.ds, deviceKind) != 10 || countLive(t, h.ds, sceneKind) != 0 {
		t.Fatal("the lock or the scene that is gone at SwitchBot is still here")
	}

	// SwitchBot reads nothing of a device whose cloud service is off. The
	// account names some, and how many more there are.
	f.edit(func() {
		for _, d := range f.devices[1:7] {
			d["enableCloudService"] = false
		}
	})
	h.syncNow(switchbotAccountKind, account)
	h.says(mustGet(t, h.ds, switchbotAccountKind, account), map[string]any{
		"syncState": "ok", "syncMessage": "Read 10 devices and 0 scenes. Turn on Cloud Services in the SwitchBot app for " +
			"Curtain, Curtain right, Kitchen blind, Plug, Bulb and 1 more, to see how they stand.",
	})
	f.edit(func() { f.devices = nil })
	h.syncNow(switchbotAccountKind, account)
	if got := countLive(t, h.ds, deviceKind); got != 10 {
		t.Fatalf("an answer without a list of devices left %d of the 10", got)
	}
}

// TestSwitchbotIsSetFromTheSmartHome: a tool call becomes a command, the
// provider carries it out, and the device follows without another read.
func TestSwitchbotIsSetFromTheSmartHome(t *testing.T) {
	h, f, account := switchbotHome(t, "read")
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Desk lamp"}, "on": false},
		"set Access to Read and control on "+switchbotAccountKind+"/"+account)

	// Access is what every device shows it takes, so changing it reads again.
	h.patch(switchbotAccountKind, account, map[string]any{"access": "control"})
	h.says(h.device("Bulb"), map[string]any{"controls": "[on brightness colortemperature color]"})
	h.says(h.device("Curtain"), map[string]any{"controls": "[position]"})
	h.says(h.device("Door lock"), map[string]any{"controls": nil})
	h.says(h.device("Thermometer"), map[string]any{"controls": nil})

	h.settled(h.do("controldevices", map[string]any{"devices": []any{"desk lamp", "Hall 2"}, "on": true}), "done", "")
	f.wantSent(t, "P1 turnOn default", "R1 turnOn 2")
	h.says(h.device("Hall 2"), map[string]any{"on": true})
	h.says(h.device("Hall 1"), map[string]any{"on": true})

	h.settled(h.do("controldevices", map[string]any{"category": "blind", "position": 60}), "done", "")
	f.wantSent(t, "C1 setPosition 0,ff,40", "T1 setPosition up;60")
	h.says(h.device("Curtain"), map[string]any{"position": 60})
	h.says(h.device("Kitchen blind"), map[string]any{"position": 60})

	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Bulb"}, "color": "0000FF", "brightness": 20}), "done", "")
	f.wantSent(t, "B1 turnOn default", "B1 setBrightness 20", "B1 setColor 0:0:255")
	h.says(h.device("Bulb"), map[string]any{"on": true, "brightness": 20, "color": "#0000ff"})

	// Two things asked of one lamp in one breath are both set.
	red := h.ask("controldevices", map[string]any{"devices": []any{"Bulb"}, "color": "#ff0000"})
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Bulb"}, "brightness": 35}), "done", "")
	h.settled(red, "done", "")
	f.wantSent(t, "B1 turnOn default", "B1 setColor 255:0:0", "B1 turnOn default", "B1 setBrightness 35")
	h.says(h.device("Bulb"), map[string]any{"on": true, "brightness": 35, "color": "#ff0000"})

	// What was written for each is what SwitchBot says of it.
	before := h.versions(deviceKind, switchbotDeviceKind)
	h.syncNow(switchbotAccountKind, account)
	if after := h.versions(deviceKind, switchbotDeviceKind); !maps.Equal(before, after) {
		t.Fatalf("a read after the commands wrote %v, was %v", after, before)
	}

	// One that cannot be reached is named, and the others are still set.
	f.edit(func() { f.code["B1"] = 161 })
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Bulb", "Desk lamp"}, "on": false}),
		"done", "Bulb: SwitchBot cannot reach it.")
	f.wantSent(t, "P1 turnOff default")
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Bulb"}, "on": false}),
		"failed", "Bulb: SwitchBot cannot reach it.")

	// SwitchBot does not say what a scene did, so it is read afterwards.
	f.edit(func() { f.code["B1"] = 0 })
	h.settled(h.do("runscene", map[string]any{"scene": "good night"}), "done", "")
	f.wantSent(t, "scene S1")
	h.says(h.device("Bulb"), map[string]any{"on": false})
}

// TestSwitchbotSaysTheRest: what a device says that few others do is among its
// details, one of them is set by its name, and a reading that hardly moves
// writes nothing.
func TestSwitchbotSaysTheRest(t *testing.T) {
	h, f, account := switchbotHome(t, "control")
	f.edit(func() {
		for id, kind := range map[string]string{
			"A1": "Air Purifier PM2.5", "F1": "Circulator Fan", "V1": "Smart Radiator Thermostat", "W1": "Water Detector",
			"G1": "MeterPro(CO2)", "K1": "Robot Vacuum Cleaner S9",
		} {
			f.devices = append(f.devices, map[string]any{"deviceId": id, "deviceName": kind, "deviceType": kind, "hubDeviceId": "H1"})
		}
		maps.Copy(f.status, map[string]map[string]any{
			"A1": {"power": "on", "mode": 2, "childLock": 0, "filterElement": map[string]any{"effectiveUsageHours": 240, "usedHours": 20}},
			"F1": {"power": "on", "mode": "natural", "fanSpeed": 30, "oscillation": "off", "nightStatus": "1", "chargingStatus": "charging"},
			"V1": {"temperature": 19.5, "mode": 1, "battery": 80}, "W1": {"status": 1, "battery": 90},
			"G1": {"temperature": 21.5, "humidity": 48, "CO2": 640, "battery": 90},
			"K1": {"workingStatus": "Charging", "aNewWord": 7, "aList": []any{1}, "onlineStatus": "online"},
		})
	})
	h.syncNow(switchbotAccountKind, account)
	choice := func(name, label, value string, choices ...any) map[string]any {
		return map[string]any{"key": name, "name": label, "value": value, "choices": choices, "settable": true}
	}
	mode := []any{"normal", "automatic", "sleep", "pet"}
	filter := map[string]any{"key": "filterLife", "name": "Filter left", "value": "92", "unit": "%"}
	for name, want := range map[string]map[string]any{
		"Air Purifier PM2.5": {
			"controls": "[on fanspeed other]",
			"details":  []any{choice("childLock", "Child lock", "off", "off", "on"), filter, choice("mode", "Mode", "automatic", mode...)},
		},
		"Circulator Fan": {"fanSpeed": 30, "details": []any{
			map[string]any{"key": "chargingStatus", "name": "Charging", "value": "charging"},
			choice("mode", "Mode", "natural", "direct", "natural", "sleep", "baby"),
			choice("nightStatus", "Night light", "bright", "off", "bright", "dim"),
			choice("oscillation", "Swings sideways", "off", "off", "on"),
		}},
		"Smart Radiator Thermostat": {"temperature": map[string]any{"unit": "Cel", "value": "19.5"}, "details": []any{
			choice("mode", "Mode", "manual", "schedule", "manual", "off", "energy saving", "comfort", "quick heating"),
			map[string]any{"key": "targetTemperature", "name": "Set to", "unit": "°C", "min": 4, "max": 35, "settable": true},
		}},
		"Water Detector": {"leak": true, "details": nil}, "MeterPro(CO2)": {"co2": map[string]any{"unit": "ppm", "value": "640"}},
		"Robot Vacuum Cleaner S9": {"online": true, "details": []any{
			map[string]any{"key": "aNewWord", "name": "A new word", "value": "7"},
			map[string]any{"key": "workingStatus", "name": "Doing", "value": "Charging"},
		}},
		"Front door": {"details": []any{map[string]any{"key": "brightness", "name": "Light around it", "value": "dim"}}},
		"Door lock":  {"controls": nil, "details": []any{map[string]any{"key": "lockState", "name": "Lock", "value": "locked"}}},
	} {
		h.says(h.device(name), want)
	}

	set := func(device string, settings map[string]any, sent ...string) {
		t.Helper()
		h.settled(h.do("controldevices", map[string]any{"devices": []any{device}, "settings": settings}), "done", "")
		f.wantSent(t, sent...)
	}
	set("Air Purifier", map[string]any{"mode": "Sleep", "childLock": true}, "A1 setMode map[mode:3]", "A1 setChildLock 1")
	h.says(h.device("Air Purifier PM2.5"), map[string]any{
		"details": []any{choice("childLock", "Child lock", "on", "off", "on"), filter, choice("mode", "Mode", "sleep", mode...)},
	})
	set("Circulator Fan", map[string]any{"nightStatus": "dim", "oscillation": "on"}, "F1 setNightLightMode 2", "F1 setOscillation on")
	set("Smart Radiator Thermostat", map[string]any{"targetTemperature": 21}, "V1 setManualModeTemperature 21")
	h.wantRefusal("controldevices", map[string]any{"devices": []any{"Door lock"}, "settings": map[string]any{"lockState": "unlocked"}},
		"it takes no settings")

	before := h.versions(deviceKind, switchbotDeviceKind)
	f.edit(func() {
		maps.Copy(f.status["G1"], map[string]any{"temperature": 21.6, "humidity": 49, "CO2": 661})
		f.status["P1"]["weight"] = 13.1
	})
	h.syncNow(switchbotAccountKind, account)
	if after := h.versions(deviceKind, switchbotDeviceKind); !maps.Equal(before, after) {
		t.Fatalf("readings that hardly moved wrote %v, was %v", after, before)
	}
	f.edit(func() { f.status["G1"]["CO2"] = 671 })
	h.syncNow(switchbotAccountKind, account)
	h.says(h.device("MeterPro(CO2)"), map[string]any{"co2": map[string]any{"unit": "ppm", "value": "671"}})
}

// TestSwitchbotCarriesOutLate: a command waits for a service that is down,
// gives way to one asked for later, and is dropped once it is too old.
func TestSwitchbotCarriesOutLate(t *testing.T) {
	h, f, account := switchbotHome(t, "control")
	turn := func(on bool, names ...any) map[string]any {
		h.t.Helper()
		said := h.ask("controldevices", map[string]any{"devices": names, "on": on})
		drainTriggers(t, h.ds)
		return said
	}
	f.edit(func() { f.down = true })
	first := turn(false, "Desk lamp", "Hall 1")
	h.settled(first, "pending", "")
	f.edit(func() { f.down = false })
	second := turn(true, "Desk lamp")
	h.settled(second, "done", "")
	f.wantSent(t, "P1 turnOn default")
	h.retried(first, "done", "Desk lamp was set again before this could reach it.")
	f.wantSent(t, "R1 turnOff 1")
	h.says(h.device("Desk lamp"), map[string]any{"on": true})

	// One that is tried again just as another is asked for runs beside it: it gives way
	// to what is still to be done as well.
	f.edit(func() { f.down = true })
	older := turn(false, "Desk lamp", "Hall 1")
	f.edit(func() { f.down = false })
	newer := h.ask("controldevices", map[string]any{"devices": []any{"Desk lamp"}, "on": true})
	carry := newStepper(t, h.ds, switchbotPackage+"/switchbotcontrol", map[string]any{
		"accounts": []any{map[string]any{"kind": switchbotAccountKind, "id": account, "properties": map[string]any{"access": "control"}}},
		"inputs": map[string]any{"connector": map[string]any{"properties": map[string]any{
			"token": fakeToken, "secret": switchbotSecret, "apiBase": f.URL,
		}}},
	})
	carry.setEnvelope(map[string]any{"change": map[string]any{"kind": commandKind, "id": older["commands"].([]any)[0], "op": "create"}})
	carry.step(nil)
	carry.apply()
	h.settled(older, "done", "Desk lamp was set again before this could reach it.")
	f.wantSent(t, "R1 turnOff 1")
	drainTriggers(t, h.ds)
	h.settled(newer, "done", "")
	f.wantSent(t, "P1 turnOn default")

	f.edit(func() { f.down = true })
	late := turn(false, "Desk lamp")
	id, _ := late["commands"].([]any)[0].(string)
	if _, err := h.ds.Patch(t.Context(), substrate.FunctionActor(vocabulary.SplitKindRef(smarthomePackage+"/controldevices")), commandKind, id,
		substrate.PatchInput{Properties: map[string]any{"expiresAt": ago(time.Second)}}); err != nil {
		t.Fatal(err)
	}
	f.edit(func() { f.down = false })
	h.retried(late, "expired", "SwitchBot could not be asked in time.")
	f.wantSent(t)

	// What a scene of SwitchBot's sets it does not say, so nothing asked for
	// before it is set over it.
	f.edit(func() { f.down = true })
	before := turn(true, "Desk lamp")
	f.edit(func() { f.down = false })
	scene := h.ask("runscene", map[string]any{"scene": "Good night"})
	drainTriggers(t, h.ds)
	h.settled(scene, "done", "")
	h.retried(before, "failed", "A scene was run on this account before this could be set.")
	f.wantSent(t, "scene S1")
	h.says(h.device("Desk lamp"), map[string]any{"on": false})
}

// TestSwitchbotTrustsNoCommand: what the smart home would not have asked for is
// not carried out, whoever wrote the command.
func TestSwitchbotTrustsNoCommand(t *testing.T) {
	h, f, account := switchbotHome(t, "control")
	forge := func(device string, settings map[string]any) map[string]any {
		t.Helper()
		settings["ref"] = deviceKind + "/" + h.device(device).ID
		written := h.put(commandKind, "", map[string]any{
			"account": switchbotAccountKind + "/" + account, "summary": device, "expiresAt": ahead(time.Minute), "devices": []any{settings},
		})
		healthDrain(t, h.ds)
		return map[string]any{"commands": []any{written.ID}}
	}
	h.settled(forge("Door lock", map[string]any{"on": true}), "failed", "Door lock does not take that.")
	h.settled(forge("Curtain", map[string]any{"on": true}), "failed", "Curtain does not take that.")
	f.wantSent(t)
	h.patch(switchbotAccountKind, account, map[string]any{"access": "read"})
	h.settled(forge("Desk lamp", map[string]any{"on": false}), "failed", "This account is only read.")
	f.wantSent(t)
}

// TestSwitchbotReadsBesideACommand: a read that had a lamp's old state in hand
// when a command set it does not write that state over the new one.
func TestSwitchbotReadsBesideACommand(t *testing.T) {
	h, f, account := switchbotHome(t, "control")
	asked, free := make(chan struct{}), make(chan struct{})
	var once sync.Once
	answer := f.Config.Handler
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/L1/status") {
			// The last device answers only after the lamp was set.
			once.Do(func() { close(asked); <-free })
		}
		answer.ServeHTTP(w, r)
	})
	read := make(chan error, 1)
	go func() {
		_, _, err := h.ds.CallFunction(t.Context(), substrate.ActorPerson, switchbotPackage+"/switchbotsync", map[string]any{"account": account})
		read <- err
	}()
	<-asked
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Desk lamp"}, "on": false}), "done", "")
	close(free)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	healthDrain(t, h.ds)
	h.says(h.device("Desk lamp"), map[string]any{"on": false})
	h.syncNow(switchbotAccountKind, account)
	h.says(h.device("Desk lamp"), map[string]any{"on": false})
}

// TestSwitchbotWaitsForTheOwner: a policy on the command kind holds what is
// asked, and one the owner accepts is carried out like any other.
func TestSwitchbotWaitsForTheOwner(t *testing.T) {
	h, f, _ := switchbotHome(t, "control")
	const request = "substrate.reamde.dev/core/recordpatchrequest"
	h.put(vocabulary.KindRecordPatchPolicy, "ask-before-switching", map[string]any{
		"action":   "gate",
		"selector": map[string]any{"kinds": []any{commandKind}, "functions": []any{smarthomePackage + "/controldevices"}},
	})
	said := h.do("controldevices", map[string]any{"devices": []any{"Desk lamp"}, "on": false})
	f.wantSent(t)
	held := listLive(t, h.ds, request)
	if len(held) != 1 || countLive(t, h.ds, commandKind) != 0 {
		t.Fatalf("%d requests wait for the owner and %d commands were made, want one and none", len(held), countLive(t, h.ds, commandKind))
	}
	if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, request, held[0].ID, substrate.PatchInput{
		Properties: map[string]any{"decision": "accepted"}, IfVersion: &held[0].Version,
	}); err != nil {
		t.Fatal(err)
	}
	healthDrain(t, h.ds)
	h.settled(said, "done", "")
	f.wantSent(t, "P1 turnOff default")
}

// TestSwitchbotSaysWhyItCouldNotRead: the account says what is wrong in words,
// and keeps the rows it has.
func TestSwitchbotSaysWhyItCouldNotRead(t *testing.T) {
	h, f, account := switchbotHome(t, "read")
	rows := countLive(t, h.ds, switchbotDeviceKind)
	h.put(switchbotConfigKind, "default", map[string]any{"token": fakeToken, "secret": "another", "apiBase": f.URL})
	h.syncNow(switchbotAccountKind, account)
	got := mustGet(t, h.ds, switchbotAccountKind, account).Properties
	if got["syncState"] != "erroring" || !strings.Contains(fmt.Sprint(got["syncError"]), "refused the token and the secret key") {
		t.Fatalf("with the wrong keys the account is %v: %v", got["syncState"], got["syncError"])
	}
	h.put(switchbotConfigKind, "default", map[string]any{"apiBase": "https://switchbot.example.com"})
	h.syncNow(switchbotAccountKind, account)
	if got := mustGet(t, h.ds, switchbotAccountKind, account).Properties; !strings.Contains(fmt.Sprint(got["syncError"]), "nothing was sent to it") {
		t.Fatalf("with a strange address the account says %v", got["syncError"])
	}
	if now := countLive(t, h.ds, switchbotDeviceKind); now != rows {
		t.Fatalf("a read that failed left %d rows of %d", now, rows)
	}
}
