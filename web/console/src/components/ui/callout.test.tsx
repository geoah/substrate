// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { Callout } from "./callout"

afterEach(cleanup)

describe("Callout", () => {
  it("renders neutral default tone without alert role", () => {
    render(<Callout>Saved copy notice.</Callout>)
    const el = screen.getByText("Saved copy notice.")
    expect(el.getAttribute("data-slot")).toBe("callout")
    expect(el.getAttribute("data-tone")).toBe("neutral")
    expect(el.getAttribute("role")).toBeNull()
    expect(el.className).toContain("bg-panel")
  })

  it("sets role=alert automatically for bad tone unless overridden", () => {
    const { rerender } = render(<Callout tone="bad">Request failed.</Callout>)
    const alert = screen.getByRole("alert")
    expect(alert.getAttribute("data-tone")).toBe("bad")
    expect(alert.className).toContain("bg-bad-soft")
    expect(alert.className).toContain("text-destructive")

    rerender(
      <Callout tone="bad" role="note" data-slot="custom-problem">
        Problems summary
      </Callout>
    )
    expect(screen.queryByRole("alert")).toBeNull()
    const note = screen.getByText("Problems summary")
    expect(note.getAttribute("role")).toBe("note")
    expect(note.getAttribute("data-slot")).toBe("custom-problem")
  })

  it("supports warn, ok, accent tones and compact size", () => {
    render(
      <Callout tone="warn" size="compact" className="mt-2">
        Check key
      </Callout>
    )
    const el = screen.getByText("Check key")
    expect(el.getAttribute("data-tone")).toBe("warn")
    expect(el.className).toContain("bg-warn-soft")
    expect(el.className).toContain("rounded-md")
    expect(el.className).toContain("mt-2")
  })
})
