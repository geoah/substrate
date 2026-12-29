package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
)

// routeRecorder records the route each call's context carried.
type routeRecorder struct {
	*idempotencyRecorder
	routes []string
}

func (d *routeRecorder) CallFunction(ctx context.Context, caller substrate.Actor, name string, in any) (any, int, error) {
	d.routes = append(d.routes, substrate.RouteFrom(ctx))
	return d.idempotencyRecorder.CallFunction(ctx, caller, name, in)
}

// The engine learns which route a write came through by its pattern, so a log
// line that names it holds no id.
func TestTheEngineIsToldTheRouteAndNotThePath(t *testing.T) {
	ds := &routeRecorder{idempotencyRecorder: newIdempotencyRecorder()}
	env := newStubEnv(t, ds)
	rec := env.do(t, http.MethodPost, "/api/v1/substrate.reamde.dev/core/function/adder/call", stubToken, map[string]any{"input": 1})
	wantStatus(t, rec, http.StatusOK)
	if len(ds.routes) != 1 || ds.routes[0] != "/api/v1/substrate.reamde.dev/core/function/{name}/call" {
		t.Fatalf("the engine saw the routes %q", ds.routes)
	}
}
