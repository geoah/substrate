// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { Button } from "./button"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe("Button", () => {
  it("renders a native button by default", () => {
    render(<Button>Save</Button>)
    const button = screen.getByRole("button", { name: "Save" })
    expect(button.tagName).toBe("BUTTON")
  })

  it("defaults nativeButton to false when rendering a non-button element so Base UI does not warn", () => {
    const errors = vi.spyOn(console, "error").mockImplementation(() => {})
    render(<Button render={<a href="/x">Go</a>} />)
    const link = screen.getByRole("button", { name: "Go" })
    expect(link.tagName).toBe("A")
    expect(link.getAttribute("href")).toBe("/x")
    expect(errors).not.toHaveBeenCalled()
  })
})
