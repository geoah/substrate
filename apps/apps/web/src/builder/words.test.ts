import { describe, expect, it } from "vitest"
import { toolWords } from "./words"

describe("a tool call in the build chat", () => {
  const line = {
    icon: "records",
    action: "Search recipes for “soup”",
    doing: "Searching recipes for “soup”",
    done: "Searched recipes for “soup”",
  }

  it("is the server's line, in the form of its state", () => {
    const call = { name: "query", arguments: '{"q":"soup"}', line }
    expect(toolWords(call, "doing")).toBe(line.doing)
    expect(toolWords(call, "done")).toBe(line.done)
    expect(toolWords(call, "action")).toBe(line.action)
  })

  it("is worded here for a server that sends no line", () => {
    expect(
      toolWords({ name: "query", arguments: '{"q":"soup"}' }, "done")
    ).toBe("Searched your records for “soup”")
  })

  it("calls the app's draft the program, whatever the server's line says", () => {
    const draft = (args: object) => ({
      name: "edit",
      callable:
        "substrate.reamde.dev/core/function/substrate.reamde.dev/core/edit",
      arguments: JSON.stringify({ kind: "~/apps/draft", id: "a1", ...args }),
      line,
    })
    expect(toolWords(draft({ op: "view" }), "doing")).toBe(
      "Reading the program"
    )
    const change = draft({ op: "replace", edits: [{}, {}] })
    expect(toolWords(change, "doing")).toBe("Changing the program: 2 edits")
    expect(toolWords(change, "action")).toBe("Change the program: 2 edits")
  })
})
