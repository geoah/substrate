package providertest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	huePackage     = providersAuthority + "/hue"
	hueAccountKind = huePackage + "/account"
	hueRoomKind    = huePackage + "/room"
	hueDeviceKind  = huePackage + "/device"
	hueSceneKind   = huePackage + "/scene"

	huecloudDir         = "../../kinds/providers.substrate.reamde.dev/huecloud"
	huecloudPackage     = providersAuthority + "/huecloud"
	huecloudConfigKind  = huecloudPackage + "/config"
	huecloudAccountKind = huecloudPackage + "/account"
)

// hueBridge is a loopback Hue Bridge, and Hue's cloud in front of it where
// `cloud` says so: it makes a key only after its button is pressed, answers
// only to that key and does to its lamps what it is asked. Every name and id
// in it is made up.
type hueBridge struct {
	*httptest.Server
	cloud     bool
	mu        sync.Mutex
	resources []map[string]any
	// problems is what the bridge says of a list that is not all it has.
	problems []any
	// tokens is what each sign-in was given, and keys what the bridge made.
	tokens, keys []string
	button       bool
	// away is each lamp that is switched off at the wall, and down answers
	// everything with a 503.
	away map[string]bool
	down bool
	sent []string
	// asked is how many requests reached it.
	asked int
}

func newHueBridge(t *testing.T, cloud bool) *hueBridge {
	t.Helper()
	f := &hueBridge{cloud: cloud, away: map[string]bool{}, problems: []any{}}
	add := func(kind, id string, more map[string]any) map[string]any {
		more["type"], more["id"] = kind, id
		f.resources = append(f.resources, more)
		return map[string]any{"rid": id, "rtype": kind}
	}
	device := func(id, name, archetype, product string, services ...any) map[string]any {
		return add("device", id, map[string]any{
			"metadata":     map[string]any{"name": name, "archetype": archetype},
			"product_data": map[string]any{"product_name": product, "model_id": "M-" + id, "manufacturer_name": "Example Lighting"},
			"services":     services,
		})
	}
	light := func(id string, serviceID int, on bool, more map[string]any) map[string]any {
		more["service_id"], more["on"] = serviceID, map[string]any{"on": on}
		more["metadata"] = map[string]any{"name": "old name", "archetype": "classic_bulb"}
		return add("light", id, more)
	}
	level := func(brightness float64) map[string]any {
		return map[string]any{"brightness": brightness, "min_dim_level": 0.2}
	}
	white := func(mirek, warmest int) map[string]any {
		return map[string]any{
			"mirek": mirek, "mirek_valid": true,
			"mirek_schema": map[string]any{"mirek_minimum": 153, "mirek_maximum": warmest},
		}
	}
	xy := func(x, y float64) map[string]any {
		return map[string]any{"xy": map[string]any{"x": x, "y": y}, "gamut_type": "C"}
	}
	zigbee := func(id, status string) map[string]any {
		return add("zigbee_connectivity", id, map[string]any{"status": status, "mac_address": "00:00:00:00:00:00:00:00"})
	}
	battery := func(id string, percent int) map[string]any {
		return add("device_power", id, map[string]any{"power_state": map[string]any{"battery_level": percent, "battery_state": "normal"}})
	}

	device("d-bridge", "Hue Bridge", "bridge_v2", "Hue Bridge",
		add("bridge", "b-1", map[string]any{"bridge_id": "0000000000000000", "time_zone": map[string]any{"time_zone": "Europe/Amsterdam"}}),
		zigbee("z-bridge", "connected"), add("entertainment", "e-1", map[string]any{"renderer": false}))
	floor := device("d-floor", "Floor lamp", "floor_shade", "Example color lamp",
		light("l-floor", 0, true, map[string]any{"dimming": level(39.92), "color_temperature": white(366, 500), "color": xy(0.4573, 0.41)}),
		zigbee("z-floor", "connected"))
	device("d-reading", "Reading lamp", "sultan_bulb", "Example white lamp",
		light("l-reading", 0, false, map[string]any{
			"dimming": level(100), "color_temperature": white(233, 454),
			"effects": map[string]any{"status": "no_effect", "effect_values": []any{"no_effect", "candle"}},
		}))
	plug := device("d-plug", "Radio", "plug", "Example plug", light("l-plug", 0, true, map[string]any{}), zigbee("z-plug", "connectivity_issue"))
	panel := device("d-panel", "Ceiling", "hue_centris", "Example panel",
		light("l-panel-b", 2, false, map[string]any{"dimming": level(10)}), light("l-panel-a", 1, true, map[string]any{"dimming": level(80)}))
	motion := device("d-motion", "Hall sensor", "unknown_archetype", "Example motion sensor",
		add("motion", "m-1", map[string]any{
			"enabled": true, "sensitivity": map[string]any{"status": "set", "sensitivity": 2, "sensitivity_max": 4},
			"motion": map[string]any{"motion": true, "motion_report": map[string]any{"changed": "2026-04-01T08:00:00Z", "motion": true}},
		}),
		add("light_level", "ll-1", map[string]any{"enabled": true, "light": map[string]any{"light_level_report": map[string]any{"changed": "2026-04-01T08:00:00Z", "light_level": 12000}}}),
		add("temperature", "t-1", map[string]any{"enabled": true, "temperature": map[string]any{"temperature_report": map[string]any{"changed": "2026-04-01T08:00:00Z", "temperature": 21.49}}}),
		battery("p-motion", 87))
	door := device("d-door", "Front door", "unknown_archetype", "Example contact sensor",
		add("contact", "c-1", map[string]any{"enabled": true, "contact_report": map[string]any{"changed": "2026-04-01T07:30:00Z", "state": "no_contact"}}),
		add("tamper", "ta-1", map[string]any{"tamper_reports": []any{map[string]any{"changed": "2026-04-01T07:00:00Z", "source": "battery_door", "state": "not_tampered"}}}))
	button := func(id string, which int, at, event string) map[string]any {
		return add("button", id, map[string]any{
			"metadata": map[string]any{"control_id": which},
			"button":   map[string]any{"button_report": map[string]any{"updated": at, "event": event}},
		})
	}
	device("d-dimmer", "Dimmer", "unknown_archetype", "Example dimmer switch",
		button("bt-1", 1, "2026-04-01T06:00:00Z", "short_release"), button("bt-2", 2, "2026-04-01T06:30:00Z", "long_release"),
		battery("p-dimmer", 54))

	add("bridge_home", "home-1", map[string]any{"children": []any{floor}})
	living := add("room", "r-living", map[string]any{
		"metadata": map[string]any{"name": "Living room", "archetype": "living_room"}, "children": []any{floor, plug, panel},
	})
	add("room", "r-hall", map[string]any{
		"metadata": map[string]any{"name": "Hall", "archetype": "hallway"}, "children": []any{motion, door},
	})
	downstairs := add("zone", "zn-down", map[string]any{
		"metadata": map[string]any{"name": "Downstairs", "archetype": "downstairs"},
		"children": []any{map[string]any{"rid": "l-floor", "rtype": "light"}},
	})
	add("scene", "s-relax", map[string]any{"metadata": map[string]any{"name": "Relax"}, "group": living, "actions": []any{}})
	add("scene", "s-bright", map[string]any{"metadata": map[string]any{"name": "Bright"}, "group": downstairs, "actions": []any{}})
	add("smart_scene", "s-natural", map[string]any{"metadata": map[string]any{"name": "Natural light"}, "group": living})

	f.Server = httptest.NewUnstartedServer(http.HandlerFunc(f.answer))
	if cloud {
		f.Start()
	} else {
		// A bridge signs its own certificate.
		f.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}}
		f.StartTLS()
	}
	t.Cleanup(f.Close)
	return f
}

func (f *hueBridge) resource(kind, id string) map[string]any {
	for _, r := range f.resources {
		if r["type"] == kind && r["id"] == id {
			return r
		}
	}
	return nil
}

func (f *hueBridge) answer(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked++
	refuse := func(status int, description string) {
		w.WriteHeader(status)
		writeJSON(w, map[string]any{"data": []any{}, "errors": []any{map[string]any{"description": description}}})
	}
	if f.down {
		refuse(http.StatusServiceUnavailable, "no bridge")
		return
	}
	if r.URL.Path == "/v2/oauth2/token" {
		if r.PostFormValue("client_id") != "hue-app" || r.PostFormValue("client_secret") != "hue-app-secret" || r.PostFormValue("code") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			writeJSON(w, map[string]any{"error": "invalid_client"})
			return
		}
		f.tokens = append(f.tokens, fmt.Sprintf("hue-token-%d", len(f.tokens)+1))
		writeJSON(w, map[string]any{
			"access_token": f.tokens[len(f.tokens)-1], "refresh_token": fmt.Sprintf("hue-refresh-%d", len(f.tokens)),
			"expires_in": 604799, "token_type": "bearer",
		})
		return
	}
	where := r.URL.Path
	if f.cloud {
		if !slices.Contains(f.tokens, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			refuse(http.StatusUnauthorized, "Invalid access token")
			return
		}
		where = strings.TrimPrefix(where, "/route")
	}
	var body map[string]any
	if r.Method != http.MethodGet && json.NewDecoder(r.Body).Decode(&body) != nil {
		refuse(http.StatusBadRequest, "body is not JSON")
		return
	}
	switch r.Method + " " + where {
	case "PUT /api/0/config":
		f.button = body["linkbutton"] == true
		writeJSON(w, []any{map[string]any{"success": map[string]any{"/config/linkbutton": true}}})
		return
	case "POST /api":
		if !f.button || body["devicetype"] == nil {
			writeJSON(w, []any{map[string]any{"error": map[string]any{"type": 101, "address": "/", "description": "link button not pressed"}}})
			return
		}
		f.button = false
		f.keys = append(f.keys, fmt.Sprintf("hue-key-%d", len(f.keys)+1))
		writeJSON(w, []any{map[string]any{"success": map[string]any{"username": f.keys[len(f.keys)-1]}}})
		return
	}
	if !slices.Contains(f.keys, r.Header.Get("hue-application-key")) {
		refuse(http.StatusForbidden, "unauthorized user")
		return
	}
	parts := strings.Split(strings.TrimPrefix(where, "/clip/v2/resource"), "/")
	switch {
	case r.Method == http.MethodGet && len(parts) == 1:
		writeJSON(w, map[string]any{"errors": f.problems, "data": f.resources})
	case r.Method == http.MethodPut && len(parts) == 3 && f.resource(parts[1], parts[2]) != nil:
		said, _ := json.Marshal(body)
		f.sent = append(f.sent, fmt.Sprintf("%s %s %s", parts[1], parts[2], said))
		problems := []any{}
		if f.away[parts[2]] {
			// What a bridge says of a lamp with no power, with the status of a success.
			w.WriteHeader(http.StatusMultiStatus)
			problems = append(problems, map[string]any{
				"description": "device (light) " + parts[2] + " has communication issues, command (.on) may not have effect",
			})
		}
		f.obey(parts[1], parts[2], body)
		writeJSON(w, map[string]any{"errors": problems, "data": []any{map[string]any{"rid": parts[2], "rtype": parts[1]}}})
	default:
		refuse(http.StatusNotFound, "Not Found")
	}
}

// obey moves a lamp the way the bridge does, so what the provider wrote for it
// can be held to what the next read says.
func (f *hueBridge) obey(kind, id string, body map[string]any) {
	lamp := f.resource(kind, id)
	switch kind {
	case "scene", "smart_scene":
		f.resource("light", "l-floor")["dimming"].(map[string]any)["brightness"] = 25.3
		return
	case "motion":
		for name, value := range body {
			if set, ok := value.(map[string]any); ok {
				maps.Copy(lamp[name].(map[string]any), set)
			} else {
				lamp[name] = value
			}
		}
		return
	}
	for name, value := range body {
		if name == "effects" {
			value = map[string]any{"status": value.(map[string]any)["effect"]}
		}
		maps.Copy(lamp[name].(map[string]any), value.(map[string]any))
	}
	if white, ok := lamp["color_temperature"].(map[string]any); ok {
		if _, colored := body["color"]; colored {
			white["mirek"], white["mirek_valid"] = nil, false
		} else if _, set := body["color_temperature"]; set {
			white["mirek_valid"] = true
		}
	}
}

// edit changes what Hue answers from the next request on.
func (f *hueBridge) edit(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

// wantSent holds what the bridge was asked to change since the last look to
// these, whatever their order.
func (f *hueBridge) wantSent(t *testing.T, want ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	slices.Sort(f.sent)
	slices.Sort(want)
	if !slices.Equal(f.sent, want) {
		t.Fatalf("the bridge was sent %q, want %q", f.sent, want)
	}
	f.sent = nil
}

// selfSigned is a certificate that nobody vouches for, as things in a home
// have, another each time.
func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "0000000000000000"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	signed, err := x509.CreateCertificate(rand.Reader, about, about, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{signed}, PrivateKey: key}
}

// hueHome is a repository with one Hue Bridge whose button was pressed.
func hueHome(t *testing.T, access string) (*smartHouse, *hueBridge, string) {
	t.Helper()
	h, f := newSmartHouse(t, huePackage), newHueBridge(t, false)
	account := h.put(hueAccountKind, "", map[string]any{"address": f.URL, "access": access}).ID
	healthDrain(t, h.ds)
	h.accountSays(hueAccountKind, account, "throttled", "Press the round button on your Hue Bridge, then press Sync now on this account.")
	h.press(f, hueAccountKind, account)
	return h, f, account
}

// press is an owner who presses the button on the bridge and then Sync now.
func (h *smartHouse) press(f *hueBridge, kind, account string) {
	h.t.Helper()
	f.edit(func() { f.button = true })
	h.syncNow(kind, account)
	h.accountSays(kind, account, "ok", "Read 8 devices, 2 rooms, 1 zone and 3 scenes.")
}

// TestHueConnects: a new account waits for the button on the bridge, and from
// then on speaks to that bridge alone.
func TestHueConnects(t *testing.T) {
	h, f, account := hueHome(t, "read")
	held := mustGet(t, h.ds, hueAccountKind, account).Properties
	if len(f.keys) != 1 || held["applicationKey"] != engine.Redacted || len(fmt.Sprint(held["certificate"])) != 64 {
		t.Fatalf("the bridge made the keys %v, and the account holds %v and %v", f.keys, held["applicationKey"], held["certificate"])
	}

	// Another bridge at the address is told nothing until the owner says it is
	// theirs, and it has never heard of the account.
	other := newHueBridge(t, false)
	h.patch(hueAccountKind, account, map[string]any{"address": other.URL})
	h.accountSays(hueAccountKind, account, "erroring", "What answers there is not the Hue Bridge this account was connected to")
	if other.asked != 0 {
		t.Fatalf("a bridge with another certificate was asked %d times", other.asked)
	}
	h.patch(hueAccountKind, account, map[string]any{"certificate": nil})
	h.syncNow(hueAccountKind, account)
	h.accountSays(hueAccountKind, account, "erroring", "The Hue Bridge does not know this account any more. Press the round button")
	if now := mustGet(t, h.ds, hueAccountKind, account).Properties; now["applicationKey"] != nil {
		t.Fatal("the key the bridge refused is still on the account")
	}
	h.press(other, hueAccountKind, account)

	// A bridge that turns away a key somebody typed is the one this account knows from
	// then on, as one that takes it is.
	typed := h.put(hueAccountKind, "", map[string]any{"address": f.URL, "applicationKey": "a-key-of-another-bridge"}).ID
	healthDrain(t, h.ds)
	h.accountSays(hueAccountKind, typed, "erroring", "The Hue Bridge does not know this account any more.")
	asked := other.asked
	h.patch(hueAccountKind, typed, map[string]any{"address": other.URL, "applicationKey": "a-key-of-another-bridge"})
	h.accountSays(hueAccountKind, typed, "erroring", "What answers there is not the Hue Bridge this account was connected to")
	if other.asked != asked {
		t.Fatal("the key went to a bridge with another certificate")
	}

	h.patch(hueAccountKind, account, map[string]any{"address": "bridge.example.com"})
	h.accountSays(hueAccountKind, account, "erroring", "Type the IP address of the Hue Bridge into Address, such as 192.168.1.20.")
	h.patch(hueAccountKind, account, map[string]any{"address": "192.168.1.20"})
	h.accountSays(hueAccountKind, account, "erroring", "The server's operator must add its address to SUBSTRATE_SANDBOX_EGRESS_ALLOW.")
}

// TestHueReadsAHome: the rooms, the devices and the scenes of a bridge are the
// smart home's, and what its sensors saw is kept by the bridge's own clock.
func TestHueReadsAHome(t *testing.T) {
	h, f, account := hueHome(t, "read")
	home := h.named(homeKind, "Home")
	h.says(home, map[string]any{"timezone": "Europe/Amsterdam"})
	living, hall := h.named(roomKind, "Living room"), h.named(roomKind, "Hall")
	h.says(living, map[string]any{"home": homeKind + "/" + home.ID})
	if n := countLive(t, h.ds, roomKind); n != 2 {
		t.Fatalf("the home has %d rooms, want 2: a zone is none", n)
	}
	owner := hueAccountKind + "/" + account
	for name, want := range map[string]map[string]any{
		"Hue Bridge": {"category": "hub", "online": true, "room": nil, "details": nil},
		"Floor lamp": {
			"category": "light", "on": true, "brightness": 40, "colorTemperature": 2730, "color": nil, "online": true, "controls": nil,
			"room": roomKind + "/" + living.ID, "manufacturer": "Example Lighting", "model": "Example color lamp", "account": owner,
		},
		"Reading lamp": {
			"category": "light", "on": false, "brightness": 100, "room": nil, "online": nil,
			"details": []any{map[string]any{"key": "effect", "name": "Effect", "value": "none", "choices": []any{"none", "candle"}}},
		},
		"Radio":     {"category": "outlet", "on": true, "brightness": nil, "online": false},
		"Ceiling 1": {"category": "light", "on": true, "brightness": 80, "part": "1", "room": roomKind + "/" + living.ID},
		"Ceiling 2": {"category": "light", "on": false, "brightness": 10, "part": "2"},
		"Hall sensor": {
			"category": "sensor", "motion": true, "battery": 87, "room": roomKind + "/" + hall.ID,
			"temperature": map[string]any{"unit": "Cel", "value": "21.49"}, "illuminance": map[string]any{"unit": "lx", "value": "16"},
			"since": map[string]any{"motion": "2026-04-01T08:00:00Z"},
			"details": []any{
				map[string]any{"key": "detecting", "name": "Motion detection", "value": "on", "choices": []any{"off", "on"}},
				map[string]any{"key": "sensitivity", "name": "Motion sensitivity", "value": "2"},
			},
		},
		"Front door": {
			"category": "sensor", "open": true, "on": nil, "since": map[string]any{"open": "2026-04-01T07:30:00Z"},
			"details": []any{map[string]any{"key": "tampered", "name": "Tampered with", "value": "no"}},
		},
		"Dimmer": {"category": "button", "battery": 54, "room": nil, "event": "button 2 long press", "eventAt": "2026-04-01T06:30:00Z"},
	} {
		h.says(h.device(name), want)
	}
	h.says(h.named(sceneKind, "Relax"), map[string]any{"account": owner, "room": roomKind + "/" + living.ID})
	h.says(h.named(sceneKind, "Bright (Downstairs)"), map[string]any{"room": nil})
	h.says(h.named(sceneKind, "Natural light"), map[string]any{"room": roomKind + "/" + living.ID})

	all := []string{homeKind, roomKind, deviceKind, sceneKind, hueRoomKind, hueDeviceKind, hueSceneKind}
	before := h.versions(all...)
	report := func(id, name string) map[string]any {
		return f.resource(name, id)[map[string]string{"temperature": "temperature", "light_level": "light"}[name]].(map[string]any)[name+"_report"].(map[string]any)
	}
	// A sensor that says the same again, or hardly another thing, writes nothing.
	f.edit(func() {
		maps.Copy(report("t-1", "temperature"), map[string]any{"temperature": 21.6, "changed": "2026-04-01T09:00:00Z"})
		maps.Copy(report("ll-1", "light_level"), map[string]any{"light_level": 12500, "changed": "2026-04-01T09:00:00Z"})
	})
	h.syncNow(hueAccountKind, account)
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("the same home read again wrote %v, was %v", after, before)
	}

	// A list that is not all the bridge has takes nothing away.
	whole := f.resources
	for said, change := range map[string]func(){
		"its list is empty": func() { f.resources = nil },
		"a service is busy": func() { f.resources, f.problems = whole[:4], []any{map[string]any{"description": "a service is busy"}} },
	} {
		f.edit(change)
		h.tick(hueAccountKind, account)
		f.edit(func() { f.resources, f.problems = whole, []any{} })
		h.accountSays(hueAccountKind, account, "erroring", "The Hue Bridge did not say all it has: "+said+".")
	}
	if after := h.versions(all...); !maps.Equal(before, after) {
		t.Fatalf("half an answer wrote %v, was %v", after, before)
	}

	// A room that goes in the Hue app leaves the room here, which may hold more
	// than Hue's lamps, and takes the lamps out of it.
	f.edit(func() {
		f.resource("room", "r-hall")["type"] = "gone"
		f.resource("room", "r-living")["metadata"].(map[string]any)["name"] = "Lounge"
		f.resource("device", "d-floor")["metadata"].(map[string]any)["name"] = "Arc lamp"
		report("t-1", "temperature")["temperature"] = 21.75
	})
	h.syncNow(hueAccountKind, account)
	h.says(h.device("Hall sensor"), map[string]any{"room": nil, "temperature": map[string]any{"unit": "Cel", "value": "21.75"}})
	h.says(h.device("Arc lamp"), map[string]any{"room": roomKind + "/" + living.ID})
	if n := countLive(t, h.ds, roomKind); n != 2 {
		t.Fatalf("the home has %d rooms, want the 2 it had", n)
	}
	h.named(roomKind, "Living room")

	// What was only Hue's goes with the account. The rooms are the owner's.
	h.disconnect(hueAccountKind, account)
	for kind, want := range map[string]int{homeKind: 1, roomKind: 2, deviceKind: 0, sceneKind: 0, hueRoomKind: 0, hueDeviceKind: 0, hueSceneKind: 0} {
		if n := countLive(t, h.ds, kind); n != want {
			t.Errorf("without the account there are %d %s, want %d", n, kind, want)
		}
	}
	h.says(h.named(roomKind, "Living room"), map[string]any{"providerRecords": nil})
}

// TestHueReadsTwoBridges: the bridge of a second account is in another home,
// called what the account is, and one that is connected again is in the home it
// was in.
func TestHueReadsTwoBridges(t *testing.T) {
	h, f, flat := hueHome(t, "read")
	holds := func(want map[string]int) {
		t.Helper()
		got := map[string]int{}
		named := func(room *substrate.Record) string {
			return fmt.Sprintf("%v in %v", room.Properties["name"], mustGet(t, h.ds, homeKind, refIDs(room, "home")[0]).Properties["name"])
		}
		for _, room := range listLive(t, h.ds, roomKind) {
			got[named(room)] = 0
		}
		for _, device := range listLive(t, h.ds, deviceKind) {
			if in := refIDs(device, "room"); len(in) == 1 {
				got[named(mustGet(t, h.ds, roomKind, in[0]))]++
			}
		}
		if !maps.Equal(got, want) || countLive(t, h.ds, homeKind) != 2 {
			t.Fatalf("in the %d homes there are %v, want %v in two", countLive(t, h.ds, homeKind), got, want)
		}
	}
	connect := func(name string) {
		t.Helper()
		account := h.put(hueAccountKind, "", map[string]any{"displayName": name, "address": f.URL}).ID
		healthDrain(t, h.ds)
		h.press(f, hueAccountKind, account)
	}
	connect("Cottage")
	holds(map[string]int{"Living room in Home": 4, "Hall in Home": 2, "Living room in Cottage": 4, "Hall in Cottage": 2})
	h.disconnect(hueAccountKind, flat)
	holds(map[string]int{"Living room in Home": 0, "Hall in Home": 0, "Living room in Cottage": 4, "Hall in Cottage": 2})
	connect("home")
	holds(map[string]int{"Living room in Home": 4, "Hall in Home": 2, "Living room in Cottage": 4, "Hall in Cottage": 2})
}

// TestHueReadsEachAccountByItself: the schedule asks the bridges of all accounts at once,
// and what one answers, or does not, is no other's trouble.
func TestHueReadsEachAccountByItself(t *testing.T) {
	h, fine, first := hueHome(t, "read")
	bridges, accounts := map[string]*hueBridge{first: fine}, []string{first}
	connect := func() *hueBridge {
		t.Helper()
		f := newHueBridge(t, false)
		f.edit(func() { f.keys = append(f.keys, "a-key-typed-by-hand") })
		account := h.put(hueAccountKind, "", map[string]any{"address": f.URL, "applicationKey": "a-key-typed-by-hand"}).ID
		healthDrain(t, h.ds)
		h.accountSays(hueAccountKind, account, "ok", "Read 8 devices")
		bridges[account], accounts = f, append(accounts, account)
		return f
	}
	padded, odd, down := connect(), connect(), connect()
	name := func(f *hueBridge, name string) {
		f.edit(func() { f.resource("device", "d-floor")["metadata"].(map[string]any)["name"] = name })
	}
	name(fine, "Reading corner")
	name(padded, "Window seat\x00\x00")
	odd.edit(func() { odd.resource("device", "d-floor")["services"] = 7 })
	down.edit(func() { down.down = true })

	// Each answers only once all were asked.
	var asked sync.WaitGroup
	asked.Add(len(bridges))
	for _, f := range bridges {
		var once sync.Once
		answer := f.Config.Handler
		f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(asked.Done)
			asked.Wait()
			answer.ServeHTTP(w, r)
		})
	}
	h.tick(hueAccountKind, accounts...)
	for account, want := range map[*hueBridge]string{
		fine: "ok: Read 8 devices", padded: "ok: Read 8 devices", down: "erroring: The Hue Bridge answered “try again later” (HTTP 503).",
		odd: "erroring: What it answered could not be read. Press Sync now to see why.",
	} {
		state, message, _ := strings.Cut(want, ": ")
		for _, id := range accounts {
			if bridges[id] == account {
				h.accountSays(hueAccountKind, id, state, message)
			}
		}
	}
	h.device("Reading corner")
	h.device("Window seat")
	if n := countLive(t, h.ds, hueDeviceKind); n != 4*8 {
		t.Fatalf("of four bridges there are %d devices, want all 32", n)
	}
}

// TestHueIsSetFromTheSmartHome: one request sets all that is asked of a lamp,
// and what was written for it is what the bridge says next.
func TestHueIsSetFromTheSmartHome(t *testing.T) {
	h, f, account := hueHome(t, "control")
	h.says(h.device("Floor lamp"), map[string]any{"controls": "[on brightness colortemperature color]"})
	h.says(h.device("Radio"), map[string]any{"controls": "[on]"})
	h.says(h.device("Front door"), map[string]any{"controls": nil})
	set := func(args map[string]any, sent ...string) {
		t.Helper()
		h.settled(h.do("controldevices", args), "done", "")
		f.wantSent(t, sent...)
	}
	set(map[string]any{"rooms": []any{"living room"}, "category": "light", "brightness": 50},
		`light l-floor {"dimming":{"brightness":50},"on":{"on":true}}`,
		`light l-panel-a {"dimming":{"brightness":50},"on":{"on":true}}`,
		`light l-panel-b {"dimming":{"brightness":50},"on":{"on":true}}`)
	h.says(h.device("Ceiling 2"), map[string]any{"on": true, "brightness": 50})
	set(map[string]any{"devices": []any{"Floor lamp"}, "color": "#ff0000"}, `light l-floor {"color":{"xy":{"x":0.7006,"y":0.2993}},"on":{"on":true}}`)
	h.says(h.device("Floor lamp"), map[string]any{"color": "#ff0000", "colorTemperature": nil})
	set(map[string]any{"devices": []any{"Radio"}, "on": false}, `light l-plug {"on":{"on":false}}`)
	// As warm as the lamp goes.
	set(map[string]any{"devices": []any{"Reading lamp"}, "colorTemperature": 1000}, `light l-reading {"color_temperature":{"mirek":454},"on":{"on":true}}`)
	h.says(h.device("Reading lamp"), map[string]any{"on": true, "colorTemperature": 2200})
	// What only this lamp has, and what only that sensor has.
	set(map[string]any{"devices": []any{"Reading lamp"}, "settings": map[string]any{"effect": "Candle"}}, `light l-reading {"effects":{"effect":"candle"}}`)
	h.says(h.device("Reading lamp"), map[string]any{"details": []any{map[string]any{
		"key": "effect", "name": "Effect", "value": "candle", "choices": []any{"none", "candle"}, "settable": true,
	}}})
	set(map[string]any{"devices": []any{"Hall sensor"}, "settings": map[string]any{"sensitivity": 4}}, `motion m-1 {"sensitivity":{"sensitivity":4}}`)
	set(map[string]any{"devices": []any{"Hall sensor"}, "settings": map[string]any{"detecting": false}}, `motion m-1 {"enabled":false}`)
	h.says(h.device("Hall sensor"), map[string]any{"controls": "[other]", "motion": nil})

	before := h.versions(deviceKind, hueDeviceKind)
	h.syncNow(hueAccountKind, account)
	if after := h.versions(deviceKind, hueDeviceKind); !maps.Equal(before, after) {
		t.Fatalf("a read after the commands wrote %v, was %v", after, before)
	}
	set(map[string]any{"devices": []any{"Floor lamp"}, "colorTemperature": 2700}, `light l-floor {"color_temperature":{"mirek":370},"on":{"on":true}}`)
	h.says(h.device("Floor lamp"), map[string]any{"color": nil, "colorTemperature": 2700})

	// The bridge takes what it is asked of a lamp that has no power, and says it
	// may not have worked.
	f.edit(func() { f.away["l-panel-a"], f.away["l-floor"] = true, true })
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Ceiling 1", "Ceiling 2"}, "on": false}),
		"done", "Ceiling 1: The Hue Bridge cannot reach it. It may be switched off at the wall.")
	h.says(h.device("Ceiling 1"), map[string]any{"on": true})
	h.says(h.device("Ceiling 2"), map[string]any{"on": false})
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Floor lamp"}, "on": false}),
		"failed", "Floor lamp: The Hue Bridge cannot reach it.")
	f.edit(func() { f.sent = nil })

	h.settled(h.do("runscene", map[string]any{"scene": "relax"}), "done", "")
	h.settled(h.do("runscene", map[string]any{"scene": "Natural light"}), "done", "")
	f.wantSent(t, `scene s-relax {"recall":{"action":"active"}}`, `smart_scene s-natural {"recall":{"action":"activate"}}`)
	h.says(h.device("Floor lamp"), map[string]any{"brightness": 25})
}

// TestHuecloud: the same bridge through Hue's cloud. Signing in has it make a
// key and reads the home, a lamp is set, and a connection Hue no longer takes
// says so until its owner signs in again.
func TestHuecloud(t *testing.T) {
	requirePython(t)
	t.Parallel()
	f := newHueBridge(t, true)
	h := &smartHouse{t: t, retry: &engine.TestClock{}, clock: &engine.TestClock{}}
	svc := newService(t, append(h.clocks(), engine.WithOAuth("test-state-key", oauthCallback, f.Client()))...)
	var err error
	if h.ds, err = enginetest.OAuthRepository(svc, testdb.Repository(t)); err != nil {
		t.Fatal(err)
	}
	install(t, h.ds, huecloudDir, func(docs []map[string]any) {
		rewriteOAuthEndpoints(t, docs, f.URL, "https://api.meethue.com")
	})
	installTriggers(t, h.ds, huecloudDir)
	h.put(huecloudConfigKind, "default", map[string]any{"clientId": "hue-app", "clientSecret": "hue-app-secret", "apiBase": f.URL})
	account := h.put(huecloudAccountKind, "", map[string]any{"access": "control"}).ID
	never := h.put(huecloudAccountKind, "", map[string]any{"displayName": "Second home"}).ID
	healthDrain(t, h.ds)
	signIn := func() {
		t.Helper()
		ctx, err := enginetest.OAuthSession(h.ds)
		if err != nil {
			t.Fatal(err)
		}
		consent, err := h.ds.StartOAuth(ctx, substrate.ActorPerson, vocabulary.RecordPath(huecloudAccountKind, account))
		if err != nil {
			t.Fatalf("start the consent: %v", err)
		}
		if _, err := enginetest.ConfirmOAuth(ctx, svc, h.ds, oauthState(t, consent), "code-123"); err != nil {
			t.Fatal(err)
		}
		healthDrain(t, h.ds)
		h.accountSays(huecloudAccountKind, account, "ok", "Read 8 devices, 2 rooms, 1 zone and 3 scenes.")
	}
	if got := mustGet(t, h.ds, huecloudAccountKind, account).Properties; got["syncState"] != nil {
		t.Fatalf("before its owner signed in the account says %v: %v", got["syncState"], got["syncMessage"])
	}
	signIn()
	h.says(h.device("Floor lamp"), map[string]any{
		"on": true, "account": huecloudAccountKind + "/" + account, "controls": "[on brightness colortemperature color]",
	})
	h.settled(h.do("controldevices", map[string]any{"devices": []any{"Floor lamp"}, "on": false}), "done", "")
	f.wantSent(t, `light l-floor {"on":{"on":false}}`)
	h.says(h.device("Floor lamp"), map[string]any{"on": false})

	rows := countLive(t, h.ds, hueDeviceKind)
	f.edit(func() { f.keys = nil })
	h.syncNow(huecloudAccountKind, account)
	h.accountSays(huecloudAccountKind, account, "erroring", "Philips Hue no longer accepts this connection. Connect the account again.")
	if _, held := mustGet(t, h.ds, huecloudAccountKind, account).Properties["applicationKey"]; held || len(f.keys) != 0 {
		t.Fatal("the key the bridge refused is still on the account, or another was made unasked")
	}
	if now := countLive(t, h.ds, hueDeviceKind); now != rows {
		t.Fatalf("a read that failed left %d rows of %d", now, rows)
	}
	signIn()
	if len(f.keys) != 1 || len(f.tokens) != 2 {
		t.Fatalf("signing in again made the keys %v of %d sign-ins, want one of the second", f.keys, len(f.tokens))
	}

	// The token alone is refused, as it is when the owner takes the access back
	// in the Hue app. Sync now can make no key then.
	f.edit(func() { f.tokens = nil })
	for range 2 {
		h.syncNow(huecloudAccountKind, account)
		h.accountSays(huecloudAccountKind, account, "erroring", "Connect the account again.")
	}

	// The clock leaves an account nobody signed in to alone.
	h.clock.Advance(16 * time.Minute)
	healthDrain(t, h.ds)
	if got := mustGet(t, h.ds, huecloudAccountKind, never).Properties; got["syncState"] != nil || got["lastSyncedAt"] != nil {
		t.Fatalf("the account nobody signed in to says %v", got)
	}

	h.disconnect(huecloudAccountKind, account)
	if n := countLive(t, h.ds, deviceKind) + countLive(t, h.ds, hueDeviceKind); n != 0 {
		t.Errorf("without the account there are %d devices", n)
	}
}
