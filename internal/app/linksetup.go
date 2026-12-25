package app

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/prusa3d/prusa-connect/internal/app/config"
	"github.com/prusa3d/prusa-connect/internal/app/resource"
	"github.com/prusa3d/prusa-connect/internal/app/resourcehost"
	"github.com/prusa3d/prusa-connect/internal/authz"
	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
	"github.com/prusa3d/prusa-connect/internal/transport/http/httpfault"
	"github.com/prusa3d/prusa-connect/sdk/fault"
	"github.com/prusa3d/prusa-connect/sdk/linkapi"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
)

// linkSettingsStore is the write of a declaration the resources API makes, and
// what the last join recorded beside it.
type linkSettingsStore interface {
	LinkParent() (resource.LinkParent, bool, error)
	Apply(
		ctx context.Context, principal string, instance ref.Ref, desired httpapi.ResourceSpec, pre httpapi.Precondition,
	) (httpapi.ApplyResult, error)
}

// linkPlane is the supervision plane as the procedure reads it.
type linkPlane interface {
	instanceReader
	Status(instance ref.Ref) (httpapi.ResourceStatus, bool)
}

// linkSetup runs accept, join, leave and access (ADR-20261222-34r). It knows the
// Fractal module by the recipe alone, installs it through the installer and
// writes its settings through the resource store, so each of them makes the
// checks those two make.
type linkSetup struct {
	core       config.Core
	configPath string
	recipe     linkRecipe
	instance   ref.Ref

	store     linkSettingsStore
	installer *moduleInstaller
	host      linkPlane
	authority linkAuthority
	probe     linkProbe
	parents   *linkParents
	log       *slog.Logger
	now       func() time.Time
	// names is what other machines may reach this server by, and whether it
	// runs in a container.
	names func() ([]string, bool)

	// running makes one operation at a time stop the module, clear its data
	// and start it again.
	running sync.Mutex
}

func newLinkSetup(
	core config.Core, configPath string, store linkSettingsStore, installer *moduleInstaller,
	host linkPlane, parents *linkParents, log *slog.Logger,
) *linkSetup {
	return &linkSetup{
		core: core, configPath: configPath, recipe: parents.recipe, instance: parents.recipe.link,
		store: store, installer: installer, host: host, parents: parents, log: log, now: time.Now,
		authority: newLinkAuthority(core.Overlay, time.Now), probe: newLinkProbe(time.Now), names: suggestedNames,
	}
}

// linkState is the link as an operation finds it.
type linkState struct {
	who      authz.Subject
	declared resource.Declaration
	found    bool
	// version is the configuration this operation read or wrote last, and
	// generation and digest are the link in it. A write quotes the version.
	version    string
	generation int64
	digest     string
	settings   map[string]any
	// reading is what the running link reported, and nil when none answered.
	reading *linkapi.Status
	// kept says the data directory holds more than the files a leave keeps.
	kept bool
	// dataDir is the directory the core grants the module.
	dataDir string
}

// installed reports whether the module is here with every grant the procedure
// needs. A module installed without an approval is installed again.
func (s linkState) installed(recipe linkRecipe) bool {
	spec := s.declared.Spec
	if !s.found || spec.Module == nil || spec.Module.Asked == nil || spec.Service == nil || !spec.Service.Data {
		return false
	}

	_, granted := spec.Service.Listen[recipe.FilesPort]

	return granted
}

func (s linkState) joins() bool   { return linkSetting[string](s.settings, linkSettingJoinAddress) != "" }
func (s linkState) accepts() bool { return linkSetting[string](s.settings, linkSettingAdvertise) != "" }

// place is where this server is under another one, and empty for a server that
// is under none. A link that does not run cannot say, so what a join left on
// disk then counts as a place.
func (s linkState) place() string {
	if s.reading != nil {
		if path := s.reading.NodePath.String(); strings.Contains(path, nodePathSeparator) {
			return path
		}

		return ""
	}

	if s.joins() && s.kept {
		return linkSetting[string](s.settings, linkSettingNodeID)
	}

	return ""
}

// linkPlan is what one operation will write.
type linkPlan struct {
	settings map[string]any
	enabled  bool
	// hosts is what the certificate of this server has to cover, and nil when
	// the operation signs none.
	hosts []string
	// parent is the authority of the server above, to keep and to trust. Nil
	// when the operation trusts none it was not given as a file.
	parent *x509.Certificate
	// install is the module the operation would install, and nil when it
	// installs none.
	install *httpapi.LinkInstall
	// clears says the data directory is cleared before the module starts.
	clears bool
	// settingsOnly says the operation needs no grant of the module, so it
	// never installs one.
	settingsOnly bool
	// guard refuses the plan for the servers below this one. It is asked while
	// the plan is made and again right before the first write, because a person
	// can approve a server between the two. Nil allows any.
	guard func(ctx context.Context, state linkState) error
	// access is what the server above may do after the operation, and devices
	// are the printers it may then control under httpapi.LinkParentSelected.
	// The answer of a dry run names both.
	access  string
	devices []string
	// resets are the settings the operation removes because they would undo
	// what it decides. The answer of a dry run names them.
	resets []string
	// record writes what the operation decided about the printers, and is nil
	// when it decided nothing.
	record func(ctx context.Context) error
}

// caller reads who asks and checks their rights. It runs before the operation
// takes its turn, so a caller without them neither waits nor makes others wait.
func (s *linkSetup) caller(ctx context.Context, principal string) (authz.Subject, error) {
	who, err := authz.ParseSubject(principal)
	if err != nil {
		return authz.Subject{}, httpfault.Unexpected("read the caller's principal")
	}

	return who, s.mayArrange(ctx, who)
}

// begin reads the link for an operation of who. Every refusal that does not
// depend on the request or on the operation is made here.
func (s *linkSetup) begin(ctx context.Context, who authz.Subject) (linkState, error) {
	var err error

	state := linkState{who: who, settings: map[string]any{}}

	root := moduleDataRoot(s.core)
	if state.dataDir, err = resourcehost.DataPath(root, s.instance); err != nil || root == "" {
		return linkState{}, httpfault.ModuleNotOffered(s.recipe.Module, anyRelease)
	}

	if state.declared, state.found, state.version, err = s.declaration(); err != nil {
		return linkState{}, err
	}

	state.generation, state.digest = state.declared.Generation, state.declared.Spec.Digest()

	if state.found {
		if state.settings, err = s.settingsOf(state); err != nil {
			return linkState{}, err
		}

		state.reading = s.reading(ctx)
	}

	if state.kept, err = resourcehost.HoldsData(root, s.instance, s.recipe.KeptFiles); err != nil {
		return linkState{}, httpfault.Unexpected("read the data directory of " + s.instance.String()).Wrap(err)
	}

	return state, nil
}

// mayArrange refuses a caller without the rights of the four operations
// (ADR-20261222-34r rule 3). The link reports the same answer as
// may_configure.
func (s *linkSetup) mayArrange(ctx context.Context, who authz.Subject) error {
	if err := s.installer.mayInstall(ctx, who); err != nil {
		return err
	}

	return s.installer.mayConfigure(ctx, who, ref.KindLink)
}

// reading is what the running link reports, and nil when none answers.
func (s *linkSetup) reading(ctx context.Context) *linkapi.Status {
	reading, answers := answeringLink(ctx, s.host, s.instance)
	if !answers {
		return nil
	}

	return &reading
}

// anyRelease stands for the version in the refusal of a module this server
// offers no release of.
const anyRelease = "any"

// declaration reads the link from both files, as a write of the store does, and
// the version of the configuration it is in.
func (s *linkSetup) declaration() (resource.Declaration, bool, string, error) {
	doc, err := resource.Load(resource.Paths{File: s.configPath, Overlay: s.core.Overlay})
	if err != nil {
		return resource.Declaration{}, false, "", httpfault.Unexpected("read the configuration").Wrap(err)
	}

	declared, found := doc.Find(s.instance)

	return declared, found, doc.Version, nil
}

// refuseOtherLink refuses to set this link up while either file declares
// another one, on or off. Each has a key and a place of its own, and the page
// and the grants know one server above.
func (s *linkSetup) refuseOtherLink() error {
	doc, err := resource.Load(resource.Paths{File: s.configPath, Overlay: s.core.Overlay})
	if err != nil {
		return httpfault.Unexpected("read the configuration").Wrap(err)
	}

	for _, declared := range doc.Instances {
		if declared.Ref.Kind() == ref.KindLink && declared.Ref != s.instance {
			return httpfault.LinkOtherExists(s.instance.String(), declared.Ref.String())
		}
	}

	return nil
}

// settingsOf decodes the settings of a declared link this procedure may write,
// and refuses one it may not.
func (s *linkSetup) settingsOf(state linkState) (map[string]any, error) {
	spec := state.declared.Spec

	if state.declared.Source == resource.SourceFile {
		return nil, httpfault.LinkDeclaredInFile(s.instance.String(), s.configPath)
	}

	if spec.Type != s.recipe.typeName {
		return nil, httpfault.ModuleNameTaken(s.instance.String(), spec.Type, s.recipe.typeName)
	}

	settings, err := decodeLinkSettings(spec.Config)
	if err != nil {
		return nil, httpfault.Unexpected("read the settings of " + s.instance.String()).Wrap(err)
	}

	if dir := linkSetting[string](settings, linkSettingDataDir); dir != "" && filepath.Clean(dir) != state.dataDir {
		return nil, httpfault.LinkDataElsewhere(s.instance.String(), state.dataDir)
	}

	return settings, nil
}

// decodeLinkSettings keeps every number as it is written, so a setting this
// procedure does not know is written back unchanged.
func decodeLinkSettings(raw json.RawMessage) (map[string]any, error) {
	settings := map[string]any{}
	if len(raw) == 0 {
		return settings, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()

	if err := decoder.Decode(&settings); err != nil {
		return nil, fmt.Errorf("decode the settings of the link: %w", err)
	}

	if settings == nil {
		settings = map[string]any{}
	}

	return settings, nil
}

// cloneLinkSettings copies the settings and each block of them, so a plan never
// changes the settings the operation found.
func cloneLinkSettings(settings map[string]any) map[string]any {
	out := maps.Clone(settings)

	for name, block := range out {
		if held, ok := block.(map[string]any); ok {
			out[name] = maps.Clone(held)
		}
	}

	return out
}

// refuseServersBelow refuses to move a server that has other servers below it
// (ADR-20261222-34r rules 16 and 22).
func (s *linkSetup) refuseServersBelow(ctx context.Context, state linkState) error {
	below, err := s.serversBelow(ctx, state)
	if err != nil || len(below) == 0 {
		return err
	}

	return httpfault.LinkHasServersBelow(s.instance.String(), strings.Join(below, ", "))
}

// serversBelow is the servers this one admitted, told from its printers as the
// API tells them. A printer of this server is a node below it too, and it moves
// with it.
func (s *linkSetup) serversBelow(ctx context.Context, state linkState) ([]string, error) {
	if state.reading == nil {
		if state.accepts() && state.kept {
			const reason = "the link does not say which servers are below it"

			return nil, httpfault.LinkNotAnswering(s.instance.String(), reason, reason)
		}

		return nil, nil
	}

	kindOf := s.parents.nodeKinds(ctx)

	var below []string

	for _, node := range state.reading.Nodes {
		if node.Admission != linkapi.AdmissionAdmitted {
			continue
		}

		switch id := node.ID.String(); kindOf(id) {
		case httpapi.LinkNodeServer:
			below = append(below, id)
		case "":
			return nil, httpfault.Unexpected("list the printers of this server")
		}
	}

	return below, nil
}

// filesPort is the port the module serves files on: the one granted at the
// install, or the one the release this server offers asks for.
func (s *linkSetup) filesPort(state linkState) (int, error) {
	if state.installed(s.recipe) {
		return state.declared.Spec.Service.Listen[s.recipe.FilesPort].Port, nil
	}

	offered, err := s.offered()
	if err != nil {
		return 0, err
	}

	for _, listen := range offered.Needs.Listen {
		if listen.Name == s.recipe.FilesPort {
			return listen.Port, nil
		}
	}

	return 0, httpfault.Unexpected("the release of " + s.recipe.Module + " asks for no port " + s.recipe.FilesPort)
}

// offered is the manifest of the release core.modules_local names.
func (s *linkSetup) offered() (manifest.Manifest, error) {
	from := strings.TrimSpace(s.core.ModulesLocal[s.recipe.Module])
	if from == "" {
		return manifest.Manifest{}, httpfault.ModuleNotOffered(s.recipe.Module, anyRelease)
	}

	offered, err := manifestIn(from)
	if err != nil {
		return manifest.Manifest{}, httpfault.ModuleNotOffered(s.recipe.Module, anyRelease).Wrap(err)
	}

	return offered, nil
}

// carryOut checks the plan and, unless it is a dry run, writes it. From the
// first write on, a caller who goes away no longer stops it: a module stopped
// halfway would stay stopped.
func (s *linkSetup) carryOut(
	ctx context.Context, principal string, state linkState, plan linkPlan, dryRun bool,
) error {
	settings, err := json.Marshal(plan.settings)
	if err != nil {
		return httpfault.Unexpected("write the settings of " + s.instance.String()).Wrap(err)
	}

	installed := state.installed(s.recipe) || plan.settingsOnly

	if err = s.check(ctx, principal, &state, plan, settings, installed); err != nil || dryRun {
		return err
	}

	ctx = context.WithoutCancel(ctx)

	s.parents.pause()
	defer s.parents.resume()

	if err = s.prepare(ctx, principal, &state, plan); err == nil {
		if installed {
			err = s.apply(ctx, principal, &state, settings, plan.enabled, false)
		} else {
			err = s.install(ctx, principal, settings)
		}
	}

	// The record goes last, so a change that fails leaves the one of the join
	// before it.
	if err == nil && plan.record != nil {
		if err = plan.record(ctx); err != nil {
			err = httpfault.Unexpected("record what the server above may control").Wrap(err)
		}
	}

	if err != nil {
		s.restore(ctx, principal, &state)
	}

	return err
}

// check makes every check of the plan that writes nothing.
func (s *linkSetup) check(
	ctx context.Context, principal string, state *linkState, plan linkPlan, settings json.RawMessage, installed bool,
) error {
	if plan.guard != nil {
		if err := plan.guard(ctx, *state); err != nil {
			return err
		}
	}

	if plan.clears {
		if err := s.refuseLostRevocations(*state); err != nil {
			return err
		}
	}

	if plan.hosts != nil || plan.parent != nil {
		if err := s.authority.check(); errors.Is(err, errLinkAuthority) {
			return httpfault.Unexpected("read the certificate authority for links").Wrap(err)
		} else if err != nil {
			return httpfault.LinkFolderNotWritable(s.instance.String(), s.authority.folder).Wrap(err)
		}
	}

	if installed {
		return s.apply(ctx, principal, state, settings, plan.enabled, true)
	}

	release, err := s.release(settings)
	if err != nil {
		return err
	}

	return s.installer.check(ctx, principal, release)
}

// prepare makes everything the module reads at its next start. The module is
// stopped before its data directory is cleared, because a running one would
// write the files again.
func (s *linkSetup) prepare(ctx context.Context, principal string, state *linkState, plan linkPlan) error {
	if plan.hosts != nil {
		if _, err := s.authority.certify(plan.hosts); err != nil {
			return httpfault.Unexpected("make the certificate of the link").Wrap(err)
		}
	}

	if plan.parent != nil {
		if _, err := s.authority.trust(plan.parent); err != nil {
			return httpfault.Unexpected("keep the certificate authority of the server above").Wrap(err)
		}
	}

	if err := s.unmoved(ctx, state, plan); err != nil || !plan.clears {
		return err
	}

	// Nothing runs while the operator switched the modules off, and the store
	// would refuse to switch the link on again.
	if state.found && state.declared.Spec.Enabled && s.core.ModulesOn() {
		if err := s.apply(ctx, principal, state, state.declared.Spec.Config, false, false); err != nil {
			return err
		}
	}

	if err := resourcehost.ClearData(moduleDataRoot(s.core), s.instance, s.recipe.KeptFiles); err != nil {
		return httpfault.Unexpected("clear the data directory of " + s.instance.String()).Wrap(err)
	}

	return nil
}

// unmoved reads the link again right before the first write of the plan, and
// refuses when somebody changed it or approved a server below it since the
// operation started.
func (s *linkSetup) unmoved(ctx context.Context, state *linkState, plan linkPlan) error {
	if same, err := s.follow(state); err != nil {
		return err
	} else if !same {
		return httpfault.LinkChanged(s.instance.String())
	}

	if plan.guard == nil {
		return nil
	}

	state.reading = s.reading(ctx)

	if err := plan.guard(ctx, *state); err != nil || !plan.clears {
		return err
	}

	return s.refuseLostRevocations(*state)
}

// follow takes the version of the configuration as it is now, and reports
// whether the link in it is the one this operation read or wrote last.
func (s *linkSetup) follow(state *linkState) (bool, error) {
	declared, found, version, err := s.declaration()
	if err != nil {
		return false, err
	}

	if found != state.found || declared.Source != state.declared.Source || declared.UID != state.declared.UID ||
		declared.Generation != state.generation || declared.Spec.Digest() != state.digest {
		return false, nil
	}

	state.version = version

	return true, nil
}

// adopt makes the declaration this operation just wrote the one it follows. A
// link that already moved on keeps an empty digest, which no declaration has.
func (s *linkSetup) adopt(state *linkState, generation int64) error {
	declared, _, version, err := s.declaration()
	if err != nil {
		return err
	}

	state.version, state.generation, state.digest = version, generation, ""
	if declared.Generation == generation {
		state.digest = declared.Spec.Digest()
	}

	return nil
}

// maxApplyTries is how often a write follows a version another write moved.
const maxApplyTries = 5

// apply writes the declaration of an installed link, unless somebody else
// changed it since this operation read it. The version covers the whole
// configuration, so a write of another resource moves it too, and the write is
// then tried again.
func (s *linkSetup) apply(
	ctx context.Context, principal string, state *linkState, settings json.RawMessage, enabled, dryRun bool,
) error {
	spec := state.declared.Spec

	for try := 1; ; try++ {
		written, err := s.store.Apply(ctx, principal, s.instance, httpapi.ResourceSpec{
			Type:                spec.Type,
			Enabled:             enabled,
			Required:            spec.Required,
			Config:              httpapi.ResourceConfig(settings),
			HiddenContributions: spec.HiddenContributions,
		}, httpapi.Precondition{DryRun: dryRun, IfMatch: []string{state.version}})

		switch {
		case err == nil && dryRun:
			return nil
		case err == nil:
			return s.adopt(state, written.Instance.Generation)
		case !fault.HasCode(err, httpfault.CodeVersionConflict()) || try == maxApplyTries:
			return err
		}

		if same, readErr := s.follow(state); readErr != nil {
			return readErr
		} else if !same {
			return httpfault.LinkChanged(s.instance.String())
		}
	}
}

// release is the release this server offers, with the settings and every grant
// it asks for.
func (s *linkSetup) release(settings json.RawMessage) (httpapi.ModuleRelease, error) {
	offered, err := s.offered()
	if err != nil {
		return httpapi.ModuleRelease{}, err
	}

	return httpapi.ModuleRelease{
		Module:        s.recipe.Module,
		Version:       offered.Version,
		Settings:      httpapi.ResourceConfig(settings),
		Approve:       true,
		ApproveListen: true,
	}, nil
}

func (s *linkSetup) install(ctx context.Context, principal string, settings json.RawMessage) error {
	release, err := s.release(settings)
	if err != nil {
		return err
	}

	_, err = s.installer.Install(ctx, principal, release)

	return err
}

// restore writes the link back as it was, after an operation failed between
// its first write and its last. A link somebody else changed in the meantime
// stays as they wrote it.
func (s *linkSetup) restore(ctx context.Context, principal string, state *linkState) {
	before := state.declared.Spec
	if !state.found || state.digest == before.Digest() {
		return
	}

	if err := s.apply(ctx, principal, state, before.Config, before.Enabled, false); err != nil {
		s.log.ErrorContext(ctx, "a link could not be started again after a failed change",
			"resource", s.instance.String(), "error", err.Error())
	}
}

// absent is the link of a server with no Fractal module, for a caller who may
// set one up. refused is what the lookup answered. Everybody else gets that.
func (s *linkSetup) absent(
	ctx context.Context, principal string, instance ref.Ref, refused error,
) (httpapi.LinkInstance, bool) {
	raised, isFault := errors.AsType[*fault.Fault](refused)
	if s == nil || instance != s.instance || !isFault || raised.Code() != httpfault.CodeResourceNotFound() {
		return httpapi.LinkInstance{}, false
	}

	who, err := authz.ParseSubject(principal)
	if err != nil || s.installer.mayConfigure(ctx, who, ref.KindLink) != nil {
		return httpapi.LinkInstance{}, false
	}

	// A link that is declared was refused because the caller may not see it.
	if _, found, _, readErr := s.declaration(); readErr != nil || found {
		return httpapi.LinkInstance{}, false
	}

	procedure := s.procedure(nil)
	procedure.Step = httpapi.LinkStepNotConfigured
	procedure.MayConfigure = s.mayArrange(ctx, who) == nil

	return httpapi.LinkInstance{
		Name: s.instance.ID(), Kind: ref.KindLink.String(), Type: s.recipe.typeName,
		Nodes: []httpapi.LinkNode{}, Listeners: []httpapi.LinkListener{}, Procedure: procedure,
	}, true
}
