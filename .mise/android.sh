#!/usr/bin/env bash
# The Android build of the apps (docs/plans/app-kit.md §5.5, §8): one
# subcommand per `android:*` task in .mise.toml, and `claims`, which those
# tasks and .mise/apps-android.sh read an APK with.
#
#   sdk             install the pinned SDK packages, each at its pinned
#                   revision, and the Swift SDK for Android, and link the
#                   bundle to the NDK
#   generate        write bridge.golden.json, the Kotlin and the fingerprint
#   generate:check  fail when any of them is stale
#   build           every module, debug and release, for SUBSTRATE_ABIS
#   test            the generator's tests and check, the bridge's Swift tests
#                   on this host, the Kotlin unit tests, and the round trip
#                   (Swift encodes, Kotlin decodes and encodes, Swift decodes)
#   smoke           on a booted emulator or device: the release build's
#                   runtime checks, three cold starts, the instrumented tests
#                   (the Gallery's: every fixture Swift makes there decodes)
#   gallery <dir>   kit-ui's gallery test, keeping each fixture's PNG in <dir>,
#                   and each app's (its :<app> module's), in <dir>/<app>
#   lock            rewrite the Gradle dependency locks and the dependency
#                   verification metadata (every artifact's sha256)
#   release:build   one app's release APK, signed, for .mise/apps.sh
#   claims <apk>    the https callbacks an APK claims as verified App Links,
#                   one a line
#
# The tasks run with the open-source Swift and the JDK as task tools
# (`tools =` on each task), so `swift` here is never Xcode's and the
# apple:* tasks keep Xcode's. lint:toolchain holds the pins below to the
# Gradle catalog and to those task tools.
set -euo pipefail

root=$(git rev-parse --show-toplevel)
cd "$root"

# --- the pins ---------------------------------------------------------------
swift_version=6.4.2
swift_sdk_bundle=swift-${swift_version}-RELEASE_android.artifactbundle
swift_sdk_url=https://download.swift.org/swift-${swift_version}-release/android-sdk/swift-${swift_version}-RELEASE/${swift_sdk_bundle}.tar.gz
swift_sdk_checksum=4d6ad63ea74becd58e123ff58b1b48c3be5ec0db0dff0ea5abe37ac007dd3233
ndk_version=30.0.16248370
# What sdkmanager installs, each at the one revision sdk_revision names (its
# source.properties' Pkg.Revision). sdkmanager installs a path's newest
# revision and updates one already in, so a path at its pin is never handed
# to it, and what it installs is held to the pin after: a path whose newest
# revision moved past the pin fails here rather than build on another.
sdk_packages=(
  "platforms;android-37.0"
  "build-tools;36.0.0"
  "ndk;${ndk_version}"
)
# platform-tools is one path for every revision and the repository offers
# only its newest, so it is the archive of its pinned revision, by URL and
# sha256 for each host the tasks run on, as the Swift SDK is.
platform_tools_version=37.0.1
platform_tools_sha256_darwin=ee39ad5967e95c2a07f04dbcbde96b1a0c916ba376096db5d2f498b7727a5d1d
platform_tools_sha256_linux=d230f13842f60f782a8645f9c813f8f845bf36089ea7289f28c48f17979313f1

abis=${SUBSTRATE_ABIS:-arm64-v8a,x86_64}

if [[ -z ${ANDROID_HOME:-} ]]; then
  if [[ -d $HOME/Library/Android/sdk ]]; then
    ANDROID_HOME=$HOME/Library/Android/sdk
  elif [[ -n ${ANDROID_SDK_ROOT:-} ]]; then
    ANDROID_HOME=$ANDROID_SDK_ROOT
  fi
fi
export ANDROID_HOME
ndk_home=${ANDROID_HOME:-}/ndk/$ndk_version
adb=${ANDROID_HOME:-}/platform-tools/adb

die() {
  printf 'android: %s\n' "$*" >&2
  exit 1
}

need_sdk() {
  [[ -n ${ANDROID_HOME:-} && -d $ANDROID_HOME ]] || die "no Android SDK; set ANDROID_HOME (or \`mise use -g android-sdk@23.0\`), then run \`mise run android:sdk\`"
  [[ -d $ndk_home ]] || die "no NDK $ndk_version; run \`mise run android:sdk\`"
}

# The task's swift, refused unless it is the open-source build of the pin.
need_swift() {
  local version
  version=$(swift --version 2>/dev/null | grep -m1 -o 'swift-[0-9.]*-RELEASE' || true)
  [[ $version == "swift-${swift_version}-RELEASE" ]] ||
    die "swift on PATH is not the open-source ${swift_version} (run this through \`mise run android:…\`)"
  SUBSTRATE_SWIFT=$(command -v swift)
  export SUBSTRATE_SWIFT
}

# The release key's variables, which reach apksigner alone (through env:,
# never its command line) and never Gradle: Gradle runs the build scripts,
# their plugins and a daemon that outlives the build, any of which could
# read them.
signing_vars=(SUBSTRATE_ANDROID_KEYSTORE SUBSTRATE_ANDROID_KEYSTORE_PASSWORD SUBSTRATE_ANDROID_KEY_ALIAS SUBSTRATE_ANDROID_KEY_PASSWORD)

gradle() {
  local scrub=() var
  for var in "${signing_vars[@]}"; do scrub+=(-u "$var"); done
  (cd apps/gradle && env "${scrub[@]}" ./gradlew --console=plain "-Psubstrate.abis=$abis" "$@")
}

# The revision each of sdk_packages is pinned to: a build-tools or NDK path
# names its own.
sdk_revision() {
  case $1 in
  "platforms;android-37.0") echo 2 ;;
  "build-tools;"* | "ndk;"*) echo "${1#*;}" ;;
  *) die "no revision is pinned for $1" ;;
  esac
}

# The Pkg.Revision of what is installed at an SDK path, empty where nothing is.
installed_revision() {
  awk -F= '/^Pkg\.Revision *=/ { gsub(/[ \r]/, "", $2); print $2; exit }' "$ANDROID_HOME/${1//;//}/source.properties" 2>/dev/null || true
}

sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

# platform-tools at its pin, unpacked from its archive in place of whatever
# revision is there: the tasks run its adb by path, and the SDK's own tools
# read the revision from its source.properties.
install_platform_tools() {
  [[ $(installed_revision platform-tools) != "$platform_tools_version" ]] || return 0
  local host sum dir
  case $(uname -s) in
  Darwin) host=darwin sum=$platform_tools_sha256_darwin ;;
  Linux) host=linux sum=$platform_tools_sha256_linux ;;
  *) die "no platform-tools archive is pinned for $(uname -s)" ;;
  esac
  dir=$(mktemp -d)
  curl -fsSL -o "$dir/platform-tools.zip" "https://dl.google.com/android/repository/platform-tools_r${platform_tools_version}-${host}.zip" ||
    die "platform-tools ${platform_tools_version} did not download"
  [[ $(sha256 "$dir/platform-tools.zip") == "$sum" ]] ||
    die "the platform-tools ${platform_tools_version} archive for ${host} is not the one pinned"
  unzip -q "$dir/platform-tools.zip" -d "$dir"
  rm -rf "$ANDROID_HOME/platform-tools"
  mv "$dir/platform-tools" "$ANDROID_HOME/platform-tools"
  rm -rf "$dir"
}

# The pinned build-tools, where zipalign, apksigner and aapt2 are.
build_tools() {
  local package
  for package in "${sdk_packages[@]}"; do
    [[ $package != "build-tools;"* ]] || printf '%s' "$ANDROID_HOME/build-tools/${package#build-tools;}"
  done
}

sdkmanager_bin() {
  local candidate
  for candidate in "$ANDROID_HOME"/cmdline-tools/latest/bin/sdkmanager "$ANDROID_HOME"/cmdline-tools/*/bin/sdkmanager; do
    [[ -x $candidate ]] && {
      printf '%s' "$candidate"
      return
    }
  done
  command -v sdkmanager || die "no sdkmanager under $ANDROID_HOME/cmdline-tools; install the Android command-line tools (\`mise use -g android-sdk@23.0\` sets ANDROID_HOME to them)"
}

# Where `swift sdk install` put the bundle: a Mac's folder, else
# $XDG_CONFIG_HOME's where that is set (SwiftPM moves there, and a CI runner
# sets it), else ~/.swiftpm's. Nothing found is an empty answer, never a
# failure, so the caller names what is missing.
swift_sdks_dir() {
  local dir
  for dir in "$HOME/Library/org.swift.swiftpm/swift-sdks" "${XDG_CONFIG_HOME:+$XDG_CONFIG_HOME/swiftpm/swift-sdks}" \
    "$HOME/.swiftpm/swift-sdks"; do
    [[ -n $dir && -d $dir/$swift_sdk_bundle ]] && {
      printf '%s' "$dir"
      return
    }
  done
  return 0
}

cmd_sdk() {
  [[ -n ${ANDROID_HOME:-} ]] || die "set ANDROID_HOME to where the Android SDK goes"
  need_swift
  local sdkmanager package revision missing=()
  sdkmanager=$(sdkmanager_bin)
  yes | "$sdkmanager" --licenses >/dev/null || true
  for package in "${sdk_packages[@]}"; do
    [[ $(installed_revision "$package") == "$(sdk_revision "$package")" ]] || missing+=("$package")
  done
  if ((${#missing[@]} > 0)); then "$sdkmanager" --install "${missing[@]}"; fi
  for package in "${sdk_packages[@]}"; do
    revision=$(installed_revision "$package")
    [[ $revision == "$(sdk_revision "$package")" ]] ||
      die "$package is at revision ${revision:-none}, and this file pins $(sdk_revision "$package"); sdkmanager installs only a path's newest revision, so move the pin to the one it installed"
  done
  install_platform_tools

  if [[ -z $(swift_sdks_dir) ]]; then
    swift sdk install "$swift_sdk_url" --checksum "$swift_sdk_checksum"
  fi
  local bundle
  bundle=$(swift_sdks_dir)/$swift_sdk_bundle
  [[ -d $bundle ]] || die "the Swift SDK for Android did not install"
  # The bundle's script links its sysroot to this NDK; run again whenever the
  # link names another one.
  local linked
  linked=$(readlink "$bundle/swift-android/ndk-sysroot/usr/include" 2>/dev/null || true)
  if [[ $linked != "$ndk_home"/* ]]; then
    ANDROID_NDK_HOME=$ndk_home "$bundle/swift-android/scripts/setup-android-sdk.sh"
  fi
  printf 'android: SDK at %s, NDK %s, Swift SDK %s\n' "$ANDROID_HOME" "$ndk_version" "$bundle"
}

# Swift for this host, not for Android: Xcode's on a Mac, whose SDK the
# kit's Apple libraries and their macros need and whose .build the apple:*
# tasks share; the task's open-source one elsewhere.
host_swift() {
  if [[ $(uname -s) == Darwin ]]; then
    xcrun swift "$@"
  else
    swift "$@"
  fi
}

# The kit's configuration first, then each app's (apps/<app>/android/bridge.json),
# which uses the kit's declarations and generates only its own.
bridgegen() {
  host_swift build --package-path apps/kit/Tools/BridgeGen --product bridgegen --quiet
  local bin config
  bin="$(host_swift build --package-path apps/kit/Tools/BridgeGen --show-bin-path)/bridgegen"
  "$bin" "$@" apps/kit/android/bridge.json
  for config in apps/*/android/bridge.json; do
    [[ $config == apps/kit/* ]] || "$bin" "$@" "$config"
  done
}

# The apps with an Android module (apps/<app>/android/build.gradle.kts), by id.
android_apps() {
  local module
  for module in apps/*/android/build.gradle.kts; do
    [[ $module == apps/kit/* ]] || basename "$(dirname "$(dirname "$module")")"
  done
}

# `:<app>:<task>` for every app's module and each task named, one a line.
app_tasks() {
  local app task
  for app in $(android_apps); do
    for task in "$@"; do printf ':%s:%s\n' "$app" "$task"; done
  done
}

# What `build`, `test` and `smoke` ask Gradle for, named once, since the
# verification metadata `lock` writes must cover every artifact they resolve.
build_tasks=(:kit-core:assembleDebug :kit-core:assembleRelease :kit-device:assembleDebug :kit-device:assembleRelease
  :kit-ui:assembleDebug :kit-ui:assembleRelease :bridge-check:assembleDebug :bridge-check:assembleRelease
  :gallery:assembleDebug :gallery:assembleRelease)
# An app's unit tests are its gallery check: every fixture its core wrote,
# drawn by its own composables.
test_tasks=(:kit-core:testDebugUnitTest :kit-device:testDebugUnitTest :kit-ui:testDebugUnitTest :build-logic:test)
while IFS= read -r task; do build_tasks+=("$task"); done < <(app_tasks assembleDebug assembleRelease)
while IFS= read -r task; do test_tasks+=("$task"); done < <(app_tasks testDebugUnitTest)
device_test_tasks=(:kit-device:assembleDebugAndroidTest :bridge-check:assembleDebugAndroidTest :gallery:assembleDebugAndroidTest)
# An app's release refuses to build without an https client id and callback
# (build-logic's requireReleaseSignIn); `build` and `lock` build every
# release, so they stamp it with these, which name no real app.
placeholder_redirect=https://example.com/app/callback
placeholder_stamp=("-Psubstrate.release.clientID=https://example.com/app/client.json"
  "-Psubstrate.release.redirect=${placeholder_redirect}")

# The https callbacks the APK $1 claims as verified App Links, one a line:
# each <data> of an `autoVerify` intent filter on kit-device's
# SignInCallback, as aapt2 prints the manifest the APK carries, an element's
# attributes two spaces in from it and its children further. A release
# claims its stamped callback and nothing else; a debug build claims none.
claims() {
  local apk=${1:-}
  [[ -f $apk ]] || die "usage: claims <apk>"
  need_sdk
  "$(build_tools)/aapt2" dump xmltree --file AndroidManifest.xml "$apk" | awk '
    function depth() { match($0, /^ */); return RLENGTH }
    function name(  s) { s = $0; sub(/^ *A: /, "", s); sub(/\(.*/, "", s); sub(/.*:/, "", s); return s }
    function value(  s) { s = $0; sub(/^[^=]*=/, "", s); if (s ~ /^"/) { sub(/^"/, "", s); sub(/".*/, "", s) } return s }
    function flush() {
      if (activity == "dev.reamde.substrate.kit.device.SignInCallback" && verified && scheme != "") print scheme "://" host path
      data = 0
    }
    /^ *E: / {
      d = depth()
      if (data && d <= data_d) flush()
      if (filter && d <= filter_d) filter = 0
      if (inside && d <= activity_d) inside = 0
      if ($2 == "activity") { inside = 1; activity_d = d; activity = "" }
      else if (inside && $2 == "intent-filter") { filter = 1; filter_d = d; verified = 0 }
      else if (filter && $2 == "data") { data = 1; data_d = d; scheme = ""; host = ""; path = "" }
      next
    }
    /^ *A: / {
      d = depth(); n = name(); v = value()
      if (data && d == data_d + 2) {
        if (n == "scheme") scheme = v; else if (n == "host") host = v; else if (n == "path") path = v
      } else if (filter && d == filter_d + 2 && n == "autoVerify") {
        verified = (v == "true" || v ~ /0xffffffff$/)
      } else if (inside && d == activity_d + 2 && n == "name") {
        activity = v
      }
    }
    END { if (data) flush() }'
}

cmd_build() {
  need_sdk
  need_swift
  gradle "${build_tasks[@]}" "${placeholder_stamp[@]}"
  # And unstamped, every app's release is refused before any of it is built.
  local app out apk claimed
  for app in $(android_apps); do
    if out=$(gradle ":$app:preReleaseBuild" 2>&1); then
      die "apps/$app's release built without its sign-in stamp"
    fi
    grep -q 'A release signs in only through its claimed https callback' <<<"$out" ||
      die "apps/$app's unstamped release failed, but not on its sign-in stamp: $out"
    printf 'android: %s release refused without its stamp\n' "$app"
    # The stamped release claims its callback alone, as a verified App Link;
    # the debug build claims none, and signs in through loopback.
    for apk in apps/"$app"/android/build/outputs/apk/release/*-unsigned.apk; do
      claimed=$(claims "$apk")
      [[ $claimed == "$placeholder_redirect" ]] ||
        die "apps/$app's release claims ${claimed:-no callback}, and it was stamped with ${placeholder_redirect}"
    done
    for apk in apps/"$app"/android/build/outputs/apk/debug/*-debug.apk; do
      [[ -z $(claims "$apk") ]] || die "apps/$app's debug build claims a callback, which only a release does"
    done
    printf 'android: %s release claims %s, its debug build none\n' "$app" "$placeholder_redirect"
  done
}

cmd_test() {
  need_sdk
  need_swift
  bridgegen --check
  host_swift test --package-path apps/kit/Tools/BridgeGen
  # The bridge's envelope, handles, calls, streams and keyed lists, and the
  # Swift half of the round trip, on this host.
  host_swift test --package-path apps/kit --filter SubstrateBridgeTests
  local kotlin_out=$root/apps/kit/android/kit-core/build/roundtrip/testDebugUnitTest/kotlin.json
  local screens_out=$root/apps/kit/android/kit-core/build/roundtrip/testDebugUnitTest/screens.json
  # kit-core's RoundTripTest and ScreenFixturesTest write Kotlin's encoding
  # of the fixtures there.
  gradle "${test_tasks[@]}"
  [[ -f $kotlin_out ]] || die "the Kotlin round trip wrote nothing to $kotlin_out"
  [[ -f $screens_out ]] || die "the screens' round trip wrote nothing to $screens_out"
  SUBSTRATE_ROUNDTRIP_KOTLIN=$kotlin_out SUBSTRATE_ROUNDTRIP_KOTLIN_SCREENS=$screens_out \
    host_swift test --package-path apps/kit --filter 'KotlinRoundTrip|ScreenFixturesFileTests'
}

cmd_smoke() {
  need_sdk
  need_swift
  [[ $($adb devices | grep -c 'device$') -ge 1 ]] || die "no booted emulator or device; start one (\`emulator -avd <name>\`)"
  gradle :bridge-check:assembleRelease
  local apk=apps/kit/android/bridge-check/build/outputs/apk/release/bridge-check-release.apk
  local app=dev.reamde.substrate.bridgecheck
  "$adb" install -r "$apk" >/dev/null
  "$adb" logcat -c
  "$adb" shell am start -W -n "$app/.MainActivity" >/dev/null
  local waited=0
  until "$adb" logcat -d -s bridge-check:I | grep 'done:' >/dev/null; do
    ((waited++ < 300)) || die "the runtime checks did not finish in five minutes"
    sleep 1
  done
  "$adb" logcat -d -s bridge-check:I | sed -n 's/.*bridge-check: //p'
  "$adb" logcat -d -s bridge-check:I | grep 'done: PASS' >/dev/null || die "a runtime check failed on the release build"
  for run in 1 2 3; do
    "$adb" shell am force-stop "$app"
    "$adb" logcat -c
    printf 'cold start %s: TotalTime %s ms, ' "$run" "$("$adb" shell am start -W -n "$app/.MainActivity" --ez checks false | sed -n 's/^TotalTime: //p' | tr -d '\r')"
    "$adb" logcat -d -s bridge-check:I | sed -n 's/.*bridge-check: start: .* in \(.*\)/Bridge.start \1/p'
  done
  printf 'release APK: %s bytes\n' "$(wc -c <"$apk" | tr -d ' ')"
  unzip -lv "$apk" | awk '/\.so$/ { printf "  %-48s %10d\n", $8, $1 }' | sort -k2 -n -r
  gradle :kit-device:connectedDebugAndroidTest :bridge-check:connectedDebugAndroidTest :gallery:connectedDebugAndroidTest
}

# One app's release APK, built by its module (`:<app>`, from apps/<app>/android)
# with the release's stamp as Gradle properties, then aligned and signed here
# with the key in the environment, which Gradle never sees (gradle scrubs
# it), and written to SUBSTRATE_RELEASE_APK. .mise/apps.sh calls this
# directly, with an environment it builds (apps-android.sh), and reads
# everything else back from the APK; its header lists what it hands in.
cmd_release_build() {
  local app=${1:-}
  [[ -n $app ]] || die "usage: release:build <app>"
  [[ -n ${SUBSTRATE_RELEASE_APK:-} ]] || die "SUBSTRATE_RELEASE_APK names where the signed APK goes; .mise/apps.sh sets it"
  [[ -d apps/$app/android ]] || die "apps/$app has no android/ module, so there is no APK to build"
  local var
  for var in "${signing_vars[@]}"; do
    [[ -n ${!var:-} ]] || die "set $var; the release key never enters the tree (apps/README.md)"
  done
  need_sdk
  need_swift
  gradle ":$app:assembleRelease" \
    "-Psubstrate.release.version=$SUBSTRATE_RELEASE_VERSION" \
    "-Psubstrate.release.versionCode=$SUBSTRATE_RELEASE_VERSION_CODE" \
    "-Psubstrate.release.channel=$SUBSTRATE_RELEASE_CHANNEL" \
    "-Psubstrate.release.commit=$SUBSTRATE_RELEASE_COMMIT" \
    "-Psubstrate.release.updatesURL=$SUBSTRATE_RELEASE_UPDATES_URL" \
    "-Psubstrate.release.clientID=$SUBSTRATE_RELEASE_CLIENT_ID" \
    "-Psubstrate.release.redirect=$SUBSTRATE_RELEASE_REDIRECT" \
    "-Psubstrate.release.siteHost=$SUBSTRATE_RELEASE_SITE_HOST"
  local built=(apps/"$app"/android/build/outputs/apk/release/*-unsigned.apk)
  [[ ${#built[@]} -eq 1 && -f ${built[0]} ]] || die "apps/$app's release build left ${#built[@]} unsigned APKs, and one is signed"
  local tools
  tools=$(build_tools)
  local aligned
  aligned=$(mktemp -d)/aligned.apk
  "$tools/zipalign" -f -p 4 "${built[0]}" "$aligned"
  mkdir -p "$(dirname "$SUBSTRATE_RELEASE_APK")"
  "$tools/apksigner" sign --ks "$SUBSTRATE_ANDROID_KEYSTORE" --ks-pass env:SUBSTRATE_ANDROID_KEYSTORE_PASSWORD \
    --ks-key-alias "$SUBSTRATE_ANDROID_KEY_ALIAS" --key-pass env:SUBSTRATE_ANDROID_KEY_PASSWORD \
    --out "$SUBSTRATE_RELEASE_APK" "$aligned"
  rm -rf "$(dirname "$aligned")"
  printf 'android: %s\n' "$SUBSTRATE_RELEASE_APK"
}

# Every fixture of apps/kit/android/fixtures/screens.json drawn by kit-ui's
# composables under Robolectric, each kept as <fixture>.png in the folder
# named (apps:gallery's Android half).
cmd_gallery() {
  local folder=${1:-}
  [[ -n $folder ]] || die "usage: gallery <folder>"
  need_sdk
  need_swift
  mkdir -p "$folder"
  gradle :kit-ui:testDebugUnitTest --tests '*KitGalleryTest' "-Psubstrate.gallery=$folder"
  local app
  for app in $(android_apps); do
    mkdir -p "$folder/$app"
    gradle ":$app:testDebugUnitTest" "-Psubstrate.gallery=$folder/$app"
  done
}

# The locks pin every version; the verification metadata
# (apps/gradle/gradle/verification-metadata.xml) pins every artifact's
# sha256, and Gradle refuses, in its default strict mode, any artifact or
# metadata file the file does not list. Written fresh from what the build,
# the tests and the device tests resolve here, so an entry nothing uses is
# dropped, then once more for aapt2, which the Android plugin fetches for
# the host it runs on: CI builds on Linux, a laptop on macOS, and the file
# must hold both. One Gradle run per set, each adding to the file, because
# the whole set in one run outgrows the daemon's heap. The runs share an
# empty Gradle home, because Gradle verifies what it fetches and CI's runner
# starts with nothing: a cold resolution fetches metadata a warm cache never
# reads again (kotlinx-coroutines-bom 1.8.0's POM, under build-logic's
# classpath), so a file written from a warm home passes here and fails there.
cmd_lock() {
  need_sdk
  need_swift
  local apps=()
  while IFS= read -r task; do apps+=("$task"); done < <(app_tasks dependencies)
  gradle :dependencies :kit-core:dependencies :kit-device:dependencies :kit-ui:dependencies :bridge-check:dependencies :gallery:dependencies \
    "${apps[@]}" --write-locks >/dev/null
  (cd apps/gradle && ./gradlew --console=plain -p build-logic dependencies --write-locks >/dev/null)
  local metadata=apps/gradle/gradle/verification-metadata.xml
  # Stopped and removed on any exit: a failed run leaves the home's daemon
  # running and its downloads on disk.
  lock_home=$(mktemp -d)
  export GRADLE_USER_HOME=$lock_home
  trap '(cd apps/gradle && ./gradlew --stop >/dev/null 2>&1) || true; rm -rf "$lock_home"' EXIT
  rm -f "$metadata"
  gradle --no-configuration-cache --write-verification-metadata sha256 "${build_tasks[@]}" "${placeholder_stamp[@]}" >/dev/null
  gradle --no-configuration-cache --write-verification-metadata sha256 "${test_tasks[@]}" >/dev/null
  gradle --no-configuration-cache --write-verification-metadata sha256 "${device_test_tasks[@]}" >/dev/null
  # The root's ktfmt, which `fmt:kotlin` runs (.mise/appsfmt.sh).
  gradle --no-configuration-cache --write-verification-metadata sha256 :ktfmt --args=--version >/dev/null
  local aapt2
  aapt2=$(sed -n 's|.*<component group="com.android.tools.build" name="aapt2" version="\([^"]*\)">.*|\1|p' "$metadata" | head -1)
  [[ -n $aapt2 ]] || die "the build resolved no aapt2, so its other hosts' artifacts cannot be added to $metadata"
  local init
  init=$(mktemp -d)/aapt2-hosts.gradle.kts
  cat >"$init" <<'KTS'
gradle.rootProject {
    tasks.register("resolveAapt2Hosts") {
        val version = providers.gradleProperty("substrate.aapt2").get()
        val hosts = listOf("linux", "osx", "windows").map {
            project.dependencies.create("com.android.tools.build:aapt2:$version:$it")
        }
        val files = project.configurations.detachedConfiguration(*hosts.toTypedArray())
        doLast { files.resolve() }
    }
}
KTS
  gradle --no-configuration-cache --write-verification-metadata sha256 -I "$init" "-Psubstrate.aapt2=$aapt2" \
    resolveAapt2Hosts >/dev/null
  rm -rf "$(dirname "$init")"
  grep -q '<verify-metadata>true</verify-metadata>' "$metadata" || die "$metadata does not verify metadata files"
  printf 'android: %s written; review its diff like a lock file\n' "$metadata"
}

case ${1:-} in
sdk) cmd_sdk ;;
generate) bridgegen ;;
generate:check) bridgegen --check ;;
build) cmd_build ;;
test) cmd_test ;;
smoke) cmd_smoke ;;
gallery) cmd_gallery "${2:-}" ;;
lock) cmd_lock ;;
release:build) cmd_release_build "${2:-}" ;;
claims) claims "${2:-}" ;;
*) die "unknown subcommand ${1:-}; see the header of .mise/android.sh" ;;
esac
