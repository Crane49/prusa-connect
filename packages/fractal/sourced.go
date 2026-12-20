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
	"github.com/prusa3d/prusa-connect/sdk/fractal"
	fractalfiles "github.com/prusa3d/prusa-connect/sdk/fractal/files"
	fractalnode "github.com/prusa3d/prusa-connect/sdk/fractal/node"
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
	lastSeenProp     fractal.PropertyName  = "lastSeen"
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
	// announceRetry is how long the source waits before it announces again
	// a printer the host refused, so a refusal that lasts costs one call and
	// one log line per printer and minute, and not one per report.
	announceRetry = time.Minute
	// resendEvery is how often the source sends again the state patches a
	// full session channel held back.
	resendEvery = time.Second
	// desireBudget is how long a change of a property waits for the printer
	// below to report the value, and desirePoll how often it looks.
	desireBudget = 10 * time.Second
	desirePoll   = 100 * time.Millisecond
	// minKeyDepth is how many segments below this server a printer key has
	// at least: the server that holds the printer, and the printer. A node
	// directly below this server is a server or one of this server's own
	// printers, never a printer this source announces.
	minKeyDepth = 2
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
	// errHistoryRefused is a history the printer node did not answer with a
	// page.
	errHistoryRefused = errors.New("the printer below answered no page of its history")
	// errNotApplied is a change of a property that the printer below did not
	// report within desireBudget. The server that holds it refused it, or it
	// did not answer.
	errNotApplied = errors.New("the server that holds the printer did not apply the change")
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

	// listings are the listings of content stores read lately, by identity.
	listings *listingCache

	mu sync.Mutex
	// live is the node this source reads, nil until the node runs.
	live *sourceLive
	// sessions are the sessions the host opened, by key.
	sessions map[string]*sourced
	// announced are the keys the host was told about and not told to
	// withdraw.
	announced map[string]struct{}
	// departed are the keys withdrawn as lost. The host keeps their devices,
	// so a revocation or a removal still withdraws them as gone.
	departed map[string]struct{}
	// refused are the keys the host refused, with the time the source may
	// announce each again.
	refused map[string]time.Time
	// jobs are the losses and revocations of children that wait for run, so
	// every call on the host is made by run, in order. wake tells run.
	jobs []func(context.Context)
	wake chan struct{}
}

// sourceLive is the running node a source reads: the shadow, what sends a
// call down, and the path of this server.
type sourceLive struct {
	store *shadow.Store
	down  below
	here  func() fractal.NodePath
}

// announces reports whether a node of the shadow is a printer this source
// shows the host: a printer of a server below this one. A node directly below
// this server is never one, whatever its Device1 says: it is a server below,
// or one of this server's own printers, which the host already has.
func (l *sourceLive) announces(path fractal.NodePath) bool {
	return deepEnough(l.here(), path) && isPrinter(l.store, path)
}

// deepEnough reports whether path is at least minKeyDepth segments below
// here.
func deepEnough(here, path fractal.NodePath) bool {
	return here.IsAncestorOf(path) && path.Depth()-here.Depth() >= minKeyDepth
}

var _ connectorapi.Outbound = (*source)(nil)

// newSource returns a source that announces printers through host. It reads
// nothing until run gives it the node.
func newSource(host hostCaller, reverse *bridge.Reverse, log *slog.Logger) *source {
	return &source{
		host: host, reverse: reverse, log: log, listings: newListingCache(),
		sessions: make(map[string]*sourced), announced: make(map[string]struct{}),
		departed: make(map[string]struct{}), refused: make(map[string]time.Time),
		wake: make(chan struct{}, 1),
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
		pending: make(map[string]json.RawMessage),
		files:   make(chan connectorapi.FileChange, sessionFileChanges),
		listed:  make(map[string]struct{}), roots: make(map[string]string),
	}

	s.mu.Lock()
	if old, held := s.sessions[session.key]; held {
		defer old.Close()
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
		s.jobs = nil
		s.mu.Unlock()
	}()

	s.rescan(ctx, live)

	missed := sub.Missed()

	resend := time.NewTicker(resendEvery)
	defer resend.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.wake:
			for _, job := range s.takeJobs() {
				job(ctx)
			}
		case <-resend.C:
			for _, session := range s.openSessions() {
				session.send(nil)
			}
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
	sent map[string]string
	// pending is the newest value at each path that a full channel held back.
	// The next send puts it on the channel first.
	pending map[string]json.RawMessage
	caps    connectorapi.Set
	epoch   uint64
	// counted names the interfaces the capabilities were worked out from.
	counted string
	// files carries the rescans of listed folders, listed has every folder
	// the host listed, and roots the last root hash of each content store.
	files  chan connectorapi.FileChange
	listed map[string]struct{}
	roots  map[string]string
	// watched is true once watchStores has seen the stores of the node.
	watched bool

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
	keys := p.interfaces()

	p.recount(keys)
	p.watchStores(keys)

	for _, key := range keys {
		p.send(p.patchesOf(key))
	}

	p.send(p.remote(keys))
}

// changed sends what one event of the shadow changed on the node.
func (p *sourced) changed(key shadow.Key) {
	keys := p.interfaces()

	p.recount(keys)
	p.watchStores([]shadow.Key{key})
	p.send(p.patchesOf(key))
	p.send(p.remote(keys))
}

// interfaces returns the interfaces of the node the printer has now. While
// Device1 reports, an interface left STALE is one the printer no longer
// registers, such as the slots of a detached MMU, and it is left out.
func (p *sourced) interfaces() []shadow.Key {
	deviceStale := true
	if status, _, ok := p.live.store.Status(p.deviceKey()); ok {
		deviceStale = status != shadow.StatusOK
	}

	var keys []shadow.Key

	for key := range p.live.store.Interfaces(p.path) {
		if !deviceStale {
			if status, _, ok := p.live.store.Status(key); ok && status == shadow.StatusStale {
				continue
			}
		}

		keys = append(keys, key)
	}

	return keys
}

// deviceKey is the Device1 instance of the node.
func (p *sourced) deviceKey() shadow.Key {
	return shadow.Key{Node: p.path, Interface: deviceIface, Instance: firstInstance}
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
// The printer reports while its Device1 is OK and its Presence1 does not say
// it is away. keys are the interfaces the printer has now.
func (p *sourced) remote(keys []shadow.Key) []connectorapi.StatePatch {
	status, _, ok := p.live.store.Status(p.deviceKey())
	connected := ok && status == shadow.StatusOK

	var lastSeen fractal.Timestamp

	for _, key := range keys {
		if _, at, held := p.live.store.Status(key); held {
			lastSeen = max(lastSeen, at)
		}
	}

	if raw, held := p.prop(presenceIface, connectedProp); held {
		if present, err := schema.ReadBool(raw); err == nil && !present {
			connected = false
		}
	}

	if raw, held := p.prop(presenceIface, lastSeenProp); held && !schema.IsNull(raw) {
		if at, err := schema.ReadInt(raw); err == nil && at > 0 {
			lastSeen = fractal.Timestamp(at)
		}
	}

	control := json.RawMessage("null")
	if raw, held := p.prop(controlIface, allowedProp); held && !schema.IsNull(raw) {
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
// moves the epoch when they changed. It does nothing while the node has the
// same interfaces as at the last count.
func (p *sourced) recount(keys []shadow.Key) {
	names := make([]string, 0, len(keys))
	for _, key := range keys {
		names = append(names, string(key.Interface))
	}

	slices.Sort(names)
	counted := strings.Join(slices.Compact(names), ",")

	p.mu.Lock()
	same := p.caps != nil && p.counted == counted
	p.mu.Unlock()

	if same {
		return
	}

	has := func(name fractal.InterfaceName) bool {
		_, found := slices.BinarySearch(names, string(name))

		return found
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

	p.counted = counted

	if p.caps == nil || caps.Digest() != p.caps.Digest() {
		p.caps = caps
		p.epoch++
	}
}

// send puts the patches that change a value on the state channel. A full
// channel holds a patch back, newest value per path, so the shadow never
// waits for the host. The next send, at the latest resendEvery later, puts
// the held patches on the channel first. A held value that a newer one
// replaces is counted as dropped.
func (p *sourced) send(patches []connectorapi.StatePatch) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return
	}

	for _, path := range slices.Sorted(maps.Keys(p.pending)) {
		select {
		case p.state <- connectorapi.StatePatch{Path: path, Value: p.pending[path]}:
			p.sent[path] = string(p.pending[path])
			delete(p.pending, path)
		default:
		}
	}

	for _, patch := range patches {
		if held, waits := p.pending[patch.Path]; waits {
			if string(held) != string(patch.Value) {
				p.dropped.Add(1)
			}

			if p.sent[patch.Path] == string(patch.Value) {
				delete(p.pending, patch.Path)
			} else {
				p.pending[patch.Path] = patch.Value
			}

			continue
		}

		if p.sent[patch.Path] == string(patch.Value) {
			continue
		}

		select {
		case p.state <- patch:
			p.sent[patch.Path] = string(patch.Value)
		default:
			p.pending[patch.Path] = patch.Value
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

	return resultOf(res), nil
}

// resultOf is the answer to a command: a printer that refuses a call answers
// with a result that is not OK, which is not a failure of the call itself.
func resultOf(res fractal.RES) connectorapi.Result {
	if res.Error != nil {
		return connectorapi.Result{OK: false, MachineReason: res.Error.Message}
	}

	return connectorapi.Result{OK: true, Raw: res.Result}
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
