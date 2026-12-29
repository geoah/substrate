import { describe, expect, it } from "vitest"
import { workLabel } from "./work-label"

describe("what the agent is doing", () => {
  const call = { callId: "c", toolCallId: "t", tool: "query" }

  it("is the line the server sent", () => {
    const line = {
      icon: "records",
      action: "Search tasks for “boiler”",
      doing: "Searching tasks for “boiler”",
      done: "Searched tasks for “boiler”",
    }
    expect(workLabel({ ...call, line })).toBe("Searching tasks for “boiler”")
  })

  it("names the tool of a server that sends no line", () => {
    expect(workLabel(call)).toBe("Searching your records")
    expect(workLabel({ ...call, tool: "show_map" })).toBe("Show map")
  })

  it("is the agent's own summary of several calls", () => {
    expect(workLabel({ callId: "c", summary: "Planning the trip" })).toBe(
      "Planning the trip"
    )
  })
})
