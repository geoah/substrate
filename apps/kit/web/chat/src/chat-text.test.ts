import { expect, test } from "vitest"

import { recordPathOf } from "./chat-text"

test("a record's path at the end of a sentence loses the full stops", () => {
  expect(recordPathOf("~/garden/plant/fern.")).toEqual({
    kind: "~/garden/plant",
    id: "fern",
  })
  expect(recordPathOf(" example.org/tasks/task/a.b_c... ")).toEqual({
    kind: "example.org/tasks/task",
    id: "a.b_c",
  })
  expect(recordPathOf("~/garden/plant/")).toBeUndefined()
  expect(recordPathOf("~/garden/plant/fern?")).toBeUndefined()
})
