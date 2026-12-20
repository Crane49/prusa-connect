package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prusa3d/fractal-link/bridge"

	"github.com/prusa3d/prusa-connect/sdk/connectorapi"
	"github.com/prusa3d/prusa-connect/sdk/driverwire"
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
	"github.com/prusa3d/prusa-connect/sdk/fractal/prusa"
	"github.com/prusa3d/prusa-connect/sdk/fractal/schema"
	"github.com/prusa3d/prusa-connect/sdk/fractal/shadow"
	"github.com/prusa3d/prusa-connect/sdk/wirerpc"
)

// The state paths a printer below carries beside the ones the mapping table
// reads back. A server above shows a printer whose link is down as not
// reporting, with the time it last heard from it, and greys out its actions
// while the server that holds it does not allow control from above
// (ADR-20261219-3jt rules 3 and 9).
const (
	remoteConnectedPath = "/remote/connected"
	remoteLastSeenPath  = "/remote/last_seen"
	remoteControlPath   = "/remote/control"
)

// The interfaces and the properties of a printer node the source reads
// itself.
const (
	deviceIface      fractal.InterfaceName = "Device1"
	presenceIface    fractal.InterfaceName = "Presence1"
	controlIface     fractal.InterfaceName = "RemoteControl1"
	nameIface        fractal.InterfaceName = "DeviceName1"
	historyIface     fractal.InterfaceName = "PrintHistory1"
	typeProp         fractal.PropertyName  = "type"
	connectedProp    fractal.PropertyName  = "connected"
	allowedProp      fractal.PropertyName  = "allowed"
	nameProp         fractal.PropertyName  = "name"
	rootHashProp     fractal.PropertyName  = "rootHash"
	freeProp         fractal.PropertyName  = "free"
	printerType                            = "printer"
	firstInstance    fractal.InstanceID    = "1"
	listMethod       fractal.MethodName    = "List"
	sessionPatches                         = 256
	sourceEventQueue                       = 1024
	announceBudget                         = 10 * time.Second
)

// The errors of the source.
var (
	// errSourceNotServing is a connect before the node of this server runs.
	errSourceNotServing = errors.New("the node of this server is not running yet")
	// errNoPrinterNode is a connect for a key that names no printer node in
	// the shadow.
	errNoPrinterNode = errors.New("the key names no printer node below this server")
	// errVerbNotOffered is a command for a verb the session does not offer.
	errVerbNotOffered = errors.New("the printer does not offer this verb")
	// errSessionClosed is a call on a session that is closed.
	errSessionClosed = errors.New("the session is closed")
	// errHistoryRefused is a history the printer node did not answer with a
	// page.
	errHistoryRefused = errors.New("the printer below answered no page of its history")
)

// below is what the source sends down the tree. *fractalnode.Node implements
// it.
type below interface {
	caller
	Desire(ctx context.Context, req fractalnode.DesireRequest) error
}

// hostCaller is the call the source makes on the host to announce and
// withdraw a printer. *wirerpc.Conn implements it.
type hostCaller interface {
	Call(ctx context.Context, method wirerpc.Method, params any) (json.RawMessage, error)
}

// source shows the printer nodes below this server to the host as devices
// (ADR-20261219-3jt). It is the connectorapi.Outbound driver the host reaches
// over sdk/driverwire, and it announces and withdraws the printers it finds
// in the shadow. One shadow subscription feeds every session.
type source struct {
	host    hostCaller
	reverse *bridge.Reverse
	log     *slog.Logger

	mu sync.Mutex
	// live is the node this source reads, nil until the node runs.
	live *sourceLive
	// sessions are the sessions the host opened, by key.
	sessions map[string]*sourced
	// announced are the keys the host was told about and not told to
	// withdraw.
	announced map[string]struct{}
}

// sourceLive is the running node a source reads: the shadow, what sends a
// call down, and the path of this server.
type sourceLive struct {
	store *shadow.Store
	down  below
	here  func() fractal.NodePath
	// own reports whether a node directly under this server is the node of
	// one of this server's own printers, which the host already has.
	own func(id string) bool
}

// announces reports whether a node of the shadow is a printer this source
// shows the host: a printer below this server that is not one of its own.
func (l *sourceLive) announces(path fractal.NodePath) bool {
	here := l.here()
	if !here.IsAncestorOf(path) || !isPrinter(l.store, path) {
		return false
	}

	parent, _ := path.Parent()

	return parent != here || !l.own(string(path.Last()))
}

var _ connectorapi.Outbound = (*source)(nil)

// newSource returns a source that announces printers through host. It reads
// nothing until run gives it the node.
func newSource(host hostCaller, reverse *bridge.Reverse, log *slog.Logger) *source {
	return &source{
		host: host, reverse: reverse, log: log,
		sessions: make(map[string]*sourced), announced: make(map[string]struct{}),
	}
}

// fileVerbs are the verbs the host checks before it lists the files of a
// printer. A printer node with ContentStore1 offers them, and the session
// answers them from the content stores, not with a call down the tree.
func fileVerbs() []connectorapi.Capability {
	return []connectorapi.Capability{connectorapi.VerbSendInfo, connectorapi.VerbSendFileInfo}
}

// sourceBaseline is every verb the mapping table carries down the tree, and
// the verbs of the files on a printer.
func sourceBaseline(reverse *bridge.Reverse) connectorapi.Set {
	out := reverse.Baseline()
	for _, verb := range fileVerbs() {
		out[verb] = connectorapi.Value{Flag: true}
	}

	return out
}

// Baseline returns every verb a printer below may offer.
func (s *source) Baseline() connectorapi.Set {
	return sourceBaseline(s.reverse)
}

// Connect opens the session of one announced printer. The endpoint address
// is the key, the node path of the printer.
func (s *source) Connect(ctx context.Context, endpoint connectorapi.Endpoint, profile connectorapi.Set) (
	connectorapi.Session, error,
) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("connect %s: %w", endpoint.Address, err)
	}

	s.mu.Lock()
	live := s.live
	s.mu.Unlock()

	if live == nil {
		return nil, errSourceNotServing
	}

	path := fractal.NodePath(endpoint.Address)
	if !live.announces(path) {
		return nil, fmt.Errorf("%w: %s", errNoPrinterNode, endpoint.Address)
	}

	session := &sourced{
		src: s, live: live, key: endpoint.Address, path: path, profile: profile.Clone(),
		state: make(chan connectorapi.StatePatch, sessionPatches), sent: make(map[string]string),
		files:  make(chan connectorapi.FileChange, sessionFileChanges),
		listed: make(map[string]struct{}), roots: make(map[string]string),
	}

	s.mu.Lock()
	if old, held := s.sessions[session.key]; held {
		defer old.Close() //nolint:errcheck // Close of a session never fails.
	}

	s.sessions[session.key] = session
	s.mu.Unlock()

	session.refresh()

	return session, nil
}

// isPrinter reports whether a node of the shadow is a printer: its Device1
// says printer.
func isPrinter(store *shadow.Store, path fractal.NodePath) bool {
	raw, ok := store.Prop(shadow.Key{Node: path, Interface: deviceIface, Instance: firstInstance}, typeProp)
	if !ok {
		return false
	}

	kind, err := schema.ReadString(raw)

	return err == nil && kind == printerType
}

// run reads the shadow of the node until ctx ends. It announces every printer
// node it finds and passes each change to the session of its printer.
func (s *source) run(ctx context.Context, live *sourceLive) error {
	sub := live.store.Subscribe(sourceEventQueue)
	defer sub.Close()

	s.mu.Lock()
	s.live = live
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		s.live = nil
		s.mu.Unlock()
	}()

	s.rescan(ctx, live)

	missed := sub.Missed()

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, open := <-sub.Events():
			if !open {
				return nil
			}

			s.change(ctx, live, event)

			// A reader that fell behind lost events, so it reads the whole
			// shadow again.
			if now := sub.Missed(); now != missed {
				missed = now
				s.rescan(ctx, live)
			}
		}
	}
}

// change handles one event of the shadow.
func (s *source) change(ctx context.Context, live *sourceLive, event shadow.Event) {
	key := string(event.Key.Node)

	if session := s.session(key); session != nil {
		session.changed(event.Key)
	}

	switch {
	case event.Removed && event.Key.Interface == deviceIface:
		s.withdraw(ctx, key, driverwire.WithdrawGone)
	case event.Status == shadow.StatusOK && live.announces(event.Key.Node):
		s.announce(ctx, key, live.here())
	}
}

// rescan announces every printer of the shadow that is not announced, and
// withdraws as gone every announced printer the shadow no longer has.
func (s *source) rescan(ctx context.Context, live *sourceLive) {
	present := make(map[string]struct{})
	store, here := live.store, live.here()

	for path := range store.Nodes() {
		if !live.announces(path) {
			continue
		}

		present[string(path)] = struct{}{}

		if status, _, ok := store.Status(shadow.Key{Node: path, Interface: deviceIface, Instance: firstInstance}); ok &&
			status == shadow.StatusOK {
			s.announce(ctx, string(path), here)
		}

		if session := s.session(string(path)); session != nil {
			session.refresh()
		}
	}

	s.mu.Lock()
	announced := slices.Collect(maps.Keys(s.announced))
	s.mu.Unlock()

	for _, key := range announced {
		if _, still := present[key]; !still {
			s.withdraw(ctx, key, driverwire.WithdrawGone)
		}
	}
}

// childLost withdraws every printer under one child of this server as lost:
// the link to it is down, and the printers come back when it returns.
func (s *source) childLost(ctx context.Context, here fractal.NodePath, id fractal.NodeID) {
	s.withdrawUnder(ctx, here, id, driverwire.WithdrawLost)
}

// childRevoked withdraws every printer under one child of this server as
// gone: an operator revoked the child.
func (s *source) childRevoked(ctx context.Context, here fractal.NodePath, id fractal.NodeID) {
	s.withdrawUnder(ctx, here, id, driverwire.WithdrawGone)
}

// withdrawUnder withdraws every announced printer under one child.
func (s *source) withdrawUnder(ctx context.Context, here fractal.NodePath, id fractal.NodeID, reason driverwire.WithdrawReason) {
	child, err := here.Child(id)
	if err != nil {
		return
	}

	s.mu.Lock()
	var under []string

	for key := range s.announced {
		if child.Covers(fractal.NodePath(key)) {
			under = append(under, key)
		}
	}
	s.mu.Unlock()

	for _, key := range under {
		s.withdraw(ctx, key, reason)
	}
}

// announce tells the host about one printer, once.
func (s *source) announce(ctx context.Context, key string, here fractal.NodePath) {
	s.mu.Lock()
	_, done := s.announced[key]
	full := len(s.announced) >= driverwire.MaxAnnounced

	if !done && !full {
		s.announced[key] = struct{}{}
	}
	s.mu.Unlock()

	switch {
	case done:
		return
	case full:
		s.log.WarnContext(ctx, "a printer below is not shown on this server, because it shows the most "+
			"printers below it may", "key", key, "limit", driverwire.MaxAnnounced)

		return
	}

	called, cancel := context.WithTimeout(ctx, announceBudget)
	defer cancel()

	_, err := s.host.Call(called, driverwire.MethodAnnounce, driverwire.AnnounceParams{Key: key, Here: string(here)})
	if err != nil {
		// The next event or rescan of the printer tries again.
		s.mu.Lock()
		delete(s.announced, key)
		s.mu.Unlock()

		s.log.WarnContext(ctx, "the host did not take a printer below", "key", key, "error", err.Error())
	}
}

// withdraw tells the host that one announced printer is lost or gone.
func (s *source) withdraw(ctx context.Context, key string, reason driverwire.WithdrawReason) {
	s.mu.Lock()
	_, held := s.announced[key]
	delete(s.announced, key)
	s.mu.Unlock()

	if !held {
		return
	}

	called, cancel := context.WithTimeout(ctx, announceBudget)
	defer cancel()

	_, err := s.host.Call(called, driverwire.MethodWithdraw, driverwire.WithdrawParams{Key: key, Reason: reason})
	if err != nil {
		s.log.WarnContext(ctx, "the host did not take the withdrawal of a printer below",
			"key", key, "reason", string(reason), "error", err.Error())
	}
}

// session returns the open session of one key, or nil.
func (s *source) session(key string) *sourced {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.sessions[key]
}

// forget drops one session when it closes.
func (s *source) forget(session *sourced) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.sessions[session.key] == session {
		delete(s.sessions, session.key)
	}
}

// sourced is the session of one printer below. Its state is the printer
// node's interfaces in the shadow, read back through the mapping table.
type sourced struct {
	src     *source
	live    *sourceLive
	key     string
	path    fractal.NodePath
	profile connectorapi.Set

	mu     sync.Mutex
	state  chan connectorapi.StatePatch
	closed bool
	// sent is the last value sent at each path, so a change that leaves a
	// value as it was sends no patch.
	sent  map[string]string
	caps  connectorapi.Set
	epoch uint64
	// files carries the rescans of listed folders, listed has every folder
	// the host listed, and roots the last root hash of each content store.
	files  chan connectorapi.FileChange
	listed map[string]struct{}
	roots  map[string]string

	dropped atomic.Uint64
}

var (
	_ connectorapi.Session       = (*sourced)(nil)
	_ connectorapi.Filesystem    = (*sourced)(nil)
	_ connectorapi.Renamer       = (*sourced)(nil)
	_ connectorapi.HistorySource = (*sourced)(nil)
	_ connectorapi.CountsLink    = (*sourced)(nil)
)

// refresh sends the whole node and works out the capabilities again.
func (p *sourced) refresh() {
	var keys []shadow.Key

	for key := range p.live.store.Interfaces(p.path) {
		keys = append(keys, key)
	}

	p.recount(keys)
	p.watchStores(keys)

	for _, key := range keys {
		p.send(p.patchesOf(key))
	}

	p.send(p.remote())
}

// changed sends what one event of the shadow changed on the node.
func (p *sourced) changed(key shadow.Key) {
	var keys []shadow.Key

	for one := range p.live.store.Interfaces(p.path) {
		keys = append(keys, one)
	}

	p.recount(keys)
	p.watchStores([]shadow.Key{key})
	p.send(p.patchesOf(key))
	p.send(p.remote())
}

// patchesOf reads one interface of the node back into state patches.
func (p *sourced) patchesOf(key shadow.Key) []connectorapi.StatePatch {
	snapshot, ok := p.live.store.Get(key)
	if !ok || snapshot.Status == shadow.StatusEmpty {
		return nil
	}

	return p.src.reverse.State(key.Interface, key.Instance, snapshot.Props)
}

// remote returns the state of the link to the printer: whether it reports
// now, when it last did, and whether its server allows control from above.
func (p *sourced) remote() []connectorapi.StatePatch {
	connected := true

	var lastSeen fractal.Timestamp

	for key := range p.live.store.Interfaces(p.path) {
		status, at, ok := p.live.store.Status(key)
		if !ok {
			continue
		}

		if status == shadow.StatusStale {
			connected = false
		}

		lastSeen = max(lastSeen, at)
	}

	if raw, ok := p.prop(presenceIface, connectedProp); ok {
		if present, err := schema.ReadBool(raw); err == nil && !present {
			connected = false
		}
	}

	control := json.RawMessage("null")
	if raw, ok := p.prop(controlIface, allowedProp); ok && !schema.IsNull(raw) {
		control = raw
	}

	seen := json.RawMessage("null")
	if lastSeen != 0 {
		seen = json.RawMessage(strconv.FormatUint(uint64(lastSeen), 10))
	}

	return []connectorapi.StatePatch{
		{Path: remoteConnectedPath, Value: json.RawMessage(strconv.FormatBool(connected))},
		{Path: remoteLastSeenPath, Value: seen},
		{Path: remoteControlPath, Value: control},
	}
}

// prop reads one property of the first instance of an interface of the node.
func (p *sourced) prop(iface fractal.InterfaceName, name fractal.PropertyName) (json.RawMessage, bool) {
	return p.live.store.Prop(shadow.Key{Node: p.path, Interface: iface, Instance: firstInstance}, name)
}

// recount works out the capabilities from the interfaces the node has, and
// moves the epoch when they changed.
func (p *sourced) recount(keys []shadow.Key) {
	has := func(name fractal.InterfaceName) bool {
		return slices.ContainsFunc(keys, func(key shadow.Key) bool { return key.Interface == name })
	}

	offered := make(connectorapi.Set)
	baseline := p.src.reverse.Baseline()

	for _, verb := range p.src.reverse.Verbs(has) {
		for key, value := range baseline {
			if key.Verb() == verb {
				offered[key] = value
			}
		}
	}

	if has(fractalfiles.InterfaceName) {
		for _, verb := range fileVerbs() {
			offered[verb] = connectorapi.Value{Flag: true}
		}
	}

	caps := offered.Intersect(p.profile)

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.caps == nil || caps.Digest() != p.caps.Digest() {
		p.caps = caps
		p.epoch++
	}
}

// send puts the patches that change a value on the state channel. A full
// channel drops a patch and counts it, so the shadow never waits for the
// host.
func (p *sourced) send(patches []connectorapi.StatePatch) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return
	}

	for _, patch := range patches {
		if p.sent[patch.Path] == string(patch.Value) {
			continue
		}

		select {
		case p.state <- patch:
			p.sent[patch.Path] = string(patch.Value)
		default:
			p.dropped.Add(1)
		}
	}
}

// Identity returns the vendor, the model, the serial and the firmware of the
// printer from its Device1 and UpgradableDevice1, and the key as its unit id.
func (p *sourced) Identity() connectorapi.Identity {
	identity := p.src.reverse.Identity(func(iface fractal.InterfaceName, name fractal.PropertyName) json.RawMessage {
		raw, _ := p.prop(iface, name)

		return raw
	})
	identity.UnitUID = p.key

	return identity
}

// Capabilities returns the verbs the interfaces of the node carry, inside the
// profile.
func (p *sourced) Capabilities() (connectorapi.Set, uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.caps.Clone(), p.epoch
}

// Do sends one command down the tree as the Fractal call it becomes.
func (p *sourced) Do(ctx context.Context, cmd connectorapi.Command) (connectorapi.Result, error) {
	if err := ctx.Err(); err != nil {
		return connectorapi.Result{}, fmt.Errorf("%s: %w", cmd.Verb, err)
	}

	caps, _ := p.Capabilities()
	if !caps.Has(cmd.Verb) {
		return connectorapi.Result{}, fmt.Errorf("%w: %s", errVerbNotOffered, cmd.Verb)
	}

	// The shadow holds the content stores already, so there is nobody to ask.
	if slices.Contains(fileVerbs(), cmd.Verb) {
		return connectorapi.Result{OK: true}, nil
	}

	call, err := p.src.reverse.Command(cmd)
	if err != nil {
		return connectorapi.Result{}, fmt.Errorf("%s: %w", cmd.Verb, err)
	}

	if call.Method == "" {
		return p.desire(ctx, call.Interface, call.Instance, call.Props)
	}

	res, err := callFractalMethod(ctx, p.live.down, fractalnode.CallRequest{
		Target: p.path, Interface: call.Interface, Instance: call.Instance, Method: call.Method, Params: call.Params,
	})
	if err != nil {
		return connectorapi.Result{}, err
	}

	if res.Error != nil {
		return connectorapi.Result{OK: false, MachineReason: res.Error.Message}, nil
	}

	return connectorapi.Result{OK: true, Raw: res.Result}, nil
}

// desire sends a change of properties down the tree. The node below answers
// no DES, so the change is accepted once it is sent.
func (p *sourced) desire(
	ctx context.Context, iface fractal.InterfaceName, instance fractal.InstanceID, props fractal.Props,
) (connectorapi.Result, error) {
	err := p.live.down.Desire(ctx, fractalnode.DesireRequest{
		Target: p.path, Interface: iface, Instance: instance, Props: props,
	})
	if err != nil {
		return connectorapi.Result{}, fmt.Errorf("change %s on %s: %w", iface, p.path, err)
	}

	return connectorapi.Result{OK: true}, nil
}

// Rename writes DeviceName1.name of the printer. The server that holds it
// decides whether the name is taken (ADR-20261219-3jt rule 10).
func (p *sourced) Rename(ctx context.Context, name string) error {
	if _, err := p.desire(ctx, nameIface, firstInstance, fractal.Props{nameProp: mustString(name)}); err != nil {
		return err
	}

	return nil
}

// History reads one page of PrintHistory1.List of the printer. A node with
// no such instance has no history, and answers an empty page.
func (p *sourced) History(ctx context.Context, after string) (connectorapi.HistoryPage, error) {
	res, err := callFractalMethod(ctx, p.live.down, fractalnode.CallRequest{
		Target: p.path, Interface: historyIface, Instance: firstInstance, Method: listMethod,
		Params: []json.RawMessage{mustString(after)},
	})
	if err != nil {
		return connectorapi.HistoryPage{}, err
	}

	if res.Error != nil {
		if res.Error.Code == fractal.CodeObjectNotFound {
			return connectorapi.HistoryPage{}, nil
		}

		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %s.%s answered %d: %s", errHistoryRefused,
			historyIface, listMethod, res.Error.Code, res.Error.Message)
	}

	var text string
	if err = json.Unmarshal(res.Result, &text); err != nil {
		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %s.%s answered no text", errHistoryRefused,
			historyIface, listMethod)
	}

	page, err := prusa.DecodeHistoryPage(text)
	if err != nil {
		return connectorapi.HistoryPage{}, fmt.Errorf("%w: %w", errHistoryRefused, err)
	}

	return historyOf(page), nil
}

// historyOf is one page of PrintHistory1 as the host reads it. Next is empty
// when it is null.
func historyOf(page prusa.HistoryPage) connectorapi.HistoryPage {
	out := connectorapi.HistoryPage{Jobs: make([]connectorapi.EndedJob, 0, len(page.Jobs))}
	if page.Next != nil {
		out.Next = *page.Next
	}

	for _, job := range page.Jobs {
		one := connectorapi.EndedJob{
			ID: job.ID, DeviceJobID: deref(job.JobNumber), Path: deref(job.Path),
			DisplayName: deref(job.DisplayName), State: deref(job.State),
			Ended: time.UnixMilli(job.Ended).UTC(), Outcome: strings.ToLower(deref(job.Outcome)),
		}

		if job.Size != nil {
			one.Size = *job.Size
		}

		if job.Progress != nil {
			one.Progress = *job.Progress
		}

		if job.Started != nil {
			one.Started = time.UnixMilli(*job.Started).UTC()
		}

		out.Jobs = append(out.Jobs, one)
	}

	return out
}

// deref is the text a value names, and empty for null.
func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

// mustString encodes one text as a JSON string.
func mustString(text string) json.RawMessage {
	raw, err := json.Marshal(text)
	if err != nil {
		return json.RawMessage(`""`)
	}

	return raw
}

// State returns the channel of the session's state patches.
func (p *sourced) State() <-chan connectorapi.StatePatch {
	return p.state
}

// Close ends the session and closes its state channel. It is safe to call
// more than once.
func (p *sourced) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil
	}

	p.closed = true
	close(p.state)
	p.src.forget(p)

	return nil
}

// Dropped is how many patches the session dropped because the host did not
// read them.
func (p *sourced) Dropped() uint64 { return p.dropped.Load() }

// Refused is zero: the shadow has already checked every value.
func (p *sourced) Refused() uint64 { return 0 }

// Storages returns the content stores of the printer node, read-only.
func (p *sourced) Storages(context.Context) ([]connectorapi.Storage, error) {
	var out []connectorapi.Storage

	for key := range p.live.store.Interfaces(p.path) {
		if key.Interface != fractalfiles.InterfaceName {
			continue
		}

		storage := connectorapi.Storage{
			Mountpoint: "/" + string(key.Instance), Name: string(key.Instance), ReadOnly: true,
		}

		if raw, ok := p.live.store.Prop(key, freeProp); ok {
			if free, err := schema.ReadInt(raw); err == nil {
				storage.FreeSpace, storage.FreeSpaceKnown = free, true
			}
		}

		out = append(out, storage)
	}

	slices.SortFunc(out, func(a, b connectorapi.Storage) int { return strings.Compare(a.Name, b.Name) })

	return out, nil
}

// List returns one directory of a content store of the printer node. It walks
// from the root listing of the store, one List call per folder.
func (p *sourced) List(ctx context.Context, path string) (connectorapi.Listing, error) {
	if err := connectorapi.RefusePathEscape(path); err != nil {
		return connectorapi.Listing{}, err //nolint:wrapcheck // the fault the contract names.
	}

	path = strings.Trim(path, "/")
	if path == "" {
		return p.root(ctx)
	}

	// Also a folder the store does not hold yet: the host keeps the failure
	// until the store changes.
	p.listedFolder(path)

	segments := strings.Split(path, "/")
	key := shadow.Key{Node: p.path, Interface: fractalfiles.InterfaceName, Instance: fractal.InstanceID(segments[0])}

	raw, ok := p.live.store.Prop(key, rootHashProp)
	if !ok || schema.IsNull(raw) {
		return connectorapi.Listing{}, nothingAt(path)
	}

	text, err := schema.ReadString(raw)
	if err != nil {
		return connectorapi.Listing{}, nothingAt(path)
	}

	id, err := fractalfiles.ParseText(text)
	if err != nil {
		return connectorapi.Listing{}, nothingAt(path)
	}

	listing, err := p.listing(ctx, key, id)
	if err != nil {
		return connectorapi.Listing{}, err
	}

	for _, segment := range segments[1:] {
		next := slices.IndexFunc(listing.Entries, func(entry fractalfiles.Entry) bool {
			return entry.Name == segment && entry.Kind == fractalfiles.KindDirectory
		})
		if next < 0 {
			return connectorapi.Listing{}, nothingAt(path)
		}

		if listing, err = p.listing(ctx, key, listing.Entries[next].Hash); err != nil {
			return connectorapi.Listing{}, err
		}
	}

	out := connectorapi.Listing{
		Directory: connectorapi.File{Path: path, Name: segments[len(segments)-1], Folder: true, ReadOnly: true},
	}

	for _, entry := range listing.Entries {
		file := connectorapi.File{Path: path + "/" + entry.Name, Name: entry.Name, ReadOnly: true}
		if entry.Kind == fractalfiles.KindDirectory {
			file.Folder = true
		} else {
			file.Size = int64(min(entry.Size, uint64(1)<<62))
		}

		out.Entries = append(out.Entries, file)
	}

	return out, nil
}

// root lists the storages as the folders of the root.
func (p *sourced) root(ctx context.Context) (connectorapi.Listing, error) {
	storages, err := p.Storages(ctx)
	if err != nil {
		return connectorapi.Listing{}, err
	}

	out := connectorapi.Listing{Directory: connectorapi.File{Folder: true, ReadOnly: true}}
	for _, storage := range storages {
		out.Entries = append(out.Entries, connectorapi.File{Path: storage.Name, Name: storage.Name, Folder: true, ReadOnly: true})
	}

	return out, nil
}

// listing reads one listing of a content store of the printer node.
func (p *sourced) listing(ctx context.Context, key shadow.Key, id fractalfiles.Identity) (fractalfiles.Listing, error) {
	data, err := listStore(ctx, p.live.down, storeAddress{node: key.Node, instance: key.Instance, id: id})
	if err != nil {
		return fractalfiles.Listing{}, fmt.Errorf("%w: %w", connectorapi.ErrListingRefused, err)
	}

	listing, err := fractalfiles.DecodeListing(data)
	if err != nil {
		return fractalfiles.Listing{}, fmt.Errorf("%w: %w", connectorapi.ErrListingRefused, err)
	}

	return listing, nil
}

// nothingAt is the error of a path the printer holds nothing at.
func nothingAt(path string) error {
	return fmt.Errorf("%w: %w: %s", connectorapi.ErrListingRefused, connectorapi.ErrNothingAtPath, path)
}
