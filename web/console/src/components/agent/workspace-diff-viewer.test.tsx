// @vitest-environment jsdom
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { WorkspaceDiffViewer } from "./workspace-diff-viewer"
import { parseWorkspaceReview } from "@/lib/workspace-diff"

afterEach(() => cleanup())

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
].join("\n")

describe("WorkspaceDiffViewer", () => {
  it("shows the existing PR, head and both bases for a reviewed merge", () => {
    const base = "1234567890abcdef1234567890abcdef12345678"
    const update = `Update PR #23 at ${"c".repeat(40)}, merging base ${base} (previous base ${"d".repeat(40)})`
    const raw = SAMPLE.replace("\n\nFile", `\n${update}\n\nFile`)
    const review = parseWorkspaceReview(raw)!
    expect(review.baseUpdate?.number).toBe(23)
    expect(parseWorkspaceReview(SAMPLE)?.baseUpdate).toBeUndefined()
    expect(
      parseWorkspaceReview(
        raw.replace(`merging base ${base}`, `merging base ${"e".repeat(40)}`)
      )
    ).toBeNull()
    render(<WorkspaceDiffViewer review={review} rawReview={raw} />)
    expect(screen.getByText(/Update PR #23/).textContent).toContain(
      "Update PR #23 at ccccccccc by merging main from ddddddddd to 123456789"
    )
  })

  it("shows metadata, PR Markdown preview/raw toggle, layout toggle, expand modal, and escapes HTML", () => {
    const parsed = parseWorkspaceReview(SAMPLE)!
    render(
      <WorkspaceDiffViewer
        review={parsed}
        rawReview={SAMPLE}
        title="Fix widget greeting"
        body={"**Bold summary**\n\n- item one"}
      />
    )

    expect(screen.getByText("https://github.com/acme/widgets.git")).toBeTruthy()
    expect(screen.getByText("Revision 2")).toBeTruthy()
    expect(screen.getByText("Checks verified")).toBeTruthy()
    expect(screen.getByText("1 file")).toBeTruthy()
    expect(screen.getAllByText("+1").length).toBeGreaterThanOrEqual(1)
    expect(screen.getAllByText("-1").length).toBeGreaterThanOrEqual(1)
    expect(screen.getByText("Fix widget greeting")).toBeTruthy()
    expect(screen.getByText("100644 → 100755")).toBeTruthy()

    // PR body renders Markdown preview by default and can switch to Raw.
    const strong = screen.getByText("Bold summary")
    expect(strong.tagName).toBe("STRONG")
    fireEvent.click(screen.getByRole("radio", { name: "Raw" }))
    expect(screen.getByText(/\*\*Bold summary\*\*/)).toBeTruthy()

    // Diff text keeps HTML tags strictly as text nodes with zero injected elements.
    const dangerousLine = screen.getByText(
      "<b>html</b><script>alert(1)</script>"
    )
    expect(dangerousLine.querySelector("script")).toBeNull()
    expect(dangerousLine.querySelector("b")).toBeNull()

    // Toggle Split view and Collapse all / Expand all.
    fireEvent.click(screen.getByRole("radio", { name: "Split" }))
    expect(screen.getByText("old line")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Collapse all" }))
    expect(screen.queryByText("old line")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Expand all" }))
    expect(screen.getByText("old line")).toBeTruthy()

    // Expand opens the wide dialog.
    fireEvent.click(screen.getByRole("button", { name: "Expand diff" }))
    const dialog = screen.getByRole("dialog")
    expect(within(dialog).getByText("Pull request diff")).toBeTruthy()
    expect(
      within(dialog).getByText("https://github.com/acme/widgets.git")
    ).toBeTruthy()
  })
})
