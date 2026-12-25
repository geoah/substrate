package providertest

import (
	"crypto/md5"
	"encoding/hex"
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

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	aqaraPackage = providersAuthority + "/aqara"

	aqaraConfigKind   = aqaraPackage + "/config"
	aqaraAccountKind  = aqaraPackage + "/account"
	aqaraPositionKind = aqaraPackage + "/position"
	aqaraDeviceKind   = aqaraPackage + "/device"
	aqaraSceneKind    = aqaraPackage + "/scene"

	aqaraKey   = "Example-App-Key"
	aqaraLogin = "owner@example.com"
)

// aqaraCloud is a loopback Aqara, which answers a request only when it is
// signed as Aqara's documentation says, gives each token once and does to its
// devices what it is asked. Every name and id in it is made up.
type aqaraCloud struct {
	*httptest.Server
	t  *testing.T
	mu sync.Mutex
	// codes is how many codes were sent, and pairs how many pairs of tokens
	// were given: the last of each is the one that counts.
	codes, pairs int
	nonces       map[string]bool
	homes        []map[string]any
	rooms        []map[string]any
	devices      []map[string]any
	scenes       []map[string]any
	// models describes each model, and matter each Matter device by itself.
	models, matter map[string]map[string]any
	// values is what each trait reads, by "device endpoint trait".
	values map[string]any
	// offline is each device Aqara takes no change for, unknown each model it
	// does not describe, and unlisted how many more of everything it counts than
	// it lists.
	offline, unknown map[string]bool
	unlisted         int
	// refuses is the code some requests are answered with.
	refuses map[string]int
	down    bool
	sent    []string
}

func newAqaraCloud(t *testing.T) *aqaraCloud {
	t.Helper()
	const flat = "real1.1"
	device := func(did, name, model, position string, state int) map[string]any {
		return map[string]any{
			"did": did, "deviceName": name, "model": model, "positionId": position, "state": state, "parentDid": "", "timeZone": "GMT+01:00",
		}
	}
	trait := func(code string, writable bool, more ...any) map[string]any {
		about := map[string]any{"readable": true, "writable": writable, "subscribable": true}
		for n := 0; n < len(more); n += 2 {
			about[more[n].(string)] = more[n+1]
		}
		return map[string]any{"traitId": 1, "traitCode": code, "parameter": about}
	}
	part := func(id int, kind, function string, traits ...any) map[string]any {
		return map[string]any{"endpointId": id, "deviceType": kind, "functions": []any{
			map[string]any{"functionId": 1, "functionCode": function, "traits": traits},
		}}
	}
	model := func(types []any, endpoints ...any) map[string]any {
		return map[string]any{"deviceTypesList": types, "endpoints": endpoints}
	}
	// Aqara's documentation gives this answer in two sets of words. This is the
	// other one.
	old := func(said map[string]any) map[string]any {
		raw, _ := json.Marshal(said)
		text := strings.NewReplacer(`"parameter"`, `"attribute"`, `"deviceTypesList"`, `"types"`, `"deviceType":"TemperatureSensor"`, `"endpointTypes":["TemperatureSensor"]`).Replace(string(raw))
		var out map[string]any
		_ = json.Unmarshal([]byte(text), &out)
		return out
	}
	matterLamp := model([]any{"Light"}, part(1, "Light", "Output", trait("OnOff", true)))
	matterLamp["deviceId"] = "matt.1"
	matterLamp["endpoints"].([]any)[0].(map[string]any)["functions"].([]any)[0].(map[string]any)["traits"].([]any)[0].(map[string]any)["value"] = true
	f := &aqaraCloud{
		t: t, nonces: map[string]bool{}, offline: map[string]bool{}, unknown: map[string]bool{"lumi.unknown": true},
		homes: []map[string]any{{"positionId": flat, "positionName": "Flat", "parentPositionId": ""}},
		rooms: []map[string]any{
			{"positionId": "real2.1", "positionName": "Hall", "parentPositionId": flat},
			{"positionId": "real2.2", "positionName": "Bedroom", "parentPositionId": flat},
		},
		devices: []map[string]any{
			device("lumi.hub", "Hub", "lumi.gateway.example", flat, 1),
			device("lumi.rockers", "Hall switch", "lumi.switch.example2", "real2.1", 1),
			device("lumi.plug", "Desk plug", "lumi.plug.example", "real2.2", 1),
			device("lumi.lamp", "Bedside lamp", "lumi.light.example", "real2.2", 1),
			device("lumi.climate", "Thermometer", "lumi.weather.example", "real2.2", 1),
			device("lumi.door", "Front door", "lumi.magnet.example", "real2.1", 1),
			device("lumi.window", "Window", "lumi.magnet.words", "real2.2", 0),
			device("lumi.presence", "Presence", "lumi.motion.example", "real2.1", 1),
			device("lumi.curtain", "Curtain", "lumi.curtain.example", "real2.2", 1),
			device("lumi.odd", "Odd one", "lumi.unknown", flat, 1),
			device("matt.1", "Matter lamp", "aqara.matter.9999_1", "real2.1", 1),
		},
		scenes: []map[string]any{{"sceneId": "AL.1", "name": "Leaving", "model": "app.scene.v1"}},
		models: map[string]map[string]any{
			"lumi.gateway.example": model([]any{"Hub"}, part(0, "Root", "BasicInformation", trait("Reachable", false))),
			"lumi.switch.example2": model([]any{"Switch", "Button"},
				part(0, "Root", "BasicInformation", trait("Reachable", false)),
				part(1, "Public", "EnergyManagement", trait("CurrentPower", false, "unit", "W")),
				part(2, "Switch", "Output", trait("OnOff", true), trait("EndpointName", true)),
				part(3, "Switch", "Output", trait("OnOff", true), trait("EndpointName", true)),
				part(4, "Button", "Button", trait("ButtonEvent", false))),
			"lumi.plug.example":    model([]any{"Outlet"}, part(1, "Outlet", "Output", trait("OnOff", true), trait("CurrentPower", false))),
			"lumi.light.example":   model([]any{"Light"}, part(1, "Light", "Output", trait("OnOff", true), trait("CurrentLevel", true), trait("ColorTemperature", true))),
			"lumi.weather.example": old(model([]any{"TemperatureSensor"}, part(1, "TemperatureSensor", "Sensor", trait("CurrentTemperature", false), trait("CurrentHumidity", false), trait("BatPercentRemaining", false)))),
			"lumi.magnet.example":  model([]any{"ContactSensor"}, part(1, "ContactSensor", "Contact", trait("ContactSensorState", false))),
			"lumi.magnet.words": model([]any{"ContactSensor"}, part(1, "ContactSensor", "Contact", trait("ContactSensorState", false,
				"supportedValues", []any{map[string]any{"value": "0", "key": "Opened"}, map[string]any{"value": "1", "key": "Closed"}}))),
			"lumi.motion.example": model([]any{"OccupancySensor"},
				part(0, "Root", "Descriptor", trait("EndpointArrayDynamic", false)),
				part(1, "OccupancySensor", "Occupancy", trait("Occupancy", false)), part(2, "OccupancySensor", "Occupancy", trait("Occupancy", false))),
			"lumi.curtain.example": model([]any{}, part(1, "Curtain", "WindowCovering", trait("CurrentPositionPercentage", false), trait("OnOff", true))),
		},
		matter: map[string]map[string]any{"matt.1": matterLamp},
		values: map[string]any{
			"lumi.rockers 1 CurrentPower": 12.6, "lumi.rockers 2 OnOff": true, "lumi.rockers 2 EndpointName": "ceiling",
			"lumi.rockers 3 OnOff": false, "lumi.rockers 3 EndpointName": "",
			"lumi.plug 1 OnOff": "1", "lumi.plug 1 CurrentPower": 40.2,
			"lumi.lamp 1 OnOff": true, "lumi.lamp 1 CurrentLevel": 40, "lumi.lamp 1 ColorTemperature": 370,
			"lumi.climate 1 CurrentTemperature": 21.37, "lumi.climate 1 CurrentHumidity": 47.6, "lumi.climate 1 BatPercentRemaining": 93,
			"lumi.door 1 ContactSensorState": true, "lumi.window 1 ContactSensorState": true,
			"lumi.presence 0 EndpointArrayDynamic": "[0,1]", "lumi.presence 1 Occupancy": false, "lumi.presence 2 Occupancy": true,
			"lumi.curtain 1 CurrentPositionPercentage": 30,
		},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(f.answer))
	t.Cleanup(f.Close)
	return f
}

// signed is the check Aqara's documentation gives.
func (f *aqaraCloud) signed(r *http.Request) bool {
	said := ""
	for _, name := range []string{"Accesstoken", "Appid", "Keyid", "Nonce", "Time"} {
		if value := r.Header.Get(name); value != "" {
			said += "&" + name + "=" + value
		}
	}
	sum := md5.Sum([]byte(strings.ToLower(strings.TrimPrefix(said, "&") + aqaraKey)))
	nonce := r.Header.Get("Nonce")
	millis, err := strconv.ParseInt(r.Header.Get("Time"), 10, 64)
	fresh := nonce != "" && !f.nonces[nonce]
	f.nonces[nonce] = true
	return err == nil && fresh && time.Since(time.UnixMilli(millis)).Abs() < time.Minute && r.Header.Get("Sign") == hex.EncodeToString(sum[:])
}

func (f *aqaraCloud) answer(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	say := func(code int, result any) {
		writeJSON(w, map[string]any{"code": code, "requestId": "1", "message": map[bool]string{true: "Success", false: "said no"}[code == 0], "result": result})
	}
	var asked struct {
		Intent string         `json:"intent"`
		Data   map[string]any `json:"data"`
	}
	switch {
	case f.down:
		say(104, "")
		return
	case r.Method != http.MethodPost || r.URL.Path != "/v3.0/open/api" || json.NewDecoder(r.Body).Decode(&asked) != nil:
		w.WriteHeader(http.StatusNotFound)
		return
	case r.Header.Get("Appid") != "example-app" || r.Header.Get("Keyid") != "K.example" || !f.signed(r):
		say(106, "")
		return
	}
	pair := func() {
		f.pairs++
		say(0, map[string]any{
			"accessToken": fmt.Sprintf("aqara-token-%d", f.pairs), "refreshToken": fmt.Sprintf("aqara-refresh-%d", f.pairs),
			"openId": "1", "expiresIn": "2592000",
		})
	}
	data := asked.Data
	switch asked.Intent {
	case "config.auth.getAuthCode":
		if data["account"] != aqaraLogin || data["accountType"] != 0.0 || data["accessTokenValidity"] != "30d" {
			say(801, "")
			return
		}
		f.codes++
		say(0, map[string]any{})
		return
	case "config.auth.getToken":
		if data["account"] != aqaraLogin || data["authCode"] != fmt.Sprintf("code-%d", f.codes) {
			say(811, "")
			return
		}
		pair()
		return
	case "config.auth.refreshToken":
		if data["refreshToken"] != fmt.Sprintf("aqara-refresh-%d", f.pairs) {
			say(2006, "")
			return
		}
		pair()
		return
	}
	if r.Header.Get("Accesstoken") != fmt.Sprintf("aqara-token-%d", f.pairs) {
		say(108, "")
		return
	}
	if code := f.refuses[asked.Intent]; code != 0 {
		say(code, "")
		return
	}
	// A page holds four, whatever size was asked for.
	page := func(all []map[string]any) {
		number, _ := data["pageNum"].(float64)
		first := min((int(number)-1)*4, len(all))
		say(0, map[string]any{"data": all[first:min(first+4, len(all))], "totalCount": len(all) + f.unlisted})
	}
	list := func(name string) (out []string) {
		values, _ := data[name].([]any)
		for _, value := range values {
			out = append(out, fmt.Sprint(value))
		}
		return out
	}
	switch asked.Intent {
	case "query.position.info":
		if parent, _ := data["parentPositionId"].(string); parent == "" {
			page(f.homes)
		} else {
			page(slices.DeleteFunc(slices.Clone(f.rooms), func(room map[string]any) bool { return room["parentPositionId"] != parent }))
		}
	case "query.device.info":
		page(f.devices)
	case "query.scene.listByPositionId":
		page(f.scenes)
	case "spec.query.qlinkmodel.config":
		models := list("models")
		if len(models) > 5 || slices.ContainsFunc(models, func(model string) bool { return f.unknown[model] }) {
			say(748, "")
			return
		}
		out := map[string]any{}
		for _, name := range models {
			out[name] = f.models[name]
		}
		say(0, map[string]any{"data": out})
	case "spec.query.specdevice.config":
		out := []any{}
		for _, did := range list("dids") {
			out = append(out, f.matter[did])
		}
		say(0, map[string]any{"data": out})
	case "spec.query.trait", "spec.write.trait":
		traits, _ := data["traits"].([]any)
		if len(traits) > 50 {
			f.t.Errorf("%s was sent %d traits, and answers for the first 50", asked.Intent, len(traits))
		}
		out := []any{}
		for _, one := range traits {
			said, _ := one.(map[string]any)
			at := fmt.Sprintf("%v %v %v", said["deviceId"], said["endpointId"], said["traitCode"])
			if asked.Intent == "spec.query.trait" {
				said["value"] = f.values[at]
			} else if said["code"] = 0; f.offline[said["deviceId"].(string)] {
				said["code"] = 602
			} else {
				f.values[at] = said["value"]
				f.sent = append(f.sent, fmt.Sprintf("%s %v %v", at, said["functionCode"], said["value"]))
			}
			out = append(out, said)
		}
		say(0, map[string]any{"data": out})
	case "config.scene.run":
		f.sent = append(f.sent, fmt.Sprintf("scene %v", data["sceneId"]))
		f.values["lumi.lamp 1 OnOff"] = false
		say(0, "")
	default:
		say(306, "")
	}
}

// edit changes what Aqara answers from the next request on.
func (f *aqaraCloud) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// wantSent holds what Aqara was asked to change since the last look to these,
// whatever their order.
func (f *aqaraCloud) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.sent)
	slices.Sort(want)
	if !slices.Equal(f.sent, want) {
		t.Fatalf("Aqara was sent %q, want %q", f.sent, want)
	}
	f.sent = nil
}

// aqaraHome is a repository with one Aqara account that waits for its code,
// and a hold on what the account says.
func aqaraHome(t *testing.T, access string) (*smartHouse, *aqaraCloud, string, func(state, message string) map[string]any) {
	t.Helper()
	h := newSmartHouse(t, aqaraPackage)
	f := newAqaraCloud(t)
	h.put(aqaraConfigKind, "default", map[string]any{"appId": "example-app", "keyId": "K.example", "appKey": aqaraKey, "apiBase": f.URL})
	account := h.put(aqaraAccountKind, "", map[string]any{"login": aqaraLogin, "access": access}).ID
	healthDrain(t, h.ds)
	says := func(state, message string) map[string]any {
		t.Helper()
		got := mustGet(t, h.ds, aqaraAccountKind, account).Properties
		if got["syncState"] != state || !strings.Contains(fmt.Sprint(got["syncMessage"]), message) {
			t.Fatalf("the account is %v: %v, want %s: %s", got["syncState"], got["syncMessage"], state, message)
		}
		return got
	}
	says("throttled", "Aqara sent a code to "+aqaraLogin+". Type it into Code on this account within ten minutes.")
	return h, f, account, says
}

// TestAqaraSignsIn: the code its owner types signs an account in, the sign-in
// is renewed before it ends, and one Aqara has ended is said so and begun
// again when asked for.
func TestAqaraSignsIn(t *testing.T) {
	h, f, account, says := aqaraHome(t, "read")
	h.patch(aqaraAccountKind, account, map[string]any{"displayName": "Home"})
	if f.codes != 1 {
		t.Fatalf("Aqara was asked for %d codes, want one", f.codes)
	}
	h.patch(aqaraAccountKind, account, map[string]any{"authCode": "wrong"})
	if got := says("erroring", "Aqara did not take that code."); got["authCode"] != nil {
		t.Fatalf("the refused code %v is still on the account", got["authCode"])
	}
	h.patch(aqaraAccountKind, account, map[string]any{"authCode": " code-1 "})
	got := says("ok", "Read 11 devices, 2 rooms and 1 scene.")
	if got["accessToken"] != engine.Redacted || got["refreshToken"] != engine.Redacted || got["authCode"] != nil || got["codeSentAt"] != nil {
		t.Fatalf("once signed in the account holds %v", got)
	}
	if left := time.Until(h.instant(mustGet(t, h.ds, aqaraAccountKind, account), "tokenExpiresAt")); left < 29*24*time.Hour {
		t.Fatalf("the sign-in ends in %s, want 30 days", left)
	}

	// An hour later there is nothing to renew. A week before it ends there is.
	h.clock.Advance(time.Hour)
	healthDrain(t, h.ds)
	if f.pairs != 1 {
		t.Fatalf("Aqara gave %d pairs of tokens, want one", f.pairs)
	}
	signer := substrate.FunctionActor(vocabulary.SplitKindRef(aqaraPackage + "/aqarasignin"))
	if _, err := h.ds.Patch(t.Context(), signer, aqaraAccountKind, account, substrate.PatchInput{
		Properties: map[string]any{"tokenExpiresAt": ahead(6 * 24 * time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(time.Hour)
	healthDrain(t, h.ds)
	if says("ok", "Read 11 devices"); f.pairs != 2 || f.codes != 1 {
		t.Fatalf("after the renewal Aqara gave %d pairs and %d codes, want a second pair for no code", f.pairs, f.codes)
	}
	h.syncNow(aqaraAccountKind, account)
	says("ok", "Read 11 devices")

	// Aqara forgets the sign-in: the read says so, the renewal ends it, and only
	// Sync now has another code sent.
	f.edit(func() { f.pairs = 40 })
	h.syncNow(aqaraAccountKind, account)
	says("erroring", "Aqara no longer accepts this sign-in. It is renewed within the hour.")
	h.clock.Advance(time.Hour)
	healthDrain(t, h.ds)
	if got := says("erroring", "Press Sync now to be sent a new code."); got["accessToken"] != nil || got["refreshToken"] != nil || f.codes != 1 {
		t.Fatalf("a sign-in that ended left %v and %d codes", got, f.codes)
	}
	h.syncNow(aqaraAccountKind, account)
	says("throttled", "Aqara sent a code to")
	h.patch(aqaraAccountKind, account, map[string]any{"authCode": "code-2"})
	says("ok", "Read 11 devices")
}

// TestAqaraReadsAHome: every rocker of a switch is a device, in the room Aqara
// has it in, and what Aqara cannot describe is there all the same.
func TestAqaraReadsAHome(t *testing.T) {
	h, f, account, says := aqaraHome(t, "read")
	mine := h.put(homeKind, "", map[string]any{"name": "Home", "timezone": "Europe/London"}).ID
	h.patch(aqaraAccountKind, account, map[string]any{"authCode": "code-1"})
	says("ok", "Read 11 devices, 2 rooms and 1 scene. Aqara's API does not describe Odd one.")

	// The one home of each side is the same home, whatever each is called.
	if n := countLive(t, h.ds, homeKind); n != 1 {
		t.Fatalf("there are %d homes, want the one there was", n)
	}
	hall, bedroom := h.named(roomKind, "Hall").ID, h.named(roomKind, "Bedroom").ID
	h.says(h.named(roomKind, "Hall"), map[string]any{"home": homeKind + "/" + mine})
	watts := func(value string) map[string]any { return map[string]any{"unit": "W", "value": value} }
	for name, want := range map[string]map[string]any{
		"Hub":                 {"category": "hub", "online": true, "room": nil, "manufacturer": "Aqara"},
		"Hall switch ceiling": {"category": "switch", "on": true, "part": "2", "room": roomKind + "/" + hall, "power": nil, "controls": nil},
		"Hall switch 2":       {"category": "switch", "on": false, "part": "3", "room": roomKind + "/" + hall, "power": nil},
		"Desk plug":           {"category": "outlet", "on": true, "part": nil, "power": watts("40"), "room": roomKind + "/" + bedroom},
		"Bedside lamp":        {"category": "light", "on": true, "brightness": 40, "colorTemperature": 2700},
		"Thermometer":         {"category": "sensor", "temperature": map[string]any{"unit": "Cel", "value": "21.37"}, "humidity": 48, "battery": 93, "on": nil},
		"Front door":          {"category": "sensor", "open": true},
		"Window":              {"category": "sensor", "open": false, "online": false},
		"Presence":            {"category": "sensor", "motion": false},
		"Curtain":             {"category": "blind", "position": 30, "on": nil, "controls": nil},
		"Odd one":             {"category": "other", "online": true, "model": "lumi.unknown"},
		"Matter lamp":         {"category": "light", "on": true, "manufacturer": nil},
	} {
		h.says(h.device(name), want)
	}
	h.says(h.named(sceneKind, "Leaving"), map[string]any{"room": nil, "account": aqaraAccountKind + "/" + account})

	all := []string{homeKind, roomKind, deviceKind, sceneKind, aqaraPositionKind, aqaraDeviceKind, aqaraSceneKind}
	before := h.versions(all...)
	h.syncNow(aqaraAccountKind, account)
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("the same home read again wrote %v, was %v", after, before)
	}

	// A device that is left out is gone only where Aqara lists all it counts,
	// and one it no longer describes is what it was.
	rest := f.devices
	f.edit(func() {
		f.devices, f.unlisted = slices.Delete(slices.Clone(rest), 2, 3), 1
		f.unknown["lumi.switch.example2"] = true
	})
	h.syncNow(aqaraAccountKind, account)
	says("ok", "Aqara counts more devices than it listed, so none was deleted. Aqara's API does not describe Hall switch, Odd one.")
	// The sign-in ends when half the home is read.
	f.edit(func() { f.refuses = map[string]int{"spec.query.qlinkmodel.config": 108} })
	h.syncNow(aqaraAccountKind, account)
	says("erroring", "Aqara no longer accepts this sign-in. It is renewed within the hour.")
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("half an answer wrote %v, was %v", after, before)
	}
	f.edit(func() { f.refuses, f.unlisted = nil, 0 })
	h.syncNow(aqaraAccountKind, account)
	says("ok", "Read 10 devices")
	if n := countLive(t, h.ds, aqaraDeviceKind); n != 10 {
		t.Fatalf("one device is gone at Aqara and there are %d rows of the 11", n)
	}

	f.edit(func() { f.down = true })
	if _, err := h.ds.Patch(t.Context(), substrate.ActorPerson, aqaraAccountKind, account, substrate.PatchInput{
		Properties: map[string]any{"syncRequestedAt": "2026-05-01T00:00:00Z"},
	}); err != nil {
		t.Fatal(err)
	}
	drainTriggers(t, h.ds)
	if got := mustGet(t, h.ds, aqaraAccountKind, account).Properties; got["syncState"] != "erroring" {
		t.Fatalf("while Aqara is busy the account is %v: %v", got["syncState"], got["syncError"])
	}
	if n := countLive(t, h.ds, aqaraDeviceKind); n != 10 {
		t.Fatalf("a read that failed left %d of the 10 rows", n)
	}
}

// TestAqaraIsSetFromTheSmartHome: each rocker is switched by itself, and a
// device Aqara takes no change for is named.
func TestAqaraIsSetFromTheSmartHome(t *testing.T) {
	h, f, account, says := aqaraHome(t, "control")
	h.patch(aqaraAccountKind, account, map[string]any{"authCode": "code-1"})
	says("ok", "Read 11 devices")
	h.says(h.device("Bedside lamp"), map[string]any{"controls": "[on brightness colortemperature]"})
	h.says(h.device("Hall switch 2"), map[string]any{"controls": "[on]"})
	h.says(h.device("Curtain"), map[string]any{"controls": nil})
	set := func(args map[string]any, sent ...string) {
		t.Helper()
		h.settled(h.do("controldevices", args), "done", "")
		f.wantSent(t, sent...)
	}
	set(map[string]any{"devices": []any{"Hall switch 2"}, "on": true}, "lumi.rockers 3 OnOff Output true")
	h.says(h.device("Hall switch 2"), map[string]any{"on": true})
	h.says(h.device("Hall switch ceiling"), map[string]any{"on": true})
	set(map[string]any{"category": "switch", "on": false}, "lumi.rockers 2 OnOff Output false", "lumi.rockers 3 OnOff Output false")
	set(map[string]any{"devices": []any{"Bedside lamp"}, "brightness": 70, "colorTemperature": 4000},
		"lumi.lamp 1 OnOff Output true", "lumi.lamp 1 CurrentLevel Output 70", "lumi.lamp 1 ColorTemperature Output 250")
	h.says(h.device("Bedside lamp"), map[string]any{"brightness": 70, "colorTemperature": 4000})
	set(map[string]any{"devices": []any{"Matter lamp"}, "on": false}, "matt.1 1 OnOff Output false")

	f.edit(func() {
		f.offline["lumi.plug"] = true
		f.matter["matt.1"]["endpoints"].([]any)[0].(map[string]any)["functions"].([]any)[0].(map[string]any)["traits"].([]any)[0].(map[string]any)["value"] = false
	})
	before := h.versions(deviceKind, aqaraDeviceKind)
	h.syncNow(aqaraAccountKind, account)
	if after := h.versions(deviceKind, aqaraDeviceKind); !maps.Equal(before, after) {
		t.Fatalf("a read after the commands wrote %v, was %v", after, before)
	}
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Desk plug", "Bedside lamp"}, "on": false}),
		"done", "Desk plug: Aqara cannot reach it.")
	f.wantSent(t, "lumi.lamp 1 OnOff Output false")
	h.says(h.device("Desk plug"), map[string]any{"on": true})

	f.edit(func() { f.values["lumi.lamp 1 OnOff"] = true })
	h.settled(h.do("runscene", map[string]any{"scene": "Leaving"}), "done", "")
	f.wantSent(t, "scene AL.1")
	h.says(h.device("Bedside lamp"), map[string]any{"on": false})
}
