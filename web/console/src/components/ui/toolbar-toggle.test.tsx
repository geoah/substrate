// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { ToolbarToggle } from "./toolbar-toggle"

afterEach(cleanup)

describe("ToolbarToggle", () => {
  it("defaults type to button and reflects active in aria-pressed", () => {
    const { rerender } = render(
      <ToolbarToggle active={false}>Group</ToolbarToggle>
    )
    const btn = screen.getByRole("button", { name: "Group" })
    expect(btn.getAttribute("type")).toBe("button")
    expect(btn.getAttribute("data-slot")).toBe("toolbar-toggle")
    expect(btn.getAttribute("aria-pressed")).toBe("false")

    rerender(<ToolbarToggle active>Group</ToolbarToggle>)
    expect(btn.getAttribute("aria-pressed")).toBe("true")
  })

  it("merges custom classes and fires click handler", () => {
    const onClick = vi.fn()
    render(
      <ToolbarToggle active className="ml-2" onClick={onClick}>
        Timeline
      </ToolbarToggle>
    )
    const btn = screen.getByRole("button", { name: "Timeline" })
    expect(btn.className).toContain("ml-2")
    fireEvent.click(btn)
    expect(onClick).toHaveBeenCalledTimes(1)
  })
})
