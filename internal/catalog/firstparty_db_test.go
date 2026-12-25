package catalog_test

// The first-party catalogues through the provider door (decision record
// 0192): an install brings every published package it requires, a package
// that declares no kinds lands its records, and a shipped trigger never takes
// an id another package's callable holds.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"gopkg.in/yaml.v3"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	applehealthID = "providers.substrate.reamde.dev/applehealth"
	environmentID = "substrate.reamde.dev/environment"
	clinicalID    = "substrate.reamde.dev/clinical"
	routinesID    = "substrate.reamde.dev/routines"
	todayID       = "substrate.reamde.dev/today"
)

// requirePublishedInstall fails unless pkg is installed in ds as a published
// package at the version the catalog ships, its kind published with it.
func requirePublishedInstall(t *testing.T, c *catalog.Catalog, ds substrate.Dataset, pkg, kind string) {
	t.Helper()
	b, ok := c.ByID(pkg)
	if !ok {
		t.Fatalf("the shipped catalog does not serve %s", pkg)
	}
	if got := sourceOf(t, ds, kindPackageRef, pkg); got != vocabulary.SourcePublished {
		t.Errorf("%s package source = %q, want %q", pkg, got, vocabulary.SourcePublished)
	}
	if kind != "" {
		if got := sourceOf(t, ds, kindKindRef, kind); got != vocabulary.SourcePublished {
			t.Errorf("%s source = %q, want %q", kind, got, vocabulary.SourcePublished)
		}
	}
	st, err := ds.(bundleStatuser).BundleStatus(context.Background(), pkg)
	if err != nil {
		t.Fatalf("bundle status %s: %v", pkg, err)
	}
	if !st.Installed || st.ShippedVersion != b.Version {
		t.Errorf("%s status: installed %v, shippedVersion %d; want installed at the shipped %d", pkg, st.Installed, st.ShippedVersion, b.Version)
	}
}

// Installing a provider on a repository without the health catalogue its
// adapter writes installs health first, published and stamped as the
// catalog's own install would leave it, metric records included; and labs,
// a catalogue that requires health, brings it the same way.
func TestAnInstallBringsThePublishedPackagesItRequires(t *testing.T) {
	ctx := context.Background()
	c := loadCatalog(t)

	t.Run("applehealth", func(t *testing.T) {
		ds := newDataset(t)
		if _, err := ds.KindByRef(ctx, healthID+"/sleep"); !errors.Is(err, substrate.ErrNotFound) {
			t.Fatalf("a fresh repository already declares health: %v", err)
		}
		if _, _, err := c.Install(ctx, substrate.ActorPerson, applehealthID, ds); err != nil {
			t.Fatalf("install %s without health: %v", applehealthID, err)
		}
		requirePublishedInstall(t, c, ds, healthID, healthID+"/sleep")
		// health requires routines for the trait its medication schedule
		// binds, so the same install brings that too.
		requirePublishedInstall(t, c, ds, routinesID, routinesID+"/routinelog")
		requirePublishedInstall(t, c, ds, healthID, healthID+"/medicationschedule")
		requirePublishedInstall(t, c, ds, applehealthID, applehealthID+"/metricbatch")
		if _, err := ds.Get(ctx, metricKind, "health/heart_rate"); err != nil {
			t.Errorf("the health metric records did not land with it: %v", err)
		}
	})

	t.Run("labs", func(t *testing.T) {
		ds := newDataset(t)
		if _, _, err := c.Install(ctx, substrate.ActorPerson, labsID, ds); err != nil {
			t.Fatalf("install %s without health: %v", labsID, err)
		}
		requirePublishedInstall(t, c, ds, healthID, healthID+"/workout")
		requirePublishedInstall(t, c, ds, labsID, labsID+"/labresult")
		// Taking labs again finds health in place and changes nothing.
		head, err := ds.Head(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Install(ctx, substrate.ActorPerson, labsID, ds); err != nil {
			t.Fatalf("re-install %s: %v", labsID, err)
		}
		if after, err := ds.Head(ctx); err != nil || after != head {
			t.Errorf("re-installing labs moved the head %d -> %d (%v)", head.Seq, after.Seq, err)
		}
	})

	// clinical requires labs, which requires health: one install brings all
	// three (decision record 0193).
	t.Run("clinical", func(t *testing.T) {
		ds := newDataset(t)
		if _, _, err := c.Install(ctx, substrate.ActorPerson, clinicalID, ds); err != nil {
			t.Fatalf("install %s without labs or health: %v", clinicalID, err)
		}
		requirePublishedInstall(t, c, ds, healthID, healthID+"/workout")
		requirePublishedInstall(t, c, ds, labsID, labsID+"/labreport")
		requirePublishedInstall(t, c, ds, clinicalID, clinicalID+"/encounter")
	})
}

// A CLINICAL RECORD LANDS IN EVERY SHAPE A PROVIDER WRITES (decision record
// 0193): a practice, a consultation whose coded entries keep their codes and
// which names the lab report filed at it, a condition recorded at it, a
// prescribed medicine and one issue of it, and a document, a message, an
// allergy, a vaccination, an appointment, a referral and a registration.
func TestClinicalRecordsLand(t *testing.T) {
	t.Run("separate catalogues", func(t *testing.T) { checkClinicalRecords(t, clinicalID, labsID) })
	t.Run("health alone", func(t *testing.T) { checkClinicalRecords(t, healthID, healthID) })
}

func checkClinicalRecords(t *testing.T, recordsPkg, reportsPkg string) {
	t.Helper()
	ctx := context.Background()
	ds := newDataset(t)
	c := loadCatalog(t)
	if _, _, err := c.Install(ctx, substrate.ActorPerson, recordsPkg, ds); err != nil {
		t.Fatalf("install %s: %v", recordsPkg, err)
	}
	kind := func(name string) string { return recordsPkg + "/" + name }
	put := func(k, id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: k, ID: id, Properties: props}); err != nil {
			t.Fatalf("put %s/%s: %v", k, id, err)
		}
	}
	practice := kind("organization") + "/" + fid("ods/A12345")
	consultation := kind("encounter") + "/" + fid("gp/c1")
	put(kind("organization"), fid("ods/A12345"), map[string]any{
		"name": "Riverside Medical Practice", "type": "gppractice",
		"identifiers": []any{map[string]any{
			"system": "https://fhir.nhs.uk/Id/ods-organization-code", "value": "A12345", "label": "ODS code",
		}},
		"address": map[string]any{"lines": []any{"1 River Road"}, "city": "London", "postalCode": "N1 1AA"},
		"phone":   "(020) 7946 0958",
	})
	put(kind("patient"), fid("nhs"), map[string]any{
		"service": "NHS England", "name": "Ada Example", "birthDate": "1990-01-01", "gender": "female",
		"identifiers": []any{map[string]any{"system": "https://fhir.nhs.uk/Id/nhs-number", "value": "9990000000", "label": "NHS number"}},
		"practice":    practice, "pharmacy": practice, "registeredAt": "2024-01-10",
	})
	put(reportsPkg+"/labreport", fid("gp/r1"), map[string]any{"lab": "Riverside Medical Practice", "at": "2026-03-02T09:30:00Z"})
	put(kind("encounter"), fid("gp/c1"), map[string]any{
		"at": "2026-03-02T09:30:00Z", "summary": "Blood pressure review", "type": "Face to face consultation",
		"class": "inperson", "status": "finished", "precision": "time", "organization": practice,
		"participants": []any{map[string]any{"name": "Dr Example", "role": "Dr"}},
		"entries": []any{map[string]any{
			"section": "Examination", "term": "O/E - blood pressure reading", "text": "128/82", "upstreamId": "e1",
			"coding": map[string]any{
				"system": "http://snomed.info/sct", "code": "163020007", "descriptionId": "254063019",
				"display": "O/E - blood pressure reading",
			},
		}},
		"text":        "**Examination**\n\nO/E - blood pressure reading: 128/82",
		"reports":     []any{reportsPkg + "/labreport/" + fid("gp/r1")},
		"appointment": kind("appointment") + "/" + fid("gp/ap1"),
		"revision":    1,
	})
	put(kind("condition"), fid("gp/p1"), map[string]any{
		"name": "Essential hypertension", "at": "2026-03-02T00:00:00Z", "precision": "day", "clinicalStatus": "active",
		"category": "problemlistitem", "verificationStatus": "confirmed", "significance": "major",
		"encounter": consultation, "organization": practice,
	})
	put(kind("allergy"), fid("gp/a1"), map[string]any{
		"name": "Allergy to penicillin", "substance": "penicillin", "type": "allergy", "category": "medication",
		"criticality": "high", "clinicalStatus": "active", "at": "2015-06-01T00:00:00Z", "precision": "year",
		"reactions": []any{map[string]any{"manifestation": "Hives", "severity": "moderate"}},
	})
	put(kind("immunization"), fid("gp/i1"), map[string]any{
		"name": "Influenza vaccination", "status": "completed", "doseNumber": "1", "at": "2025-10-01T10:00:00Z",
	})
	put(kind("medicationrequest"), fid("gp/m1"), map[string]any{
		"medication": "Amlodipine 5mg tablets", "dosage": "One tablet once a day", "quantity": "28 tablets",
		"course": "continuous", "intent": "plan", "status": "active", "at": "2026-03-02T09:40:00Z",
		"organization": practice,
	})
	put(kind("medicationdispense"), fid("eps/X1/1"), map[string]any{
		"medication": "Amlodipine 5mg tablets", "quantity": "28 tablets", "status": "completed", "sourceStatus": "Dispensed",
		"prescription": "X1", "request": kind("medicationrequest") + "/" + fid("gp/m1"), "pharmacy": practice,
		"at": "2026-03-04T12:00:00Z", "issuedAt": "2026-03-03T10:00:00Z", "statusAt": "2026-03-04T12:00:00Z",
	})
	put(kind("appointment"), fid("gp/ap1"), map[string]any{
		"name": "Telephone appointment", "status": "fulfilled", "channel": "telephone",
		"at": "2026-03-02T09:30:00Z", "endsAt": "2026-03-02T09:40:00Z", "phone": "07700 900123",
	})
	put(kind("referral"), fid("ers/1"), map[string]any{
		"specialty": "Cardiology", "status": "active", "priority": "routine", "at": "2026-03-02T10:00:00Z",
		"plannedWait": "P18W", "typicalWait": "P20W", "estimatedTreatmentAt": "2026-07-01", "waitsAsOf": "2026-03-01",
	})
	put(kind("document"), fid("gp/d1"), map[string]any{
		"name": "Discharge summary", "type": "Letter", "at": "2026-02-20T00:00:00Z", "precision": "day",
		"text": "Discharged home.", "status": "current", "encounter": consultation,
	})
	put(kind("communication"), fid("app/1"), map[string]any{
		"sender": "Riverside Medical Practice", "topic": "Blood test results",
		"body": "Your blood test results are back.", "at": "2026-03-05T08:00:00Z",
	})

	row, err := ds.Get(ctx, kind("encounter"), fid("gp/c1"))
	if err != nil {
		t.Fatalf("read the consultation back: %v", err)
	}
	entries, _ := row.Properties["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("the consultation holds %d entries, want 1: %v", len(entries), row.Properties["entries"])
	}
	coding, _ := entries[0].(map[string]any)["coding"].(map[string]any)
	if coding["code"] != "163020007" {
		t.Errorf("the entry's code did not survive the write: %v", entries[0])
	}
	if row.Title != "Blood pressure review" {
		t.Errorf("the consultation titles itself %q, want its summary", row.Title)
	}
}

// A catalogue that declares no kinds, only metric records, installs with an
// empty `installs:` and lands its records under the seeded metric kind.
func TestAPackageThatDeclaresNoKindsInstallsItsRecords(t *testing.T) {
	ctx := context.Background()
	ds := newDataset(t)
	c := loadCatalog(t)
	if _, _, err := c.Install(ctx, substrate.ActorPerson, environmentID, ds); err != nil {
		t.Fatalf("install %s: %v", environmentID, err)
	}
	requirePublishedInstall(t, c, ds, environmentID, "")
	for _, id := range []string{
		"environment/air_temperature", "environment/relative_humidity", "environment/illuminance",
		"environment/atmospheric_pressure", "environment/energy", "environment/power",
		"environment/pm25", "environment/carbon_dioxide",
	} {
		if _, err := ds.Get(ctx, metricKind, id); err != nil {
			t.Errorf("the %s metric did not land: %v", id, err)
		}
	}
	st, err := ds.(bundleStatuser).BundleStatus(ctx, environmentID)
	if err != nil {
		t.Fatal(err)
	}
	if st.Kinds != 0 {
		t.Errorf("%s holds %d kinds, want none", environmentID, st.Kinds)
	}
}

// THE TODAY CATALOGUE INSTALLS WHERE NO TASKS PACKAGE IS, AND ITS
// INSTRUCTIONS ARE THE OWNER'S TO CHANGE. An app publishes `tasks` through
// the project's authority document, so no shipped bundle owns it and today
// requires nothing: a reference to a task is pinned at core's lifecycle
// trait and its functions name the tasks kinds by a glob. It ships the
// assistant's standing instructions as records of the seeded llm package's
// kind, which an install writes and a later install leaves alone once the
// owner has edited or retired one (decision record 0191). What it asks a
// model for runs on its own agents, the preparer and the checker, never the
// assistant: a preparation reaches one of them by its reason.
func TestTheTodayCatalogueInstallsWithoutTasksAndKeepsTheOwnersInstructions(t *testing.T) {
	ctx := context.Background()
	c := loadCatalog(t)
	ds := newDataset(t)
	if _, err := ds.KindByRef(ctx, "substrate.reamde.dev/tasks/task"); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("a fresh repository already declares the tasks package: %v", err)
	}
	if _, _, err := c.Install(ctx, substrate.ActorPerson, todayID, ds); err != nil {
		t.Fatalf("install %s on a repository without tasks: %v", todayID, err)
	}
	requirePublishedInstall(t, c, ds, todayID, todayID+"/advice")
	const (
		instructionKind = "substrate.reamde.dev/llm/instruction"
		triggerKind     = "substrate.reamde.dev/core/trigger"
		moss            = "substrate.reamde.dev/core/agent/substrate.reamde.dev/assistant/moss"
	)
	shipped := []string{
		"today-suggest", "today-suggested-task", "today-add", "today-correct", "today-existing", "today-urgent",
		"today-durations", "today-dates", "today-object-once", "today-sources", "today-voice", "today-glance",
	}
	for _, id := range shipped {
		row, err := ds.Get(ctx, instructionKind, id)
		if err != nil {
			t.Fatalf("the instruction %s did not land: %v", id, err)
		}
		agent, _ := row.Properties["agent"].(map[string]any)
		if agent["ref"] != moss || row.Properties["source"] != "import" || row.Properties["active"] != true {
			t.Errorf("%s: agent %v, source %v, active %v; want the assistant's, imported and active", id, agent["ref"], row.Properties["source"], row.Properties["active"])
		}
	}
	for id, callable := range map[string]string{
		"today-fade-daily":                   "substrate.reamde.dev/core/function/" + todayID + "/fade",
		"today-prepare-morning":              "substrate.reamde.dev/core/function/" + todayID + "/prepare",
		"today-prepare-on-meeting":           "substrate.reamde.dev/core/function/" + todayID + "/prepare",
		"today-prepare-on-urgent":            "substrate.reamde.dev/core/function/" + todayID + "/prepare",
		"today-preparer-on-preparation":      "substrate.reamde.dev/core/agent/" + todayID + "/preparer",
		"today-checker-on-preparation":       "substrate.reamde.dev/core/agent/" + todayID + "/checker",
		"today-urgentchecker-on-preparation": "substrate.reamde.dev/core/agent/" + todayID + "/urgentchecker",
		"today-stamp-on-urgentcheck":         "substrate.reamde.dev/core/function/" + todayID + "/stampurgent",
		"today-stamp-on-origin":              "substrate.reamde.dev/core/function/" + todayID + "/stamporigin",
	} {
		row, err := ds.Get(ctx, triggerKind, id)
		if err != nil {
			t.Fatalf("the trigger %s did not land: %v", id, err)
		}
		if got, _ := row.Properties["callable"].(map[string]any); got["ref"] != callable {
			t.Errorf("%s calls %v, want %s", id, got["ref"], callable)
		}
	}
	// A preparation runs one agent, never two: the three guards part on
	// its reason, and the calendar trigger leaves an event that was called
	// off alone (the provider's word for it, spelled in two parts for this
	// file's speller).
	for id, want := range map[string]string{
		"today-preparer-on-preparation":      `record.properties.reason == "meeting"`,
		"today-checker-on-preparation":       `record != null && record.properties.reason == "check"`,
		"today-urgentchecker-on-preparation": `record != null && record.properties.reason == "urgent"`,
		"today-prepare-on-meeting":           `record.properties.status == "cancel` + `led"`,
	} {
		row, err := ds.Get(ctx, triggerKind, id)
		if err != nil {
			t.Fatalf("the trigger %s did not land: %v", id, err)
		}
		source, _ := row.Properties["source"].(map[string]any)
		arm, _ := source["record"].(map[string]any)
		if when, _ := arm["when"].(string); !strings.Contains(when, want) {
			t.Errorf("%s is guarded by %q, want it to hold %s", id, when, want)
		}
	}

	// WHAT VERSION 8 ADDS LANDS HERE TOO, WITHOUT TASKS (proposal 111). A
	// session is its reader's to name and a receipt the app's, so a person
	// writes each under an id of their own choosing. The engine holds what
	// the declarations say: a session's last line to 280 characters, its
	// time of last activity under the trait's own `at` (a binding moves a
	// temporal point onto no other name, so `activeAt` is not a property),
	// a receipt to no task at all, since it outlives one, and the address
	// that starts a session to holding the place its brief goes.
	for _, kind := range []string{"session", "receipt"} {
		if _, err := ds.KindByRef(ctx, todayID+"/"+kind); err != nil {
			t.Fatalf("the kind %s did not land: %v", kind, err)
		}
	}
	put := func(kind, id string, properties map[string]any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: todayID + "/" + kind, ID: id, Properties: properties})
		return err
	}
	if err := put("session", "studio:s-1", map[string]any{
		"name": "Vendor endpoint claims", "state": "waiting", "at": "2026-12-02T12:29:00Z", "lastLine": strings.Repeat("x", 280),
		"question": "Shall I ask the vendor for a token?", "links": []any{"https://github.com/example/core/pull/4201"},
	}); err != nil {
		t.Errorf("a session under its writer's id: %v", err)
	}
	for why, properties := range map[string]map[string]any{
		"a last line of 281 characters": {"name": "s", "lastLine": strings.Repeat("x", 281)},
		"a question of 281 characters":  {"name": "s", "question": strings.Repeat("x", 281)},
		"no name":                       {"state": "running"},
		"activeAt":                      {"name": "s", "activeAt": "2026-12-02T12:29:00Z"},
		"a state nobody declared":       {"name": "s", "state": "asking"},
	} {
		if err := put("session", "studio:s-2", properties); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("a session with %s was not refused as a validation error: %v", why, err)
		}
	}
	if err := put("receipt", "device-chosen-key-1", map[string]any{
		"act": "reply", "state": "sending", "approved": "send", "to": "To Lena, direct message", "text": "Yes, Thursday works.",
		"target": map[string]any{"provider": "providers.substrate.reamde.dev/slack", "channel": "D0LENA", "thread": nil},
		"at":     "2026-12-02T11:43:00Z",
	}); err != nil {
		t.Errorf("a receipt that names no task, under its writer's id: %v", err)
	}
	if err := put("receipt", "device-chosen-key-1", map[string]any{"state": "failed"}); !errors.Is(err, substrate.ErrValidation) {
		t.Errorf("a receipt in a state nobody declared was not refused: %v", err)
	}
	if err := put("preference", "default", map[string]any{"timezone": "Europe/London", "recipe": "Read before you run.", "sessionStart": "https://agents.example.com/new?prompt={prompt}"}); err != nil {
		t.Errorf("a preference with a recipe and an address that starts a session: %v", err)
	}
	if err := put("preference", "default", map[string]any{"sessionStart": "https://agents.example.com/new"}); !errors.Is(err, substrate.ErrValidation) {
		t.Errorf("an address with no place for the brief was not refused: %v", err)
	}

	// The owner rewords one and retires another; the package is added again.
	const theirs = "Write to me plainly, and keep it short."
	if _, err := ds.Patch(ctx, substrate.ActorPerson, instructionKind, "today-voice", substrate.PatchInput{
		Properties: map[string]any{"text": theirs},
	}); err != nil {
		t.Fatalf("the owner's edit: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, instructionKind, "today-glance", substrate.PatchInput{
		Properties: map[string]any{"active": false},
	}); err != nil {
		t.Fatalf("the owner's retiring one: %v", err)
	}
	if _, _, err := c.Install(ctx, substrate.ActorPerson, todayID, ds); err != nil {
		t.Fatalf("re-install %s: %v", todayID, err)
	}
	voice, err := ds.Get(ctx, instructionKind, "today-voice")
	if err != nil || voice.Properties["text"] != theirs {
		t.Errorf("the re-install left today-voice as %v (%v), want the owner's words", voice.Properties["text"], err)
	}
	glance, err := ds.Get(ctx, instructionKind, "today-glance")
	if err != nil || glance.Properties["active"] != false {
		t.Errorf("the re-install left today-glance active=%v (%v), want it retired", glance.Properties["active"], err)
	}
}

// WHAT A SESSION AND A RECEIPT ARE REFUSED FOR, AND WHAT A RECEIPT OUTLIVES
// (today 8, proposal 111). Neither kind is written by this package: a reader
// on the owner's machine writes a session and the app a receipt, so what holds
// them is what they declare, and the engine holds that at the write. A
// session's last line and its question are cut by their writer: 280
// characters are taken, lines and all, and one more is refused. The address
// that starts a session holds the place its brief goes. A receipt names a
// task only where it answers one, and only a record that has a lifecycle;
// and it is the record of something sent in the owner's name, so it stays
// when its task goes, where the advice on the same task goes with it.
func TestASessionAndAReceiptAreHeldToWhatTheyDeclareAndAReceiptOutlivesItsTask(t *testing.T) {
	ctx := context.Background()
	c := loadCatalog(t)
	ds := newDataset(t)
	// A sample task binds core's lifecycle, as the tasks package's does.
	importVocabulary(t, c, ds, append(append([]string{}, tasksRequires...), tasksBundleID, todayID)...)
	const taskKind = "samples.substrate.reamde.dev/tasks/task"
	put := func(kind, id string, properties map[string]any) error {
		_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: todayID + "/" + kind, ID: id, Properties: properties})
		return err
	}
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s was not refused as a validation error: %v", what, err)
		}
	}

	// 280 characters over three lines are a last line; 281 are not.
	lines := "Two of the three endpoints answer.\nThe third wants a token.\n"
	whole := lines + strings.Repeat("x", 280-len(lines))
	if err := put("session", "studio:s-1", map[string]any{"name": "Vendor endpoint claims", "state": "waiting", "lastLine": whole, "question": whole}); err != nil {
		t.Errorf("a session whose last line and question are 280 characters: %v", err)
	}
	refused("a last line of 281 characters", put("session", "studio:s-1", map[string]any{"name": "Vendor endpoint claims", "lastLine": whole + "x"}))
	refused("a question of 281 characters", put("session", "studio:s-1", map[string]any{"name": "Vendor endpoint claims", "question": whole + "x"}))
	kept, err := ds.Get(ctx, todayID+"/session", "studio:s-1")
	if err != nil || kept.Properties["lastLine"] != whole {
		t.Errorf("the refused writes changed the session: %v (%v)", kept, err)
	}

	// The address that starts a session, with the place for the brief and without.
	for address, taken := range map[string]bool{
		"https://agents.example.com/new?prompt={prompt}":   true,
		"agents://new/{prompt}?project=substrate":          true,
		"https://agents.example.com/new":                   false,
		"https://agents.example.com/new?prompt={ prompt }": false,
	} {
		err := put("preference", "default", map[string]any{"sessionStart": address})
		if taken && err != nil {
			t.Errorf("sessionStart %q: %v", address, err)
		}
		if !taken {
			refused("sessionStart "+address, err)
		}
	}

	// A receipt answers a task or none; what it names has a lifecycle.
	task, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: taskKind, Properties: map[string]any{"name": "Tell Karim the room is booked", "status": "open"}})
	if err != nil {
		t.Fatalf("put the task: %v", err)
	}
	path := taskKind + "/" + task.ID
	sent := map[string]any{"act": "reply", "state": "sent", "approved": "send", "to": "To Karim, direct message", "text": "Booked: Room 2 on Friday at 10:00."}
	if err := put("receipt", "device-key-none", sent); err != nil {
		t.Errorf("a receipt that names no task: %v", err)
	}
	withTask := map[string]any{"task": path}
	for k, v := range sent {
		withTask[k] = v
	}
	if err := put("receipt", "device-key-task", withTask); err != nil {
		t.Fatalf("a receipt that names its task: %v", err)
	}
	refused("a receipt whose task is a record with no lifecycle", put("receipt", "device-key-other", map[string]any{"task": todayID + "/session/studio:s-1", "state": "sent"}))
	if err := put("advice", task.ID, map[string]any{"task": path, "verdict": "show", "reason": "Karim asked you."}); err != nil {
		t.Fatalf("the advice on the task: %v", err)
	}

	// The task goes for good. The advice was the task's and goes with it; the
	// receipt stays, live, still saying which task it answered.
	if _, err := ds.Delete(ctx, substrate.ActorPerson, taskKind, task.ID, substrate.DeleteInput{Purge: true}); err != nil {
		t.Fatalf("purge the task: %v", err)
	}
	if advice, err := ds.Get(ctx, todayID+"/advice", task.ID); err == nil && advice.DeletedAt == nil {
		t.Errorf("the advice outlived its task: %v", advice.Properties)
	}
	receipt, err := ds.Get(ctx, todayID+"/receipt", "device-key-task")
	if err != nil || receipt.DeletedAt != nil {
		t.Fatalf("the receipt went with its task: %v (%v)", receipt, err)
	}
	if ref, _ := receipt.Properties["task"].(map[string]any); ref["ref"] != path || receipt.Properties["text"] != sent["text"] {
		t.Errorf("the receipt no longer says what was sent or for which task: %v", receipt.Properties)
	}
	// And it is still written to: an answer that came late settles it.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, todayID+"/receipt", "device-key-task", substrate.PatchInput{
		Properties: map[string]any{"url": "https://chat.example.com/archives/D0KARIM/p1764672000000200"},
	}); err != nil {
		t.Errorf("a receipt whose task is gone refused a later write: %v", err)
	}
}

// triggerTree is a provider tree of two packages under one authority, each
// shipping a kind, a function and a trigger, both triggers at one id.
func triggerTree(t *testing.T) *catalog.Catalog {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range []string{"alpha", "beta"} {
		pkg := triggerAuthority + "/" + name
		docs := []map[string]any{
			vocabulary.PackageManifest(pkg, 1),
			vocabulary.BundleManifest(pkg, map[string]any{
				"description": "a provider whose trigger id another package ships too",
				"installs":    []any{pkg + "/note", pkg + "/notify"},
			}),
			vocabulary.KindManifest(pkg, map[string]any{"singular": "note"},
				map[string]any{"displayTemplate": "{name}", "properties": map[string]any{
					"name": map[string]any{"type": "string"},
				}}),
			vocabulary.FunctionManifest(pkg, "notify", map[string]any{
				"description": "answers a delivery and writes nothing",
				"runtime":     vocabulary.RuntimePython,
				"source":      "def main(input, host):\n    return {\"output\": {}}\n",
			}),
			{
				"kind":     "substrate.reamde.dev/core/trigger",
				"metadata": map[string]any{"id": sharedTrigger},
				"data": map[string]any{"properties": map[string]any{
					"enabled": true,
					"source": map[string]any{"record": map[string]any{
						"kinds": []any{pkg + "/note"}, "ops": []any{"create"},
					}},
					"callable": triggerCallable(name),
				}},
			},
		}
		var file strings.Builder
		for _, d := range docs {
			out, err := yaml.Marshal(d)
			if err != nil {
				t.Fatalf("render a manifest: %v", err)
			}
			file.WriteString("---\n")
			file.Write(out)
		}
		files[name+"/bundle.yaml"] = &fstest.MapFile{Data: []byte(file.String())}
	}
	c, err := catalog.Load(catalog.ProviderRoot(files))
	if err != nil {
		t.Fatalf("load the provider tree: %v", err)
	}
	if w := c.Warnings(); len(w) > 0 {
		t.Fatalf("the provider tree did not load: %v", w)
	}
	return c
}

const (
	triggerAuthority = "triggers.example.com"
	sharedTrigger    = "shared-on-note"
)

// triggerCallable is the callable the named package's shared trigger
// delivers to.
func triggerCallable(pkg string) string {
	return "substrate.reamde.dev/core/function/" + triggerAuthority + "/" + pkg + "/notify"
}

// A trigger id is one namespace across packages, and an install's put merges,
// so a second package shipping a trigger at an id the first one's callable
// holds would repoint the first package's delivery at its own function. The
// install is refused whole, naming the trigger, the callable and the package
// that holds it, and the first package's trigger still delivers to it; the
// package that holds the id takes its own closure again.
func TestAShippedTriggerCannotTakeAnotherPackagesTriggerID(t *testing.T) {
	ctx := context.Background()
	ds := newDataset(t)
	c := triggerTree(t)
	alpha, beta := triggerAuthority+"/alpha", triggerAuthority+"/beta"
	if _, _, err := c.Install(ctx, substrate.ActorPerson, alpha, ds); err != nil {
		t.Fatalf("install %s: %v", alpha, err)
	}

	_, _, err := c.Install(ctx, substrate.ActorPerson, beta, ds)
	if !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("installing %s over %s's trigger id: err = %v, want a conflict", beta, alpha, err)
	}
	for _, want := range []string{sharedTrigger, triggerCallable("alpha"), alpha} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not name %s: %v", want, err)
		}
	}
	if _, err := ds.KindByRef(ctx, beta+"/note"); !errors.Is(err, substrate.ErrNotFound) {
		t.Errorf("the refused install left %s/note declared: %v", beta, err)
	}
	trigger := func() string {
		t.Helper()
		row, err := ds.Get(ctx, "substrate.reamde.dev/core/trigger", sharedTrigger)
		if err != nil {
			t.Fatalf("read the trigger: %v", err)
		}
		// A callable is a reference, read back as `{ref: …}`.
		switch v := row.Properties["callable"].(type) {
		case string:
			return v
		case map[string]any:
			ref, _ := v["ref"].(string)
			return ref
		}
		return ""
	}
	if got := trigger(); got != triggerCallable("alpha") {
		t.Fatalf("the refused install repointed the trigger at %s", got)
	}

	if _, _, err := c.Install(ctx, substrate.ActorPerson, alpha, ds); err != nil {
		t.Fatalf("re-install %s, which holds the trigger: %v", alpha, err)
	}
	if got := trigger(); got != triggerCallable("alpha") {
		t.Errorf("the re-install left the trigger at %s", got)
	}
}

// Re-installing or upgrading a provider writes its shipped trigger again, and
// the shipped document ships disabled and without a key. What the owner set
// on it, being enabled and the webhook key every sender was given, survives:
// a provider upgrade never turns off a webhook it does not own the key of.
func TestAReinstallKeepsAWebhookTheOwnerTurnedOn(t *testing.T) {
	ctx := context.Background()
	c := loadCatalog(t)
	ds := newDataset(t)
	if _, _, err := c.Install(ctx, substrate.ActorPerson, applehealthID, ds); err != nil {
		t.Fatalf("install %s: %v", applehealthID, err)
	}
	const triggerKind, id, key = "substrate.reamde.dev/core/trigger", "applehealth-webhook", "an-owners-key-0123456789abcdef"
	row, err := ds.Get(ctx, triggerKind, id)
	if err != nil {
		t.Fatalf("read the shipped trigger: %v", err)
	}
	source, _ := row.Properties["source"].(map[string]any)
	webhook, _ := source["webhook"].(map[string]any)
	webhook["key"] = key
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: triggerKind, ID: id, Properties: map[string]any{"enabled": true, "source": source},
	}); err != nil {
		t.Fatalf("turn the trigger on: %v", err)
	}

	if _, _, err := c.Install(ctx, substrate.ActorPerson, applehealthID, ds); err != nil {
		t.Fatalf("re-install %s: %v", applehealthID, err)
	}
	row, err = ds.Get(ctx, triggerKind, id)
	if err != nil {
		t.Fatalf("read the trigger after the re-install: %v", err)
	}
	source, _ = row.Properties["source"].(map[string]any)
	webhook, _ = source["webhook"].(map[string]any)
	if row.Properties["enabled"] != true || webhook["key"] != key {
		t.Fatalf("the re-install left enabled=%v key=%v, want the owner's true and %q", row.Properties["enabled"], webhook["key"], key)
	}
	if headers, _ := webhook["headers"].([]any); len(headers) == 0 {
		t.Errorf("the shipped headers did not land with the kept key: %v", webhook)
	}
}

// requireTree is a provider tree of two packages under one authority, each
// declaring one kind: `needs` at version v, requiring `needed` when requires
// is set, and `needed`.
func requireTree(t *testing.T, v int64, requires bool) *catalog.Catalog {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range []string{"needs", "needed"} {
		pkg := requireAuthority + "/" + name
		version := int64(1)
		header := map[string]any{"description": "a provider of one kind", "installs": []any{pkg + "/note"}}
		if name == "needs" {
			version = v
			if requires {
				header["requires"] = []any{requireAuthority + "/needed"}
			}
		}
		docs := []map[string]any{
			vocabulary.PackageManifest(pkg, version),
			vocabulary.BundleManifest(pkg, header),
			vocabulary.KindManifest(pkg, map[string]any{"singular": "note"},
				map[string]any{"displayTemplate": "{name}", "properties": map[string]any{
					"name": map[string]any{"type": "string"},
				}}),
		}
		var file strings.Builder
		for _, d := range docs {
			out, err := yaml.Marshal(d)
			if err != nil {
				t.Fatalf("render a manifest: %v", err)
			}
			file.WriteString("---\n")
			file.Write(out)
		}
		files[name+"/bundle.yaml"] = &fstest.MapFile{Data: []byte(file.String())}
	}
	c, err := catalog.Load(catalog.ProviderRoot(files))
	if err != nil {
		t.Fatalf("load the provider tree: %v", err)
	}
	if w := c.Warnings(); len(w) > 0 {
		t.Fatalf("the provider tree did not load: %v", w)
	}
	return c
}

const requireAuthority = "requires.example.com"

// A provider whose next version requires a published package the repository
// lacks is offered that version unblocked: the install brings the
// requirement first, so the preview stages it too and lists what it adds.
// Taking the upgrade then installs both.
func TestAnUpgradePreviewCountsTheRequirementsTheInstallBrings(t *testing.T) {
	ctx := context.Background()
	ds := newDataset(t)
	needs, needed := requireAuthority+"/needs", requireAuthority+"/needed"
	if _, _, err := requireTree(t, 1, false).Install(ctx, substrate.ActorPerson, needs, ds); err != nil {
		t.Fatalf("install %s: %v", needs, err)
	}

	next := requireTree(t, 2, true)
	plan, err := next.Upgrade(ctx, needs, ds, nil)
	if err != nil {
		t.Fatalf("preview %s: %v", needs, err)
	}
	if plan == nil || !plan.Available || len(plan.Blockers) > 0 {
		t.Fatalf("preview = %+v, want an unblocked upgrade", plan)
	}
	brings := false
	for _, ch := range plan.Changes {
		if ch.ID == needed+"/note" {
			brings = true
		}
	}
	if !brings {
		t.Errorf("the preview does not list %s/note, which the upgrade installs: %+v", needed, plan.Changes)
	}

	if _, _, err := next.Install(ctx, substrate.ActorPerson, needs, ds); err != nil {
		t.Fatalf("take the upgrade: %v", err)
	}
	if _, err := ds.KindByRef(ctx, needed+"/note"); err != nil {
		t.Errorf("the upgrade did not bring %s: %v", needed, err)
	}
}

// fid is the minted id a fixture gives the record it would have named
// name: a new record of a kind the repository does not keep internal takes
// a minted id (decision 0228).
func fid(name string) string { return vocabulary.DerivedMintedID("fixture", name) }
