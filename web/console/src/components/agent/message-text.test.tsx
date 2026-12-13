// @vitest-environment jsdom
/** A reply's links: a web page opens outside the console with no opener and
 * no referrer, a record link is the record, and no other target becomes an
 * address. */

import { cleanup, render, screen } from "@testing-library/react"
import type { ReactNode } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children: ReactNode }) => (
    <a data-record-ref="">{children}</a>
  ),
}))

import { MessageText } from "./message-text"

afterEach(cleanup)

describe("MessageText links", () => {
  it("opens a web link outside the console", () => {
    render(
      <MessageText text="See [BBC Weather](https://www.bbc.com/weather/2761369)." />
    )
    const link = screen.getByRole("link", {
      name: "BBC Weather (opens in a new tab)",
    })
    expect(link.getAttribute("href")).toBe(
      "https://www.bbc.com/weather/2761369"
    )
    expect(link.getAttribute("target")).toBe("_blank")
    expect(link.getAttribute("rel")).toContain("noopener")
    expect(link.getAttribute("rel")).toContain("noreferrer")
    // The reader sees it leaves the console before they click.
    expect(link.querySelector("[data-external-link-mark]")).not.toBeNull()
  })

  it("renders a record link as the record, not its markdown", () => {
    const { container } = render(
      <MessageText text="[Skittle Lane](substrate://mneme.rxtx.dev/coffee/bean/skittle) is saved" />
    )
    expect(container.querySelector("[data-record-ref]")).toBeTruthy()
    expect(container.textContent).not.toContain("substrate://")
    expect(container.textContent).not.toContain("](")
  })

  it("gives no other target an address", () => {
    const { container } = render(
      <MessageText text="[click](javascript:alert(1))" />
    )
    expect(container.querySelector("a")).toBeNull()
    expect(container.textContent).toBe("click (javascript:alert(1))")
  })

  it("shows a link to a missing record as its text alone", () => {
    const kind = "ada.example.com/tasks/task"
    const { container } = render(
      <MessageText
        text={`[Q4 budget](substrate://${kind}/q4) and [Ghost](substrate://${kind}/ghost)`}
        mentions={[
          { kind, id: "q4", text: "Q4 budget" },
          { kind, id: "ghost", text: "Ghost", missing: true },
        ]}
      />
    )
    expect(container.querySelectorAll("[data-record-ref]")).toHaveLength(1)
    expect(container.textContent).toContain("Ghost")
    expect(container.textContent).not.toContain("substrate://")
  })
})

describe("MessageText Markdown", () => {
  it("renders aligned tables with inline Markdown and pads short rows", () => {
    render(
      <MessageText
        text={[
          "| Name | Value | Source |",
          "| :--- | :---: | ---: |",
          "| **First** | `x|y` | [Source](https://example.com) |",
          "| Second \\| third |",
          "",
          "After the table.",
        ].join("\n")}
      />
    )

    expect(
      screen.getAllByRole("columnheader").map((cell) => cell.style.textAlign)
    ).toEqual(["start", "center", "end"])
    const cells = screen.getAllByRole("cell")
    expect(cells[0].querySelector("strong")?.textContent).toBe("First")
    expect(cells[1].querySelector("code")?.textContent).toBe("x|y")
    expect(cells[2].querySelector("a")?.getAttribute("href")).toBe(
      "https://example.com/"
    )
    expect(cells.slice(3).map((cell) => cell.textContent)).toEqual([
      "Second | third",
      "",
      "",
    ])
    expect(screen.getByText("After the table.").closest("table")).toBeNull()
  })

  it("draws a streaming header before its alignment row arrives", () => {
    const header = "| Name | Value |"
    const { rerender } = render(<MessageText text={header} streaming />)
    expect(screen.getAllByRole("columnheader")).toHaveLength(2)
    rerender(<MessageText text={`${header}\n| --- | -`} streaming />)
    expect(screen.getAllByRole("columnheader")).toHaveLength(2)
    rerender(
      <MessageText text={`${header}\n| --- | ---: |\n| This | 42`} streaming />
    )
    expect(screen.getByRole("cell", { name: "42" }).style.textAlign).toBe("end")
    rerender(<MessageText text={header} />)
    expect(screen.queryByRole("table")).toBeNull()
    expect(screen.getByText(header)).toBeTruthy()
  })

  it("renders nested blocks, task states, emphasis, and unfinished code", () => {
    const { container } = render(
      <MessageText
        text={[
          "Notes",
          "-----",
          "",
          "> 3. **Read *this*** and ~~skip this~~",
          ">    - [x] Done",
          ">    - [ ] Later",
          "",
          "***",
          "",
          "~~~html",
          "\t<img src=x>",
        ].join("\n")}
      />
    )

    expect(
      screen.getByRole("heading", { level: 2, name: "Notes" })
    ).toBeTruthy()
    expect(
      container.querySelector("blockquote ol")?.getAttribute("start")
    ).toBe("3")
    expect(container.querySelector("ol li ul")).toBeTruthy()
    expect(container.querySelector("strong em")?.textContent).toBe("this")
    expect(container.querySelector("del")?.textContent).toBe("skip this")
    expect(
      screen.getByRole("checkbox", { name: "Completed task", checked: true })
    ).toBeTruthy()
    expect(
      screen.getByRole("checkbox", { name: "Incomplete task", checked: false })
    ).toBeTruthy()
    expect(screen.getByRole("separator")).toBeTruthy()
    expect(container.querySelector("pre code")?.textContent).toBe(
      "\t<img src=x>"
    )
    expect(container.querySelector("img")).toBeNull()
  })
})
