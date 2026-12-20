package app

// The devices a link module announces (ADR-20261219-5m2). A link that keeps a
// copy of the servers below announces their printers, and the host opens a
// driver session for each one on the module's own process. From there the
// device is an ordinary printer of this server, with no endpoint, no owner and
// a source that says where it comes from.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/app/resourcehost"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/extension/supervisor"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/printer/capability"
	"github.com/prusa3d/prusa-connect/internal/printer/profile"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
)

// retirementSourceGone is why a device id stops naming a machine when the link
// module that announced it says it has left for good, or is uninstalled.
const retirementSourceGone = "removed_at_source"

// sourceNamePath is the state path a device from a source reports the name its
// own server gives it at (ADR-20261219-5m2 rule 17).
const sourceNamePath = "/name"

// sourceTimeout bounds the work a withdraw and an uninstall start after the
// call that caused them has been answered.
const sourceTimeout = time.Minute

// errSourceNotReady refuses an announce that arrives before the host can take
// a device, or from a link whose install recorded no devices block.
var errSourceNotReady = errors.New("the host takes no device from this link module")

// sourcedUnitPrefix starts the unit id of every device a link module
// announced. The rest is the instance name, a colon, and the key relative to
// this server (ADR-20261219-5m2 rule 7). A printer connected here is refused a
// unit id with this prefix, so it can never take such a device's id.
func sourcedUnitPrefix() string { return ref.KindLink.String() + ":" }

// sourcedUnit is the unit id the host binds a device of a link instance to.
func sourcedUnit(instance ref.Ref, relative string) string {
	return instance.String() + ":" + relative
}

// sourcedOf splits the unit id of a device from a source into the link
// instance and the key relative to this server, and reports false for the
// unit id of any other device.
func sourcedOf(unitUID string) (instance string, relative string, sourced bool) {
	rest, sourced := strings.CutPrefix(unitUID, sourcedUnitPrefix())
	if !sourced {
		return "", "", false
	}

	name, relative, sourced := strings.Cut(rest, ":")
	if !sourced || name == "" || relative == "" {
		return "", "", false
	}

	return sourcedUnitPrefix() + name, relative, true
}

// isSourcedUnit reports a unit id of the shape the host gives a device of a
// source.
func isSourcedUnit(unitUID string) bool {
	_, _, sourced := sourcedOf(identityKeyOf(unitUID))

	return sourced
}

// relativeKey is the key without here, which is what stays the same when this
// server is moved under another one. driverwire has checked that the key is
// below here.
func relativeKey(announced driverwire.AnnounceParams) string {
	if announced.Here == "" {
		return announced.Key
	}

	return strings.TrimPrefix(announced.Key, announced.Here+"/")
}

// deviceSourceOf is where a device comes from on the wire, and nil for a printer
// connected to this server. The path is the relative key without its last
// segment, which names the printer itself.
func deviceSourceOf(unitUID string) *httpapi.DeviceSource {
	instance, relative, sourced := sourcedOf(unitUID)
	if !sourced {
		return nil
	}

	segments := strings.Split(relative, "/")

	return &httpapi.DeviceSource{Module: instance, Path: segments[:len(segments)-1]}
}

// fallbackNameTailRunes is how many trailing runes of a serial or key segment
// end a fallback name.
const fallbackNameTailRunes = 4

// sourcedFallbackName is the name of a device from a source that reports none:
// its model and the last four characters of its serial, or of its own key
// segment when it has no serial (ADR-20261219-5m2 rule 19).
func sourcedFallbackName(identity connectorapi.Identity, relative string) string {
	tail := identity.Serial
	if tail == "" {
		tail = relative[strings.LastIndex(relative, "/")+1:]
	}

	if runes := []rune(tail); len(runes) > fallbackNameTailRunes {
		tail = string(runes[len(runes)-fallbackNameTailRunes:])
	}

	return strings.TrimSpace(identity.Model + " …" + tail)
}

// sourcedName is what a device from a source is called: the name it reports in
// its state, else its fallback. It reports false for any other device. The
// caller holds the entry's lock.
func (e *device) sourcedNameLocked() (string, bool) {
	_, relative, sourced := sourcedOf(e.identity.UnitUID)
	if !sourced {
		return "", false
	}

	var named string
	if raw, held := e.state[sourceNamePath]; held && json.Unmarshal(raw, &named) == nil {
		if named = strings.TrimSpace(named); named != "" {
			return named, true
		}
	}

	return sourcedFallbackName(e.identity, relative), true
}

// devicesOf decodes and checks a link module's devices block, and returns its
// baseline, which names at least one verb. The install refuses a block it
// fails, and the announce reads the same block.
func devicesOf(rawBaseline json.RawMessage) (connectorapi.Set, error) {
	var baseline connectorapi.Set

	if err := strictJSON(rawBaseline, &baseline); err != nil {
		return nil, fmt.Errorf("%w: devices.baseline: %w", errBadDriverBlock, err)
	}

	if len(baseline.Verbs()) == 0 {
		return nil, fmt.Errorf("%w: devices.baseline declares no verb", errBadDriverBlock)
	}

	return baseline, nil
}

// sourceArrivals is the host surface the devices of one link instance arrive
// through. It holds them to the module's baseline, admits them with no owner,
// and files them under the instance (ADR-20261219-5m2 rule 9).
func (d *devices) sourceArrivals(instance ref.Ref, baseline connectorapi.Set) arrivals {
	return arrivals{
		plane:    d,
		driver:   connectorapi.Ref(instance.String()),
		baseline: baseline,
		// A link ships no profile registry, so its whole baseline applies, as
		// a module driver's does.
		resolver: capability.NewResolver(profile.Registry{}, d.log),
		kind:     authz.DeviceKindPrinter,
		sourced:  true,
	}
}

// retireSourced retires a device its source says has left for good: the id
// stops naming a machine, its grants and cameras are removed, and the binding
// is released, so the printer announced again later is a new device
// (ADR-20261219-5m2 rule 11). Its history stays readable to the org.
func (d *devices) retireSourced(ctx context.Context, id string) error {
	if err := d.retireIdentity(ctx, id, retirementSourceGone, time.Now()); err != nil {
		return err
	}

	d.identities.release(id)

	if d.dropCameras != nil {
		d.dropCameras(ctx, id)
	}

	if err := d.graph.WithdrawDeviceGrants(ctx, id); err != nil {
		return fmt.Errorf("withdraw the grants of %s: %w", id, err)
	}

	d.log.InfoContext(ctx, "a printer another server held was removed there, so it is retired here",
		"printer", id)

	return nil
}

// sourcedEntry is one device of a link instance this process holds an entry
// for, by its key relative to this server.
type sourcedEntry struct {
	instance string
	relative string
	id       string
}

// sourcedEntries is every device from a source this process holds an entry
// for, live or departed, and not retired.
func (d *devices) sourcedEntries() []sourcedEntry {
	d.mu.Lock()

	held := make([]*device, 0, len(d.entries)+len(d.departed))
	for _, table := range []map[string]*device{d.entries, d.departed} {
		for _, entry := range table {
			held = append(held, entry)
		}
	}

	d.mu.Unlock()

	var out []sourcedEntry

	for _, entry := range held {
		instance, relative, sourced := sourcedOf(entry.identity.UnitUID)
		if !sourced {
			continue
		}

		if _, _, retired := entry.retirement(); !retired {
			out = append(out, sourcedEntry{instance: instance, relative: relative, id: entry.id})
		}
	}

	return out
}

// moduleSources is the host's side of every link module that announces
// devices. It is built empty with the supervision plane, which hands its
// Source to each link at start, and bound once the fleet exists.
type moduleSources struct {
	// baseline is the devices baseline the install recorded for a link
	// instance.
	baseline func(instance ref.Ref) (connectorapi.Set, error)
	// reach is the session with an instance's running process, and the
	// channel that closes when that session ends.
	reach func(ctx context.Context, instance ref.Ref) (driverwire.Peer, <-chan struct{}, error)
	// client is the host's driver side of an instance.
	client func(instance ref.Ref) *driverwire.Client
	plane  *devices
	log    *slog.Logger

	mu      sync.Mutex
	sources map[ref.Ref]*linkSource
}

// bind fills the holder from the store, the supervision host and the fleet.
// It runs once, before any module starts.
func (m *moduleSources) bind(store *resource.Store, host *resourcehost.Host, fleet *devices, log *slog.Logger) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.baseline = func(instance ref.Ref) (connectorapi.Set, error) {
		return recordedBaseline(store.Document(), instance)
	}
	m.reach = func(ctx context.Context, instance ref.Ref) (driverwire.Peer, <-chan struct{}, error) {
		return modulePeer(ctx, host.Supervising(ref.KindLink), instance)
	}
	m.client = host.DriverClient
	m.plane = fleet
	m.log = log
}

// recordedBaseline reads the devices block the install of a link instance
// recorded.
func recordedBaseline(document resource.Document, instance ref.Ref) (connectorapi.Set, error) {
	for _, declared := range document.Instances {
		if declared.Ref != instance || declared.Spec.Module == nil || declared.Spec.Module.Devices == nil {
			continue
		}

		return devicesOf(declared.Spec.Module.Devices.Baseline)
	}

	return nil, fmt.Errorf("%w: %s declares no devices block", errSourceNotReady, instance)
}

// forModule is the Source a link instance's process calls. One serves every
// process the instance runs, so a device announced again after a restart
// meets the entry it left.
func (m *moduleSources) forModule(instance ref.Ref) driverwire.Source {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.sources == nil {
		m.sources = map[ref.Ref]*linkSource{}
	}

	one, held := m.sources[instance]
	if !held {
		one = &linkSource{instance: instance, parent: m, held: map[string]*sourced{}}
		m.sources[instance] = one
	}

	return one
}

// bound is the fleet and the logger, and false before bind ran.
func (m *moduleSources) bound() (*devices, *slog.Logger, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.plane, m.log, m.plane != nil
}

// SyncDeviceSources retires every device of a link that is no longer declared
// with a devices block, which is how an uninstall reaches the fleet
// (ADR-20261219-5m2 rule 13). The store calls it holding its lock, so the
// retirement runs on its own.
func (m *moduleSources) SyncDeviceSources(_ context.Context, declared []ref.Ref) {
	fleet, log, ready := m.bound()
	if !ready {
		return
	}

	kept := map[string]bool{}
	for _, instance := range declared {
		kept[instance.String()] = true
	}

	var removed []sourcedEntry

	for _, held := range fleet.sourcedEntries() {
		if !kept[held.instance] {
			removed = append(removed, held)
		}
	}

	m.mu.Lock()
	for instance, one := range m.sources {
		if !kept[instance.String()] {
			delete(m.sources, instance)
			one.stopAll()
		}
	}
	m.mu.Unlock()

	if len(removed) == 0 {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(fleet.life), sourceTimeout)
		defer cancel()

		for _, held := range removed {
			if err := fleet.retireSourced(ctx, held.id); err != nil {
				log.ErrorContext(ctx, "a printer of an uninstalled link module could not be retired",
					"resource", held.instance, "printer", held.id, "error", err.Error())
			}
		}
	}()
}

// modulePeer is the session with a module instance's running process, and the
// channel that closes when it ends. supervising is the host's instances of the
// instance's kind.
func modulePeer(
	ctx context.Context, supervising map[ref.Ref]*supervisor.Instance[any], instance ref.Ref,
) (driverwire.Peer, <-chan struct{}, error) {
	runner, declared := supervising[instance]
	if !declared {
		return nil, nil, fmt.Errorf("%w: %s", errDriverModuleDown, instance)
	}

	type reached struct {
		peer driverwire.Peer
		gone <-chan struct{}
	}

	// Only the lookup runs under supervision. A connect can wait seconds on a
	// printer that is booting, which is longer than a supervised call may take.
	running, err := supervisor.Call(ctx, runner, "connect", func(_ context.Context, target any) (reached, error) {
		child, ok := target.(driverPeer)
		if !ok {
			return reached{}, fmt.Errorf("%w: %s runs no process", errDriverModuleDown, instance)
		}

		peer, gone := child.DriverPeer()

		return reached{peer: peer, gone: gone}, nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", instance, err)
	}

	return running.peer, running.gone, nil
}

// linkSource is the host's side of one link instance's devices, by key.
type linkSource struct {
	instance ref.Ref
	parent   *moduleSources

	mu   sync.Mutex
	held map[string]*sourced
}

var _ driverwire.Source = (*linkSource)(nil)

// sourced is one announced device: the goroutine that holds its session, and
// the unit id the host binds it to.
type sourced struct {
	unit string
	stop context.CancelFunc
	done chan struct{}
	// gone closes when the module process that serves the session ends. It
	// is nil until the session is dialled.
	gone <-chan struct{}
	// after is the session of the same device from an ended module process,
	// which the fleet still holds. This one arrives once that one is let go.
	after *sourced
}

// Announce starts the device's session and answers at once. The module serves
// the driver.connect the host makes next, and it is waiting for this answer.
func (s *linkSource) Announce(_ context.Context, announced driverwire.AnnounceParams) error {
	fleet, _, ready := s.parent.bound()
	if !ready {
		return errSourceNotReady
	}

	baseline, err := s.parent.baseline(s.instance)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var after *sourced

	if one, held := s.held[announced.Key]; held && !closed(one.done) {
		if one.gone == nil || !closed(one.gone) {
			return nil // the same device, and its session is held
		}

		// A module that started again announces its devices again, and the
		// fleet may not have let the session of the ended process go yet.
		after = one
	}

	ctx, stop := context.WithCancel(fleet.life)
	one := &sourced{
		unit: sourcedUnit(s.instance, relativeKey(announced)), stop: stop, done: make(chan struct{}), after: after,
	}
	s.held[announced.Key] = one

	go s.serve(ctx, announced.Key, one, baseline)

	return nil
}

// serve opens one device's session on the module, hands it to the fleet and
// holds it until the fleet releases it or the device is withdrawn. A session
// that ends is not opened again: the module announces the device again when
// it can reach it.
func (s *linkSource) serve(ctx context.Context, key string, one *sourced, baseline connectorapi.Set) {
	defer close(one.done)
	defer s.forget(key, one)

	fleet, base, _ := s.parent.bound()
	log := base.With("resource", s.instance.String(), "key", key)

	if one.after != nil {
		select {
		case <-one.after.done:
			one.after = nil
		case <-ctx.Done():
			return
		}
	}

	session, err := s.connect(ctx, key, one, baseline)
	if err != nil {
		log.WarnContext(ctx, "a printer a link module announced could not be reached", "error", err.Error())

		return
	}

	watched, released := watchSession(session)
	host := fleet.sourceArrivals(s.instance, baseline)

	if _, err = host.Admit(ctx, watched.Identity()); err != nil {
		log.WarnContext(ctx, "a printer a link module announced was not admitted", "error", err.Error())
		closeDialled(log, watched)

		return
	}

	id := host.DeviceID(watched.Identity())
	needed, arrived := fleet.needsHistory(ctx, id), time.Now()

	if err = host.Arrived(ctx, watched); err != nil {
		log.WarnContext(ctx, "the host did not take a printer a link module announced", "error", err.Error())
		closeDialled(log, watched)

		return
	}

	log.InfoContext(ctx, "a printer a link module announced arrived", "printer", id)

	fleet.backfillSourced(ctx, log, id, watched, needed, arrived)

	select {
	case <-released:
	case <-ctx.Done():
		closeDialled(log, watched)
	}
}

// connect opens the session at the key, under the unit id the host binds it
// to. The deadline covers the call and not the session.
func (s *linkSource) connect(
	ctx context.Context, key string, one *sourced, baseline connectorapi.Set,
) (connectorapi.Session, error) {
	dialCtx, done := context.WithTimeout(ctx, supervisor.DefaultStartTimeout)
	defer done()

	peer, gone, err := s.parent.reach(dialCtx, s.instance)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	one.gone = gone
	s.mu.Unlock()

	session, err := s.parent.client(s.instance).Connect(dialCtx, peer, gone,
		connectorapi.Endpoint{Address: key}, baseline.Clone())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.instance, err)
	}

	return &sourcedSession{Session: session, unit: one.unit}, nil
}

// closed is whether the channel is closed.
func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// forget drops a device whose session has ended, unless an announce has
// replaced it since.
func (s *linkSource) forget(key string, one *sourced) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.held[key] == one {
		delete(s.held, key)
	}
}

// stopAll ends every session of an instance that is uninstalled.
func (s *linkSource) stopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for key, one := range s.held {
		one.stop()
		delete(s.held, key)
	}
}

// Withdraw ends the device's session, and for gone retires it too
// (ADR-20261219-5m2 rules 10 and 11). It answers at once: the retirement
// waits for the session to end, and the session is closed on the module.
func (s *linkSource) Withdraw(_ context.Context, withdrawn driverwire.WithdrawParams) error {
	fleet, log, ready := s.parent.bound()
	if !ready {
		return errSourceNotReady
	}

	s.mu.Lock()
	one, held := s.held[withdrawn.Key]
	delete(s.held, withdrawn.Key)
	s.mu.Unlock()

	if held {
		one.stop()
	}

	if withdrawn.Reason != driverwire.WithdrawGone {
		return nil
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(fleet.life), sourceTimeout)
		defer cancel()

		if held {
			<-one.done
		}

		id := s.withdrawnID(fleet, withdrawn.Key)
		if id == "" {
			return
		}

		if err := fleet.retireSourced(ctx, id); err != nil {
			log.ErrorContext(ctx, "a printer removed at its own server could not be retired here",
				"resource", s.instance.String(), "printer", id, "error", err.Error())
		}
	}()

	return nil
}

// withdrawnID is the device a withdrawn key names. A withdraw does not carry
// here, so the key is matched to the relative key a device was bound under,
// on whole segments. The longest match wins.
func (s *linkSource) withdrawnID(fleet *devices, key string) string {
	var found, matched string

	for _, held := range fleet.sourcedEntries() {
		if held.instance != s.instance.String() || len(held.relative) <= len(matched) {
			continue
		}

		if key == held.relative || strings.HasSuffix(key, "/"+held.relative) {
			found, matched = held.id, held.relative
		}
	}

	return found
}

// sourcedSession is the session of a device a link module announced, under
// the unit id the host binds it to. What the module says the unit id is does
// not count, so a module cannot take the id of another device.
type sourcedSession struct {
	connectorapi.Session

	unit string
}

func (s *sourcedSession) Identity() connectorapi.Identity {
	identity := s.Session.Identity()
	identity.UnitUID, identity.UnitUIDAlias = s.unit, ""

	return identity
}

// Unwrap returns the module's session. capability.As calls it to find the
// optional parts, such as the renamer.
func (s *sourcedSession) Unwrap() connectorapi.Session { return s.Session }
