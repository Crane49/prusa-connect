package main

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"gopkg.in/yaml.v3"

	"github.com/prusa3d/fractal-link/files"
	"github.com/prusa3d/fractal-link/natsbind"
	"github.com/prusa3d/fractal-link/natsbind/joinwire"

	"github.com/prusa3d/prusa-connect/sdk/fractal"
	"github.com/prusa3d/prusa-connect/sdk/fractal/join"
	"github.com/prusa3d/prusa-connect/sdk/manifest"
)

// coreRecipe is the file the core reads to set this module up. The core
// imports nothing from this module, so a name in the file that is not this
// module's own is found here and nowhere else.
const coreRecipe = "../../internal/app/linkrecipe.json"

// recipe is that file.
type recipe struct {
	Module        string   `json:"module"`
	Instance      string   `json:"instance"`
	Settings      []string `json:"settings"`
	Principal     string   `json:"parent_principal"`
	TrustMode     string   `json:"trust_mode"`
	ClientPort    int      `json:"client_port"`
	LeafPort      int      `json:"leaf_port"`
	FilesPort     string   `json:"files_port"`
	FilesNumber   int      `json:"files_port_number"`
	Challenge     string   `json:"files_challenge"`
	KeptFiles     []string `json:"kept_files"`
	Revocations   string   `json:"revocations_file"`
	ExpirySetting string   `json:"expiry_setting"`
	Expiry        string   `json:"expiry"`
	WaitingCodes  []int    `json:"waiting_codes"`
	RefusedCodes  []int    `json:"refused_codes"`

	Refusals map[string][]int `json:"refusals"`

	RefusedFaults []string `json:"refused_faults"`
}

// TestTheCoreRecipeNamesThisModule: every setting, file, port and code the
// recipe of the core names is one this module has (ADR-20261222-34r rule 8).
func TestTheCoreRecipeNamesThisModule(t *testing.T) {
	t.Parallel()

	held := readRecipe(t)

	if module := modulePath(t); held.Module != module {
		t.Errorf("the recipe is for %q and go.mod names %q", held.Module, module)
	}

	declared := declaredManifest(t)

	if held.Instance != declared.Name {
		t.Errorf("the recipe names the instance %q and module.yaml %q", held.Instance, declared.Name)
	}

	if !slices.ContainsFunc(declared.Needs.Listen, func(port manifest.Listen) bool {
		return port.Name == held.FilesPort && port.Port == held.FilesNumber && port.Network == manifest.NetworkTCP
	}) {
		t.Errorf("module.yaml asks for no TCP port %d named %q", held.FilesNumber, held.FilesPort)
	}

	if held.Challenge != files.ProofHeader {
		t.Errorf("the recipe knows the files port by %q, and it asks for %q", held.Challenge, files.ProofHeader)
	}

	if expiry, err := time.ParseDuration(held.Expiry); err != nil || expiry != joinwire.DefaultPendingExpiry {
		t.Errorf("the recipe says a request expires after %q, and it does after %s",
			held.Expiry, joinwire.DefaultPendingExpiry)
	}

	for _, path := range append(slices.Clone(held.Settings), held.ExpirySetting) {
		if !settingExists(reflect.TypeFor[Config](), path) {
			t.Errorf("the recipe names the setting %q and this module has none of that name", path)
		}
	}

	if held.Principal != PrincipalNode {
		t.Errorf("the recipe says the server above is limited by %q, and it is by %q", held.Principal, PrincipalNode)
	}

	// The core removes the setting, so the module has to read that as node.
	above := principalOf(Config{}, func() fractal.NodePath { return "hq/brno" })("hq")
	if above != "node:hq" {
		t.Errorf("without command_principal a command from above runs as %q", above)
	}

	if held.TrustMode != string(natsbind.ModeTOFU) {
		t.Errorf("the recipe writes the trust mode %q, and trust on first use is %q",
			held.TrustMode, natsbind.ModeTOFU)
	}

	if held.ClientPort != server.DEFAULT_PORT || held.LeafPort != server.DEFAULT_LEAFNODE_PORT {
		t.Errorf("the recipe names the ports %d and %d, and an address with no port means %d and %d",
			held.ClientPort, held.LeafPort, server.DEFAULT_PORT, server.DEFAULT_LEAFNODE_PORT)
	}

	checkRecipeCodes(t, held)
	checkRecipeFiles(t, held)
}

// coreSettings are the settings the core writes for accept and join, one file
// for each value of tls. A test in internal/app compares them with what the
// two operations write.
const coreSettings = "../../internal/app/testdata/linksettings"

// TestTheModuleReadsTheSettingsOfTheCore: a setting of the right name with a
// value this module refuses would stop the link at its next start.
func TestTheModuleReadsTheSettingsOfTheCore(t *testing.T) {
	t.Parallel()

	for _, operation := range []string{"accept", "join"} {
		for _, encryption := range []string{"auto", "files", "off"} {
			name := operation + "-" + encryption

			raw, err := os.ReadFile(filepath.Join(coreSettings, name+".json"))
			if err != nil {
				t.Fatalf("read the settings of the core: %v", err)
			}

			held, err := ParseConfig(raw)
			if err != nil {
				t.Errorf("%s: this module refuses the settings: %v", name, err)

				continue
			}

			bound, err := held.Binding()
			if err != nil {
				t.Errorf("%s: this module cannot use the settings: %v", name, err)

				continue
			}

			if encrypts := bound.TLS != nil; encrypts != (encryption != "off") {
				t.Errorf("%s: the link encrypts: %t", name, encrypts)
			}

			if accepts := !bound.LocalOnly; accepts != (operation == "accept") {
				t.Errorf("%s: the link accepts servers: %t", name, accepts)
			}

			if joins := bound.ParentAddr != ""; joins != (operation == "join") {
				t.Errorf("%s: the link joins a server: %t", name, joins)
			}
		}
	}
}

// checkRecipeCodes compares the codes of the recipe with the refusals of the
// protocol and the registered codes of this module.
func checkRecipeCodes(t *testing.T, held recipe) {
	t.Helper()

	waiting, err := fractal.CodeJoinUnauthorized.Refine(1)
	if err != nil {
		t.Fatalf("refine the code: %v", err)
	}

	if want := []int{int(waiting)}; !slices.Equal(held.WaitingCodes, want) {
		t.Errorf("the recipe reads the codes %v as waiting for approval, want %v", held.WaitingCodes, want)
	}

	refused := []int{
		int(fractal.CodeJoinUnauthorized), int(fractal.CodeJoinCollision),
		int(fractal.CodeJoinRevoked), int(fractal.CodeJoinRejected),
	}
	if !slices.Equal(held.RefusedCodes, refused) {
		t.Errorf("the recipe reads the codes %v as refused, want %v", held.RefusedCodes, refused)
	}

	refusals := map[string][]int{
		"unavailable": {int(fractal.CodeJoinUnavailable)},
		"credential":  {int(fractal.CodeExpired), int(fractal.CodeJoinUnauthorized)},
		"collision":   {int(fractal.CodeJoinCollision)},
		"removed":     {int(fractal.CodeJoinRevoked)},
	}
	if !maps.EqualFunc(held.Refusals, refusals, slices.Equal) {
		t.Errorf("the recipe sorts the refusals as %v, want %v", held.Refusals, refusals)
	}

	faults := []string{GrantRefused.Code().String(), RefusalUnreadable.Code().String()}
	if !slices.Equal(held.RefusedFaults, faults) {
		t.Errorf("the recipe reads the faults %v as refused, want %v", held.RefusedFaults, faults)
	}
}

// checkRecipeFiles starts this module once and looks for each file the core
// keeps when it clears the data directory.
func checkRecipeFiles(t *testing.T, held recipe) {
	t.Helper()

	if len(held.KeptFiles) == 0 {
		t.Fatal("the recipe keeps no file, so a leave would change the key of the server")
	}

	if !slices.Contains(held.KeptFiles, held.Revocations) {
		t.Errorf("the recipe does not keep %q, so a leave would admit a revoked server again", held.Revocations)
	}

	dir := t.TempDir()

	// The module writes the file of revocations when a person revokes a
	// server, or when it finds a revocation an older release wrote.
	if err := join.NewFileAdmissionStore(filepath.Join(dir, "admissions.json")).SaveAdmission(t.Context(),
		join.Admission{NodeID: "brno", Identity: "UBRNO", Revoked: true}); err != nil {
		t.Fatalf("write a revocation: %v", err)
	}

	settings, err := json.Marshal(map[string]any{
		"node_id": "recipe", "data_dir": dir, "dedup_window": "5m",
	})
	if err != nil {
		t.Fatalf("encode the settings: %v", err)
	}

	started(t.Context(), t, string(settings), noMachines{})

	// The module writes this file when a person shares the first folder.
	shares, err := files.OpenShares(dir)
	if err != nil {
		t.Fatalf("open the shared folders: %v", err)
	}

	if err = shares.Share("local", "models"); err != nil {
		t.Fatalf("share a folder: %v", err)
	}

	for _, name := range held.KeptFiles {
		if _, err = os.Stat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			t.Errorf("the recipe keeps the file %q and this module wrote none", name)
		} else if err != nil {
			t.Errorf("read %s: %v", name, err)
		}
	}

	// The core reads these members of the file, and no others.
	raw, err := os.ReadFile(filepath.Join(dir, held.Revocations))
	if err != nil {
		t.Fatalf("read the revocations: %v", err)
	}

	var kept struct {
		Admissions []struct {
			NodeID  string `json:"nodeId"`
			Revoked bool   `json:"revoked"`
		} `json:"admissions"`
	}
	if err = json.Unmarshal(raw, &kept); err != nil {
		t.Fatalf("decode the revocations: %v", err)
	}

	if len(kept.Admissions) != 1 || kept.Admissions[0].NodeID != "brno" || !kept.Admissions[0].Revoked {
		t.Errorf("the core reads %+v in %s, want brno revoked: %s", kept.Admissions, held.Revocations, raw)
	}
}

// settingExists reports whether a dotted path names a key of the settings.
func settingExists(in reflect.Type, path string) bool {
	key, rest, nested := strings.Cut(path, ".")

	for field := range in.Fields() {
		if field.Tag.Get("json") != key {
			continue
		}

		if !nested {
			return true
		}

		below := field.Type
		if below.Kind() == reflect.Pointer {
			below = below.Elem()
		}

		return below.Kind() == reflect.Struct && settingExists(below, rest)
	}

	return false
}

func readRecipe(t *testing.T) recipe {
	t.Helper()

	raw, err := os.ReadFile(coreRecipe)
	if err != nil {
		t.Fatalf("read the recipe of the core: %v", err)
	}

	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	// A member this test does not know is a name nobody compares.
	decoder.DisallowUnknownFields()

	var held recipe
	if err = decoder.Decode(&held); err != nil {
		t.Fatalf("decode the recipe of the core: %v", err)
	}

	return held
}

func modulePath(t *testing.T) string {
	t.Helper()

	raw, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	for line := range strings.Lines(string(raw)) {
		if path, found := strings.CutPrefix(strings.TrimSpace(line), "module "); found {
			return path
		}
	}

	t.Fatal("go.mod names no module")

	return ""
}

func declaredManifest(t *testing.T) manifest.Manifest {
	t.Helper()

	raw, err := os.ReadFile("module.yaml")
	if err != nil {
		t.Fatalf("read module.yaml: %v", err)
	}

	declared, err := manifest.Parse("module.yaml", raw, yaml.Unmarshal)
	if err != nil {
		t.Fatalf("decode module.yaml: %v", err)
	}

	return declared
}
