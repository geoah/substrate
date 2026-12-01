#!/usr/bin/env python3
"""Embed this directory's sources into the package's manifests.

The function bodies and the agents' prompts are kept here as plain files, so
they can be read, run and replayed apart from the YAML. The manifests are what
ships: each function's `source: |` block and each agent's `prompt: |` block
holds a copy. This rewrites those blocks from the files and touches nothing
else in a manifest.

    python3 kinds/substrate.reamde.dev/today/src/embed.py          # rewrite
    python3 kinds/substrate.reamde.dev/today/src/embed.py --check  # exit 1 if stale

Running it twice changes nothing. An agent's prompt is its files joined by one
blank line. Remember the package version (today.yaml) when a body or a prompt
changes: a changed declaration ships a changed version.
"""

import pathlib
import sys

SRC = pathlib.Path(__file__).resolve().parent
PACKAGE = SRC.parent
INDENT = "    "

# manifest -> (the key whose block is rewritten, the files it is made of)
EMBEDS = {
    "gather.yaml": ("source", ["gather.py"]),
    "admit.yaml": ("source", ["admit.py"]),
    "evidence.yaml": ("source", ["evidence.py"]),
    "advise.yaml": ("source", ["advise.py"]),
    "preparer.yaml": ("prompt", ["preparer.prompt.txt"]),
    "checker.yaml": ("prompt", ["checker.prompt.txt"]),
    "urgentchecker.yaml": ("prompt", ["checker.urgent.prompt.txt"]),
}


def block(files):
    """The files as one YAML literal block: joined by a blank line, each line
    indented, nothing after a line's last character, one newline at the end."""
    text = "\n\n".join((SRC / name).read_text(encoding="utf-8").strip("\n") for name in files)
    lines = [(INDENT + line.rstrip()) if line.strip() else "" for line in text.split("\n")]
    return "\n".join(lines) + "\n"


def embedded(manifest, key, files):
    """The manifest with the block under `  <key>: |` replaced. The block runs
    to the next line indented less than it, or to the end of the file."""
    lines = manifest.split("\n")
    head = "  %s: |" % key
    starts = [i for i, line in enumerate(lines) if line == head]
    if len(starts) != 1:
        raise SystemExit("embed: expected one `%s` line, found %d" % (head.strip(), len(starts)))
    end = starts[0] + 1
    while end < len(lines) and (not lines[end].strip() or lines[end].startswith(INDENT)):
        end += 1
    rest = "\n".join(lines[end:])
    return "\n".join(lines[:starts[0] + 1]) + "\n" + block(files) + rest


def main(argv):
    check = "--check" in argv
    stale = []
    for name, (key, files) in sorted(EMBEDS.items()):
        path = PACKAGE / name
        before = path.read_text(encoding="utf-8")
        after = embedded(before, key, files)
        if after == before:
            continue
        stale.append(name)
        if not check:
            path.write_text(after, encoding="utf-8")
    if check and stale:
        print("embed: stale, run src/embed.py: " + ", ".join(stale))
        return 1
    print("embed: %s" % (("rewrote " + ", ".join(stale)) if stale else "nothing to do"))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
