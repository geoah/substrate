#!/usr/bin/env bash
# Produce a private Docker context from one committed revision. Do not
# copy a working directory, its remotes, hooks, reflogs or local config.
set -euo pipefail
umask 077
if [[ $# != 4 || ! $2 =~ ^[a-f0-9]{40}$ || ! $3 =~ ^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$ || $3 == */. || $3 == */.. ]]; then
  echo "usage: prepare.sh LOCAL_REPOSITORY FULL_COMMIT OWNER/REPO NEW_DIRECTORY" >&2
  exit 2
fi
source_dir=$(cd -- "$1" && pwd -P)
revision=$2
repository=$3
context=$4
mkdir -- "$context"
git_dir="$context/objects.git"

# A file transport honors depth and won't hard-link the source object store.
# Clear caller-supplied Git settings, including filters and credential helpers.
seed_git() {
  env -i PATH="$PATH" GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_ALLOW_PROTOCOL=file \
    GIT_NO_REPLACE_OBJECTS=1 git -c core.hooksPath=/dev/null "$@"
}
seed_git init --quiet --bare --template= "$git_dir"
seed_git --git-dir="$git_dir" fetch --no-write-fetch-head --no-tags --depth=1 -- "$source_dir" "$revision"
seed_git --git-dir="$git_dir" update-ref --no-deref HEAD "$revision"
seed_git --git-dir="$git_dir" remote add origin "https://github.com/$repository.git"
seed_git --git-dir="$git_dir" config core.bare false
# A macOS builder may have initialized this store on a case-folding
# filesystem. Checkout happens on the Linux image filesystem.
seed_git --git-dir="$git_dir" config core.ignoreCase false
seed_git --git-dir="$git_dir" config core.precomposeUnicode false
cp "$(dirname "$0")/Dockerfile" "$context/Dockerfile"
printf '%s\n' "$revision" >"$context/revision"
