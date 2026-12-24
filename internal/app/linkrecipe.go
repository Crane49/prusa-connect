package app

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/prusa3d/prusa-connect/internal/kernel/ref"
	"github.com/prusa3d/prusa-connect/sdk/extension"
)

// linkRecipeFile is what the core knows about the Fractal module
// (ADR-20261222-34r rule 7). It is data, because the core imports nothing of
// the protocol. TestTheCoreRecipeNamesThisModule in packages/fractal compares
// every name in it with the module's own.
//
//go:embed linkrecipe.json
var linkRecipeFile []byte

// The settings accept, join and leave write, as the recipe lists them.
const (
	linkSettingNodeID         = "node_id"
	linkSettingDataDir        = "data_dir"
	linkSettingJoin           = "join"
	linkSettingAccept         = "accept"
	linkSettingTLS            = "tls"
	linkSettingFiles          = "files"
	linkSettingJoinAddress    = "join.address"
	linkSettingJoinCredential = "join.credential" //nolint:gosec // the name of a setting
	linkSettingAdvertise      = "accept.advertise"
	linkSettingClientListen   = "accept.client_listen"
	linkSettingLeafListen     = "accept.leaf_listen"
	linkSettingVerification   = "accept.verification"
	linkSettingAskFirst       = "accept.ask_first"
	linkSettingCertificate    = "tls.cert_file"
	linkSettingKey            = "tls.key_file"
	linkSettingAuthorities    = "tls.ca_files"
	linkSettingFilesURL       = "files.base_url"
	linkSettingFilesCleartext = "files.allow_cleartext_parent"
	linkSettingShadow         = "shadow.patterns"
	linkSettingPrincipal      = "command_principal"
)

// errNotInRecipe reports a setting the recipe does not name, so no test in the
// module's own tree holds it to the module.
var errNotInRecipe = errors.New("app: the recipe of the link names no such setting")

// linkRecipe is the decoded recipe.
type linkRecipe struct {
	// Module is the module path the release is installed under.
	Module string `json:"module"`
	// Instance is the name of the link, which is the name in the manifest.
	Instance string `json:"instance"`
	// Settings are the dotted names of the settings the procedure writes.
	Settings []string `json:"settings"`
	// ParentPrincipal is the value of command_principal under which a command
	// from above has the rights of the server above. It is the default.
	ParentPrincipal string `json:"parent_principal"`
	// TrustMode is the value of accept.verification that trusts the key a
	// new server presents first.
	TrustMode string `json:"trust_mode"`
	// ClientPort and LeafPort are the two ports a server below connects to.
	ClientPort int `json:"client_port"`
	LeafPort   int `json:"leaf_port"`
	// FilesPort is the name of the port the manifest asks for.
	FilesPort string `json:"files_port"`
	// FilesPortNumber is the number the manifest asks for under that name, and
	// FilesChallenge is what the port answers a request without a proof with.
	FilesPortNumber int    `json:"files_port_number"`
	FilesChallenge  string `json:"files_challenge"`
	// KeptFiles are the files of the data directory a leave does not delete.
	KeptFiles []string `json:"kept_files"`
	// RevocationsFile is the kept file with the servers a person revoked. An
	// older release of the module does not write it.
	RevocationsFile string `json:"revocations_file"`
	// ExpirySetting says how long a request to join waits for a person, counted
	// from the last time the server below asked. Expiry is the time without it.
	ExpirySetting string `json:"expiry_setting"`
	Expiry        string `json:"expiry"`
	// WaitingCodes and RefusedCodes are the protocol's numbers of a refusal
	// that ends when a person approves the server, and of one that does not.
	WaitingCodes []int `json:"waiting_codes"`
	RefusedCodes []int `json:"refused_codes"`
	// Refusals are the protocol's numbers by what a person can do about them,
	// under the values of httpapi.LinkProcedure.Refusal.
	Refusals map[string][]int `json:"refusals"`
	// RefusedFaults are the module's own codes for a refusal with no number.
	RefusedFaults []string `json:"refused_faults"`

	// link is the instance the procedure sets up, and typeName the type an
	// install of the module declares.
	link     ref.Ref
	typeName string
}

// readLinkRecipe decodes the recipe compiled into this binary.
func readLinkRecipe() (linkRecipe, error) {
	decoder := json.NewDecoder(bytes.NewReader(linkRecipeFile))
	decoder.DisallowUnknownFields()

	var recipe linkRecipe
	if err := decoder.Decode(&recipe); err != nil {
		return linkRecipe{}, fmt.Errorf("read the recipe of the link: %w", err)
	}

	link, err := ref.New(ref.KindLink, recipe.Instance)
	if err != nil {
		return linkRecipe{}, fmt.Errorf("name the link of the recipe: %w", err)
	}

	namespace, err := extension.NamespaceOf(recipe.Module)
	if err != nil {
		return linkRecipe{}, fmt.Errorf("name the type of the link: %w", err)
	}

	recipe.link = link
	recipe.typeName = string(namespace) + extension.QualifiedSeparator + recipe.Instance

	return recipe, nil
}

// expiry is how long a request to join waits under these settings.
func (r linkRecipe) expiry(settings map[string]any) (time.Duration, error) {
	written, err := time.ParseDuration(linkSetting[string](settings, r.ExpirySetting))
	if err == nil && written > 0 {
		return written, nil
	}

	usual, err := time.ParseDuration(r.Expiry)
	if err != nil {
		return 0, fmt.Errorf("read the expiry of the recipe: %w", err)
	}

	return usual, nil
}

// set writes one setting under its dotted name, and makes the block around it
// when the settings have none.
func (r linkRecipe) set(settings map[string]any, path string, value any) error {
	if !slices.Contains(r.Settings, path) {
		return fmt.Errorf("%w: %s", errNotInRecipe, path)
	}

	block, key, nested := strings.Cut(path, ".")
	if !nested {
		settings[path] = value

		return nil
	}

	held, ok := settings[block].(map[string]any)
	if !ok {
		held = map[string]any{}
		settings[block] = held
	}

	held[key] = value

	return nil
}

// limitParent makes a command from above have the rights of the server above
// and not the ones of the module, which no choice of parent_access limits. It
// answers the settings it removed.
func (r linkRecipe) limitParent(settings map[string]any) []string {
	held, written := settings[linkSettingPrincipal]
	if !written || held == r.ParentPrincipal {
		return nil
	}

	delete(settings, linkSettingPrincipal)

	return []string{linkSettingPrincipal}
}

// linkSetting reads one setting under its dotted name, and answers the zero
// value when the settings hold none of that type.
func linkSetting[T any](settings map[string]any, path string) T {
	block, key, nested := strings.Cut(path, ".")

	held := settings[block]

	if nested {
		inner, _ := held.(map[string]any)
		held = inner[key]
	}

	value, _ := held.(T)

	return value
}
