package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// An environment that names no image starts from the default one, which the
// agent builds on the machine from what stands here. Everything here is part
// of the image's name, so a change makes a new image.
const (
	defaultName = "Ubuntu 24.04"
	defaultFrom = "ubuntu:24.04@sha256:541f4bc68ba6724c7bbf055e3f8e9fd1be134f690a5521a22e7904249ed82f09"

	// mise gives a repository its own versions of languages and tools. The
	// hashes are of the release's .tar.xz files.
	defaultMise      = "2026.12.10"
	defaultMiseAMD64 = "94728d42b194c504cb8e2fe613ad352bc8478404a67ea4bd1a2eefc734153402"
	defaultMiseARM64 = "6935b9c4770ae16931b888c4b3cf94b17b28ccc64d619712d829dd1749c24537"

	defaultImagePrefix = "substrate-default:"
)

// defaultBuild runs as root in a container of defaultFrom. $1 is mise's
// version, $2 and $3 are its hashes for x86-64 and ARM64. There is no sudo: a
// command in a sandbox can gain no right, so it could only fail.
const defaultBuild = `set -u
export DEBIAN_FRONTEND=noninteractive
case $(uname -m) in
  x86_64) build=x64 hash=$2 ;;
  aarch64) build=arm64 hash=$3 ;;
  *) exit 98 ;;
esac
apt-get -q update -o APT::Update::Error-Mode=any || exit 90
apt-get -q install -y --no-install-recommends \
  build-essential ca-certificates curl git jq pkg-config python3 python3-pip python3-venv \
  ripgrep unzip xz-utils zip zstd || exit 95
cd /tmp || exit 94
curl -fsSL --retry 3 --connect-timeout 30 --speed-limit 1000 --speed-time 60 -o mise.tar.xz \
  "https://github.com/jdx/mise/releases/download/v$1/mise-v$1-linux-$build.tar.xz"
case $? in
  0) ;;
  23) exit 99 ;;
  *) exit 96 ;;
esac
echo "$hash  mise.tar.xz" | sha256sum --check --status || exit 97
tar --extract --file=mise.tar.xz --no-same-owner mise/bin/mise && install -m 755 mise/bin/mise /usr/local/bin/mise || exit 94
rm -rf mise mise.tar.xz /var/lib/apt/lists/* /var/cache/apt/archives/*.deb
groupadd --gid 65532 sandbox && useradd --uid 65532 --gid 65532 --create-home --shell /bin/bash sandbox || exit 94
su sandbox -c 'mkdir -p ~/.local/bin ~/.local/share/mise/shims' || exit 94
mkdir -p /workspace && chown 65532:65532 /workspace || exit 94
exit 0`

// defaultSettings hold for every shell, also one that reads no file at its
// start. A repository's mise files are trusted: whoever wrote them also wrote
// what the setup command runs, as the same user and in the same container, so
// a question would protect nothing.
var defaultSettings = []string{
	"ENV PATH=/home/sandbox/.local/share/mise/shims:/home/sandbox/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	"ENV MISE_TRUSTED_CONFIG_PATHS=/workspace",
	"ENV LANG=C.UTF-8",
}

// defaultRecipe names the default image by its content.
func defaultRecipe() string {
	raw, _ := json.Marshal([]any{defaultFrom, defaultMise, defaultMiseAMD64, defaultMiseARM64, defaultBuild, defaultSettings})
	return digest(raw)
}

// loadDefault builds the default image, unless the machine has it.
func (m *machineImages) loadDefault(ctx context.Context, say func(string)) (id, log string, err error) {
	tag := defaultImagePrefix + m.recipe[:32]
	if id := m.find(ctx, tag); id != "" {
		return id, "", nil
	}
	say("Building the image. This takes some minutes the first time.")
	from, log, err := m.pull(ctx, defaultFrom)
	if err != nil {
		return "", log, err
	}
	id, said, err := m.make(ctx, from, tag, defaultBuild, []string{defaultMise, defaultMiseAMD64, defaultMiseARM64}, defaultSettings)
	log = said.last(maxPreparationLog)
	var exit exitCode
	if !errors.As(err, &exit) {
		return id, log, err
	}
	switch exit {
	case 90, 95:
		err = errors.New("the image could not be built, as its system packages cannot be downloaded. Containers on this machine need to reach archive.ubuntu.com or ports.ubuntu.com")
	case 96:
		err = errors.New("the image could not be built, as mise cannot be downloaded. Containers on this machine need to reach github.com")
	case 97:
		err = errors.New("the image could not be built: the download of mise is not the file that was expected")
	case 99:
		err = errDisk
	case 98:
		err = errors.New("the image can only be built for x86-64 and ARM64. Choose an image for this machine")
	default:
		err = fmt.Errorf("the image could not be built. The last it said is: %s", lastLine(said.last(1<<10)))
	}
	return "", log, err
}
