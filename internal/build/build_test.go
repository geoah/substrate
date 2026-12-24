package build

import (
	"errors"
	"io/fs"
	"os"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// marker exists so the test can ask the toolchain for this package's import
// path rather than spelling it, which is the half of the guard below that a
// package move must not be able to slip past.
type marker struct{}

func TestChoose(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	tagged := &debug.BuildInfo{
		Main:     debug.Module{Version: "v0.1.0"},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: sha}},
	}
	devel := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}

	for _, tc := range []struct {
		name            string
		version, commit string
		info            *debug.BuildInfo
		wantVersion     string
		wantCommit      string
	}{
		{
			name: "a release stamp is reported as it was stamped",
			// The stamp names the tag the release was cut from even when the
			// build context carries no repository at all, which is the image
			// build's whole case.
			version: "v0.2.0", commit: sha, info: nil,
			wantVersion: "v0.2.0", wantCommit: sha,
		},
		{
			name:    "the stamp wins over what the toolchain recorded",
			version: "v0.2.0", info: tagged,
			wantVersion: "v0.2.0", wantCommit: sha,
		},
		{
			name: "an unstamped build falls back to the recorded version",
			info: tagged,
			// `go install ...@v0.1.0` and a clean checkout at the tag both
			// land here, and both are a real release: report it.
			wantVersion: "v0.1.0", wantCommit: sha,
		},
		{
			name:        "a build with no version of any kind is dev",
			info:        devel,
			wantVersion: "dev",
		},
		{
			name:        "no build info at all is dev",
			wantVersion: "dev",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotVersion, gotCommit := choose(tc.version, tc.commit, tc.info)
			if gotVersion != tc.wantVersion {
				t.Errorf("version = %q, want %q", gotVersion, tc.wantVersion)
			}
			if gotCommit != tc.wantCommit {
				t.Errorf("commit = %q, want %q", gotCommit, tc.wantCommit)
			}
		})
	}
}

// A test binary is stamped by nothing and records no module version, so it is
// the fallback's own case: whatever else changes, this must never report a
// version that reads like a release.
func TestUnstampedBuildIsDev(t *testing.T) {
	if got := Version(); got != "dev" {
		t.Fatalf("Version() = %q in a test binary, want %q", got, "dev")
	}
}

// The guard the package comment promises. A -X flag names a symbol as a
// STRING: move this package, rename either variable, and the linker drops the
// flag without a word, so the release builds, ships, and reports "dev". The
// variables are held by this file referencing them (a rename stops compiling)
// and the paths by comparing against the import path the toolchain reports.
func TestStampedSymbolsAreTheOnesShipped(t *testing.T) {
	_, _ = version, commit

	pkg := reflect.TypeOf(marker{}).PkgPath()
	// Only the symbol path is checked, never the whole flag: yamlfmt rewraps
	// .goreleaser.yaml's folded scalars and a Dockerfile RUN continues over
	// lines, so the surrounding text is not stable. The path carries no
	// space, so it cannot be broken across a wrap.
	want := []string{pkg + ".version=", pkg + ".commit="}

	// Every file that cuts a versioned artifact, and how many binaries each one
	// cuts. .goreleaser.yaml stamps the released CLI, server and Voice PE
	// bridge. The Dockerfile stamps both binaries of the source image, which
	// `image:push` and the latest workflow ship, the `slack-socket` and
	// `beeper-socket` bridges, the `push-relay` and the Home Assistant
	// Voice PE bridge its `voice-pe` target builds. Both stamp the agent for
	// machines.
	//
	// The COUNT is the guard, not mere presence. Each file builds several binaries,
	// so "the symbol appears somewhere" passes while one of the builds
	// stamps nothing and ships a binary reporting "dev". Raise the number with
	// the build, or the new artifact is unstamped and silent about it.
	for name, builds := range map[string]int{
		"../../.goreleaser.yaml": 4,
		"../../Dockerfile":       7,
	} {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, w := range want {
			if got := strings.Count(string(b), w); got != builds {
				t.Errorf("%s stamps %q %d time(s), want %d: an unstamped build reports \"dev\" and nothing failed to say so",
					name, w, got, builds)
			}
		}
	}
}

// Each release image names its binaries, and goreleaser SKIPS the image build
// for a platform one of its named ids did not produce, rather than failing it:
// narrowing a build's goos or goarch below the image's platforms would publish
// a release missing an architecture, with nothing in the log to catch. Every id
// the image names is held to every platform the image ships.
func TestReleaseImageIDsCoverEveryPlatform(t *testing.T) {
	type build struct {
		ID     string   `yaml:"id"`
		Goos   []string `yaml:"goos"`
		Goarch []string `yaml:"goarch"`
	}
	type image struct {
		ID        string   `yaml:"id"`
		IDs       []string `yaml:"ids"`
		Platforms []string `yaml:"platforms"`
	}
	var release struct {
		Builds []build `yaml:"builds"`
		Images []image `yaml:"dockers_v2"`
	}

	b, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatalf("read .goreleaser.yaml: %v", err)
	}
	if err := yaml.Unmarshal(b, &release); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	if len(release.Images) == 0 {
		t.Fatal(".goreleaser.yaml declares no dockers_v2 image; this guard checked nothing")
	}

	for _, img := range release.Images {
		if len(img.IDs) == 0 {
			t.Errorf("image %q names no build ids", img.ID)
		}
		for _, id := range img.IDs {
			i := slices.IndexFunc(release.Builds, func(b build) bool { return b.ID == id })
			if i < 0 {
				t.Errorf("image %q names build id %q, which no build declares: goreleaser stages nothing and the COPY fails",
					img.ID, id)
				continue
			}
			for _, platform := range img.Platforms {
				goos, goarch, ok := strings.Cut(platform, "/")
				if !ok {
					t.Errorf("image %q has platform %q, which is not <goos>/<goarch>", img.ID, platform)
					continue
				}
				if !slices.Contains(release.Builds[i].Goos, goos) || !slices.Contains(release.Builds[i].Goarch, goarch) {
					t.Errorf("image %q ships %s, but build %q does not: goreleaser SKIPS that image rather than failing, so the release quietly loses an architecture",
						img.ID, platform, id)
				}
			}
		}
	}
}

// Every server image has the agent for machines of both architectures. Only an
// image's own platform is laid out for it, so the agent's builds go in as a
// folder, and the build has to write them to that folder.
func TestReleaseImageHasTheAgentForEveryMachine(t *testing.T) {
	type build struct {
		ID        string   `yaml:"id"`
		Binary    string   `yaml:"binary"`
		PlainPath bool     `yaml:"no_unique_dist_dir"`
		Goos      []string `yaml:"goos"`
		Goarch    []string `yaml:"goarch"`
	}
	var release struct {
		Builds []build `yaml:"builds"`
		Images []struct {
			ID         string   `yaml:"id"`
			ExtraFiles []string `yaml:"extra_files"`
		} `yaml:"dockers_v2"`
	}
	b, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &release); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(release.Builds, func(b build) bool { return b.ID == "substrate-sandbox" })
	if i < 0 {
		t.Fatal(".goreleaser.yaml does not build the agent")
	}
	want := build{"substrate-sandbox", "agent/linux-{{ .Arch }}/substrate-sandbox", true, []string{"linux"}, []string{"amd64", "arm64"}}
	if got := release.Builds[i]; !reflect.DeepEqual(got, want) {
		t.Errorf("the agent's build is %+v, want %+v", got, want)
	}
	for _, img := range release.Images {
		if img.ID == "substrate" && !slices.Contains(img.ExtraFiles, "dist/agent") {
			t.Errorf("the server's image gets %v, without dist/agent", img.ExtraFiles)
		}
	}
	df, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"COPY --from=agent-build /out /agent\n",
		"COPY --chmod=0755 dist/agent /agent\n",
		"COPY --from=artifacts /agent /usr/share/substrate/agent\n",
		"SUBSTRATE_AGENT_DIR=/usr/share/substrate/agent",
	} {
		if !strings.Contains(string(df), line) {
			t.Errorf("the Dockerfile lacks %q", line)
		}
	}
}

// An operator pins the server and bridge with one version variable.
func TestVoicePEFollowsServerReleases(t *testing.T) {
	type image struct {
		Images    []string `yaml:"images"`
		Platforms []string `yaml:"platforms"`
		Tags      []string `yaml:"tags"`
		Flags     []string `yaml:"flags"`
	}
	var release struct {
		Images []image `yaml:"dockers_v2"`
	}
	b, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &release); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]image)
	for _, img := range release.Images {
		for _, name := range img.Images {
			byName[name] = img
		}
	}
	server := byName["ghcr.io/geoah/substrate"]
	bridge := byName["ghcr.io/geoah/substrate/voice-pe"]
	if !slices.Contains(bridge.Flags, "--target=voice-pe") {
		t.Fatal("missing Voice PE release image or Docker target")
	}
	if len(server.Tags) == 0 || !slices.Equal(bridge.Tags, server.Tags) {
		t.Errorf("Voice PE release tags %v differ from server tags %v", bridge.Tags, server.Tags)
	}
	if !slices.Equal(bridge.Platforms, server.Platforms) {
		t.Errorf("Voice PE platforms %v differ from server platforms %v", bridge.Platforms, server.Platforms)
	}
}

// The release image is built from THE Dockerfile, through its prebuilt
// switch, and from nothing else. A second Dockerfile mirroring the runtime
// stage by hand is how the published image came to create no
// /var/lib/substrate while the source build did: a fresh volume mounted over
// it was root-owned, and every published image crash-looped at boot. The
// image a release ships must be the one `ci:image` built and booted.
func TestReleaseImageBuildsFromTheOneDockerfile(t *testing.T) {
	var release struct {
		Images []struct {
			ID         string            `yaml:"id"`
			Dockerfile string            `yaml:"dockerfile"`
			BuildArgs  map[string]string `yaml:"build_args"`
		} `yaml:"dockers_v2"`
	}
	b, err := os.ReadFile("../../.goreleaser.yaml")
	if err != nil {
		t.Fatalf("read .goreleaser.yaml: %v", err)
	}
	if err := yaml.Unmarshal(b, &release); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	if len(release.Images) == 0 {
		t.Fatal(".goreleaser.yaml declares no dockers_v2 image; this guard checked nothing")
	}
	for _, img := range release.Images {
		if img.Dockerfile != "Dockerfile" {
			t.Errorf("image %q builds from %q: the release must ship the runtime stage of the one Dockerfile, not a copy of it",
				img.ID, img.Dockerfile)
		}
		if got := img.BuildArgs["ARTIFACTS"]; got != "prebuilt" {
			t.Errorf("image %q passes ARTIFACTS=%q, want prebuilt: without it the release compiles the tree again under emulation, and the context goreleaser lays out has no tree",
				img.ID, got)
		}
	}

	df, err := os.ReadFile("../../Dockerfile")
	if err != nil {
		t.Fatalf("read Dockerfile: %v", err)
	}
	for _, want := range []string{
		"ARG ARTIFACTS=source",
		"FROM scratch AS source",
		"FROM scratch AS prebuilt",
		"FROM ${ARTIFACTS} AS artifacts",
	} {
		if !strings.Contains(string(df), want) {
			t.Errorf("Dockerfile lacks %q: the release's build arg selects nothing", want)
		}
	}

	if _, err := os.Stat("../../Dockerfile.release"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Dockerfile.release exists (stat: %v): the release runtime is the Dockerfile's, and a second copy is the drift this test exists to refuse", err)
	}
}
