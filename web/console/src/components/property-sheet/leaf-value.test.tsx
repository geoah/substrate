// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { LeafValue } from "@/components/property-sheet/leaf-value"
import type { PropSpec } from "@/lib/record-schema"

afterEach(cleanup)

const URL_SPEC: PropSpec = {
  name: "website",
  label: "Website",
  kind: "url",
  required: false,
  repeated: false,
  keyed: false,
  managed: false,
}

describe("LeafValue url rendering", () => {
  it("renders https and mailto URLs as clickable external links", () => {
    for (const valid of ["https://example.com", "mailto:ada@example.com"]) {
      const { container, unmount } = render(
        <LeafValue spec={URL_SPEC} value={valid} />
      )
      const anchor = container.querySelector("a")
      expect(anchor, valid).not.toBeNull()
      expect(anchor?.getAttribute("href")).toBe(valid)
      expect(anchor?.getAttribute("target")).toBe("_blank")
      unmount()
    }
  })

  it("renders dangerous or relative URLs as inert plain text", () => {
    for (const unsafe of [
      "data:text/html,<svg onload=alert(1)>",
      "javascript:alert(1)",
      "file:///etc/passwd",
      "/relative",
    ]) {
      const { container, unmount } = render(
        <LeafValue spec={URL_SPEC} value={unsafe} />
      )
      expect(container.querySelector("a"), unsafe).toBeNull()
      expect(container.textContent).toBe(unsafe)
      unmount()
    }
  })
})
