// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { ExternalLink } from "@/components/external-link"
import { safeExternalHref } from "@/lib/safe-url"

afterEach(cleanup)

describe("safeExternalHref", () => {
  it("accepts https, http, and mailto URLs", () => {
    expect(safeExternalHref("https://example.com/path?a=1")).toBe(
      "https://example.com/path?a=1"
    )
    expect(safeExternalHref("  http://localhost:8080/healthz  ")).toBe(
      "http://localhost:8080/healthz"
    )
    expect(safeExternalHref("mailto:ada@example.com")).toBe(
      "mailto:ada@example.com"
    )
  })

  it("handles relative paths only when allowRelative is set", () => {
    expect(safeExternalHref("/providers/a/b")).toBeNull()
    expect(safeExternalHref("/providers/a/b", { allowRelative: true })).toBe(
      "/providers/a/b"
    )
    expect(
      safeExternalHref("//evil.example/path", { allowRelative: true })
    ).toBeNull()
    expect(
      safeExternalHref("/\\evil.example/path", { allowRelative: true })
    ).toBeNull()
  })

  it("rejects dangerous, empty, and unknown schemes", () => {
    for (const bad of [
      "",
      "   ",
      "javascript:alert(1)",
      "JavaScript:alert(1)",
      "java\tscript:alert(1)",
      "da\nta:text/html,<script>alert(1)</script>",
      "data:text/html,<script>alert(1)</script>",
      "blob:https://example.com/123",
      "file:///etc/passwd",
      "vbscript:msgbox(1)",
      "custom://app/open",
      "mailto:",
      "mailto:   ",
      "https://",
    ]) {
      expect(safeExternalHref(bad), bad).toBeNull()
    }
  })
})

describe("ExternalLink", () => {
  it("renders a safe link as an external anchor", () => {
    render(<ExternalLink href="https://example.com">Open</ExternalLink>)
    const link = screen.getByRole("link", {
      name: "Open (opens in a new tab)",
    })
    expect(link.getAttribute("href")).toBe("https://example.com")
    expect(link.getAttribute("target")).toBe("_blank")
    expect(link.getAttribute("rel")).toBe("noopener noreferrer")
    expect(link.querySelector("[data-external-link-mark]")).not.toBeNull()
  })

  it("renders relative paths when allowRelative is passed", () => {
    render(
      <ExternalLink href="/providers/substrate.reamde.dev/google" allowRelative>
        Open its page
      </ExternalLink>
    )
    const link = screen.getByRole("link", {
      name: "Open its page (opens in a new tab)",
    })
    expect(link.getAttribute("href")).toBe(
      "/providers/substrate.reamde.dev/google"
    )
  })

  it("renders unsafe URLs as inert plain text with no anchor or icon", () => {
    for (const bad of [
      "javascript:alert(1)",
      "java\tscript:alert(1)",
      "data:text/html,<script>alert(1)</script>",
      "blob:https://example.com/1",
      "file:///etc/passwd",
      "vbscript:x",
      "custom://x",
      "mailto:",
      "/relative",
    ]) {
      const { container, unmount } = render(
        <ExternalLink href={bad}>{bad}</ExternalLink>
      )
      expect(container.querySelector("a"), bad).toBeNull()
      expect(
        container.querySelector("[data-external-link-mark]"),
        bad
      ).toBeNull()
      expect(container.querySelector("[data-unsafe-href]"), bad).not.toBeNull()
      expect(container.textContent).toBe(bad)
      unmount()
    }
  })
})
