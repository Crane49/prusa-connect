package app

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strconv"

	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
)

// describe adds the procedure member and the expiry of each waiting server to a
// declared link the procedure sets up. For the link of that name it also says
// when the operator's own file declares it, whatever its type.
func (s *linkSetup) describe(
	ctx context.Context, principal string, declared httpapi.ResourceInstance, reading *linkapi.Status,
	link *httpapi.LinkInstance,
) {
	if s == nil || declared.Name != s.instance.ID() {
		return
	}

	stored, found, _, err := s.declaration()
	if err != nil || !found {
		return
	}

	who, callerErr := authz.ParseSubject(principal)
	mayConfigure := callerErr == nil && s.mayArrange(ctx, who) == nil

	if stored.Source == resource.SourceFile && mayConfigure {
		link.DeclaredInFile = s.configPath
	}

	if declared.Type != s.recipe.typeName {
		return
	}

	settings, err := decodeLinkSettings(stored.Spec.Config)
	if err != nil {
		s.log.WarnContext(ctx, "the settings of a link cannot be read",
			"resource", s.instance.String(), "error", err.Error())

		return
	}

	s.expire(link.Nodes, settings)

	out := s.procedure(settings)
	link.Procedure = out
	out.Step, out.Reason = s.step(settings, declared.Enabled, reading)
	out.Refusal = s.recipe.refusal(reading)

	if callerErr != nil {
		return
	}

	out.MayConfigure = mayConfigure

	// A person can point the join at another server without this procedure, and
	// the choice was not made for that one.
	held, _, readErr := s.store.LinkParent()
	if joins := linkSetting[string](settings, linkSettingJoinAddress); readErr == nil &&
		joins != "" && held.Address == joins {
		out.ParentAccess, out.Devices = held.Access, s.selected(ctx, who, held)
	}
}

// tellKinds says of each node whether it is a server or a printer of this one.
func (s *linkSetup) tellKinds(ctx context.Context, nodes []httpapi.LinkNode) {
	if s == nil {
		return
	}

	kindOf := s.parents.nodeKinds(ctx)
	for index := range nodes {
		nodes[index].Kind = kindOf(nodes[index].ID)
	}
}

// expire says when the request of each waiting server is removed. A release of
// the module that does not report when the server last asked gets no answer.
func (s *linkSetup) expire(nodes []httpapi.LinkNode, settings map[string]any) {
	after, err := s.recipe.expiry(settings)
	if err != nil {
		return
	}

	for index := range nodes {
		node := &nodes[index]
		if node.Admission == linkapi.AdmissionPending.String() && node.LastHeartbeat != nil {
			expires := node.LastHeartbeat.Add(after)
			node.ExpiresAt = &expires
		}
	}
}

// maxSelected is the most printers one request may select, which the API
// documents as maxItems.
const maxSelected = 1000

// selected is the printers a choice names that who administers. Those are the
// ones a request may name, so a person can send the answer back. It is nil for
// a choice that names none.
func (s *linkSetup) selected(ctx context.Context, who authz.Subject, choice resource.LinkParent) []string {
	if choice.Access != httpapi.LinkParentSelected {
		return nil
	}

	own, err := s.parents.administered(ctx, who)
	if err != nil {
		s.log.WarnContext(ctx, "the selected printers of a link cannot be read",
			"resource", s.instance.String(), "error", err.Error())

		return nil
	}

	var out []string

	for _, device := range choice.Devices {
		if len(out) < maxSelected && slices.Contains(own, device) {
			out = append(out, device)
		}
	}

	return out
}

// procedure is the part of the member the settings decide.
func (s *linkSetup) procedure(settings map[string]any) *httpapi.LinkProcedure {
	_, contained := s.names()
	out := &httpapi.LinkProcedure{
		Container: contained, AuthorityFingerprint: s.authority.fingerprint(), TLS: s.encryptionIn(settings),
	}

	host, _, accepts := linkAddress(linkSetting[string](settings, linkSettingAdvertise), s.recipe.LeafPort)
	if !accepts {
		return out
	}

	client := portIn(linkSetting[string](settings, linkSettingClientListen), s.recipe.ClientPort)

	out.Address = host
	if client != s.recipe.ClientPort {
		out.Address = net.JoinHostPort(host, strconv.Itoa(client))
	}

	out.Ports = []httpapi.LinkPort{
		{Name: linkPortJoin, Protocol: "tcp", Port: client, Purpose: "a server below asks to join here"},
		{
			Name: linkPortMessages, Protocol: "tcp", Purpose: "a server below keeps its connection open here",
			Port: portIn(linkSetting[string](settings, linkSettingLeafListen), s.recipe.LeafPort),
		},
	}

	if files, err := url.Parse(linkSetting[string](settings, linkSettingFilesURL)); err == nil && files.Host != "" {
		out.Ports = append(out.Ports, httpapi.LinkPort{
			Name: linkPortFiles, Protocol: "tcp", Purpose: "a server below fetches the files of a print here",
			Port: portIn(files.Host, httpsPort),
		})
	}

	return out
}

// httpsPort is the port of an https address that names none.
const httpsPort = 443

// portIn is the port of a host and a port, or fallback.
func portIn(address string, fallback int) int {
	_, written, err := net.SplitHostPort(address)
	if err != nil {
		return fallback
	}

	port, err := strconv.Atoi(written)
	if err != nil {
		return fallback
	}

	return port
}

// preview adds what the real call would change to the answer of a dry run.
func (s *linkSetup) preview(out *httpapi.LinkProcedure, plan linkPlan) {
	if out == nil {
		return
	}

	planned := s.procedure(plan.settings)
	out.Address, out.Ports, out.TLS, out.Install = planned.Address, planned.Ports, planned.TLS, plan.install
	out.Resets = plan.resets

	if plan.access != "" || plan.clears {
		out.ParentAccess, out.Devices = plan.access, plan.devices
	}

	if plan.parent != nil {
		out.ParentFingerprint = certificateFingerprint(plan.parent)
	}
}

// step is where the link stands under the server above, and why
// (ADR-20261222-34r rule 6). A refusal a person can end by approving this
// server reads apart from one that stays.
func (s *linkSetup) step(settings map[string]any, enabled bool, reading *linkapi.Status) (step, reason string) {
	if linkSetting[string](settings, linkSettingJoinAddress) == "" {
		return httpapi.LinkStepNotConfigured, ""
	}

	if reading == nil {
		if !enabled {
			return httpapi.LinkStepUnreachable, "the link is switched off"
		}

		if status, supervised := s.host.Status(s.instance); supervised {
			if reason = startFrom(status).reason; reason != "" {
				return httpapi.LinkStepUnreachable, reason
			}
		}

		return httpapi.LinkStepJoining, ""
	}

	if reading.Uplink == nil {
		return httpapi.LinkStepJoining, ""
	}

	switch uplink := reading.Uplink; uplink.State {
	case linkapi.UplinkConnected:
		return httpapi.LinkStepConnected, ""
	case linkapi.UplinkLost:
		return httpapi.LinkStepUnreachable, uplink.Reason
	case linkapi.UplinkDenied:
		return s.recipe.denied(*uplink), uplink.Reason
	case linkapi.UplinkNotConfigured, linkapi.UplinkJoining:
	}

	if reason = reading.Uplink.Reason; reason != "" {
		return httpapi.LinkStepUnreachable, reason
	}

	return httpapi.LinkStepJoining, ""
}

// refusalClass is the part of a refusal's number that names what was refused.
// The rest refines it, and a later release of the protocol may add to that.
const refusalClass = ^0xF

// denied is the step of a link the server above refused.
func (r linkRecipe) denied(uplink linkapi.Uplink) string {
	switch {
	case slices.Contains(r.WaitingCodes, uplink.Code):
		return httpapi.LinkStepWaiting
	case slices.Contains(r.RefusedCodes, uplink.Code&refusalClass), slices.Contains(r.RefusedFaults, uplink.FaultCode):
		return httpapi.LinkStepRefused
	}

	return httpapi.LinkStepJoining
}

// refusal is what the server above refused, for a client that says what to do
// about it. It is empty while there is no refusal.
func (r linkRecipe) refusal(reading *linkapi.Status) string {
	if reading == nil || reading.Uplink == nil || reading.Uplink.State != linkapi.UplinkDenied {
		return ""
	}

	code := reading.Uplink.Code
	if slices.Contains(r.WaitingCodes, code) {
		return httpapi.LinkRefusalWaiting
	}

	for name, codes := range r.Refusals {
		if slices.Contains(codes, code&refusalClass) {
			return name
		}
	}

	return httpapi.LinkRefusalOther
}
