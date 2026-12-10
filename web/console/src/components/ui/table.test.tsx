// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { TableFrame } from "./table"

afterEach(cleanup)

describe("TableFrame", () => {
  it("renders a scrollable bordered frame with rounded-surface", () => {
    render(
      <TableFrame>
        <table>
          <tbody>
            <tr>
              <td>Row</td>
            </tr>
          </tbody>
        </table>
      </TableFrame>
    )
    const frame = screen.getByText("Row").closest('[data-slot="table-frame"]')
    expect(frame).toBeTruthy()
    expect(frame?.className).toContain("overflow-x-auto")
    expect(frame?.className).toContain("rounded-surface")
    expect(frame?.className).toContain("border-border")
  })

  it("merges rounded overrides cleanly via tailwind-merge", () => {
    render(
      <TableFrame className="mb-4 rounded-md" data-testid="frame">
        Content
      </TableFrame>
    )
    const frame = screen.getByTestId("frame")
    expect(frame.className).toContain("mb-4")
    expect(frame.className).toContain("rounded-md")
    expect(frame.className).not.toContain("rounded-surface")
  })
})
