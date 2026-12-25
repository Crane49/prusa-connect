package app

import (
	"crypto/tls"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/prusa3d/prusa-connect/internal/transport/http/httpapi"
)

// linkSettingsFolder holds the settings accept and join write, one file for
// each value of tls. TestTheModuleReadsTheSettingsOfTheCore in packages/fractal
// reads them with the module's own parser.
const linkSettingsFolder = "testdata/linksettings"

var updateLinkSettings = flag.Bool("update-link-settings", false,
	"rewrite "+linkSettingsFolder+" from the settings accept and join write")

// TestTheSettingsTheModuleIsTestedWithAreTheOnesTheCoreWrites keeps those files
// true.
func TestTheSettingsTheModuleIsTestedWithAreTheOnesTheCoreWrites(t *testing.T) {
	t.Parallel()

	own := t.TempDir()
	made, err := linkAuthority{folder: own, now: time.Now}.certify([]string{"hq.example", "0.0.0.0", "127.0.0.1"})
	require.NoError(t, err)

	files := &httpapi.LinkTLSFilePaths{Certificate: made.Certificate, Key: made.Key, Authority: made.Authorities[0]}

	for mode, encryption := range map[string]httpapi.LinkEncryption{
		httpapi.LinkTLSAuto:  {TLS: httpapi.LinkTLSAuto},
		httpapi.LinkTLSFiles: {TLS: httpapi.LinkTLSFiles, TLSFiles: files},
		httpapi.LinkTLSOff:   {TLS: httpapi.LinkTLSOff, AcceptCleartext: true},
	} {
		accepting := aLinkBench(t, "")
		_, err = accepting.links.AcceptLinks(t.Context(), accepting.deployment.principal, "fractal",
			httpapi.LinkAccept{Address: "hq.example", LinkEncryption: encryption}, false)
		require.NoError(t, err)
		holdSettings(t, accepting, "accept-"+mode, map[string]string{own: "/etc/prusa"})

		address, signer := aParent(t)
		request := httpapi.LinkJoin{Name: "brno", LinkEncryption: encryption}
		known := map[string]string{own: "/etc/prusa"}

		switch mode {
		case httpapi.LinkTLSAuto:
			request.Fingerprint = certificateFingerprint(signer)
			parent, fileErr := linkAuthority{folder: own}.parentFile(signer)
			require.NoError(t, fileErr)

			known[filepath.Base(parent)] = "parent-ab12.crt"
		case httpapi.LinkTLSFiles:
			pair, pairErr := tls.LoadX509KeyPair(made.Certificate, made.Key)
			require.NoError(t, pairErr)

			address = parentServer(t, securedGreeting, &pair)
		case httpapi.LinkTLSOff:
			address = parentServer(t, joinPortGreeting, nil)
		}

		request.Address, known[address] = address, "hq.example:4222"

		joining := aLinkBench(t, "")
		_, err = joining.links.JoinLink(t.Context(), joining.deployment.principal, "fractal", request, false)
		require.NoError(t, err)
		holdSettings(t, joining, "join-"+mode, known)
	}
}

// holdSettings compares the settings of the link with their file. known maps
// what differs from run to run to what the file says in its place.
func holdSettings(t *testing.T, bench *linkBench, name string, known map[string]string) {
	t.Helper()

	known[bench.root] = "/config"

	raw, err := json.MarshalIndent(steady(bench.settings(t), known), "", "  ")
	require.NoError(t, err)

	path := filepath.Join(linkSettingsFolder, name+".json")
	raw = append(raw, '\n')

	if *updateLinkSettings {
		require.NoError(t, os.MkdirAll(linkSettingsFolder, 0o750))
		require.NoError(t, os.WriteFile(path, raw, 0o600))
	}

	require.JSONEq(t, string(readFile(t, path)), string(raw),
		"run go test ./internal/app -run TheSettingsTheModuleIsTestedWith -update-link-settings")
}

// steady replaces what differs from run to run in every text of a value.
func steady(value any, known map[string]string) any {
	switch held := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(held))
		for key, one := range held {
			out[key] = steady(one, known)
		}

		return out
	case []any:
		out := make([]any, 0, len(held))
		for _, one := range held {
			out = append(out, steady(one, known))
		}

		return out
	case string:
		for from, to := range known {
			held = strings.ReplaceAll(held, from, to)
		}

		return filepath.ToSlash(held)
	}

	return value
}
