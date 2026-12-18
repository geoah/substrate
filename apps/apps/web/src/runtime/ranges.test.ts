import { describe, expect, it } from "vitest"
import { ToolRefusal } from "./declarations"
import type { KindDeclaration } from "./declarations"
import { previousRange, rangeCondition, rangeFor, resolveRange } from "./ranges"

// Sunday, 22 November 2026, on the viewer's own clock.
const today = new Date(2026, 10, 22, 15, 30)

const kind = {
  kind: "~/scratch/book",
  properties: {
    finished: { type: "date" },
    startedAt: { type: "datetime" },
    pages: { type: "int" },
  },
} as unknown as KindDeclaration

describe("a dashboard filter's range", () => {
  it("uses local calendar boundaries for yesterday and this quarter", () => {
    expect(resolveRange("yesterday", new Date(2026, 0, 1))).toEqual({
      from: "2025-12-31",
      to: "2025-12-31",
    })
    expect(resolveRange("qtd", today)).toEqual({
      from: "2026-10-01",
      to: "2026-11-22",
    })
    expect(rangeFor("qtd", "previous", new Date(2026, 3, 1))).toEqual({
      from: "2026-03-31",
      to: "2026-03-31",
    })
  })

  it("counts a preset back from today, today included", () => {
    expect(resolveRange("7d", today)).toEqual({
      from: "2026-11-16",
      to: "2026-11-22",
    })
    expect(resolveRange("30d", today)).toEqual({
      from: "2026-10-24",
      to: "2026-11-22",
    })
    expect(resolveRange("2w", today)).toEqual({
      from: "2026-11-09",
      to: "2026-11-22",
    })
    expect(resolveRange("12m", today)).toEqual({
      from: "2025-11-23",
      to: "2026-11-22",
    })
    expect(resolveRange("1y", today)).toEqual({
      from: "2025-11-23",
      to: "2026-11-22",
    })
    expect(resolveRange("ytd", today)).toEqual({
      from: "2026-01-01",
      to: "2026-11-22",
    })
    expect(resolveRange("mtd", today)).toEqual({
      from: "2026-11-01",
      to: "2026-11-22",
    })
    expect(resolveRange("today", today)).toEqual({
      from: "2026-11-22",
      to: "2026-11-22",
    })
  })

  it("keeps a month's step within the month it lands in", () => {
    expect(resolveRange("1m", new Date(2026, 2, 31))).toEqual({
      from: "2026-03-01",
      to: "2026-03-31",
    })
  })

  it("takes two days, in either order", () => {
    expect(resolveRange("2026-10-01..2026-10-31", today)).toEqual({
      from: "2026-10-01",
      to: "2026-10-31",
    })
    expect(resolveRange("2026-10-31..2026-10-01", today)).toEqual({
      from: "2026-10-01",
      to: "2026-10-31",
    })
  })

  it("is no range for all, and for a filter nobody set", () => {
    for (const none of ["all", "ALL", "", null, undefined])
      expect(resolveRange(none, today)).toBeNull()
  })

  it("refuses anything else, saying what it takes", () => {
    for (const bad of ["last month", "0d", "2026-10-01", "30", 30, {}])
      expect(() => resolveRange(bad, today)).toThrow(ToolRefusal)
    expect(() => resolveRange("soon", today)).toThrow(/"7d", "30d", "12m"/)
  })

  it("has a period before it of the same number of days", () => {
    expect(previousRange({ from: "2026-10-24", to: "2026-11-22" })).toEqual({
      from: "2026-09-24",
      to: "2026-10-23",
    })
    expect(previousRange({ from: "2026-11-22", to: "2026-11-22" })).toEqual({
      from: "2026-11-21",
      to: "2026-11-21",
    })
    expect(rangeFor("7d", "previous", today)).toEqual({
      from: "2026-11-09",
      to: "2026-11-15",
    })
    expect(rangeFor("7d", "current", today)).toEqual(resolveRange("7d", today))
    expect(rangeFor("7d", "", today)).toEqual(resolveRange("7d", today))
    expect(rangeFor("all", "previous", today)).toBe("empty")
    expect(() => rangeFor("7d", "next", today)).toThrow(ToolRefusal)
  })
})

describe("a range as a filter condition", () => {
  const days = { from: "2026-10-24", to: "2026-11-22" }

  it("is whole days on a date property", () => {
    expect(rangeCondition("finished", days, kind)).toEqual({
      name: "finished",
      condition: { gte: "2026-10-24", lte: "2026-11-22" },
    })
  })

  it("is instants on a datetime, from the first midnight to the one after the last", () => {
    const dated = rangeCondition("startedAt", days, kind)
    if (!("condition" in dated)) throw new Error("no condition")
    expect(dated.condition.gte).toMatch(/^2026-10-24T00:00:00[+-]\d{2}:\d{2}$/)
    expect(dated.condition.lt).toMatch(/^2026-11-23T00:00:00[+-]\d{2}:\d{2}$/)
    expect(new Date(dated.condition.gte ?? "").getTime()).toBe(
      new Date(2026, 9, 24).getTime()
    )
  })

  it("needs the property that dates a record, and one that is a date", () => {
    expect(() => rangeCondition(undefined, days, kind)).toThrow(/needs date/)
    expect(() => rangeCondition("pages", days, kind)).toThrow(/pages is int/)
    expect(rangeCondition("dueDate", days, kind)).toEqual({
      unknown: "dueDate",
    })
  })
})
