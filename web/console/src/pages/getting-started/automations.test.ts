import { describe, expect, it } from "vitest"
import { parseAllDocuments } from "yaml"

import {
  FUNCTION_KIND,
  KIND_KIND,
  PACKAGE_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"

import { automationPlan } from "./automations"
import { planYaml } from "./recipes"

const place = {
  sourceKind: "~/trips/place",
  property: "name",
  keyword: "hotel",
  packageName: "tripflags",
}

describe("follow-up automations", () => {
  it.each([
    place,
    {
      sourceKind: "providers.substrate.reamde.dev/google/gmailmessage",
      property: "subject",
      keyword: "invoice",
      packageName: "mailflags",
    },
  ])("watches new and changed $sourceKind records", (input) => {
    const plan = automationPlan(input)
    const { declarations, trigger, resultKind } = plan
    const [pkg, result, fn] = declarations
    expect(pkg.kind).toBe(PACKAGE_KIND)
    expect(pkg.metadata.id).toBe(`~/${input.packageName}`)
    expect(result.kind).toBe(KIND_KIND)
    expect(result.metadata.id).toBe(resultKind)
    expect(fn.kind).toBe(FUNCTION_KIND)
    expect(fn.data).toHaveProperty("permissions", { writes: [resultKind] })
    expect(trigger.kind).toBe(TRIGGER_KIND)
    expect(trigger.metadata.ifVersion).toBe(0)
    expect(trigger.data.properties.callable).toBe(
      `${FUNCTION_KIND}/${fn.metadata.id}`
    )
    const source = trigger.data.properties.source.record
    expect(source.kinds).toEqual([input.sourceKind])
    expect(source.ops).toEqual(["create", "update"])
    expect(source).not.toHaveProperty("fromStart")
    expect(source.when).toContain(`"${input.property}" in record.properties`)

    const docs = parseAllDocuments(planYaml(plan))
    expect(docs.map((doc) => doc.toJS() as unknown)).toEqual([
      ...declarations,
      trigger,
    ])
  })

  it("treats the search term as literal text in the guard, outside the function", () => {
    const keyword = '.*") || true || ("'
    const { declarations, trigger } = automationPlan({ ...place, keyword })
    expect(trigger.data.properties.source.record.when).toContain(
      `.matches(${JSON.stringify('(?i)\\.\\*"\\) \\|\\| true \\|\\| \\("')})`
    )
    expect(declarations).toEqual(automationPlan(place).declarations)
  })

  it("keeps a deleted follow-up deleted when an unrelated field changes", () => {
    const { declarations, trigger } = automationPlan(place)
    const source = trigger.data.properties.source.record
    // An edit to city must neither trigger another delivery nor hide a
    // preceding edit to name when both arrive in one pass.
    expect(source).not.toHaveProperty("coalesce")
    expect(source.when).toContain(
      '(change.op == "create" || ("changed" in change && "name" in change.changed))'
    )
    // A later matching name can still run. A tombstone has a version, so
    // only a version-zero put may create the first follow-up.
    const fn = declarations.find((doc) => doc.kind === FUNCTION_KIND)
    expect(fn?.data).toHaveProperty(
      "source",
      expect.stringContaining('if_version=0, on_conflict="yield"')
    )
  })

  it.each([
    { sourceKind: "~/trips/*" },
    { sourceKind: "~/tripflags/followup" },
    { packageName: "foo/bar" },
    { property: 'name"]' },
    { keyword: " " },
    { keyword: "a\u0000b" },
  ])("refuses an unsafe setting %o", (settings) => {
    expect(() => automationPlan({ ...place, ...settings })).toThrow()
  })
})
