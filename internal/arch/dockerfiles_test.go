package arch_test

import (
	"regexp"
	"slices"
	"testing"
)

// devDockerfilePath is the server image for local development, which builds
// the image docker/server/Dockerfile builds, faster and on a developer's
// machine only.
const devDockerfilePath = "docker/server/Dockerfile.dev"

// moduleReleasePattern matches a line of a final stage that copies a release
// into /opt/modules, and captures its destination.
var moduleReleasePattern = regexp.MustCompile(`(?m)^COPY --from=\S+ \S+ (/opt/modules/\S+)\s*$`)

// TestTheDevImageCarriesTheSameModules fails when the two server Dockerfiles
// put a different set of releases in /opt/modules.
//
// Dockerfile.dev is kept in sync with the official file by hand, and nothing
// else reads both. An extension added to one alone builds an image without it
// from the other, and the tests that run over the dev image do not say so.
func TestTheDevImageCarriesTheSameModules(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	official := moduleReleases(read(t, root, dockerfilePath))
	dev := moduleReleases(read(t, root, devDockerfilePath))

	if len(official) == 0 {
		t.Fatalf("%s copies nothing into /opt/modules, and this gate reads lines like\n"+
			"`COPY --from=<stage> <path> /opt/modules/<name>`. Update the pattern.", dockerfilePath)
	}

	if !slices.Equal(official, dev) {
		t.Errorf("the two server images carry different modules.\n"+
			"  %s: %v\n  %s: %v\n"+
			"Add the build of the missing release to the other file.",
			dockerfilePath, official, devDockerfilePath, dev)
	}
}

// moduleReleases returns the sorted destinations under /opt/modules that a
// Dockerfile copies releases to.
func moduleReleases(dockerfile string) []string {
	var found []string
	for _, match := range moduleReleasePattern.FindAllStringSubmatch(dockerfile, -1) {
		found = append(found, match[1])
	}

	slices.Sort(found)

	return found
}
