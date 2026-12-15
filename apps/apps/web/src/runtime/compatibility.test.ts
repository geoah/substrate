import { library as oldPages } from "intelligent-legacy"
import { library as oldDashboards } from "dashboard-legacy"
import { library as pages } from "@openuidev/intelligent-ui-library"
import { library as dashboards } from "@openuidev/dashboard-library"
import { expect, it } from "vitest"
import { compatible } from "./compatibility"
import { loadLibrary } from "./libraries"
import { viewState } from "./view"

// Compare positional arguments in order. Expand the shared Option schema
// and allow the two backwards-compatible extensions to filter options.
function signatures(lib: typeof pages) {
  const defs = lib.toJSONSchema().$defs as Record<
    string,
    { properties: Record<string, unknown>; required?: string[] }
  >
  return Object.fromEntries(
    Object.keys(lib.components).map((name) => {
      const def = defs[name]
      const args = Object.entries(def.properties).map(([key, type]) => [
        key,
        def.required?.includes(key) ?? false,
        type,
      ])
      return [
        name,
        JSON.stringify(args, (key, value: unknown) => {
          const schema = value as {
            $ref?: string
            anyOf?: { $ref?: string }[]
          } | null
          if (key === "description") return undefined
          if (schema?.$ref === "#/$defs/Option") return defs.Option
          if (key === "anyOf" && name === "FilterBar" && Array.isArray(value))
            return (value as { $ref: string }[]).filter(
              (v) => v.$ref !== "#/$defs/SearchFilter"
            )
          if (
            key === "items" &&
            ["SelectFilter", "MultiSelectFilter"].includes(name) &&
            schema?.anyOf?.[0]?.$ref === "#/$defs/Option"
          )
            return defs.Option
          return value
        }),
      ]
    })
  )
}

it("retains each old component's argument order, required fields and types", () => {
  expect(signatures(pages)).toMatchObject(signatures(oldPages))
  expect(signatures(dashboards)).toMatchObject(signatures(oldDashboards))
})

it("warns only for affected tables on the known dashboard upgrade", async () => {
  const lib = await loadLibrary("openui-dashboard")
  const saved = "1.1.1+functions.0.0.6+apps.1"
  const program = (search: string) =>
    `root = Dashboard([Section("Titles", [Row([Card("Books", [Table([Column("Name", ["Dune"])], 10, false${search})])])])])`
  expect(compatible(lib, saved, program(""))).toBe(true)
  expect(compatible(lib, saved, program(', "Dune"'))).toBe(false)
  expect(compatible(lib, saved, program(", $search") + '\n$search = ""')).toBe(
    true
  )
  const page = await loadLibrary("openui-intelligent")
  expect(compatible(page, "0.0.2+apps.1", "root = Col([])")).toBe(true)
  expect(compatible(page, "0.0.2+apps.2", "root = Col([])")).toBe(false)
}, 30000)

it("keeps view controls but drops drafts, dialogs and record objects", () => {
  const prefs = {
    $layout: "grid",
    $search: "a",
    $sort: "name",
    $filterTags: ["a"],
    $status: "all",
    $range: "qtd",
  }
  expect(
    viewState({
      ...prefs,
      $open: true,
      $name: "draft",
      $id: "123",
      $filterRecord: { id: 1 },
      $notes: "secret",
    })
  ).toEqual(prefs)
})
