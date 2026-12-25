package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/extension/supervisor"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// linkParentGraph is the authorization graph as the grants for the server
// above need it.
type linkParentGraph interface {
	ListDevices(
		ctx context.Context, subject authz.Subject, action authz.Action, page authz.Page,
	) ([]authz.DeviceRow, error)
	DevicesOfKind(ctx context.Context, kind ref.DeviceKind) ([]string, error)
	NodeControlled(ctx context.Context, node authz.Subject) ([]string, error)
	GrantNodeControl(ctx context.Context, device string, node authz.Subject) error
	WithdrawNodeControl(ctx context.Context, device string, node authz.Subject) error
}

// linkParentRecord is where the choice of the last join is kept.
type linkParentRecord interface {
	LinkParent() (resource.LinkParent, bool, error)
	RecordLinkParent(parent *resource.LinkParent) error
}

// linkParents writes the grants a join promised the server above
// (ADR-20261222-34r rules 24 to 27 and 30). It writes them and takes them back
// with the authority of the server, because a choice stays in force when the
// person who made it loses their role.
//
// Three things call for a look: the link reported a change, its module started
// to serve, and a printer arrived. Each only wakes run. The first two come from
// inside the supervision plane, which must not wait for the graph, and one look
// covers everything that happened before it.
type linkParents struct {
	recipe linkRecipe
	log    *slog.Logger
	wake   chan struct{}

	// mu is held over one look and over a change of the record, so a look
	// never writes back a record a join or a leave has just replaced.
	mu     sync.Mutex
	record linkParentRecord
	graph  linkParentGraph
	// reading is the status of the running link, and false while it has none.
	reading func(ctx context.Context) (linkapi.Status, bool)
	// elsewhere is the printers connected to other servers, by id. This
	// server shows them and does not hand them on.
	elsewhere func() map[string]bool
	// left says the record still holds grants to take back.
	left bool
	// paused is set while an operation changes the link. The module can then
	// already run with the settings of a join that fails later.
	paused bool
}

func newLinkParents(recipe linkRecipe, log *slog.Logger) *linkParents {
	return &linkParents{recipe: recipe, log: log, wake: make(chan struct{}, 1)}
}

// bind fills the holder from the parts built after the supervision plane.
func (p *linkParents) bind(
	record linkParentRecord, graph linkParentGraph,
	reading func(ctx context.Context) (linkapi.Status, bool), elsewhere func() map[string]bool,
) {
	p.mu.Lock()
	p.record, p.graph, p.reading, p.elsewhere = record, graph, reading, elsewhere
	p.mu.Unlock()

	p.look()
}

// look asks run for one more look and never blocks.
func (p *linkParents) look() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// pause stops every look until resume.
func (p *linkParents) pause() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.paused = true
}

// resume ends a pause and asks for a look, because one can have been skipped.
func (p *linkParents) resume() {
	p.mu.Lock()
	p.paused = false
	p.mu.Unlock()

	p.look()
}

// changed is a report of a link module.
func (p *linkParents) changed(instance ref.Ref) {
	if instance == p.recipe.link {
		p.look()
	}
}

// observe is a status change of the supervision plane. A report the module
// sent before it was serving is refused and not sent again, so its start to
// serve calls for a look too.
func (p *linkParents) observe(status supervisor.Status) {
	if status.Ref == p.recipe.link && status.Serving() {
		p.look()
	}
}

// linkParentRetry is how long run waits before it looks again after a look
// that left something to do.
const linkParentRetry = 10 * time.Minute

func (p *linkParents) run(ctx context.Context) {
	retry := time.NewTimer(linkParentRetry)
	retry.Stop()

	defer retry.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-p.wake:
		case <-retry.C:
		}

		retry.Stop()

		err := p.settle(ctx)
		if err != nil && ctx.Err() == nil {
			p.log.ErrorContext(ctx, "the printers the server above may control could not be written",
				"resource", p.recipe.link.String(), "error", err.Error())
		}

		if err != nil || p.owes() {
			retry.Reset(linkParentRetry)
		}
	}
}

// owes reports whether the last look left grants to take back.
func (p *linkParents) owes() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.left
}

// settle takes back every grant that has no join behind it any more, writes
// every grant that is due, and records both.
func (p *linkParents) settle(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.record == nil || p.paused {
		return nil
	}

	last, recorded, err := p.record.LinkParent()
	if err != nil {
		return fmt.Errorf("read what the last join decided: %w", err)
	}

	held := heldParent{last}

	if !recorded {
		p.left = false

		return nil
	}

	above, read := p.above(ctx)
	ended := read && held.endedBy(above)

	if ended {
		p.log.WarnContext(ctx, "the server above is another one than the join named, so it controls no printer",
			"resource", p.recipe.link.String(), "joined", held.Address, "node", held.Node,
			"address", above.address, "found", above.name)

		if err = p.end(ctx, &held); err != nil {
			return err
		}
	}

	withdrawn := p.withdraw(ctx, &held)
	given, err := p.give(ctx, &held, above)

	if ended || withdrawn || given {
		err = errors.Join(err, p.save(held))
	}

	p.left = len(held.Left) > 0

	return err
}

// end forgets the join and leaves every grant of its server to be taken back.
func (p *linkParents) end(ctx context.Context, held *heldParent) error {
	devices, err := p.controlled(ctx, held.Node)
	if err != nil {
		return err
	}

	held.leave(held.Node, devices)
	held.LinkParent = resource.LinkParent{By: held.By, Left: held.Left}

	return nil
}

// controlled is every device a server may control, also one a person switched
// on with set-node-control, which the record does not name.
func (p *linkParents) controlled(ctx context.Context, name string) ([]string, error) {
	node, err := authz.NewSubject(authz.TypeNode, name)
	if err != nil {
		return nil, fmt.Errorf("name the server above: %w", err)
	}

	devices, err := p.graph.NodeControlled(ctx, node)
	if err != nil {
		return nil, fmt.Errorf("list what %s may control: %w", name, err)
	}

	return devices, nil
}

// heldParent is the record of a join as this file changes it.
type heldParent struct{ resource.LinkParent }

// parentAbove is the server above as the running link reports it. Both are
// empty while the link joins none, and name is empty until it is connected.
type parentAbove struct{ address, name string }

// endedBy reports whether the server above is another one than the join named.
// A join that never connected gave nothing, so it waits for its address.
func (h *heldParent) endedBy(above parentAbove) bool {
	return h.Node != "" && (above.address != h.Address || above.name != "" && above.name != h.Node)
}

// leave adds grants to be taken back.
func (h *heldParent) leave(node string, devices []string) {
	if len(devices) == 0 {
		return
	}

	for index := range h.Left {
		if h.Left[index].Node != node {
			continue
		}

		for _, device := range devices {
			if !slices.Contains(h.Left[index].Devices, device) {
				h.Left[index].Devices = append(h.Left[index].Devices, device)
			}
		}

		return
	}

	h.Left = append(h.Left, resource.LinkParentGrants{Node: node, Devices: slices.Clone(devices)})
}

// names reports whether the choice covers a device. A camera on a selected
// printer is not named: it follows the grant of its printer.
func (h *heldParent) names(device string) bool {
	return h.Access == httpapi.LinkParentAll ||
		h.Access == httpapi.LinkParentSelected && slices.Contains(h.Devices, device)
}

// stays takes grants of one server out of the ones to be taken back, because
// the choice of today gives them.
func (h *heldParent) stays(node string, given func(device string) bool) {
	for index := range h.Left {
		if h.Left[index].Node == node {
			h.Left[index].Devices = slices.DeleteFunc(h.Left[index].Devices, given)
		}
	}

	h.Left = slices.DeleteFunc(h.Left, func(one resource.LinkParentGrants) bool { return len(one.Devices) == 0 })
}

// save writes the record, and removes one that says nothing.
func (p *linkParents) save(held heldParent) error {
	if held.Address == "" && len(held.Left) == 0 {
		return p.record.RecordLinkParent(nil)
	}

	return p.record.RecordLinkParent(&held.LinkParent)
}

// withdraw takes back the grants that are left, and reports whether it took
// back any. A grant it cannot take back stays in the record.
func (p *linkParents) withdraw(ctx context.Context, held *heldParent) bool {
	taken := false

	var left []resource.LinkParentGrants

	for _, grants := range held.Left {
		var devices []string

		for _, device := range grants.Devices {
			if err := p.takeBack(ctx, grants.Node, device); err != nil {
				p.log.WarnContext(ctx, "the server that was above still may control a printer",
					"resource", p.recipe.link.String(), "printer", device, "node", grants.Node, "error", err.Error())

				devices = append(devices, device)
			}
		}

		taken = taken || len(devices) < len(grants.Devices)

		if len(devices) > 0 {
			left = append(left, resource.LinkParentGrants{Node: grants.Node, Devices: devices})
		}
	}

	held.Left = left

	return taken
}

// takeBack removes one grant. A printer that was removed took its grants with
// it, and that is no error.
func (p *linkParents) takeBack(ctx context.Context, name, device string) error {
	node, err := authz.NewSubject(authz.TypeNode, name)
	if err != nil {
		return fmt.Errorf("name the server that was above: %w", err)
	}

	return p.graph.WithdrawNodeControl(ctx, device, node)
}

// give writes the grants that are due while the link is connected to the
// server the join named, and reports whether the record changed. The name of
// that server is recorded under every choice, because the grants of rule 26 end
// with it.
func (p *linkParents) give(ctx context.Context, held *heldParent, above parentAbove) (bool, error) {
	if held.Address == "" || above.address != held.Address || above.name == "" {
		return false, nil
	}

	node, err := authz.NewSubject(authz.TypeNode, above.name)
	if err != nil {
		return false, fmt.Errorf("name the server above: %w", err)
	}

	changed := held.Node == ""
	held.Node = above.name

	due, err := p.due(ctx, held.LinkParent)
	if err != nil {
		return changed, err
	}

	for _, device := range due {
		if err = p.graph.GrantNodeControl(ctx, device, node); err != nil {
			p.log.WarnContext(ctx, "the server above may not control a printer the join named",
				"resource", p.recipe.link.String(), "printer", device, "node", held.Node, "error", err.Error())

			continue
		}

		held.stays(held.Node, func(one string) bool { return one == device })
		held.Given, changed = append(held.Given, device), true
	}

	return changed, nil
}

// above is the server above the running link reports, and false while the link
// does not answer.
func (p *linkParents) above(ctx context.Context) (parentAbove, bool) {
	status, read := p.reading(ctx)
	if !read {
		return parentAbove{}, false
	}

	return parentIn(status), true
}

// parentIn is the server above in one status.
func parentIn(status linkapi.Status) parentAbove {
	if status.Uplink == nil {
		return parentAbove{}
	}

	found := parentAbove{address: status.Uplink.Address}

	if status.Uplink.State == linkapi.UplinkConnected {
		found.name = placedUnder(status)
	}

	return found
}

// placedUnder is the name of the server this one has its place under, connected
// or not, and empty for a server that has none.
func placedUnder(status linkapi.Status) string {
	above, _, placed := strings.CutLast(status.NodePath.String(), nodePathSeparator)
	if !placed {
		return ""
	}

	return above[strings.LastIndex(above, nodePathSeparator)+1:]
}

// nodePathSeparator separates the servers of a node path, from the root down.
const nodePathSeparator = "/"

// due is the printers the choice names that never had a grant.
func (p *linkParents) due(ctx context.Context, held resource.LinkParent) ([]string, error) {
	named := held.Devices

	if held.Access == httpapi.LinkParentAll {
		var err error
		if named, err = p.printers(ctx); err != nil {
			return nil, err
		}
	}

	var out []string

	for _, device := range named {
		if !slices.Contains(held.Given, device) {
			out = append(out, device)
		}
	}

	return out, nil
}

// printers is every printer connected to this server.
func (p *linkParents) printers(ctx context.Context) ([]string, error) {
	printers, err := p.graph.DevicesOfKind(ctx, authz.DeviceKindPrinter)
	if err != nil {
		return nil, fmt.Errorf("list the printers of this server: %w", err)
	}

	elsewhere := p.elsewhere()

	return slices.DeleteFunc(printers, func(id string) bool { return elsewhere[id] }), nil
}

// nodeKinds says of a node directly below this server whether it is another
// server or the node of a printer connected to this one (ADR-20261113-6t7 rule
// 1). The id cannot say it, because a person may name a server like one. The
// printers are read once, when the first node is asked about, and the answer is
// empty when they cannot be read.
func (p *linkParents) nodeKinds(ctx context.Context) func(node string) string {
	read := sync.OnceValues(func() ([]string, error) {
		own, err := p.printers(ctx)
		if err != nil {
			p.log.WarnContext(ctx, "the nodes of a link cannot be told apart",
				"resource", p.recipe.link.String(), "error", err.Error())
		}

		return own, err
	})

	return func(node string) string {
		own, err := read()

		switch {
		case err != nil:
			return ""
		case slices.Contains(own, node):
			return httpapi.LinkNodePrinter
		}

		return httpapi.LinkNodeServer
	}
}

// administered is every printer connected to this server that who administers.
func (p *linkParents) administered(ctx context.Context, who authz.Subject) ([]string, error) {
	elsewhere := p.elsewhere()

	var out []string

	limit, _ := authz.Page{Limit: devicePage}.Bounds()

	for offset := 0; ; offset += limit {
		rows, err := p.graph.ListDevices(ctx, who, authz.ActionAdminister, authz.Page{Limit: limit, Offset: offset})
		if err != nil {
			return nil, fmt.Errorf("list the printers of this server: %w", err)
		}

		for _, row := range rows {
			printer := row.Kind == "" || row.Kind == authz.DeviceKindPrinter
			if printer && !elsewhere[row.ID] {
				out = append(out, row.ID)
			}
		}

		if len(rows) < limit {
			return out, nil
		}
	}
}

// devicePage is how many devices one read of the directory asks for.
const devicePage = 500

// replace records what a join or a leave decided, with nil for a leave, and
// takes back every grant of the server before it. by is who asks, and found is
// the status before the operation, nil when the link did not answer.
func (p *linkParents) replace(
	ctx context.Context, by authz.Subject, next *resource.LinkParent, found *linkapi.Status,
) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	last, recorded, err := p.record.LinkParent()
	if err != nil {
		return fmt.Errorf("read what the last join decided: %w", err)
	}

	held := heldParent{}
	if next != nil {
		held.LinkParent = *next
	}

	if err = p.endBefore(ctx, last, &held, found); err != nil {
		return err
	}

	if !recorded && next == nil && len(held.Left) == 0 {
		return nil
	}

	return p.decide(ctx, by, held)
}

// change records what the server above may do from now on, and writes the
// grants to match when the link is connected. A printer that was given control
// once stays in the record, so one a person switched off stays off.
func (p *linkParents) change(
	ctx context.Context, by authz.Subject, next resource.LinkParent, found *linkapi.Status,
) error {
	if err := p.changeRecord(ctx, by, next, found); err != nil {
		return err
	}

	if err := p.settle(ctx); err != nil {
		p.log.ErrorContext(ctx, "the printers the server above may control could not be written",
			"resource", p.recipe.link.String(), "error", err.Error())
		p.look()
	}

	return nil
}

func (p *linkParents) changeRecord(
	ctx context.Context, by authz.Subject, next resource.LinkParent, found *linkapi.Status,
) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	last, _, err := p.record.LinkParent()
	if err != nil {
		return fmt.Errorf("read what the last join decided: %w", err)
	}

	above := parentAbove{}
	if found != nil {
		above = parentIn(*found)
	}

	before, held := heldParent{last}, heldParent{next}

	if before.Address == held.Address && (found == nil || !before.endedBy(above)) {
		held.Node = before.Node
		held.Given = slices.DeleteFunc(slices.Clone(before.Given),
			func(device string) bool { return !held.names(device) })
	}

	if held.Node == "" && above.address == held.Address {
		held.Node = above.name
	}

	if err = p.endBefore(ctx, last, &held, found); err != nil {
		return err
	}

	return p.decide(ctx, by, held)
}

// endBefore leaves to be taken back every grant of the server the last record
// names and of the one found above, except what the new choice names for the
// same server.
func (p *linkParents) endBefore(
	ctx context.Context, last resource.LinkParent, held *heldParent, found *linkapi.Status,
) error {
	held.Left = last.Left

	names := []string{last.Node}
	if found != nil {
		names = append(names, placedUnder(*found))
	}

	slices.Sort(names)

	for _, name := range slices.Compact(names) {
		if name == "" {
			continue
		}

		devices, err := p.controlled(ctx, name)
		if err != nil {
			return err
		}

		held.leave(name, devices)
	}

	held.stays(held.Node, held.names)

	return nil
}

// decide writes the record of a choice by made, and then the grants to match. A
// grant that cannot be taken back is logged and not returned. It stays in the
// record, and settle tries again.
func (p *linkParents) decide(ctx context.Context, by authz.Subject, held heldParent) error {
	held.By = by.String()

	if err := p.save(held); err != nil {
		return fmt.Errorf("record what the join decided: %w", err)
	}

	p.giveAgain(ctx, held)

	if p.withdraw(ctx, &held) {
		if err := p.save(held); err != nil {
			p.log.ErrorContext(ctx, "the grants taken back from the server that was above could not be recorded",
				"resource", p.recipe.link.String(), "error", err.Error())
		}
	}

	p.left = len(held.Left) > 0

	return nil
}

// giveAgain switches the selected printers on that a person switched off. The
// request names each of them, and a request for all of them names none.
func (p *linkParents) giveAgain(ctx context.Context, held heldParent) {
	if held.Access != httpapi.LinkParentSelected || len(held.Given) == 0 {
		return
	}

	node, err := authz.NewSubject(authz.TypeNode, held.Node)
	if err != nil {
		p.log.ErrorContext(ctx, "the server above has no name a grant can carry",
			"resource", p.recipe.link.String(), "node", held.Node, "error", err.Error())

		return
	}

	for _, device := range held.Given {
		if err = p.graph.GrantNodeControl(ctx, device, node); err != nil {
			p.log.WarnContext(ctx, "the server above may not control a printer the change named",
				"resource", p.recipe.link.String(), "printer", device, "node", held.Node, "error", err.Error())
		}
	}
}

// linkReading is the status of the running Fractal link.
func (p *plane) linkReading(ctx context.Context) (linkapi.Status, bool) {
	return answeringLink(ctx, p.host, p.parents.recipe.link)
}
