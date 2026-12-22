/** The table datetime voice: local timezone, `Aug 6, 01:10`, year only when
 * it differs. Expected values are built from Date's own local parts so the
 * tests hold in any timezone. */

import { describe, expect, it } from "vitest"

import {
  cellValue,
  cleanTitle,
  recordTitle,
  referenceCell,
  referenceID,
  referenceObjects,
  feedStamp,
  scalarText,
  shortDate,
  tableDateTime,
  timeAhead,
} from "./format"
import { SHIPPED_UNITS } from "@/lib/unit-graph.test-fixtures"

const pad = (n: number) => String(n).padStart(2, "0")
const MONTHS = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
]

describe("feedStamp", () => {
  // Local noon, so neighbours stay on their local day in any timezone.
  const at = (day: number, h = 12, m = 0, sec = 0) =>
    new Date(2026, 8, day, h, m, sec).toISOString()
  const now = Date.parse(at(27, 18))

  it("dates the first row of each day and clocks the rest", () => {
    expect(feedStamp(at(27, 12, 4, 9), undefined, now)).toBe("Today, 12:04:09")
    expect(feedStamp(at(27, 11, 0, 1), at(27, 12, 4, 9), now)).toBe("11:00:01")
    expect(feedStamp(at(26, 23, 59, 0), at(27, 0, 1), now)).toBe(
      "Yesterday, 23:59:00"
    )
    expect(feedStamp(at(25, 9, 30, 0), at(26, 8), now)).toBe("Sep 25, 09:30:00")
  })

  it("adds the year once it differs from now's", () => {
    const old = new Date(2025, 2, 4, 9, 5, 0).toISOString()
    expect(feedStamp(old, undefined, now)).toBe("Mar 4 2025, 09:05:00")
  })
})

describe("tableDateTime", () => {
  it("renders the LOCAL month-day and time", () => {
    const iso = "2026-08-06T01:10:00Z"
    const d = new Date(iso)
    const now = Date.parse("2026-08-20T12:00:00Z")
    expect(tableDateTime(iso, now)).toBe(
      `${MONTHS[d.getMonth()]} ${d.getDate()}, ${pad(d.getHours())}:${pad(d.getMinutes())}`
    )
  })

  it("adds the year once it differs from now's", () => {
    const iso = "2025-03-04T09:05:00Z"
    const d = new Date(iso)
    const now = Date.parse("2026-08-20T12:00:00Z")
    expect(tableDateTime(iso, now)).toBe(
      `${MONTHS[d.getMonth()]} ${d.getDate()} ${d.getFullYear()}, ${pad(d.getHours())}:${pad(d.getMinutes())}`
    )
  })

  it("passes garbage through untouched", () => {
    expect(tableDateTime("not a date")).toBe("not a date")
  })
})

describe("timeAhead", () => {
  it("names the day only when it is another one", () => {
    const at = (day: number, h: number, m = 0) =>
      new Date(2026, 11, day, h, m).getTime()
    const now = at(31, 22, 30)
    expect(timeAhead(at(31, 23), now)).toBe("23:00")
    expect(timeAhead(at(32, 0), now)).toBe("00:00 tomorrow")
    expect(timeAhead(at(32, 22, 45), now)).toBe("22:45 tomorrow")
    expect(timeAhead(at(33, 1), now)).toBe("01:00 on Jan 2")
  })
})

describe("shortDate", () => {
  it("names the LOCAL calendar day, not the UTC one", () => {
    const iso = "2026-08-06T23:59:00Z"
    const d = new Date(iso)
    expect(shortDate(iso)).toBe(
      `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
    )
  })
})

describe("referenceID / referenceCell", () => {
  it("names the record, not the kind the column already says", () => {
    // The served shape: the path under `ref`, whether or not the declaration
    // hangs link properties off it.
    expect(
      referenceID({ ref: "substrate.reamde.dev/llm/provider/claude" })
    ).toBe("claude")
    expect(referenceID({ ref: "tasks.example.com/tasks/task/abc123" })).toBe(
      "abc123"
    )
    expect(
      referenceID({ ref: "tasks.example.com/tasks/task/p1", round: 2 })
    ).toBe("p1")
    expect(
      referenceCell([
        { ref: "tasks.example.com/tasks/task/a" },
        { ref: "tasks.example.com/tasks/task/b" },
      ])
    ).toBe("a, b")
  })

  it("still reads the bare path, the write-time shorthand", () => {
    // A path string reaches these functions from an authored document the
    // console has not sent yet; the server serves the object.
    expect(referenceID("tasks.example.com/tasks/task/abc123")).toBe("abc123")
    expect(
      referenceCell([
        "tasks.example.com/tasks/task/a",
        "tasks.example.com/tasks/task/b",
      ])
    ).toBe("a, b")
  })

  it("answers nothing for a value that is not a path", () => {
    expect(referenceID("claude")).toBe("")
    expect(referenceID({ kind: "task", id: "a" })).toBe("")
  })

  it("is the datatype's job, never cellValue's guess at a slash", () => {
    // cellValue is datatype-blind, so it must leave a URL (and any other
    // slashed string) whole rather than reading it as a path.
    expect(cellValue(SHIPPED_UNITS, "https://example.com/x")).toBe(
      "https://example.com/x"
    )
  })
})

describe("cellValue", () => {
  it("reads money and a quantity by their shape, anything else as keys", () => {
    expect(cellValue(SHIPPED_UNITS, { amount: 1999, currency: "EUR" })).toBe(
      "19.99 EUR"
    )
    expect(cellValue(SHIPPED_UNITS, { value: "37", unit: "Cel" })).toBe("37 °C")
    expect(
      cellValue(SHIPPED_UNITS, [
        { value: "0.5", unit: "ng/mL", comparator: "<" },
        { value: "8000", unit: "{steps}" },
      ])
    ).toBe("<0.5 ng/mL, 8000 steps")
    // A number where the digits belong is not the shape.
    expect(cellValue(SHIPPED_UNITS, { value: 37, unit: "Cel" })).toBe(
      "{value, unit}"
    )
  })
})

describe("referenceObjects", () => {
  it("reads the served object, one or repeated", () => {
    const one = { ref: "tasks.example.com/tasks/task/a" }
    expect(referenceObjects(one)).toEqual([one])
    const link = { ref: "tasks.example.com/tasks/task/a", round: 2 }
    expect(referenceObjects(link)).toEqual([link])
    expect(referenceObjects([one, link])).toEqual([one, link])
  })

  it("refuses everything a declaration would have had to vouch for", () => {
    // A bare path string: undeclared, it is a string with slashes in it.
    expect(referenceObjects("tasks.example.com/tasks/task/a")).toBeUndefined()
    // An object that names no path, and a `ref` that is not one.
    expect(referenceObjects({ kind: "task", id: "a" })).toBeUndefined()
    expect(referenceObjects({ ref: "claude" })).toBeUndefined()
    // One non-reference element disqualifies the whole list: half a column of
    // pills and half of JSON would read as two different datatypes.
    expect(
      referenceObjects([{ ref: "tasks.example.com/tasks/task/a" }, { n: 1 }])
    ).toBeUndefined()
    expect(referenceObjects([])).toBeUndefined()
    expect(referenceObjects(null)).toBeUndefined()
  })
})

describe("cleanTitle", () => {
  it("drops the separator an empty template token left at an edge", () => {
    expect(cleanTitle(": Grace Hopper + Grace B. Hopper")).toBe(
      "Grace Hopper + Grace B. Hopper"
    )
    expect(cleanTitle("proposed: Grace Hopper +")).toBe(
      "proposed: Grace Hopper"
    )
    expect(recordTitle({ title: ": target-1" })).toBe("target-1")
  })

  it("leaves a title that only looks like one alone", () => {
    expect(cleanTitle("C++")).toBe("C++")
    expect(cleanTitle("Q3: plan")).toBe("Q3: plan")
    expect(cleanTitle("-5 degrees")).toBe("-5 degrees")
  })
})

describe("scalarText", () => {
  it("spells a JSON scalar the way String does", () => {
    expect(scalarText("open")).toBe("open")
    expect(scalarText("")).toBe("")
    expect(scalarText(35)).toBe("35")
    expect(scalarText(0)).toBe("0")
    expect(scalarText(false)).toBe("false")
  })

  it("answers the fallback for anything that is not a scalar", () => {
    expect(scalarText(undefined)).toBe("")
    expect(scalarText(null, "builtin")).toBe("builtin")
    expect(scalarText({ en: "Task" }, "task")).toBe("task")
    expect(scalarText(["a", "b"])).toBe("")
  })
})
