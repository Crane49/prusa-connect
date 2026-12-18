package routesapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/sdk/manifest"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// MaxFragmentBytes bounds the OpenAPI fragment a module ships. The fragment
// is part of the plugin.info answer, which is one control frame.
const MaxFragmentBytes = 512 << 10

// ErrFragment reports an OpenAPI fragment a host will not accept. The message
// names the path and the operation.
var ErrFragment = errors.New("routesapi: the OpenAPI fragment is refused")

// fragmentVersion is the OpenAPI version a fragment must declare. The host
// publishes 3.1.
const fragmentVersion = "3.1"

// TimeoutExtension is the operation member a module names a longer budget
// under, in whole seconds, for a route that waits on something slow: a
// printer finishing a move, or a remote service. The host serves a route
// that names none within its own default, which is ten seconds.
//
// It is an OpenAPI extension rather than a key in module.yaml because the
// fragment is where the routes are named, and a budget written beside its
// route cannot name a route the module does not serve. A generated client
// reads the same member, so it knows to wait as long.
const TimeoutExtension = "x-timeout-seconds"

// MaxRouteTimeout is the longest budget TimeoutExtension may name. The HTTP
// server stops writing an answer 60 seconds after it read the request, so a
// longer budget would end in a broken connection rather than in an answer,
// and the ten seconds left are for writing the answer.
//
// A call that runs this long holds one of the instance's concurrent call
// slots all that time, so a module names it for the routes that wait and for
// no other.
const MaxRouteTimeout = 50 * time.Second

// operationMethods are the path-item members that are operations. A path item
// may also carry parameters or a summary, which are not.
//
//nolint:gochecknoglobals // a fixed set the walk reads; a const cannot hold a slice.
var operationMethods = []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}

// Fragment is the OpenAPI 3.1 document a module ships for the routes it serves.
//
// Its paths are relative to the mount: a module writes /spools. The host
// rebases them under the mount and serves the result at <mount>/openapi.json.
// Build one with ParseFragment.
type Fragment struct {
	members map[string]json.RawMessage
	paths   map[string]json.RawMessage
	// timeouts is every operation that names TimeoutExtension, in path order.
	timeouts []routeTimeout
}

// routeTimeout is one operation's own budget.
type routeTimeout struct {
	// route is the operation's method and path, normalised by timeoutRoute.
	route manifest.Route
	// literal is how many segments of the path are not a {parameter}.
	literal int
	budget  time.Duration
}

// timeoutRoute is a method and a path in the one form a timeout is compared
// in: the method in upper case, as manifest.Route.Matches compares it, and the
// path with one leading slash and no trailing one. A request and the fragment
// may write either differently.
func timeoutRoute(method, path string) manifest.Route {
	return manifest.Route{Method: strings.ToUpper(method), Path: "/" + strings.Trim(path, "/")}
}

// ParseFragment reads a fragment and refuses one a host cannot publish. The
// document must parse and declare OpenAPI 3.1. Every path must be relative,
// and every operation needs an operationId, a summary and a description.
func ParseFragment(document []byte) (Fragment, error) {
	if len(document) > MaxFragmentBytes {
		return Fragment{}, fmt.Errorf("%w: the document is %d bytes and the limit is %d",
			ErrFragment, len(document), MaxFragmentBytes)
	}

	var members map[string]json.RawMessage
	if err := json.Unmarshal(document, &members); err != nil {
		return Fragment{}, fmt.Errorf("%w: it does not parse as a JSON object: %w", ErrFragment, err)
	}

	var version string
	if err := json.Unmarshal(members["openapi"], &version); err != nil || !strings.HasPrefix(version, fragmentVersion) {
		return Fragment{}, fmt.Errorf("%w: the openapi member is %s and a fragment declares %s",
			ErrFragment, string(members["openapi"]), fragmentVersion)
	}

	var paths map[string]json.RawMessage
	if err := json.Unmarshal(members["paths"], &paths); err != nil || len(paths) == 0 {
		return Fragment{}, fmt.Errorf("%w: paths is not an object naming at least one path", ErrFragment)
	}

	seen := map[string]string{}

	var timeouts []routeTimeout

	for _, path := range sortedKeys(paths) {
		declared, err := checkPath(path, paths[path], seen)
		if err != nil {
			return Fragment{}, err
		}

		timeouts = append(timeouts, declared...)
	}

	return Fragment{members: members, paths: paths, timeouts: timeouts}, nil
}

// Timeout is the budget the fragment names for one request, by its method and
// its path relative to the mount, and false when the operation that serves it
// names none.
//
// A path segment written as a {parameter} in the fragment matches any one
// segment. Where two paths match, the one with more literal segments wins,
// which is the order OpenAPI gives a concrete path over a templated one.
func (f Fragment) Timeout(method, path string) (time.Duration, bool) {
	request := timeoutRoute(method, path)

	var (
		best    time.Duration
		literal = -1
	)

	for _, declared := range f.timeouts {
		if declared.route.Matches(request.Method, request.Path) && declared.literal > literal {
			best, literal = declared.budget, declared.literal
		}
	}

	return best, literal >= 0
}

// literalSegments counts the segments of a path that are not a {parameter}.
func literalSegments(path string) int {
	literal := 0

	for segment := range strings.SplitSeq(path, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			literal++
		}
	}

	return literal
}

// Paths lists the relative paths the fragment describes, sorted.
func (f Fragment) Paths() []string {
	return sortedKeys(f.paths)
}

// Rebase renders the document with every path under mount. Every other
// member is unchanged.
func (f Fragment) Rebase(mount string) ([]byte, error) {
	if f.paths == nil {
		return nil, fmt.Errorf("%w: the zero Fragment describes nothing", ErrFragment)
	}

	mount = strings.TrimSuffix(mount, "/")

	rebased := make(map[string]json.RawMessage, len(f.paths))
	for path, item := range f.paths {
		rebased[mount+path] = item
	}

	paths, err := json.Marshal(rebased)
	if err != nil {
		return nil, fmt.Errorf("routesapi: render the rebased paths: %w", err)
	}

	out := maps.Clone(f.members)
	out["paths"] = paths

	document, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("routesapi: render the rebased document: %w", err)
	}

	return document, nil
}

// Describe declares the routes a module serves on the info it answers
// plugin.info with. It names MethodServe in Serves and attaches the fragment,
// and it refuses a fragment the host would refuse. A host mounts a module
// that names MethodServe only when a fragment comes with it.
func Describe(info wirerpc.Info, fragment []byte) (wirerpc.Info, error) {
	if _, err := ParseFragment(fragment); err != nil {
		return wirerpc.Info{}, err
	}

	if !info.Answers(MethodServe) {
		info.Serves = append(slices.Clone(info.Serves), MethodServe)
	}

	info.OpenAPI = json.RawMessage(bytes.Clone(fragment))

	return info, nil
}

// checkPath holds one path and its operations to the rule, and returns the
// budgets its operations name.
func checkPath(path string, raw json.RawMessage, seen map[string]string) ([]routeTimeout, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "/api/") || strings.Contains(path, "//") {
		return nil, fmt.Errorf("%w: the path %q is not relative to the mount", ErrFragment, path)
	}

	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return nil, fmt.Errorf("%w: the path %q carries a dot segment", ErrFragment, path)
		}
	}

	var item map[string]json.RawMessage
	if err := json.Unmarshal(raw, &item); err != nil {
		return nil, fmt.Errorf("%w: the path %q is not an object: %w", ErrFragment, path, err)
	}

	var (
		operations int
		timeouts   []routeTimeout
	)

	for _, method := range sortedKeys(item) {
		if !slices.Contains(operationMethods, method) {
			continue
		}

		operations++

		budget, err := checkOperation(path, method, item[method], seen)
		if err != nil {
			return nil, err
		}

		if budget > 0 {
			route := timeoutRoute(method, path)

			timeouts = append(timeouts, routeTimeout{
				route:   route,
				literal: literalSegments(route.Path),
				budget:  budget,
			})
		}
	}

	if operations == 0 {
		return nil, fmt.Errorf("%w: the path %q declares no operation", ErrFragment, path)
	}

	return timeouts, nil
}

// operation is the part of an operation object the rule reads.
type operation struct {
	ID          string          `json:"operationId"`
	Summary     string          `json:"summary"`
	Description string          `json:"description"`
	Timeout     json.RawMessage `json:"x-timeout-seconds"`
}

// checkOperation holds one operation to what a generated client and its
// reference need: an id to name the method by, and the two sentences the
// reference renders. It returns the budget the operation names under
// TimeoutExtension, and zero when it names none.
func checkOperation(path, method string, raw json.RawMessage, seen map[string]string) (time.Duration, error) {
	where := strings.ToUpper(method) + " " + path

	var op operation
	if err := json.Unmarshal(raw, &op); err != nil {
		return 0, fmt.Errorf("%w: %s is not an operation object: %w", ErrFragment, where, err)
	}

	switch {
	case strings.TrimSpace(op.ID) == "":
		return 0, fmt.Errorf("%w: %s carries no operationId", ErrFragment, where)
	case strings.TrimSpace(op.Summary) == "":
		return 0, fmt.Errorf("%w: %s carries no summary", ErrFragment, where)
	case strings.TrimSpace(op.Description) == "":
		return 0, fmt.Errorf("%w: %s carries no description", ErrFragment, where)
	}

	if other, taken := seen[op.ID]; taken {
		return 0, fmt.Errorf("%w: %s and %s share the operationId %q", ErrFragment, other, where, op.ID)
	}

	seen[op.ID] = where

	return operationTimeout(where, op.Timeout)
}

// operationTimeout reads TimeoutExtension: a whole number of seconds, from one
// to MaxRouteTimeout.
func operationTimeout(where string, raw json.RawMessage) (time.Duration, error) {
	if len(raw) == 0 {
		return 0, nil
	}

	var seconds int
	if err := json.Unmarshal(raw, &seconds); err != nil {
		return 0, fmt.Errorf("%w: %s names %s %s, and it is a whole number of seconds",
			ErrFragment, where, TimeoutExtension, string(raw))
	}

	limit := int(MaxRouteTimeout / time.Second)
	if seconds < 1 || seconds > limit {
		return 0, fmt.Errorf("%w: %s names %s %d, and it is from 1 to %d",
			ErrFragment, where, TimeoutExtension, seconds, limit)
	}

	return time.Duration(seconds) * time.Second, nil
}

// sortedKeys is the keys of one object, sorted.
func sortedKeys(members map[string]json.RawMessage) []string {
	return slices.Sorted(maps.Keys(members))
}
