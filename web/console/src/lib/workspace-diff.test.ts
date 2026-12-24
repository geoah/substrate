import { describe, expect, it } from "vitest"

import {
  extractPullRequestLink,
  parsePublishedPullRequest,
  parseWorkspaceReview,
  unquoteGoString,
} from "./workspace-diff"

describe("unquoteGoString", () => {
  it("decodes Go %q escapes into plain text", () => {
    expect(
      unquoteGoString(String.raw`"a \"quote\" \\ \n\t\r\x41\u003c\U0001f680"`)
    ).toBe('a "quote" \\ \n\t\rA<\u{1f680}')
    expect(unquoteGoString(String.raw`"\a\b\f\v\'"`)).toBe("\x07\b\f\v'")
  })

  it("rejects malformed or non-double-quoted strings", () => {
    expect(unquoteGoString("'single'")).toBeNull()
    expect(unquoteGoString('"unterminated')).toBeNull()
    expect(unquoteGoString(String.raw`"\xZZ"`)).toBeNull()
    expect(unquoteGoString(String.raw`"\U00200000"`)).toBeNull()
  })
})

describe("parseWorkspaceReview", () => {
  const sampleReview = [
    "Repository acme/widgets",
    "Base main at 0123456789abcdef0123456789abcdef01234567",
    "Branch substrate/deadbeefdeadbeef",
    "Revision 4",
    "Verified true",
    "Check output SHA-256 " + "a".repeat(64),
    "",
    'File "src/app.ts" (100644 to 100644)',
    "@@ -1,3 +1,4 @@",
    '  "import { ok } from \\"./ok\\""',
    '- "export const v = 1"',
    '+ "export const v = 2"',
    '+ "export const unsafe = \\"<script>alert(1)</script>\\""',
    '  ""',
    "@@ -10,2 +11,2 @@",
    '  "footer()"',
    '+ "// end"',
    "",
    'File "scripts/run.sh" (absent to 100755)',
    "@@ -0,0 +1,2 @@",
    '+ "#!/bin/sh"',
    '+ "echo ok"',
    "",
    'File "old/legacy.txt" (100644 to absent)',
    "@@ -1,1 +0,0 @@",
    '- "remove me"',
  ].join("\n")

  it("parses header metadata, file statuses, mode transitions, and line numbers", () => {
    const parsed = parseWorkspaceReview(sampleReview)
    expect(parsed).not.toBeNull()
    expect(parsed).toMatchObject({
      repository: "acme/widgets",
      base: "main",
      baseSha: "0123456789abcdef0123456789abcdef01234567",
      branch: "substrate/deadbeefdeadbeef",
      revision: 4,
      verified: true,
      outputDigest: "a".repeat(64),
      totalAdditions: 5,
      totalDeletions: 2,
    })
    expect(parsed?.files).toHaveLength(3)

    const [mod, add, del] = parsed!.files
    expect(mod.path).toBe("src/app.ts")
    expect(mod.status).toBe("modified")
    expect(mod.additions).toBe(3)
    expect(mod.deletions).toBe(1)
    expect(mod.hunks).toHaveLength(2)
    expect(
      mod.hunks[0].lines.map((l) => [l.kind, l.oldLine, l.newLine])
    ).toEqual([
      ["context", 1, 1],
      ["del", 2, null],
      ["add", null, 2],
      ["add", null, 3],
      ["context", 3, 4],
    ])
    expect(mod.hunks[0].lines[3].text).toBe(
      'export const unsafe = "<script>alert(1)</script>"'
    )

    expect(add).toMatchObject({
      path: "scripts/run.sh",
      status: "added",
      oldMode: "absent",
      newMode: "100755",
      additions: 2,
      deletions: 0,
    })
    expect(del).toMatchObject({
      path: "old/legacy.txt",
      status: "deleted",
      oldMode: "100644",
      newMode: "absent",
      additions: 0,
      deletions: 1,
    })
  })

  it("does not count the empty line after a file's last line end", () => {
    const review = (file: string, lines: string[]) =>
      parseWorkspaceReview(
        [
          "Repository acme/widgets",
          "Base main at 0123456789abcdef0123456789abcdef01234567",
          "Branch substrate/deadbeefdeadbeef",
          `File "a.txt" (${file})`,
          "@@ -1,2 +1,2 @@",
          ...lines,
        ].join("\n")
      )
    expect(
      review("absent to 100644", ['+ "one"', '+ ""'])?.totalAdditions
    ).toBe(1)
    expect(
      review("100644 to absent", ['- "one"', '- ""'])?.totalDeletions
    ).toBe(1)
    expect(
      review("absent to 100644", ['+ "one"', '+ ""', '+ ""'])?.totalAdditions
    ).toBe(2)
  })

  it("returns null on malformed or non-review text", () => {
    expect(parseWorkspaceReview("")).toBeNull()
    expect(parseWorkspaceReview("plain unparsed diff\n+ added\n")).toBeNull()
    expect(
      parseWorkspaceReview(
        "Repository acme/widgets\nBase main at abc\nBranch substrate/t\n"
      )
    ).toBeNull()
  })
})

describe("parsePublishedPullRequest & extractPullRequestLink", () => {
  it("extracts https PR links from flat, answer-wrapped, and stringified JSON", () => {
    expect(
      parsePublishedPullRequest(
        JSON.stringify({
          number: 42,
          url: "https://github.com/acme/widgets/pull/42",
          branch: "substrate/t1",
        })
      )
    ).toEqual({
      number: 42,
      url: "https://github.com/acme/widgets/pull/42",
      branch: "substrate/t1",
    })

    const nested = JSON.stringify({
      output: JSON.stringify({
        answer: {
          prNumber: 77,
          prUrl: "https://github.com/acme/widgets/pull/77",
        },
      }),
    })
    expect(parsePublishedPullRequest(nested)).toEqual({
      number: 77,
      url: "https://github.com/acme/widgets/pull/77",
    })
  })

  it("rejects unsafe schemes and falls back cleanly on free-form text", () => {
    expect(
      parsePublishedPullRequest(
        JSON.stringify({ number: 1, url: "javascript:alert(1)" })
      )
    ).toBeNull()
    expect(
      parsePublishedPullRequest(
        JSON.stringify({ number: 1, url: "http://github.com/acme/repo/pull/1" })
      )
    ).toBeNull()
    expect(
      extractPullRequestLink(
        "Opened https://github.com/acme/widgets/pull/91 cleanly"
      )
    ).toEqual({
      number: 91,
      url: "https://github.com/acme/widgets/pull/91",
    })
    expect(extractPullRequestLink("http://insecure.test/pull/9")).toBeNull()
  })
})
