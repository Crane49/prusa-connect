package app

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/kernel/machinetext"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
)

// anyInterface is the address the module listens on for the servers below.
const anyInterface = "0.0.0.0"

// loopback is the address the module listens on when its settings name none.
const loopback = "127.0.0.1"

// accept is AcceptLinks of the links API (ADR-20261222-34r rules 9 to 11).
func (s *linkSetup) accept(
	ctx context.Context, principal string, request httpapi.LinkAccept, dryRun bool,
) (linkPlan, error) {
	who, err := s.caller(ctx, principal)
	if err != nil {
		return linkPlan{}, err
	}

	if err = modulesRefused(s.core); err != nil {
		return linkPlan{}, err
	}

	s.running.Lock()
	defer s.running.Unlock()

	state, err := s.begin(ctx, who)
	if err != nil {
		return linkPlan{}, err
	}

	if err = s.refuseOtherLink(); err != nil {
		return linkPlan{}, err
	}

	host, address, ok := linkAddress(request.Address, s.recipe.ClientPort)
	if !ok || address != net.JoinHostPort(host, strconv.Itoa(s.recipe.ClientPort)) {
		return linkPlan{}, httpfault.RequestInvalid("body.address",
			"expected a host name or an IP address, with no port",
			"the address is not a host name or an IP address")
	}

	encryption, err := s.encryptionOf(state, request.LinkEncryption)
	if err != nil {
		return linkPlan{}, err
	}

	plan := linkPlan{settings: cloneLinkSettings(state.settings), enabled: true}

	if err = s.planShared(state, &plan, encryption, host); err != nil {
		return linkPlan{}, err
	}

	if parent := linkSetting[string](state.settings, linkSettingJoinAddress); parent != "" {
		_, above, _ := linkAddress(parent, s.recipe.ClientPort)

		if encrypts := joinEncrypts(state.settings); encrypts != encryption.encrypts() {
			return linkPlan{}, httpfault.LinkEncryptionDiffers(above, encrypts)
		}
	}

	if state.accepts() && s.trustIn(state.settings) != s.trustIn(plan.settings) {
		plan.guard = s.refuseEncryptionChange
	}

	if err = s.planAccept(&plan, state, request, encryption, host); err != nil {
		return linkPlan{}, err
	}

	return plan, s.carryOut(ctx, principal, state, plan, dryRun)
}

// planAccept writes the accept and shadow blocks. A setting the request leaves
// out keeps the value it has.
func (s *linkSetup) planAccept(
	plan *linkPlan, state linkState, request httpapi.LinkAccept, encryption linkEncryption, host string,
) error {
	nodeID := linkSetting[string](plan.settings, linkSettingNodeID)
	if nodeID == "" {
		nodeID = nodeNameOf(host)
	}

	verification := linkSetting[string](plan.settings, linkSettingVerification)
	if verification == "" {
		verification = s.recipe.TrustMode
	}

	patterns := linkSetting[[]any](plan.settings, linkSettingShadow)
	if len(patterns) == 0 {
		patterns = []any{"*"}
	}

	// The module reads a missing ask_first as false, and a server that already
	// accepts others with it missing keeps that.
	askFirst := !state.accepts() || linkSetting[bool](state.settings, linkSettingAskFirst)
	if request.AskFirst != nil {
		askFirst = *request.AskFirst
	}

	return s.recipe.setAll(plan.settings, map[string]any{
		linkSettingNodeID:       nodeID,
		linkSettingAdvertise:    encryption.scheme() + net.JoinHostPort(host, strconv.Itoa(s.recipe.LeafPort)),
		linkSettingClientListen: net.JoinHostPort(anyInterface, strconv.Itoa(s.recipe.ClientPort)),
		linkSettingLeafListen:   net.JoinHostPort(anyInterface, strconv.Itoa(s.recipe.LeafPort)),
		linkSettingVerification: verification,
		linkSettingAskFirst:     askFirst,
		linkSettingShadow:       patterns,
	})
}

// refuseEncryptionChange refuses to change how this server encrypts while
// servers below it connect with the encryption it has. A module that cannot
// start with its certificate files serves none of them, and a change is the way
// out.
func (s *linkSetup) refuseEncryptionChange(ctx context.Context, state linkState) error {
	if state.reading == nil && s.filesBroken(state) {
		return nil
	}

	below, err := s.serversBelow(ctx, state)
	if err != nil || len(below) == 0 {
		return err
	}

	return httpfault.LinkEncryptionInUse(s.instance.String(), strings.Join(below, ", "))
}

// join is JoinLink of the links API (ADR-20261222-34r rules 12 to 16 and 24
// to 26).
func (s *linkSetup) join(
	ctx context.Context, principal string, request httpapi.LinkJoin, dryRun bool,
) (linkPlan, error) {
	who, err := s.caller(ctx, principal)
	if err != nil {
		return linkPlan{}, err
	}

	if err = modulesRefused(s.core); err != nil {
		return linkPlan{}, err
	}

	s.running.Lock()
	defer s.running.Unlock()

	state, err := s.begin(ctx, who)
	if err != nil {
		return linkPlan{}, err
	}

	if err = s.refuseOtherLink(); err != nil {
		return linkPlan{}, err
	}

	if err = s.refuseServersBelow(ctx, state); err != nil {
		return linkPlan{}, err
	}

	if place := state.place(); place != "" && !request.ReplacePlace {
		return linkPlan{}, httpfault.LinkHasPlace(s.instance.String(), place)
	}

	// The host refuses this name for a server below it, because its device
	// filter uses it for the printers connected to the server itself.
	if strings.EqualFold(request.Name, sourceLocal) {
		return linkPlan{}, httpfault.RequestInvalid("body.name", "expected another name",
			sourceLocal+" names the printers connected to a server itself")
	}

	record, err := s.parentRecord(ctx, state, request.ParentAccess, request.Devices)
	if err != nil {
		return linkPlan{}, err
	}

	plan, err := s.planJoin(ctx, state, request, dryRun)
	if err != nil {
		return linkPlan{}, err
	}

	record.Address = linkSetting[string](plan.settings, linkSettingJoinAddress)

	held, _, err := s.store.LinkParent()
	if err != nil {
		return linkPlan{}, httpfault.Unexpected("read what the last join decided").Wrap(err)
	}

	plan.resets = s.recipe.limitParent(plan.settings)

	// A join of the same server again that leaves parent_access out keeps what
	// a person decided for it.
	plan.access, plan.devices = record.Access, record.Devices
	if request.ParentAccess == "" && held.Address == record.Address {
		plan.access, plan.devices = held.Access, s.selected(ctx, state.who, held)
	} else {
		plan.record = func(ctx context.Context) error { return s.parents.replace(ctx, state.who, &record, state.reading) }
	}

	return plan, s.carryOut(ctx, principal, state, plan, dryRun)
}

// leave is LeaveLink of the links API (ADR-20261222-34r rules 20 to 23).
func (s *linkSetup) leave(ctx context.Context, principal string, dryRun bool) (linkPlan, error) {
	who, err := s.caller(ctx, principal)
	if err != nil {
		return linkPlan{}, err
	}

	s.running.Lock()
	defer s.running.Unlock()

	state, err := s.begin(ctx, who)
	if err != nil {
		return linkPlan{}, err
	}

	plan := linkPlan{
		settings: cloneLinkSettings(state.settings), clears: true, settingsOnly: true, guard: s.refuseServersBelow,
		record: func(ctx context.Context) error { return s.parents.replace(ctx, state.who, nil, state.reading) },
	}

	if state.found {
		if err = s.refuseServersBelow(ctx, state); err != nil {
			return linkPlan{}, err
		}
	}

	// A server that joins none can still hold a record: somebody removed the
	// module or the join block without a leave.
	if !state.found || !state.joins() && state.place() == "" {
		if dryRun {
			return plan, nil
		}

		if err = plan.record(context.WithoutCancel(ctx)); err != nil {
			return linkPlan{}, httpfault.Unexpected("take back what the server above may control").Wrap(err)
		}

		return plan, nil
	}

	plan.enabled = state.declared.Spec.Enabled
	delete(plan.settings, linkSettingJoin)

	trusted := linkSetting[[]any](plan.settings, linkSettingAuthorities)
	if own := s.withoutParents(trusted); len(own) < len(trusted) {
		if err = s.recipe.set(plan.settings, linkSettingAuthorities, own); err != nil {
			return linkPlan{}, err
		}
	}

	return plan, s.carryOut(ctx, principal, state, plan, dryRun)
}

// withoutParents is a list of authority files without the ones a join kept of a
// server above.
func (s *linkSetup) withoutParents(files []any) []any {
	return slices.DeleteFunc(slices.Clone(files), func(one any) bool {
		path, _ := one.(string)

		return s.authority.keepsParent(path)
	})
}

// access is SetLinkAccess of the links API (ADR-20261222-34r rule 30).
func (s *linkSetup) access(
	ctx context.Context, principal string, request httpapi.LinkAccess, dryRun bool,
) (linkPlan, error) {
	who, err := s.caller(ctx, principal)
	if err != nil {
		return linkPlan{}, err
	}

	s.running.Lock()
	defer s.running.Unlock()

	state, err := s.begin(ctx, who)
	if err != nil {
		return linkPlan{}, err
	}

	if !state.joins() {
		return linkPlan{}, httpfault.LinkNotJoined(s.instance.String())
	}

	record, err := s.parentRecord(ctx, state, request.ParentAccess, request.Devices)
	if err != nil {
		return linkPlan{}, err
	}

	record.Address = linkSetting[string](state.settings, linkSettingJoinAddress)
	plan := linkPlan{
		settings: cloneLinkSettings(state.settings), enabled: state.declared.Spec.Enabled, settingsOnly: true,
		access: record.Access, devices: record.Devices,
		record: func(ctx context.Context) error { return s.parents.change(ctx, state.who, record, state.reading) },
	}

	// Only this setting makes the module start again.
	if plan.resets = s.recipe.limitParent(plan.settings); len(plan.resets) > 0 {
		return plan, s.carryOut(ctx, principal, state, plan, dryRun)
	}

	if dryRun {
		return plan, nil
	}

	if err = plan.record(context.WithoutCancel(ctx)); err != nil {
		return linkPlan{}, httpfault.Unexpected("record what the server above may control").Wrap(err)
	}

	return plan, nil
}

// planJoin looks at the server above and writes the settings of the join.
func (s *linkSetup) planJoin(
	ctx context.Context, state linkState, request httpapi.LinkJoin, dryRun bool,
) (linkPlan, error) {
	plan := linkPlan{
		settings: cloneLinkSettings(state.settings), enabled: true, clears: true, guard: s.refuseServersBelow,
	}

	_, address, ok := linkAddress(request.Address, s.recipe.ClientPort)
	if !ok {
		return linkPlan{}, httpfault.RequestInvalid("body.address",
			"expected a host name or an IP address, with or without a port",
			"the address is not a host name or an IP address")
	}

	encryption, err := s.encryptionOf(state, request.LinkEncryption)
	if err != nil {
		return linkPlan{}, err
	}

	if err = s.planShared(state, &plan, encryption, ""); err != nil {
		return linkPlan{}, err
	}

	trusted, err := s.lookAbove(ctx, &plan, address, encryption, request.Fingerprint, dryRun)
	if err != nil {
		return linkPlan{}, err
	}

	// The real call asks only the join port. A server above that shares no files
	// can be joined, and the person saw the answer of the dry run.
	if dryRun {
		if err = s.lookAtPorts(ctx, plan.parent, address, encryption, request); err != nil {
			return linkPlan{}, err
		}
	}

	if trusted != "" {
		trusts := linkSetting[[]any](plan.settings, linkSettingAuthorities)
		if err = s.recipe.set(
			plan.settings,
			linkSettingAuthorities,
			append(slices.Clone(trusts), trusted),
		); err != nil {
			return linkPlan{}, err
		}
	}

	written := map[string]any{
		linkSettingNodeID:      request.Name,
		linkSettingJoinAddress: encryption.scheme() + address,
	}
	// A server above that checks tokens needs the one the person wrote into the
	// settings, and no request carries it.
	if token := linkSetting[string](plan.settings, linkSettingJoinCredential); token != "" {
		written[linkSettingJoinCredential] = token
	}

	delete(plan.settings, linkSettingJoin)

	if err = s.recipe.setAll(plan.settings, written); err != nil {
		return linkPlan{}, err
	}

	// A server that also accepts others tells them how to connect, and that
	// has to change with the encryption.
	if advertised := linkSetting[string](plan.settings, linkSettingAdvertise); advertised != "" {
		_, own, _ := linkAddress(advertised, s.recipe.LeafPort)
		err = s.recipe.set(plan.settings, linkSettingAdvertise, encryption.scheme()+own)
	}

	return plan, err
}

// planShared plans what accept and join have in common: the install of the
// module, the data directory, the certificates and the files block. host is the address accept
// was given, and empty for a join, which keeps the one this server has.
func (s *linkSetup) planShared(
	state linkState, plan *linkPlan, encryption linkEncryption, host string,
) error {
	port, err := s.filesPort(state)
	if err != nil {
		return err
	}

	if !state.installed(s.recipe) {
		offered, offerErr := s.offered()
		if offerErr != nil {
			return offerErr
		}

		plan.install = &httpapi.LinkInstall{
			Module: s.recipe.Module, Version: offered.Version, Requests: resource.RequestsOf(asksOf(offered)),
		}
	}

	accepting := host != ""
	names, _ := s.names()

	if host == "" {
		host = s.ownHost(state.settings, names)
	}

	// An accept keeps the trust in the server above, and a join replaces it.
	var kept []any
	if accepting && state.joins() {
		kept = linkSetting[[]any](state.settings, linkSettingAuthorities)
	}

	scheme := "https"

	switch encryption.mode {
	case httpapi.LinkTLSOff:
		scheme = "http"

		delete(plan.settings, linkSettingTLS)
	case httpapi.LinkTLSFiles:
		covered := host
		if !accepting && !state.accepts() {
			covered = ""
		}

		if err = s.checkFiles(encryption, covered, ownListen(state.settings, accepting)); err != nil {
			return err
		}

		err = s.certificates(plan.settings, encryption.linkCertificate, kept)
	default:
		// The host the settings name now stays covered, so the servers below that
		// connect to it, and a change that fails, still find it.
		hosts := append([]string{host, s.ownHost(state.settings, names), anyInterface, loopback}, names...)
		err = s.planCertificate(plan, hosts, kept)
	}

	if err != nil {
		return err
	}

	return s.recipe.setAll(plan.settings, map[string]any{
		linkSettingDataDir:        state.dataDir,
		linkSettingFilesURL:       (&url.URL{Scheme: scheme, Host: net.JoinHostPort(host, strconv.Itoa(port))}).String(),
		linkSettingFilesCleartext: scheme == "http",
	})
}

// planCertificate names the certificate this server signs itself, for every
// host it goes by.
func (s *linkSetup) planCertificate(plan *linkPlan, hosts []string, kept []any) error {
	own, err := s.authority.files()
	if err != nil {
		return httpfault.Unexpected("name the certificate files of the link").Wrap(err)
	}

	slices.Sort(hosts)
	plan.hosts = slices.Compact(hosts)

	return s.certificates(plan.settings, own, kept)
}

func (s *linkSetup) certificates(
	settings map[string]any, served linkCertificate, kept []any,
) error {
	trusted := make([]any, 0, len(served.Authorities)+len(kept))
	for _, one := range served.Authorities {
		trusted = append(trusted, one)
	}

	for _, one := range kept {
		if !slices.Contains(trusted, one) {
			trusted = append(trusted, one)
		}
	}

	return s.recipe.setAll(settings, map[string]any{
		linkSettingCertificate: served.Certificate,
		linkSettingKey:         served.Key,
		linkSettingAuthorities: trusted,
	})
}

// ownHost is the host the settings already give this server, or the first name
// it goes by. A server that accepts none is reached at neither, and its files
// block still needs one.
func (s *linkSetup) ownHost(settings map[string]any, names []string) string {
	for _, written := range []string{
		linkSetting[string](settings, linkSettingAdvertise), linkSetting[string](settings, linkSettingFilesURL),
	} {
		if host, _, ok := linkAddress(written, s.recipe.LeafPort); ok {
			return host
		}
	}

	if len(names) > 0 {
		return names[0]
	}

	return "localhost"
}

// ownListen is the host the module listens on for servers that join. The module
// connects to itself there and checks the certificate by that address, so a
// certificate that does not cover it stops the module.
func ownListen(settings map[string]any, accepting bool) string {
	if accepting {
		return anyInterface
	}

	host, _, err := net.SplitHostPort(linkSetting[string](settings, linkSettingClientListen))
	if err != nil {
		return loopback
	}

	if host == "" {
		return anyInterface
	}

	return host
}

// parentRecord checks what a request allows the server above.
func (s *linkSetup) parentRecord(
	ctx context.Context, state linkState, access string, devices []string,
) (resource.LinkParent, error) {
	record := resource.LinkParent{Access: access}
	if record.Access == "" {
		record.Access = httpapi.LinkParentView
	}

	if (record.Access == httpapi.LinkParentSelected) != (len(devices) > 0) {
		return record, httpfault.RequestInvalid("body.devices",
			"expected at least one printer when parent_access is selected, and none otherwise",
			"parent_access and devices do not go together")
	}

	if record.Access == httpapi.LinkParentView {
		return record, nil
	}

	own, err := s.parents.administered(ctx, state.who)
	if err != nil {
		return record, httpfault.Unexpected("list the printers of this server").Wrap(err)
	}

	if record.Access == httpapi.LinkParentAll {
		return record, s.refusePartOfAll(ctx, own)
	}

	for index, device := range devices {
		if !slices.Contains(own, device) {
			return record, httpfault.RequestInvalid("body.devices["+strconv.Itoa(index)+"]",
				"expected a printer connected to this server that the caller administers",
				device+" is no such printer")
		}

		if !slices.Contains(record.Devices, device) {
			record.Devices = append(record.Devices, device)
		}
	}

	return record, nil
}

// refusePartOfAll refuses the choice of all printers by a person who does not
// administer each of them. The core writes the grants with its own authority,
// so the graph does not refuse that person when it writes them.
func (s *linkSetup) refusePartOfAll(ctx context.Context, own []string) error {
	printers, err := s.parents.printers(ctx)
	if err != nil {
		return httpfault.Unexpected("list the printers of this server").Wrap(err)
	}

	for _, device := range printers {
		if !slices.Contains(own, device) {
			return httpfault.RequestInvalid("body.parent_access",
				"expected selected with the printers the caller administers",
				"this server has a printer the caller does not administer, so the caller cannot choose all")
		}
	}

	return nil
}

// maxNodeName is the longest name the network takes for a server.
const maxNodeName = 64

// nodeNameOf makes a name for a server at the top of its network from the
// address the servers below reach it at.
func nodeNameOf(host string) string {
	if net.ParseIP(host) == nil {
		host, _, _ = strings.Cut(host, ".")
	}

	name := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}

		return '-'
	}, strings.ToLower(host))

	name = strings.Trim(name, "-")
	name = strings.TrimRight(machinetext.Clip(name, maxNodeName), "-"+machinetext.Marker)

	if name == "" || name == sourceLocal {
		return "server"
	}

	return name
}

// setAll writes several settings.
func (r linkRecipe) setAll(settings, values map[string]any) error {
	for path, value := range values {
		if err := r.set(settings, path, value); err != nil {
			return httpfault.Unexpected("write a setting of the link").Wrap(err)
		}
	}

	return nil
}
