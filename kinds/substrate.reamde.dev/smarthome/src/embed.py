#!/usr/bin/env python3
"""Put the modules several bundles run into each of them.

A bundle's modules are its own: a function of the Hue bundle can import no
module of the SwitchBot bundle, nor one of this catalogue. So what the smart
home's providers do alike is kept once, and the manifest of each holds a copy.
This rewrites those copies and touches nothing else in a manifest.

    python3 kinds/substrate.reamde.dev/smarthome/src/embed.py          # rewrite
    python3 kinds/substrate.reamde.dev/smarthome/src/embed.py --check  # exit 1 if stale

Running it twice changes nothing, and TestSmartHomeModulesAreOneText holds the
copies. Remember each provider's package version when a module changes: a
changed declaration ships a changed version.
"""

import pathlib
import sys

SRC = pathlib.Path(__file__).resolve().parent
PROVIDERS = SRC.parents[2] / "providers.substrate.reamde.dev"
# Each module, and the bundles that hold it.
HELD = (
    (SRC / "homesync.py", ("aqara", "homekit", "hue", "huecloud", "matter", "switchbot", "unifi")),
    (SRC / "colors.py", ("hue", "huecloud", "matter")),
    (PROVIDERS / "hue" / "src" / "hue_api.py", ("hue", "huecloud")),
)
INDENT = "      "


def embedded(manifest, module):
    """The manifest with the block under `    <module>: |` replaced. The block
    runs to the next line indented less than it, or to the end of the file."""
    lines, head = manifest.split("\n"), "    %s: |" % module.name
    if lines.count(head) != 1:
        raise SystemExit("embed: expected one `%s` line, found %d" % (head.strip(), lines.count(head)))
    start = lines.index(head) + 1
    end = start
    while end < len(lines) and (not lines[end].strip() or lines[end].startswith(INDENT)):
        end += 1
    text = module.read_text(encoding="utf-8").strip("\n").split("\n")
    return "\n".join(lines[:start] + [(INDENT + line) if line else "" for line in text] + lines[end:])


def main(argv):
    stale = []
    for module, bundles in HELD:
        for name in bundles:
            manifest = PROVIDERS / name / "bundle.yaml"
            before = manifest.read_text(encoding="utf-8")
            after = embedded(before, module)
            if after != before:
                stale.append("%s in %s" % (module.name, name))
                if "--check" not in argv:
                    manifest.write_text(after, encoding="utf-8")
    if stale and "--check" in argv:
        print("embed: stale, run src/embed.py: " + ", ".join(stale))
        return 1
    print("embed: %s" % ("rewrote " + ", ".join(stale) if stale else "nothing to do"))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
