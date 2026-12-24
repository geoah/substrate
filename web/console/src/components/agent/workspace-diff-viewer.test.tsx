// @vitest-environment jsdom
/** A proposed pull request: the card names the change, and a page of its own
 * holds all of it. That page folds its files and opens them again, and keeps
 * what decides on the change with it while there is something to decide. */

import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { WorkspaceChange, WorkspaceChangePage } from "./workspace-diff-viewer"
import { parseWorkspaceReview, proposedChange } from "@/lib/workspace-diff"

afterEach(cleanup)

const SAMPLE = [
  "Repository acme/widgets",
  "Base main at 1234567890abcdef1234567890abcdef12345678",
  "Branch substrate/task123",
  "Revision 2",
  "Verified true",
  "Check output SHA-256 " + "b".repeat(64),
  "",
  'File "src/hello.txt" (100644 to 100755)',
  "@@ -1,2 +1,2 @@",
  '- "old line"',
  '+ "<b>html</b><script>alert(1)</script>"',
  '  "context"',
  "",
  'File "src/second.txt" (100644 to 100644)',
  "@@ -1,1 +1,2 @@",
  '  "kept"',
  '+ "another line"',
].join("\n")

const change = (review = SAMPLE, more: Record<string, unknown> = {}) =>
  proposedChange({ review, ...more })!

function openPage(
  shown = change(),
  props: Partial<Parameters<typeof WorkspaceChangePage>[0]> = {}
) {
  render(
    <WorkspaceChangePage change={shown} open onClose={() => {}} {...props} />
  )
  return within(screen.getByRole("dialog"))
}

describe("a proposed change", () => {
  it("says on the card which open PR it updates, and on the page its head and both bases", () => {
    const base = "1234567890abcdef1234567890abcdef12345678"
    const update = `Update PR #23 at ${"c".repeat(40)}, merging base ${base} (previous base ${"d".repeat(40)})`
    const raw = SAMPLE.replace("\n\nFile", `\n${update}\n\nFile`)
    expect(parseWorkspaceReview(raw)!.baseUpdate?.number).toBe(23)
    expect(parseWorkspaceReview(SAMPLE)?.baseUpdate).toBeUndefined()
    expect(
      parseWorkspaceReview(
        raw.replace(`merging base ${base}`, `merging base ${"e".repeat(40)}`)
      )
    ).toBeNull()
    const { container, unmount } = render(
      <WorkspaceChange change={change(raw)} decided={false} onOpen={() => {}} />
    )
    expect(container.textContent).toContain(
      "Updates PR #23 and merges the newer main into it"
    )
    expect(container.textContent).not.toContain("title and description")
    unmount()
    expect(
      openPage(change(raw)).getByText(/Update PR #23/).textContent
    ).toContain(
      "Update PR #23 at ccccccccc by merging main from ddddddddd to 123456789"
    )
    cleanup()

    const both = change(raw, { retitle: true })
    const card = render(
      <WorkspaceChange change={both} decided={false} onOpen={() => {}} />
    )
    expect(card.container.textContent).toContain(
      "Updates PR #23 and merges the newer main into it, and changes its title and description"
    )
    card.unmount()
    expect(
      openPage(both).getByText(
        "Adds a commit to PR #23 and changes its title and description."
      )
    ).toBeTruthy()
  })

  it.each([
    [
      false,
      false,
      "Adds a commit to PR #7, which keeps its title and description.",
    ],
    [
      false,
      true,
      "Adds a commit to PR #7 and changes its title and description.",
    ],
    [
      true,
      false,
      "PR #7 has these files already and keeps its title and description, so nothing changes.",
    ],
    [
      true,
      true,
      "Changes the title and description of PR #7, which has these files already.",
    ],
  ])(
    "says on the page what the pull request gets (has the revision: %s, new words: %s)",
    (published, retitle, words) => {
      const shown = { ...change(SAMPLE, { retitle }), updates: 7, published }
      expect(openPage(shown).getByText(words)).toBeTruthy()
    }
  )

  it("names the change on the card, and leaves its files to the page", () => {
    const onOpen = vi.fn()
    const shown = change(SAMPLE, {
      title: "Fix widget greeting",
      githubAccount: `ada-github (${"a1".repeat(32)})`,
    })
    const { rerender } = render(
      <WorkspaceChange change={shown} decided={false} onOpen={onOpen} />
    )
    for (const words of [
      "Fix widget greeting",
      "https://github.com/acme/widgets.git",
      "ada-github",
      "2 files",
      "+2",
      "-1",
      "Checks verified",
    ])
      expect(screen.getByText(words)).toBeTruthy()
    expect(screen.queryByText(/Updates PR/)).toBeNull()
    // In the card they would push what decides off the screen.
    expect(screen.queryByText("src/hello.txt")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Review the change" }))
    expect(onOpen).toHaveBeenCalledTimes(1)

    rerender(<WorkspaceChange change={shown} decided onOpen={onOpen} />)
    expect(screen.getByRole("button", { name: "See the change" })).toBeTruthy()
  })

  it.each([
    ["true", "b".repeat(64), "Checks verified"],
    ["false", "b".repeat(64), "Check failed"],
    ["false", "", "Not checked"],
  ])(
    "says on the card and on the page what the check came to (verified %s, output %s)",
    (verified, output, words) => {
      const shown = change(
        SAMPLE.replace("Verified true", `Verified ${verified}`).replace(
          "b".repeat(64),
          output
        )
      )
      const check = /^(Checks verified|Check failed|Not checked)$/
      render(
        <WorkspaceChange change={shown} decided={false} onOpen={() => {}} />
      )
      expect(screen.getByText(check).textContent).toBe(words)
      cleanup()
      expect(openPage(shown).getByText(check).textContent).toBe(words)
    }
  )

  it("shows all of it on the page as plain text", () => {
    const page = openPage(
      change(SAMPLE, {
        title: "Fix widget greeting",
        body: "**Bold summary**\n\n- item one",
      })
    )
    expect(page.getByText("Fix widget greeting")).toBeTruthy()
    expect(page.getByText("https://github.com/acme/widgets.git")).toBeTruthy()
    expect(page.getByText("Revision 2")).toBeTruthy()
    expect(page.getByText("100644 → 100755")).toBeTruthy()

    const strong = page.getByText("Bold summary")
    expect(strong.tagName).toBe("STRONG")
    fireEvent.click(page.getByRole("radio", { name: "Raw" }))
    expect(page.getByText(/\*\*Bold summary\*\*/)).toBeTruthy()

    const dangerousLine = page.getByText("<b>html</b><script>alert(1)</script>")
    expect(dangerousLine.querySelector("script")).toBeNull()
    expect(dangerousLine.querySelector("b")).toBeNull()

    fireEvent.click(page.getByRole("radio", { name: "Split" }))
    expect(page.getByText("old line")).toBeTruthy()
  })

  it("keeps a folded file in the list, and opens it again", () => {
    const page = openPage()
    const file = page.getByRole("button", { name: "src/hello.txt" })
    expect(file.getAttribute("aria-expanded")).toBe("true")
    fireEvent.click(file)
    expect(file.getAttribute("aria-expanded")).toBe("false")
    expect(page.queryByText("old line")).toBeNull()
    expect(page.getByText("another line")).toBeTruthy()
    // Never squeezed to nothing by the files around it.
    expect(file.closest(".shrink-0")).toBeTruthy()
    fireEvent.click(file)
    expect(page.getByText("old line")).toBeTruthy()

    fireEvent.click(page.getByRole("button", { name: "Collapse all" }))
    for (const path of ["src/hello.txt", "src/second.txt"])
      expect(
        page.getByRole("button", { name: path }).getAttribute("aria-expanded")
      ).toBe("false")
    fireEvent.click(page.getByRole("button", { name: "src/second.txt" }))
    expect(page.getByText("another line")).toBeTruthy()
    fireEvent.click(page.getByRole("button", { name: "Expand all" }))
    expect(page.getByText("old line")).toBeTruthy()
  })

  it("opens a long change with its files folded", () => {
    const added = Array.from({ length: 1501 }, (_, i) => `+ "line ${i}"`)
    const page = openPage(
      change(
        SAMPLE.replace(
          '@@ -1,1 +1,2 @@\n  "kept"\n+ "another line"',
          ["@@ -1,1 +1,1502 @@", '  "kept"', ...added].join("\n")
        )
      )
    )
    expect(page.queryByText("old line")).toBeNull()
    fireEvent.click(page.getByRole("button", { name: "src/hello.txt" }))
    expect(page.getByText("old line")).toBeTruthy()
  })

  it("keeps what decides on the page while there is something to decide", () => {
    const onClose = vi.fn()
    const page = openPage(change(), {
      onClose,
      children: <button type="button">Approve</button>,
    })
    expect(page.getByText("Review the change")).toBeTruthy()
    // Beside the part that scrolls, never in it.
    const approve = page.getByRole("button", { name: "Approve" })
    expect(approve.closest(".overflow-y-auto")).toBeNull()
    fireEvent.click(page.getByRole("button", { name: "Close" }))
    expect(onClose).toHaveBeenCalledTimes(1)

    cleanup()
    expect(
      openPage(change(), { children: false }).getByText("The change")
    ).toBeTruthy()
  })
})

describe("proposedChange", () => {
  it("leaves out empty words, and the digest that pins the account", () => {
    const digest = "0f".repeat(32)
    expect(
      change(SAMPLE, {
        title: "",
        body: 3,
        githubAccount: `ada-github (${digest})`,
      })
    ).toMatchObject({
      rawReview: SAMPLE,
      title: undefined,
      body: undefined,
      account: "ada-github",
    })
    expect(change(SAMPLE, { githubAccount: "ada-github" }).account).toBe(
      "ada-github"
    )
    expect(change().account).toBeUndefined()
  })

  it.each([
    ["no review", {}],
    ["a review of another shape", { review: "Base main at 123" }],
    ["a review that is no text", { review: { files: [] } }],
  ])("is nothing for %s", (_, args) => {
    expect(proposedChange(args)).toBeNull()
  })
})
