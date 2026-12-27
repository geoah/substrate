import { expect, it } from "vitest"
import { describeQuery } from "./query"

it("distinguishes individual reads from searches without exposing their inputs", () => {
  const kind = "example.org/tasks/task"
  expect(describeQuery({ kind, id: "private" })).toBe("Read a task")
  expect(
    describeQuery(
      JSON.stringify({ filter: { kinds: [kind], search: "private" } })
    )
  ).toBe("Search tasks")
  expect(
    describeQuery({
      filter: { kinds: [kind], properties: { status: { eq: "open" } } },
    })
  ).toBe("Find open tasks")
  expect(
    describeQuery({
      filter: {
        kinds: ["untrusted phrase"],
        properties: { status: "private" },
      },
    })
  ).toBe("Find records")
  expect(describeQuery("{")).toBe("Look up records")
})
