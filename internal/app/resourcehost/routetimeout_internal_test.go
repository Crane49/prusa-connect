package resourcehost

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/app/config/install"
	"github.com/prusa3d/prusa-connect/internal/extension/supervisor"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// slowRoutes names a budget on one operation and leaves the other without one.
const slowRoutes = `{
  "openapi": "3.1.0",
  "paths": {
    "/moves": {
      "post": {"operationId": "move", "summary": "s", "description": "d", "x-timeout-seconds": 40},
      "get": {"operationId": "moves", "summary": "s", "description": "d"}
    }
  }
}`

// The mount serves a route within the budget its operation names, and every
// other route within the instance's policy, which a zero here stands for.
func TestTheMountReadsTheBudgetAnOperationNames(t *testing.T) {
	t.Parallel()

	fragment, err := routesapi.ParseFragment([]byte(slowRoutes))
	require.NoError(t, err)

	host := &Host{cfg: Config{Logger: slog.New(slog.DiscardHandler)}, running: map[ref.Ref]*instance{}}
	declared := declaredAs(t, ref.KindSink, "mover", "com.github.acme.mover/mover", install.RuntimeService)
	superviseOnHost(t, host, declared, &serviceChild{routes: &fragment, stopped: make(chan struct{})})

	supervised, ok := host.Instance(declared.Ref)
	require.True(t, ok)

	assert.Equal(t, 40*time.Second, routeTimeoutOf(supervised, "POST", "/moves"))
	assert.Zero(t, routeTimeoutOf(supervised, "GET", "/moves"))
	assert.Zero(t, routeTimeoutOf(supervised, "POST", "/elsewhere"))
}

// A child that shipped no fragment names no budget, and its routes take the
// policy's.
func TestAChildWithNoFragmentNamesNoBudget(t *testing.T) {
	t.Parallel()

	host := &Host{cfg: Config{Logger: slog.New(slog.DiscardHandler)}, running: map[ref.Ref]*instance{}}
	declared := declaredAs(t, ref.KindSink, "plain", "com.github.acme.plain/plain", install.RuntimeService)
	superviseOnHost(t, host, declared, &serviceChild{stopped: make(chan struct{})})

	supervised, ok := host.Instance(declared.Ref)
	require.True(t, ok)

	assert.Zero(t, routeTimeoutOf(supervised, "POST", "/moves"))
}

// timedTarget is a module called by another module. It names a budget on one
// route, as a child with an OpenAPI fragment does, and records how long each
// call it serves was given.
type timedTarget struct {
	relayedTarget

	fragment *routesapi.Fragment
	left     chan time.Duration
}

func (r *timedTarget) routeTimeout(method, path string) time.Duration {
	named, _ := r.fragment.Timeout(method, path)

	return named
}

func (r *timedTarget) Call(ctx context.Context, op string, params any) (json.RawMessage, error) {
	deadline, bounded := ctx.Deadline()
	if bounded {
		r.left <- time.Until(deadline)
	} else {
		r.left <- 0
	}

	return r.relayedTarget.Call(ctx, op, params)
}

// A module's call to another module's route takes the budget that route
// names, as a request through the mount does, and any other route takes the
// instance's policy.
func TestAModuleCallTakesTheBudgetTheCalledRouteNames(t *testing.T) {
	t.Parallel()

	fragment, err := routesapi.ParseFragment([]byte(slowRoutes))
	require.NoError(t, err)

	host, calls, _ := callingModule(t, "com.github.acme.slicer")
	declared := declaredAs(t, ref.KindSink, "slicer", "com.github.acme.slicer/slicer", install.RuntimeService)
	target := &timedTarget{
		host: host, instance: declared.Ref,
		fragment: &fragment,
		left:     make(chan time.Duration, 2),
	}
	superviseOnHost(t, host, declared, target)

	_, err = calls.Call(t.Context(),
		routesapi.CallParams{Module: "com.github.acme.slicer", Method: http.MethodPost, Path: "/moves"})
	require.NoError(t, err)

	named := <-target.left
	assert.Greater(t, named, 30*time.Second, "the named route was given %s", named)

	_, err = calls.Call(t.Context(),
		routesapi.CallParams{Module: "com.github.acme.slicer", Method: http.MethodGet, Path: "/moves"})
	require.NoError(t, err)

	policy := <-target.left
	assert.LessOrEqual(t, policy, supervisor.DefaultPolicy().CallTimeout, "an unnamed route was given %s", policy)
	assert.Positive(t, policy)
}
