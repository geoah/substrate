package kinds_test

import (
	"io/fs"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/vocabulary"
	"github.com/geoah/substrate/kinds"
)

// THE PROVIDERS HOLD ONE TEXT. A bundle imports no other bundle's module, so a
// module that several smart home providers run is kept once, and each manifest
// embeds a copy, which src/embed.py writes. A copy edited by hand, or left
// behind by an edit of the file, would ship one provider without a fix the
// others have.
func TestSmartHomeModulesAreOneText(t *testing.T) {
	sources := map[string]string{
		"homesync.py": smarthomePackage + "/src",
		"colors.py":   smarthomePackage + "/src",
		"hue_api.py":  "providers.substrate.reamde.dev/hue/src",
	}
	held := map[string][]string{}
	for _, d := range readTreeDocuments(t) {
		if d.Kind != vocabulary.DocBundle || !slices.Contains(asList(d.Data["requires"]), any(smarthomePackage)) {
			continue
		}
		for module, text := range asMapping(d.Data["modules"]) {
			held[module] = append(held[module], path.Base(d.ID))
			source := sources[module]
			if source == "" {
				continue
			}
			raw, err := fs.ReadFile(kinds.All(), source+"/"+module)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := text.(string); strings.Trim(got, "\n") != strings.Trim(string(raw), "\n") {
				t.Errorf("%s: its %s is not what %s holds; run kinds/%s/src/embed.py", d.ID, module, source, smarthomePackage)
			}
		}
	}
	for module, bundles := range held {
		slices.Sort(bundles)
		if len(bundles) > 1 && sources[module] == "" {
			t.Errorf("%v each hold %s, which no source is kept of", bundles, module)
		}
	}
	for module, want := range map[string][]string{
		"homesync.py": {"aqara", "homekit", "hue", "huecloud", "matter", "switchbot", "unifi"},
		"colors.py":   {"hue", "huecloud", "matter"},
		"hue_api.py":  {"hue", "huecloud"},
	} {
		if !slices.Equal(held[module], want) {
			t.Errorf("%v hold %s, want %v", held[module], module, want)
		}
	}
}

// A SETTING IS SPELLED ONE WAY. What a scene, an automation and a command say
// of a device is one block, written out in three kinds. The assistant's tool
// takes each setting as an argument, a device has the property that shows it
// once it has landed, and `controls` names it in lower case, the only way an
// enum may spell it. What only some devices take is in one list beside that,
// which a device's controls say `other` for. So is what sort of thing a device
// is: the tools are asked for the sorts a device may be.
func TestSmartHomeSettingsAreOneBlock(t *testing.T) {
	declared := map[string]map[string]any{}
	arguments := map[string]map[string]map[string]any{}
	for _, d := range readTreeDocuments(t) {
		name, ok := strings.CutPrefix(d.ID, smarthomePackage+"/")
		switch {
		case !ok:
		case d.Kind == vocabulary.DocKind:
			declared[name] = asMapping(d.Data["properties"])
		case d.Kind == vocabulary.DocFunction:
			arguments[name] = map[string]map[string]any{}
			for _, v := range asList(d.Data["arguments"]) {
				argument, _ := asMapping(v)["name"].(string)
				arguments[name][argument] = asMapping(v)
			}
		}
	}
	setting := arguments["controldevices"]
	settings := func(kind string) map[string]any {
		return asMapping(asMapping(declared[kind]["devices"])["properties"])
	}
	want := settings("scene")
	if len(want) == 0 {
		t.Fatal("a scene says nothing of how its devices end up")
	}
	for _, kind := range []string{"automation", "command"} {
		if got := settings(kind); !reflect.DeepEqual(got, want) {
			t.Errorf("%s sets a device with\n%v\nand a scene with\n%v", kind, got, want)
		}
	}
	// What only some devices take goes by its name where a person writes it, and
	// by the key that never changes where a provider reads it.
	for kind, said := range map[string]string{"scene": "name", "automation": "name", "command": "key"} {
		fields := slices.Sorted(maps.Keys(asMapping(asMapping(declared[kind]["settings"])["fields"])))
		if want := []string{"device", said, "value"}; !slices.Equal(fields, want) {
			t.Errorf("a %s sets the rest with %v, want %v", kind, fields, want)
		}
	}
	device := declared["device"]
	names := []string{"other"}
	for name, v := range want {
		names = append(names, strings.ToLower(name))
		datatype := asMapping(v)["type"]
		if got := asMapping(device[name])["type"]; got != datatype {
			t.Errorf("a scene sets %s, a %v, and a device shows it as %v", name, datatype, got)
		}
		if got := setting[name]["type"]; got != datatype {
			t.Errorf("a scene sets %s, a %v, and control_devices takes it as %v", name, datatype, got)
		}
	}
	// YAML ends an unquoted text at " #", so a description that names #rrggbb
	// loses it without quotes, and the assistant is left to guess.
	for where, color := range map[string]any{
		"a scene":         want["color"],
		"a device":        device["color"],
		"control_devices": setting["color"],
	} {
		if text, _ := asMapping(color)["description"].(string); !strings.Contains(text, "#rrggbb") {
			t.Errorf("%s says of its color %q, and not how one is spelled", where, text)
		}
	}
	valuesOf := func(property any) []string {
		var out []string
		for _, v := range asList(asMapping(property)["values"]) {
			// A property gives each value with its label, and an argument alone.
			value, ok := v.(string)
			if !ok {
				value, _ = asMapping(v)["value"].(string)
			}
			out = append(out, value)
		}
		return out
	}
	sorts := valuesOf(device["category"])
	if said := valuesOf(arguments["homestatus"]["category"]); !slices.Equal(said, sorts) {
		t.Errorf("home_status says the sorts %v, and a device is one of %v", said, sorts)
	}
	for _, sort := range valuesOf(setting["category"]) {
		if !slices.Contains(sorts, sort) {
			t.Errorf("control_devices sets every %s, which no device is", sort)
		}
	}
	controls := valuesOf(device["controls"])
	slices.Sort(names)
	slices.Sort(controls)
	if !slices.Equal(controls, names) {
		t.Errorf("a device's controls are %v, want one for each setting: %v", controls, names)
	}
	for _, reading := range valuesOf(declared["automation"]["reading"]) {
		// Another reading is one of the device's details, which `detail` names.
		if _, ok := device[reading]; !ok && reading != "other" {
			t.Errorf("an automation watches %s, which a device does not have", reading)
		}
	}
}

// THE TABS READ WHAT IS DECLARED. The engine admits any JSON as a view's
// filter, and one that asks for a category nobody declares is an empty tab
// that says nothing of why.
func TestSmartHomeViewsReadWhatIsDeclared(t *testing.T) {
	cat := shippedCatalog(t)
	reg := loadSeed(t)
	if err := installClosure(reg, bundlesByID(cat), shippedBundle(t, cat, smarthomePackage), map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	for id, view := range shippedRecords(t, collectionViewKind, smarthomePackage) {
		declaration, _ := asMapping(view["appliesTo"])["ref"].(string)
		kind, ok := reg.ByIdentity(strings.TrimPrefix(declaration, "substrate.reamde.dev/core/kind/"))
		if !ok || !strings.HasPrefix(id, smarthomePackage+"/"+kind.Name+"-") {
			t.Errorf("%s: applies to %q, and its id names another kind", id, declaration)
			continue
		}
		checkShippedView(t, reg, id, view)
		for name, raw := range asMapping(view["where"]) {
			var declared []string
			if prop := kind.Props[name]; prop != nil {
				declared = prop.ValueStrings()
			}
			cond := asMapping(raw)
			asked := asList(cond["in"])
			if one, ok := cond["eq"]; ok {
				asked = append(asked, one)
			}
			for _, value := range asked {
				if word, ok := value.(string); ok && !slices.Contains(declared, word) {
					t.Errorf("%s: asks for a %s of %q, and %s declares %v", id, name, word, declaration, declared)
				}
			}
		}
	}
}

// A PROVIDER SETS WHAT IT IS ASKED TO AND DECIDES NOTHING ABOUT THE HOME
// (record 0375). Its adapter hands its rows to the catalogue's `adopt`, so a
// provider writes no record of the catalogue but the command it answers. Its
// trigger takes the commands of its own accounts alone, an account is read
// only until its owner says otherwise, and the assistant is offered the
// catalogue's tools and none of a provider's.
func TestSmartHomeProvidersAnswerTheirOwnCommands(t *testing.T) {
	const command = smarthomePackage + "/command"
	cat := shippedCatalog(t)
	providers := 0
	for _, b := range cat.Bundles() {
		if !slices.Contains(b.Requires, smarthomePackage) {
			continue
		}
		providers++
		reg := loadSeed(t)
		if err := installClosure(reg, bundlesByID(cat), b, map[string]bool{}); err != nil {
			t.Fatal(err)
		}
		var adapters, answerers []string
		for _, id := range b.Closure.Functions {
			fn, err := reg.ResolveFunction(id)
			if err != nil {
				t.Fatalf("%s did not install: %v", id, err)
			}
			if fn.Offer != nil {
				t.Errorf("%s offers itself to agents", id)
			}
			if slices.Contains(fn.Caps.Call, smarthomePackage+"/adopt") {
				adapters = append(adapters, id)
			}
			for _, kind := range fn.Caps.Emit {
				switch pkg := vocabulary.KindPackage(kind); {
				case kind == command:
					answerers = append(answerers, id)
				case pkg != b.ID && (pkg == smarthomePackage || !slices.Contains(b.Requires, pkg)):
					t.Errorf("%s writes %s", id, kind)
				}
			}
		}
		if len(adapters) != 1 || len(answerers) != 1 {
			t.Fatalf("%s: %v call adopt and %v answer commands, want one of each", b.ID, adapters, answerers)
		}

		account := b.ID + "/account"
		k, ok := b.Kind(account)
		if !ok {
			t.Fatalf("%s has no account kind", b.ID)
		}
		access := asMapping(asMapping(k.Definition["properties"])["access"])
		if access["default"] != "read" || access["writer"] != "person" {
			t.Errorf("%s: access is %v by default and written by %v, want read and person", account, access["default"], access["writer"])
		}
		// The console files a bool of an account under what it brings in, and
		// makes no account while all of those are off. These bring in all there
		// is, so whatever else one asks its owner is a choice, not a switch.
		for name, p := range asMapping(k.Definition["properties"]) {
			if asMapping(p)["type"] == "bool" && name != "syncPaused" {
				t.Errorf("%s: %s is a switch, so the console makes no account until its owner turns it on", account, name)
			}
		}

		asked := 0
		triggers := decodeRecords(t, kinds.All(), b.ID+"/triggers.yaml", vocabulary.CoreKind("trigger"))
		for id, trigger := range triggers {
			record := asMapping(asMapping(trigger["source"])["record"])
			if !slices.Contains(asList(record["kinds"]), any(command)) {
				continue
			}
			asked++
			when, _ := record["when"].(string)
			if !strings.Contains(when, `startsWith("`+account+`/")`) {
				t.Errorf("%s takes the commands of other accounts than its own: %s", id, when)
			}
		}
		if asked == 0 {
			t.Errorf("%s has no trigger on a command", b.ID)
		}
	}
	if providers == 0 {
		t.Fatalf("no shipped package requires %s", smarthomePackage)
	}
}
