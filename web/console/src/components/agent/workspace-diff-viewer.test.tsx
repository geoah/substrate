// @vitest-environment jsdom
/** A proposed pull request: the card names the change, and a page of its own
 * holds all of it. That page has a place in the address, folds its files and
 * opens them again, and keeps the decision with it while there is one. */

import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { NuqsTestingAdapter, type UrlUpdateEvent } from "nuqs/adapters/testing"
import { afterEach, describe, expect, it, vi } from "vitest"

import { WorkspaceDiffViewer } from "./workspace-diff-viewer"
import { parseWorkspaceReview } from "@/lib/workspace-diff"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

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

function show(
  raw = SAMPLE,
  props: Partial<Parameters<typeof WorkspaceDiffViewer>[0]> = {},
  searchParams = "?thread=t1"
) {
  const updates: UrlUpdateEvent[] = []
  render(
    <NuqsTestingAdapter
      hasMemory
      searchParams={searchParams}
      onUrlUpdate={(event) => updates.push(event)}
    >
      <WorkspaceDiffViewer
        id="a1"
        review={parseWorkspaceReview(raw)!}
        rawReview={raw}
        {...props}
      />
    </NuqsTestingAdapter>
  )
  return updates
}

async function openPage() {
  fireEvent.click(screen.getByRole("button", { name: /the change$/ }))
  return within(await screen.findByRole("dialog"))
}

describe("WorkspaceDiffViewer", () => {
  it("shows the existing PR, head and both bases for a reviewed merge", async () => {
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
    show(raw)
    const page = await openPage()
    expect(page.getByText(/Update PR #23/).textContent).toContain(
      "Update PR #23 at ccccccccc by merging main from ddddddddd to 123456789"
    )
  })

  it("names the change, and shows all of it on a page of its own as plain text", async () => {
    show(SAMPLE, {
      title: "Fix widget greeting",
      body: "**Bold summary**\n\n- item one",
      account: "ada-github",
    })
    expect(screen.getByText("Fix widget greeting")).toBeTruthy()
    expect(screen.getByText("https://github.com/acme/widgets.git")).toBeTruthy()
    expect(screen.getByText("ada-github")).toBeTruthy()
    expect(screen.getByText("2 files")).toBeTruthy()
    expect(screen.getByText("+2")).toBeTruthy()
    expect(screen.getByText("-1")).toBeTruthy()
    expect(screen.getByText("Checks verified")).toBeTruthy()
    // The files wait on the page: in the card they would push what decides
    // off the screen.
    expect(screen.queryByText("src/hello.txt")).toBeNull()

    const page = await openPage()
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

  it("keeps a folded file in the list, and opens it again", async () => {
    show()
    const page = await openPage()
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

  it("opens a long change with its files folded", async () => {
    const added = Array.from({ length: 1501 }, (_, i) => `+ "line ${i}"`)
    show(
      SAMPLE.replace(
        '@@ -1,1 +1,2 @@\n  "kept"\n+ "another line"',
        ["@@ -1,1 +1,1502 @@", '  "kept"', ...added].join("\n")
      )
    )
    const page = await openPage()
    expect(page.queryByText("old line")).toBeNull()
    fireEvent.click(page.getByRole("button", { name: "src/hello.txt" }))
    expect(page.getByText("old line")).toBeTruthy()
  })

  it("opens as a step in the address that closing takes back", async () => {
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {})
    const updates = show()
    const page = await openPage()
    await waitFor(() => expect(updates).toHaveLength(1))
    expect(updates[0].searchParams.toString()).toBe("thread=t1&review=a1")
    expect(updates[0].options.history).toBe("push")
    fireEvent.click(page.getByRole("button", { name: "Close" }))
    expect(back).toHaveBeenCalledTimes(1)
    expect(updates).toHaveLength(1)
  })

  it("opens from a link, and then closing leaves no step to go back to", async () => {
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {})
    const updates = show(SAMPLE, {}, "?thread=t1&review=a1")
    const page = within(await screen.findByRole("dialog"))
    fireEvent.click(page.getByRole("button", { name: "Close" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(updates[0].searchParams.toString()).toBe("thread=t1")
    expect(updates[0].options.history).toBe("replace")
    expect(back).not.toHaveBeenCalled()

    cleanup()
    show(SAMPLE, {}, "?thread=t1&review=another")
    expect(screen.queryByRole("dialog")).toBeNull()
  })

  it("keeps the decision on the page while there is one", async () => {
    const back = vi.spyOn(window.history, "back").mockImplementation(() => {})
    const decided = vi.fn()
    show(SAMPLE, {
      decision: (close) => (
        <button
          type="button"
          onClick={() => {
            decided()
            close()
          }}
        >
          Approve
        </button>
      ),
    })
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Review the change" }))
    const page = within(
      await screen.findByRole("dialog", { name: "Review the change" })
    )
    fireEvent.click(page.getByRole("button", { name: "Approve" }))
    expect(decided).toHaveBeenCalledTimes(1)
    expect(back).toHaveBeenCalledTimes(1)

    cleanup()
    show()
    fireEvent.click(screen.getByRole("button", { name: "See the change" }))
    expect(
      await screen.findByRole("dialog", { name: "The change" })
    ).toBeTruthy()
  })
})
