import { describe, expect, it } from "vitest"

import { lastUsedWords } from "./token-use"

describe("lastUsedWords", () => {
  const now = Date.parse("2026-08-12T12:00:00Z")
  const token = {
    id: "tok-1",
    label: "laptop",
    createdAt: "2026-05-01T12:00:00Z",
  }
  const from = "2026-08-01T12:00:00Z"
  it.each([
    [{ lastUsedAt: "2026-08-11T12:01:00Z" }, "In the last day"],
    [{ lastUsedAt: "2026-08-09T12:00:00Z" }, "3d ago"],
    [{ neverUsed: true, usesRecordedFrom: from }, "Never"],
    [{ usesRecordedFrom: from }, "Not since 2026-08-01"],
    // Recorded by a server whose clock is behind the one that made it.
    [{ usesRecordedFrom: "2026-04-01T12:00:00Z" }, "Not since 2026-04-01"],
    [{}, "Unknown"],
  ])("%j reads as %s", (use, words) => {
    expect(lastUsedWords({ ...token, ...use }, now).text).toBe(words)
  })
})
