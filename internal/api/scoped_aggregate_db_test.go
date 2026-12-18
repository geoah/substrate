package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/engine"
	"github.com/geoah/substrate/internal/scope"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestScopedAggregateBucketRecordsFilterIsolation(t *testing.T) {
	t.Parallel()
	env := newDBEnv(t, withEngine(engine.WithUnitSeed(true)))

	observation := vocabulary.PackageObservations + "/observation"
	source := vocabulary.PackageObservations + "/source"
	sourcelink := vocabulary.PackageObservations + "/sourcelink"
	const metricID = "vitals/heart_rate"
	metric := kindMetric + "/" + metricID
	env.put(t, kindMetric, metricID, map[string]any{
		"name": "Heart rate", "unit": map[string]any{"ref": "substrate.reamde.dev/core/unit/1/min"},
		"form": "gauge", "reducers": []any{"avg", "count"},
	})
	ref := func(kind, id string) map[string]any {
		return map[string]any{vocabulary.ReferenceValueKey: kind + "/" + id}
	}
	env.put(t, source, "s1", map[string]any{"name": "Whoop", "class": "watch", "priorities": map[string]any{metric: 1}})
	env.put(t, source, "s2", map[string]any{"name": "Garmin", "class": "watch", "priorities": map[string]any{metric: 2}})

	pkg := env.repository + "/vitals"
	night := pkg + "/night"
	secret := pkg + "/secret"
	chat := env.repository + "/chat"
	appAgentsApply(t, env,
		vocabulary.PackageManifest(pkg, 1),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "night"}, map[string]any{
			"traits": []any{"substrate.reamde.dev/core/temporal(range)"},
			"properties": map[string]any{
				"name":   map[string]any{"type": "string"},
				"source": map[string]any{"type": "reference", "kind": source},
			},
		}),
		vocabulary.KindManifest(pkg, map[string]any{"singular": "secret"}, map[string]any{
			"purpose": vocabulary.PurposeInternal,
			"traits":  []any{"substrate.reamde.dev/core/temporal(range)"},
			"properties": map[string]any{
				"name": map[string]any{"type": "string"},
			},
		}),
		vocabulary.PackageManifest(chat, 1),
		vocabulary.AgentManifest(chat, "a", map[string]any{
			"description": "helper", "prompt": "You are helper.",
			"provider": "openai", "model": "gpt-4o",
		}),
	)

	env.put(t, night, "n1", map[string]any{
		"name": "Night 1", "source": ref(source, "s1"),
		"at": "2026-04-07T00:00:00Z", "endsAt": "2026-04-07T08:00:00Z",
	})
	env.put(t, night, "n2", map[string]any{
		"name": "Night 2", "source": ref(source, "s2"),
		"at": "2026-04-07T01:00:00Z", "endsAt": "2026-04-07T07:00:00Z",
	})
	env.put(t, secret, "sec1", map[string]any{
		"name": "Classified Window",
		"at":   "2026-04-08T00:00:00Z", "endsAt": "2026-04-08T08:00:00Z",
	})
	env.put(t, observation, "o1", map[string]any{
		"metric": ref(kindMetric, metricID), "source": ref(source, "s1"), "form": "gauge",
		"value": map[string]any{"value": "60", "unit": "/min"}, "at": "2026-04-07T02:00:00Z", "hold": "PT1H", "utcOffset": 0,
	})
	env.put(t, observation, "o2", map[string]any{
		"metric": ref(kindMetric, metricID), "source": ref(source, "s2"), "form": "gauge",
		"value": map[string]any{"value": "70", "unit": "/min"}, "at": "2026-04-08T02:00:00Z", "hold": "PT1H", "utcOffset": 0,
	})

	aggReq := func(bearer string, agg, filter map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		rawAgg, _ := json.Marshal(agg)
		path := recordsPath + "?aggregate=" + url.QueryEscape(string(rawAgg))
		if filter != nil {
			rawF, _ := json.Marshal(filter)
			path += "&filter=" + url.QueryEscape(string(rawF))
		}
		return appScopedDo(t, env, http.MethodGet, path, bearer, nil, "")
	}
	recordsAgg := func(recFilter, recSources, aggSources map[string]any) map[string]any {
		recBucket := map[string]any{"filter": recFilter}
		if recSources != nil {
			recBucket["sources"] = recSources
		}
		agg := map[string]any{
			"metric":   map[string]any{"ref": metric},
			"range":    map[string]any{"gte": "2026-04-06T00:00:00Z", "lt": "2026-04-10T00:00:00Z"},
			"bucket":   map[string]any{"records": recBucket},
			"reducers": []string{"avg"},
		}
		if aggSources != nil {
			agg["sources"] = aggSources
		}
		return agg
	}

	app := appScopedToken(t, env, "read:"+observation, "read:"+kindMetric, "read:"+night, "agents:~/chat/a")

	// 1. Explicit unreadable/internal kinds in bucket.records.filter.kinds -> 404.
	for _, forbiddenKind := range []string{kindTrigger, vocabulary.CoreKind("token"), secret} {
		rec := aggReq(app, recordsAgg(map[string]any{"kinds": []string{forbiddenKind}}, nil, nil), map[string]any{"kinds": []string{observation}})
		wantStatus(t, rec, http.StatusNotFound)
	}

	// 2. Omitted bucket.records.filter.kinds -> 200 containing ONLY readable ~/vitals/night buckets.
	rec := aggReq(app, recordsAgg(map[string]any{}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusOK)
	res := decodeJSON[substrate.AggregateResult](t, rec)
	if len(res.Rows) != 2 {
		t.Fatalf("omitted kinds returned %d rows, want 2 night windows: %+v", len(res.Rows), res.Rows)
	}
	for _, row := range res.Rows {
		if row.Record == nil || !strings.HasPrefix(row.Record.Ref, "~/vitals/night/") {
			t.Fatalf("omitted kinds leaked unexpected bucket record: %+v", row.Record)
		}
	}

	// 3. Row-gated kind (llm/thread for agents: app) in bucket.records.filter.kinds -> 403.
	rec = aggReq(app, recordsAgg(map[string]any{"kinds": []string{kindThread}}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusForbidden)

	// 4. bucket.records.filter.purposes: ["internal"] -> 200 with 0 rows.
	rec = aggReq(app, recordsAgg(map[string]any{"purposes": []string{vocabulary.PurposeInternal}}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusOK)
	if res := decodeJSON[substrate.AggregateResult](t, rec); len(res.Rows) != 0 {
		t.Fatalf("internal purpose filter returned %d rows, want 0: %+v", len(res.Rows), res.Rows)
	}

	// 5. bucket.records.filter.referencing targeting unreadable kind -> 404;
	//    reference property filter targeting unreadable kind -> 403.
	rec = aggReq(app, recordsAgg(map[string]any{
		"kinds":       []string{night},
		"referencing": map[string]any{"ref": source + "/s1"},
	}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusNotFound)

	rec = aggReq(app, recordsAgg(map[string]any{
		"kinds":      []string{night},
		"properties": map[string]any{"source": map[string]any{"eq": source + "/s1"}},
	}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusForbidden)

	// 6. bucket.records.sources priority order naming unreadable observations/source -> 403;
	//    with read:observations/source -> 200 keeping only n1.
	recSources := map[string]any{
		"policy":   substrate.RecordSourcesPriority,
		"property": "source",
		"order":    []string{"s1", "s2"},
	}
	rec = aggReq(app, recordsAgg(map[string]any{"kinds": []string{night}}, recSources, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusForbidden)

	appWithSource := appScopedToken(t, env, "read:"+observation, "read:"+kindMetric, "read:"+night, "read:"+source)
	rec = aggReq(appWithSource, recordsAgg(map[string]any{"kinds": []string{night}}, recSources, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusOK)
	res = decodeJSON[substrate.AggregateResult](t, rec)
	if len(res.Rows) != 1 || res.Rows[0].Record == nil || res.Rows[0].Record.Ref != "~/vitals/night/n1" {
		t.Fatalf("with read:source, priority record buckets = %+v, want n1 only", res.Rows)
	}

	// 7. aggregate.sources priority policy: without order needs source & sourcelink;
	//    with order still needs sourcelink.
	aggPrioNoOrder := recordsAgg(map[string]any{"kinds": []string{night}}, nil, map[string]any{"policy": substrate.SourcesPriority})
	aggPrioOrder := recordsAgg(map[string]any{"kinds": []string{night}}, nil, map[string]any{
		"policy": substrate.SourcesPriority,
		"order":  []string{source + "/s1"},
	})
	wantStatus(t, aggReq(app, aggPrioNoOrder, map[string]any{"kinds": []string{observation}}), http.StatusForbidden)
	wantStatus(t, aggReq(appWithSource, aggPrioNoOrder, map[string]any{"kinds": []string{observation}}), http.StatusForbidden)
	wantStatus(t, aggReq(appWithSource, aggPrioOrder, map[string]any{"kinds": []string{observation}}), http.StatusForbidden)

	appWithLinks := appScopedToken(t, env, "read:"+observation, "read:"+kindMetric, "read:"+night, "read:"+source, "read:"+sourcelink)
	wantStatus(t, aggReq(appWithLinks, aggPrioNoOrder, map[string]any{"kinds": []string{observation}}), http.StatusOK)
	wantStatus(t, aggReq(appWithLinks, aggPrioOrder, map[string]any{"kinds": []string{observation}}), http.StatusOK)

	// 8. Non-admin viewer: core/token -> 404, core/device -> 403, empty filter -> 200 without control/device kinds.
	viewer := addPerson(t, env, "v", scope.RoleViewer)
	wantStatus(t, env.do(t, http.MethodPut, pushDevice+viewer.tokenID, viewer.token, pushDeviceBody("v1.viewer")), http.StatusCreated)
	wantStatus(t, aggReq(viewer.token, recordsAgg(map[string]any{"kinds": []string{vocabulary.CoreKind("token")}}, nil, nil), map[string]any{"kinds": []string{observation}}), http.StatusNotFound)
	wantStatus(t, aggReq(viewer.token, recordsAgg(map[string]any{"kinds": []string{vocabulary.KindDevice}}, nil, nil), map[string]any{"kinds": []string{observation}}), http.StatusForbidden)

	rec = aggReq(viewer.token, recordsAgg(map[string]any{}, nil, nil), map[string]any{"kinds": []string{observation}})
	wantStatus(t, rec, http.StatusOK)
	res = decodeJSON[substrate.AggregateResult](t, rec)
	for _, row := range res.Rows {
		if row.Record == nil {
			continue
		}
		k := kindOfPath(row.Record.Ref)
		if k == vocabulary.CoreKind("token") || k == kindTrigger || k == vocabulary.KindDevice {
			t.Fatalf("viewer aggregate leaked control/device bucket record: %+v", row.Record)
		}
	}
}
