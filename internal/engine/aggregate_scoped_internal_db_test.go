package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func newAggregateSecurityFixture(t *testing.T) (*rolesRepository, string, string, string) {
	t.Helper()
	ctx := context.Background()
	rr := newRolesRepository(t)
	ds := rr.ds

	metricKind := vocabulary.PackageObservations + "/metric"
	observationKind := vocabulary.PackageObservations + "/observation"
	sourceKind := vocabulary.PackageObservations + "/source"
	const metricID = "sec/state"
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind: metricKind, ID: metricID,
		Properties: map[string]any{"name": "State", "form": "gauge", "codeSet": []any{"ok"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind: sourceKind, ID: fid("s1"),
		Properties: map[string]any{"name": "Watch", "class": "watch"},
	}); err != nil {
		t.Fatal(err)
	}
	metricRef := vocabulary.RecordPath(metricKind, metricID)
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind: observationKind, ID: fid("o1"),
		Properties: map[string]any{
			"metric": map[string]any{vocabulary.ReferenceValueKey: metricRef},
			"source": map[string]any{vocabulary.ReferenceValueKey: sourceKind + "/" + fid("s1")},
			"form":   "gauge",
			"code":   "ok",
			"at":     "2026-04-07T02:00:00Z",
			"hold":   "PT1H",
		},
	}); err != nil {
		t.Fatal(err)
	}

	pkg := ds.Repository().Authority + "/sec"
	noteKind := pkg + "/note"
	secretKind := pkg + "/secret"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "note"}, map[string]any{
			"traits": []any{vocabulary.TraitTemporalCore + "(range)"},
			"properties": map[string]any{
				"name":   map[string]any{"type": "string"},
				"source": map[string]any{"type": "reference", "kind": sourceKind},
			},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "secret"}, map[string]any{
			"purpose": vocabulary.PurposeInternal,
			"traits":  []any{vocabulary.TraitTemporalCore + "(range)"},
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
			},
		}),
	}); err != nil {
		t.Fatalf("apply vocabulary: %v", err)
	}
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind: noteKind, ID: fid("n1"),
		Properties: map[string]any{
			"name":   "Note 1",
			"source": map[string]any{vocabulary.ReferenceValueKey: sourceKind + "/" + fid("s1")},
			"at":     "2026-04-07T00:00:00Z", "endsAt": "2026-04-07T08:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(rr.as(rr.adaID), substrate.ActorPerson, substrate.PutInput{
		Kind: secretKind, ID: fid("sec1"),
		Properties: map[string]any{
			"name": "Secret 1",
			"at":   "2026-04-07T00:00:00Z", "endsAt": "2026-04-07T08:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}
	return rr, metricRef, noteKind, secretKind
}

func TestCallBackendAggregateEnforcesBucketRecordsAndHolders(t *testing.T) {
	t.Parallel()
	rr, metricRef, noteKind, secretKind := newAggregateSecurityFixture(t)
	observationKind := vocabulary.PackageObservations + "/observation"
	sourceKind := vocabulary.PackageObservations + "/source"
	metricKind := vocabulary.PackageObservations + "/metric"
	tokenKind := vocabulary.CoreKind("token")

	makeBackend := func(reads ...string) *callBackend {
		fn := &vocabulary.Function{
			Name:    "aggfn",
			Package: "~/sec",
			Caps: vocabulary.FunctionCaps{
				Reads: &vocabulary.FunctionReads{Kinds: reads},
			},
		}
		return &callBackend{inv: &invocation{ds: rr.ds}, fn: fn, id: "test-inv"}
	}

	baseQuery := func(filterKinds, bucketKinds []string, recSources *substrate.AggregateRecordSources) substrate.AggregateQuery {
		return substrate.AggregateQuery{
			Filter: substrate.Filter{Kinds: filterKinds},
			Aggregate: &substrate.Aggregate{
				Metric: &substrate.AggregateMetric{Ref: metricRef},
				Range:  &substrate.AggregateRange{Gte: "2026-04-06T00:00:00Z", Lt: "2026-04-09T00:00:00Z"},
				Bucket: &substrate.AggregateBucket{Records: &substrate.AggregateRecords{
					Filter:  substrate.Filter{Kinds: bucketKinds},
					Sources: recSources,
				}},
				Reducers: []substrate.AggregateReducer{{Name: substrate.ReducerCount}},
			},
		}
	}

	ctx := substrate.WithOnBehalfOf(rr.as(rr.adaID), substrate.ActorPerson)
	b := makeBackend(observationKind, metricKind, "~/sec/note")

	// Omitted Filter.Kinds -> ErrReadForbidden.
	if _, err := b.Aggregate(ctx, baseQuery(nil, []string{noteKind}, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("omitted Filter.Kinds: err = %v, want ErrReadForbidden", err)
	}
	// Ungranted Filter.Kinds -> ErrReadForbidden.
	if _, err := b.Aggregate(ctx, baseQuery([]string{secretKind}, []string{noteKind}, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("ungranted Filter.Kinds: err = %v, want ErrReadForbidden", err)
	}
	// Omitted Bucket.Records.Filter.Kinds -> ErrReadForbidden.
	if _, err := b.Aggregate(ctx, baseQuery([]string{observationKind}, nil, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("omitted Bucket.Records.Filter.Kinds: err = %v, want ErrReadForbidden", err)
	}
	// Ungranted Bucket.Records.Filter.Kinds -> ErrReadForbidden.
	if _, err := b.Aggregate(ctx, baseQuery([]string{observationKind}, []string{secretKind}, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("ungranted Bucket.Records.Filter.Kinds: err = %v, want ErrReadForbidden", err)
	}
	// Ungranted reference kind in Bucket.Records.Sources.Order -> ErrReadForbidden.
	recSources := &substrate.AggregateRecordSources{
		Policy: substrate.RecordSourcesPriority, Property: "source", Order: []string{fid("s1")},
	}
	if _, err := b.Aggregate(ctx, baseQuery([]string{observationKind}, []string{noteKind}, recSources)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("ungranted Bucket.Records.Sources target: err = %v, want ErrReadForbidden", err)
	}

	// Granted to function (including core/token & source), but forbidden to caller holder ctx.
	wide := makeBackend(observationKind, metricKind, "~/sec/note", tokenKind, sourceKind)
	viewerCtx := substrate.WithOnBehalfOf(rr.as(rr.cyID), substrate.ActorPerson)
	if _, err := wide.Aggregate(viewerCtx, baseQuery([]string{observationKind}, []string{tokenKind}, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("viewer holder on core/token bucket: err = %v, want ErrReadForbidden", err)
	}
	// Scoped app token holder lacking noteKind -> ErrReadForbidden.
	info, _, err := rr.ds.MintToken(rr.as(rr.adaID), substrate.MintTokenInput{
		Label: "agg-app", Scopes: []string{"read:" + observationKind, "read:" + metricKind},
		ClientID: "https://agg.example.org/client.json", ClientName: "agg",
	})
	if err != nil {
		t.Fatal(err)
	}
	appCtx := substrate.WithPrincipal(substrate.WithOnBehalfOf(rr.as(rr.adaID), substrate.ActorPerson), info.ID)
	if _, err := wide.Aggregate(appCtx, baseQuery([]string{observationKind}, []string{noteKind}, nil)); !errors.Is(err, runner.ErrReadForbidden) {
		t.Fatalf("app holder without noteKind: err = %v, want ErrReadForbidden", err)
	}

	// Succeeds when both allowlist and holder permit every kind.
	res, err := wide.Aggregate(ctx, baseQuery([]string{observationKind}, []string{noteKind}, recSources))
	if err != nil {
		t.Fatalf("authorized callBackend.Aggregate failed: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0].Record == nil || res.Rows[0].Record.Ref != "~/sec/note/"+fid("n1") {
		t.Fatalf("unexpected rows: %+v", res.Rows)
	}
}

func TestRecordBucketsDefenseInDepthEnforcesHeldReads(t *testing.T) {
	t.Parallel()
	rr, metricRef, noteKind, _ := newAggregateSecurityFixture(t)
	observationKind := vocabulary.PackageObservations + "/observation"
	metricKind := vocabulary.PackageObservations + "/metric"

	mkQuery := func(bucketFilter substrate.Filter) substrate.AggregateQuery {
		return substrate.AggregateQuery{
			Filter: substrate.Filter{Kinds: []string{observationKind}},
			Aggregate: &substrate.Aggregate{
				Metric: &substrate.AggregateMetric{Ref: metricRef},
				Range:  &substrate.AggregateRange{Gte: "2026-04-06T00:00:00Z", Lt: "2026-04-09T00:00:00Z"},
				Bucket: &substrate.AggregateBucket{Records: &substrate.AggregateRecords{
					Filter: bucketFilter,
				}},
				Reducers: []substrate.AggregateReducer{{Name: substrate.ReducerCount}},
			},
		}
	}

	viewerCtx := substrate.WithOnBehalfOf(rr.as(rr.cyID), substrate.ActorPerson)
	adaCtx := substrate.WithOnBehalfOf(rr.as(rr.adaID), substrate.ActorPerson)

	// Viewer cy naming core/token -> ErrForbidden / ErrNotPermitted.
	if _, err := rr.ds.Aggregate(viewerCtx, mkQuery(substrate.Filter{Kinds: []string{vocabulary.CoreKind("token")}})); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("viewer on core/token: err = %v, want ErrForbidden", err)
	}
	// Viewer cy with empty bucket filter -> scans all kinds including control kinds -> ErrForbidden.
	if _, err := rr.ds.Aggregate(viewerCtx, mkQuery(substrate.Filter{})); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("viewer with empty bucket filter: err = %v, want ErrForbidden", err)
	}

	// App token context naming unreadable kind -> ErrForbidden.
	info, _, err := rr.ds.MintToken(rr.as(rr.adaID), substrate.MintTokenInput{
		Label: "bucket-app", Scopes: []string{"read:" + observationKind, "read:" + metricKind},
		ClientID: "https://bucket.example.org/client.json", ClientName: "bucket",
	})
	if err != nil {
		t.Fatal(err)
	}
	appCtx := substrate.WithPrincipal(substrate.WithOnBehalfOf(rr.as(rr.adaID), substrate.ActorPerson), info.ID)
	if _, err := rr.ds.Aggregate(appCtx, mkQuery(substrate.Filter{Kinds: []string{noteKind}})); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("app token without noteKind: err = %v, want ErrForbidden", err)
	}

	// Rules DB fault -> returns errRulesFault.
	rr.r.failRules(errRulesFault, "roles")
	_, faultErr := rr.ds.Aggregate(adaCtx, mkQuery(substrate.Filter{Kinds: []string{noteKind}}))
	rr.r.failRules(nil)
	if !faulted(faultErr) {
		t.Fatalf("rules DB fault returned %v, want %v", faultErr, errRulesFault)
	}

	// Admin ada with empty bucket filter -> succeeds.
	ctx, cancel := context.WithTimeout(adaCtx, 10*time.Second)
	defer cancel()
	res, err := rr.ds.Aggregate(ctx, mkQuery(substrate.Filter{}))
	if err != nil {
		t.Fatalf("admin aggregate failed: %v", err)
	}
	if len(res.Rows) == 0 {
		t.Fatal("admin aggregate with empty bucket filter returned 0 rows, expected at least note/secret")
	}
}

func TestCallHostFunctionRefusesScopedContext(t *testing.T) {
	t.Parallel()
	rr, _, noteKind, _ := newAggregateSecurityFixture(t)
	scopedCtx := substrate.WithScopes(rr.as(rr.adaID), []string{"read:*"})

	for _, fn := range []string{vocabulary.HostFunctionQuery, vocabulary.HostFunctionNeighborhood} {
		args := map[string]any{"kind": noteKind}
		if fn == vocabulary.HostFunctionNeighborhood {
			args = map[string]any{"seeds": []any{vocabulary.RecordPath(noteKind, fid("n1"))}}
		}
		if _, _, err := rr.ds.CallFunction(scopedCtx, substrate.ActorPerson, fn, args); !errors.Is(err, substrate.ErrForbidden) {
			t.Fatalf("%s under scoped ctx: err = %v, want ErrForbidden", fn, err)
		}
	}
}
