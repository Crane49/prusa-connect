// The codes this driver fails with.
//
// A failure that reaches a person or a client is a registered code, never a
// bare English sentence. Registering a code takes its documentation with it,
// and the sdk refuses a registration without it.
package formlabs

import (
	"fmt"
	"net/http"

	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// faultDomain is the first half of every code below, derived from this
// module's path so no other author can register a code under it.
//
//nolint:gochecknoglobals // a domain built once at start-up; a const cannot hold one.
var faultDomain = mustDomain("com.github.aux.crane49.prusa-driver-formlabs")

// The codes this driver raises.
//
//nolint:gochecknoglobals // definitions built once at start-up.
var (
	// InvalidConfig is a config block or endpoint option this driver cannot
	// act on. Only an edit fixes it.
	InvalidConfig = fault.Register(faultDomain, "INVALID_CONFIG", http.StatusBadRequest, fault.Document(
		"The configuration for this Formlabs printer cannot be used",
		"Correct the connector's config block or the endpoint's options. The message names the key.",
		fault.RetryNever,
		fault.ShowDetail,
		"key",
	))

	// PreFormServerUnreachable is a PreFormServer that did not answer, or
	// answered something this driver cannot read. A server that is still
	// starting answers the next attempt.
	PreFormServerUnreachable = fault.Register(faultDomain, "PREFORMSERVER_UNREACHABLE",
		http.StatusBadGateway, fault.Document(
			"PreFormServer did not answer",
			"Check that PreFormServer is running and that the endpoint address reaches it, "+
				"such as http://127.0.0.1:44388.",
			fault.RetryAllowed,
			fault.ShowDetail,
			"address",
		))

	// PrinterNotFound is a PreFormServer that answered and does not list the
	// printer. A printer that is switched off, or that PreFormServer has not
	// found on the network yet, is listed on a later attempt.
	PrinterNotFound = fault.Register(faultDomain, "PRINTER_NOT_FOUND", http.StatusNotFound, fault.Document(
		"PreFormServer does not list the Formlabs printer",
		"Check that the printer is switched on and on the same network. When PreFormServer lists "+
			"more than one printer, name one in the endpoint option printer.",
		fault.RetryAllowed,
		fault.ShowDetail,
		"printer",
	))
)

// mustDomain builds this driver's fault domain. A name the sdk refuses is a
// mistake in this file, so it stops the process at start-up.
func mustDomain(name string) fault.Domain {
	domain, err := fault.NewDomain(name)
	if err != nil {
		panic(fmt.Sprintf("formlabs: %s is not a fault domain: %v", name, err))
	}

	return domain
}
