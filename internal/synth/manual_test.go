package synth

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// The kinds the manual records are, the first-party ones every repository
// names the same way (decision record 0192).
const (
	labResultKind   = "substrate.reamde.dev/health/labresult"
	observationKind = "substrate.reamde.dev/observations/observation"
	sourceKind      = "substrate.reamde.dev/observations/source"
	metricPath      = "substrate.reamde.dev/observations/metric/"
)

// catalogueCodes is every code each shipped metric lists, by metric id, from
// the Health catalogue.
func catalogueCodes(t *testing.T) map[string]map[string]bool {
	t.Helper()
	out := map[string]map[string]bool{}
	for _, file := range []string{"metrics.yaml", "lab_metrics.yaml"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "kinds", "substrate.reamde.dev", "health", file))
		if err != nil {
			t.Fatal(err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		for {
			var doc struct {
				Metadata struct{ ID string } `yaml:"metadata"`
				Data     struct {
					Properties struct {
						Codes []struct{ Code string } `yaml:"codes"`
					} `yaml:"properties"`
				} `yaml:"data"`
			}
			if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				t.Fatal(err)
			}
			out[doc.Metadata.ID] = map[string]bool{}
			for _, c := range doc.Data.Properties.Codes {
				out[doc.Metadata.ID][c.Code] = true
			}
		}
	}
	return out
}

// manualDocs decodes the manual emitter's labs.yaml for the range o names.
func manualDocs(t *testing.T, o Options) []map[string]any {
	t.Helper()
	p, err := NewPersona(o)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Manual{}.Emit(p)
	if err != nil {
		t.Fatal(err)
	}
	var docs []map[string]any
	dec := yaml.NewDecoder(bytes.NewReader(out.Files[0].Body))
	for {
		var doc map[string]any
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				return docs
			}
			t.Fatal(err)
		}
		docs = append(docs, doc)
	}
}

// The hand-entered records in the shapes Health declares: a lab
// result's code is one its metric lists, each reference range bound a
// quantity, a US panel in mg/dL on the mass twins for convertlab to bridge,
// and the hotel weigh-in held for the day like the catalogue's body gauges.
func TestManualWritesTheLabsCataloguesShapes(t *testing.T) {
	t.Parallel()
	codes := catalogueCodes(t)
	var results, mass, weighIns int
	for _, doc := range manualDocs(t, Options{}) {
		kind, _ := doc["kind"].(string)
		props := doc["data"].(map[string]any)["properties"].(map[string]any)
		id := doc["metadata"].(map[string]any)["id"]
		switch kind {
		case labResultKind:
			results++
			metric := strings.TrimPrefix(props["metric"].(map[string]any)["ref"].(string), metricPath)
			if !strings.HasPrefix(metric, "labs/") {
				t.Errorf("%s is a lab result on %s, outside the lab metric namespace", id, metric)
			}
			code := props["coding"].(map[string]any)["code"].(string)
			if !codes[metric][code] {
				t.Errorf("%s codes %s, which %s does not list", id, code, metric)
			}
			for _, rr := range props["referenceRanges"].([]any) {
				rng := rr.(map[string]any)
				if _, ok := rng["unit"]; ok {
					t.Errorf("%s has a range with a unit beside its bounds: %v", id, rng)
				}
				for _, bound := range []string{"low", "high"} {
					if v, ok := rng[bound]; ok {
						q, _ := v.(map[string]any)
						if q["value"] == nil || q["unit"] == nil {
							t.Errorf("%s range %s is %v, want a quantity", id, bound, v)
						}
					}
				}
			}
			if v := props["value"].(map[string]any); strings.HasSuffix(metric, "_mass") && v["unit"] == "mg/dL" {
				mass++
			}
		case observationKind:
			weighIns++
			if props["hold"] != "PT0S" {
				t.Errorf("the hotel weigh-in %s holds %v, want PT0S", id, props["hold"])
			}
			if ref := props["metric"].(map[string]any)["ref"]; ref != metricPath+"health/body_mass" {
				t.Errorf("the hotel weigh-in %s is on %v, want health/body_mass", id, ref)
			}
		default:
			if kind != sourceKind && kind != "substrate.reamde.dev/health/labreport" {
				t.Errorf("%s is a %s, which the manual records never are", id, kind)
			}
		}
	}
	if results < 30 || mass < 5 || weighIns != 1 {
		t.Errorf("%d lab results (%d in mg/dL on a mass twin) and %d weigh-ins", results, mass, weighIns)
	}
}

// A source's class says what sort of source it is, from the source kind's
// own values: a lab is `lab` and the hand entry `manual`, so an app that
// filters sources by class finds them.
func TestManualSourcesCarryTheirClass(t *testing.T) {
	t.Parallel()
	classes := map[string]string{}
	for _, doc := range manualDocs(t, Options{}) {
		if doc["kind"] != sourceKind {
			continue
		}
		id := doc["metadata"].(map[string]any)["id"].(string)
		classes[id], _ = doc["data"].(map[string]any)["properties"].(map[string]any)["class"].(string)
	}
	if classes[ManualID("manual")] != "manual" {
		t.Errorf("the hand entry is class %q, want manual", classes[ManualID("manual")])
	}
	labs := 0
	for id, class := range classes {
		if id == ManualID("manual") {
			continue
		}
		labs++
		if class != "lab" {
			t.Errorf("lab %s is class %q, want lab", id, class)
		}
	}
	if labs == 0 {
		t.Fatal("no lab source written")
	}
}

// The hotel weigh-in is on the trip's third day, and only a range holding
// that day writes it, though a range holding any trip day keeps the trip.
func TestManualWeighsInAtTheHotelInsideTheRange(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		start Date
		want  int
	}{
		{NewDate(2026, time.September, 22), 1},
		{NewDate(2026, time.September, 23), 0},
	} {
		weighIns := 0
		for _, doc := range manualDocs(t, Options{Start: c.start, End: NewDate(2026, time.September, 30)}) {
			if id := doc["metadata"].(map[string]any)["id"]; id == ManualID("manual/2026-09-22-weight") {
				weighIns++
			}
		}
		if weighIns != c.want {
			t.Errorf("a range from %s writes %d hotel weigh-ins, want %d", c.start, weighIns, c.want)
		}
	}
}
