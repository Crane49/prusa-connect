package app

// The name an operator gives a device. What a person calls the machine is part
// of the device's identity.
//
// A tag is not a name. A device carries many tags, and nothing in a list of
// tags says which of them a screen puts at the top of a card. The name is the
// one value a screen shows instead of the model and the serial.
//
// Nothing here reaches the authorization graph with a name and nothing in the
// graph reads one. The name narrows a listing through the search filter and can
// never widen one, exactly as a tag cannot.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/fault"
)

// maxDeviceNameRunes bounds one name. It is counted in characters and not in
// bytes, because a person naming a printer in Czech or in Japanese would
// otherwise get a shorter name than a person naming one in English.
//
// The limit is the same 96 the derived display name is clipped to, so a name a
// person typed and a name this server composed are the same size on a screen.
const maxDeviceNameRunes = printerNameLimit

// SetName writes what an operator calls one device and returns what it now
// carries. An empty name takes the operator's name off, and the device reads
// under the model and the serial it reported again.
//
// It takes administer on the device, which is what SetTags takes and for the same
// reason: naming a machine is an administrative fact about it rather than
// something the machine did, so it sits above the operator who runs prints on
// it.
func (d *devices) SetName(ctx context.Context, principal string, id string, name string) (string, error) {
	return d.nameHolding(ctx, principal, id, name, authz.ActionAdminister)
}

// RenameFromAbove writes the name a server above this one gave one device, and
// returns what the device now carries. The module that links the two servers
// carries the rename here (deviceapi.MethodRename).
//
// It takes operate, the permission a call from above needs to control the
// printer (ADR-20261219-3jt rule 10). A server above is granted operator on a
// printer when this server allows control from above, and never administer, so
// asking for administer would refuse every rename from above. A person still
// renames through SetName and needs administer.
func (d *devices) RenameFromAbove(ctx context.Context, principal string, id string, name string) (string, error) {
	return d.nameHolding(ctx, principal, id, name, authz.ActionOperate)
}

// nameHolding is SetName with the action the principal must hold on the device.
func (d *devices) nameHolding(
	ctx context.Context, principal string, id string, name string, action authz.Action,
) (string, error) {
	trimmed, err := validDeviceName(name)
	if err != nil {
		return "", err
	}

	entry, _, err := d.reachHolding(ctx, principal, id, action)
	if err != nil {
		return "", err
	}

	if isSourcedUnit(entry.identity.UnitUID) {
		return d.renameSourced(ctx, entry, trimmed)
	}

	held := entry.setName(trimmed)

	// Immediately rather than on the next tick, for the reason a tag is
	// written immediately: a person typed it, and the frame that reports it
	// belongs to the same moment as an arrival or a departure.
	d.writeSoon(entry)

	if held != "" {
		return held, nil
	}

	// A device nobody names reads under what the machine said it is. The answer
	// is what a listing then shows, so a client that cleared the name renders
	// the same string the next read gives it.
	return entry.displayedName(""), nil
}

// renameSourced sends a rename of a device another server holds to that
// server, which decides whether it is allowed (ADR-20261219-5m2 rule 17).
// The device reports the name it then carries in its state, and that is what
// a listing shows. An empty name asks the server below for none.
func (d *devices) renameSourced(ctx context.Context, entry *device, name string) (string, error) {
	if entry.departure() != nil || entry.session == nil {
		return "", fault.PrinterSessionEnded.
			New("the printer's session has ended, so its server cannot be asked to rename it").
			With(fault.StringParam("device_id", entry.id))
	}

	if entry.renamer == nil {
		return "", connectorapi.CapabilityNotSupported.
			New("the server that holds the printer does not take a rename")
	}

	if err := entry.renamer.Rename(ctx, name); err != nil {
		return "", d.renameRefused(ctx, entry, err)
	}

	if name == "" {
		return entry.displayedName(""), nil
	}

	return name, nil
}

// renameRefused is the fault a client is given for a rename the link module
// did not take. A fault the server below raised crosses whole. A session that
// ended and a part the session lacks are the faults the host raises for them,
// and any other failure is the link not answering, with its detail logged.
func (d *devices) renameRefused(ctx context.Context, entry *device, err error) error {
	if raised, ok := errors.AsType[*fault.Fault](err); ok {
		return raised
	}

	switch {
	case errors.Is(err, driverwire.ErrNoSession):
		return fault.PrinterSessionEnded.
			New("the printer's session has ended, so its server cannot be asked to rename it").
			With(fault.StringParam("device_id", entry.id))
	case errors.Is(err, driverwire.ErrNotSupported):
		return connectorapi.CapabilityNotSupported.
			New("the server that holds the printer does not take a rename")
	}

	instance, _, _ := sourcedOf(entry.identity.UnitUID)

	d.log.WarnContext(ctx, "the link module did not take the rename of a printer",
		"resource", instance, "printer", entry.id, "error", err.Error())

	return httpfault.LinkNotAnswering(instance, "the rename was not taken",
		"the link module did not take the rename. Its log says why")
}

// setName writes the name onto the entry and marks the record behind it.
func (e *device) setName(name string) string {
	e.mu.Lock()
	defer e.mu.Unlock()

	e.name = name
	e.changed = true

	return e.name
}

// displayedName is what a screen shows for this device: the operator's name
// where there is one, the directory's display name next, and what the machine
// said it is where the directory holds nothing.
//
// directory is the name the graph's own row carries, which register writes from
// the reported model and serial on every arrival.
func (e *device) displayedName(directory string) string {
	e.mu.Lock()
	named := e.name
	sourcedName, sourced := e.sourcedNameLocked()
	e.mu.Unlock()

	// A device another server holds is called what that server calls it.
	if sourced {
		return sourcedName
	}

	if named != "" {
		return named
	}

	if directory != "" {
		return directory
	}

	return displayName(e.id, e.identity)
}

// validDeviceName holds one name to its bounds before anything is written.
//
// There are three rules. The name is trimmed, because trailing space is
// invisible and a person cannot see why two names differ. It is bounded in
// characters. And it carries no control character, because a name is written
// into an event payload, a log line and a page, and a newline in one forges a
// frame in the first two.
func validDeviceName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)

	if utf8.RuneCountInString(trimmed) > maxDeviceNameRunes {
		return "", httpfault.RequestInvalid("body.name",
			"at most 96 characters",
			"the request carries a longer name")
	}

	if !utf8.ValidString(trimmed) {
		return "", httpfault.RequestInvalid("body.name",
			"valid UTF-8", "the request carries bytes that are not")
	}

	for _, char := range trimmed {
		if char < ' ' || char == 0x7f {
			return "", httpfault.RequestInvalid("body.name",
				"no control characters",
				"the request carries one")
		}
	}

	return trimmed, nil
}

// operatorFacts is what a person wrote about this machine on the entry a new
// activation replaces: the name and the tags.
//
// Both are carried across because both are a person's and not a machine's. A
// device coming back is the same device, and a name that lasted until the
// printer next reconnected would be a name nobody could rely on. Everything
// else on a new entry comes from the handshake, which is what the machine is
// saying about itself now.
//
// It reads the live table and the departed one, because a machine that comes
// back after its session ended is in the second.
func (d *devices) operatorFacts(id string) (name string, tags []string) {
	entry, seen := d.known(id)
	if !seen {
		return "", nil
	}

	entry.mu.Lock()
	defer entry.mu.Unlock()

	return entry.name, slices.Clone(entry.tags)
}
