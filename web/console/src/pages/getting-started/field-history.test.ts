import { describe, expect, it } from "vitest"
import { parseAllDocuments } from "yaml"

import { FUNCTION_KIND, KIND_KIND, TRIGGER_KIND } from "@/lib/core-kinds"

import { fieldHistoryPlan } from "./field-history"
import { planYaml } from "./recipes"

const input = {
  sourceKind: "~/trips/place",
  property: "name",
  packageName: "history",
}

describe("field snapshots", () => {
  it("watches new and changed text without backfill, keyword filtering or coalescing", () => {
    const plan = fieldHistoryPlan(input)
    const { trigger } = plan
    expect(trigger.kind).toBe(TRIGGER_KIND)
    expect(trigger.metadata.ifVersion).toBe(0)
    expect(trigger.data.properties.callable).toBe(
      `${FUNCTION_KIND}/~/history/capture`
    )
    expect(trigger.data.properties.source.record).toEqual({
      kinds: [input.sourceKind],
      ops: ["create", "update"],
      when: [
        "record != null",
        '(change.op == "create" || ("changed" in change && "name" in change.changed))',
        '"name" in record.properties',
        'type(record.properties["name"]) == string',
      ].join(" && "),
    })
    expect(
      parseAllDocuments(planYaml(plan)).map((doc) => doc.toJS() as unknown)
    ).toEqual([...plan.declarations, trigger])
  })

  it("links snapshots to the source and limits writes to a new row per observed version", () => {
    const { declarations, resultKind } = fieldHistoryPlan({
      ...input,
      property: "tripNotes",
    })
    expect(resultKind).toBe("~/history/snapshot")
    const [, kind, fn] = declarations
    expect(kind.kind).toBe(KIND_KIND)
    expect(kind.data).toHaveProperty("properties", {
      text: { type: "text" },
      sourceVersion: { type: "int" },
      source: {
        type: "reference",
        kind: input.sourceKind,
        mustExist: true,
        onDelete: "cascade",
      },
    })
    expect(fn.kind).toBe(FUNCTION_KIND)
    expect(fn.data).toHaveProperty("permissions", { writes: [resultKind] })
    for (const line of [
      'source = record["kind"] + "/" + record["id"]',
      "version = host.version(record)",
      "host.ids.minted(source, str(version))",
      'record["properties"]["tripNotes"]',
      'if_version=0, on_conflict="yield"',
    ]) {
      expect(fn.data).toHaveProperty("source", expect.stringContaining(line))
    }
  })

  it.each([
    { sourceKind: "providers.substrate.reamde.dev/google/gmailmessage" },
    { sourceKind: "~/trips/*" },
    { sourceKind: "~/history/snapshot" },
    { property: 'text"]' },
    { packageName: "trips/history" },
  ])("rejects an unsafe watch %j", (change) => {
    expect(() => fieldHistoryPlan({ ...input, ...change })).toThrow()
  })
})
