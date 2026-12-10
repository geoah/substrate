// A program drawn as the app draws it, over rows held in memory: no
// substrate, no sign-in, no model. For looking at what the library and the
// app's styles make of a program.
//
//   pnpm dev, then http://127.0.0.1:5181/dev/gallery.html?p=books
//
// `p` names a program: `example` is the app builder's worked example,
// `dashboard-example` the dashboard builder's, `words` a page of
// flashcards over records, `sample` what an app with no program draws,
// anything else `dev/fixtures/<p>.openui`. `lib` names the library it is
// written in (`openui-intelligent`, `openui-dashboard`): the app library
// when absent, the dashboard one for a program named `dashboard-…`.
// `empty=1` starts every kind with no rows, and `dir=rtl` lays the page out
// right to left, as it is for a person who reads that way.

import { StrictMode, useMemo } from "react"
import { createRoot } from "react-dom/client"
import "../src/index.css"
import { BOOKS_EXAMPLE } from "../src/package"
import { EXAMPLES } from "../src/package"
import { WORD_CARDS } from "../src/package/examples/words"
import { AppFrame, AppRenderer, SAMPLE_PROGRAM } from "../src/runtime"
import { rangeFor } from "../src/runtime/ranges"
import type { ToolProvider } from "../src/runtime"
import seed from "./fixtures/rows.json"

type Row = Record<string, unknown>

const fixtures = import.meta.glob<string>("./fixtures/*.openui", {
  query: "?raw",
  import: "default",
  eager: true,
})

function programNamed(name: string): string {
  if (name === "example") return BOOKS_EXAMPLE
  if (name === "dashboard-example") return EXAMPLES["openui-dashboard"]
  if (name === "words") return WORD_CARDS
  if (name === "sample") return SAMPLE_PROGRAM
  return (
    fixtures[`./fixtures/${name}.openui`] ??
    `root = Col([Empty("No program named ${name}", "Name one of dev/fixtures.", "file-question")])`
  )
}

/** A value as the words to match on: a string or a number, else none. */
function words(value: unknown): string {
  return typeof value === "string" || typeof value === "number"
    ? String(value).toLowerCase()
    : ""
}

function blank(value: unknown): boolean {
  return (
    value === null ||
    value === undefined ||
    value === "" ||
    (Array.isArray(value) && value.length === 0)
  )
}

function holds(row: Row, name: string, test: unknown): boolean {
  const value = row[name]
  if (test === null || typeof test !== "object") return value === test
  return Object.entries(test as Row).every(([op, operand]) => {
    const text = words(value)
    const word = words(operand)
    switch (op) {
      case "eq":
        return value === operand
      case "in":
        return (operand as unknown[]).includes(value)
      case "prefix":
        return text.startsWith(word)
      case "match":
        return text.includes(word)
      case "contains":
        return Array.isArray(value) && value.includes(operand)
      case "gt":
        return value != null && (value as number) > (operand as number)
      case "gte":
        return value != null && (value as number) >= (operand as number)
      case "lt":
        return value != null && (value as number) < (operand as number)
      case "lte":
        return value != null && (value as number) <= (operand as number)
      case "exists":
        return (value != null) === operand
      default:
        return true
    }
  })
}

function sorted(rows: Row[], orderBy: unknown): Row[] {
  const keys = (Array.isArray(orderBy) ? orderBy : [orderBy])
    .filter((k): k is string => typeof k === "string" && k !== "")
    .map((k) => {
      const [name = "", way] = k.split(":")
      return { name, down: way === "desc" }
    })
  if (!keys.length) return rows
  return [...rows].sort((a, b) => {
    for (const { name, down } of keys) {
      const [x, y] = [a[name], b[name]]
      if (x === y) continue
      if (x == null) return 1
      if (y == null) return -1
      return (x < y ? -1 : 1) * (down ? -1 : 1)
    }
    return 0
  })
}

/** The six tools over rows in memory, close enough to the real ones to
 * draw with: no declarations, no refusals. */
function memoryTools(start: Record<string, Row[]>): ToolProvider {
  const store = new Map<string, Row[]>(
    Object.entries(start).map(([kind, rows]) => [
      kind,
      rows.map((r) => ({ ...r })),
    ])
  )
  const of = (kind: unknown) => store.get(String(kind)) ?? []
  const now = () => new Date().toISOString()
  let minted = 0
  return {
    list_records: (args) => {
      const where = Object.entries((args.where ?? {}) as Row).filter(
        ([, test]) => !blank(test)
      )
      const search = words(args.search)
      const days = rangeFor(args.range, args.period, new Date())
      if (days === "empty") return Promise.resolve({ rows: [], count: 0 })
      const dated = typeof args.date === "string" ? args.date : ""
      const all = of(args.kind).filter(
        (row) =>
          (!days ||
            (typeof row[dated] === "string" &&
              row[dated].slice(0, 10) >= days.from &&
              row[dated].slice(0, 10) <= days.to)) &&
          where.every(([name, test]) => holds(row, name, test)) &&
          (!search ||
            Object.values(row).some(
              (v) => typeof v === "string" && v.toLowerCase().includes(search)
            ))
      )
      const first = Math.min(Number(args.first ?? 100) || 100, 5000)
      return Promise.resolve({
        rows: sorted(all, args.orderBy).slice(0, first),
        count: all.length,
        ...(days ? { from: days.from, to: days.to } : {}),
      })
    },
    get_record: (args) =>
      Promise.resolve(of(args.kind).find((r) => r.id === args.id) ?? null),
    aggregate_records: (args) => {
      const property =
        typeof args.property === "string" ? args.property : undefined
      const anchor =
        typeof args.anchor === "string"
          ? args.anchor
          : typeof args.date === "string"
            ? args.date
            : "createdAt"
      const days = rangeFor(args.range, args.period, new Date())
      if (days === "empty") return Promise.resolve({ rows: [] })
      const where = Object.entries((args.where ?? {}) as Row).filter(
        ([, test]) => !blank(test)
      )
      const matched = of(args.kind).filter(
        (row) =>
          (!days ||
            (typeof row[anchor] === "string" &&
              row[anchor].slice(0, 10) >= days.from &&
              row[anchor].slice(0, 10) <= days.to)) &&
          where.every(([name, test]) => holds(row, name, test))
      )
      const groupBy = Array.isArray(args.groupBy)
        ? args.groupBy.filter((g): g is string => typeof g === "string")
        : []
      const reducers = Array.isArray(args.reducers)
        ? args.reducers.filter((r): r is string => typeof r === "string")
        : ["count"]
      const bucket = typeof args.bucket === "string" ? args.bucket : ""
      const bucketOf = (row: Row) => {
        const raw = row[anchor] ?? row.createdAt
        const day = typeof raw === "string" ? raw.slice(0, 10) : ""
        if (!bucket || !day) return days?.from ?? "1970-01-01"
        if (bucket === "month") return `${day.slice(0, 7)}-01`
        return day
      }
      const groups = new Map<string, { b: string; g: Row; items: Row[] }>()
      for (const row of matched) {
        const b = bucketOf(row)
        const g: Row = {}
        for (const k of groupBy) g[k] = row[k]
        const key = `${b}\0${JSON.stringify(g)}`
        let entry = groups.get(key)
        if (!entry) {
          entry = { b, g, items: [] }
          groups.set(key, entry)
        }
        entry.items.push(row)
      }
      const rows = [...groups.values()]
        .sort((a, c) => a.b.localeCompare(c.b))
        .map(({ b, g, items }) => {
          const out: Row = {
            start: `${b}T00:00:00Z`,
            end: `${b}T23:59:59Z`,
            date: b,
            count: items.length,
            ...g,
          }
          const nums = property
            ? items
                .map((r) => Number(r[property]))
                .filter((n) => Number.isFinite(n))
            : []
          for (const r of reducers) {
            if (r === "count") out.count = items.length
            else if (r === "sum")
              out.sum = nums.reduce((acc, n) => acc + n, 0)
            else if (r === "avg")
              out.avg = nums.length
                ? nums.reduce((acc, n) => acc + n, 0) / nums.length
                : null
            else if (r === "min")
              out.min = nums.length ? Math.min(...nums) : null
            else if (r === "max")
              out.max = nums.length ? Math.max(...nums) : null
          }
          return out
        })
      return Promise.resolve({
        rows,
        ...(days ? { from: days.from, to: days.to } : {}),
      })
    },
    create_record: (args) => {
      const kind = String(args.kind)
      const id = `new-${++minted}`
      const properties = (args.properties ?? {}) as Row
      const row: Row = {
        id,
        kind,
        ref: `${kind}/${id}`,
        title: words(properties.name) ? String(properties.name) : id,
        version: 1,
        createdAt: now(),
        updatedAt: now(),
        ...properties,
      }
      store.set(kind, [...of(kind), row])
      return Promise.resolve(row)
    },
    update_record: (args) => {
      const row = of(args.kind).find((r) => r.id === args.id)
      if (!row) return Promise.reject(new Error("No such record."))
      Object.assign(row, args.properties, { updatedAt: now() })
      if (typeof row.name === "string") row.title = row.name
      return Promise.resolve(row)
    },
    delete_record: (args) => {
      const kind = String(args.kind)
      store.set(
        kind,
        of(kind).filter((r) => r.id !== args.id)
      )
      return Promise.resolve({ deleted: true })
    },
  }
}

function Gallery() {
  const params = new URLSearchParams(location.search)
  const name = params.get("p") ?? "example"
  const library =
    params.get("lib") ??
    (name.startsWith("dashboard") ? "openui-dashboard" : "openui-intelligent")
  const tools = useMemo(
    () => memoryTools(params.get("empty") ? {} : seed),
    // One store for the page's life.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    []
  )
  return (
    <div className="min-h-full w-full py-4" data-gallery={name}>
      <AppFrame library={library}>
        <AppRenderer
          program={programNamed(name)}
          library={library}
          toolProvider={tools}
        />
      </AppFrame>
    </div>
  )
}

if (new URLSearchParams(location.search).get("dir") === "rtl")
  document.documentElement.dir = "rtl"

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Gallery />
  </StrictMode>
)
