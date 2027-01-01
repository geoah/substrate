import { describe, expect, it } from "vitest"
import { parseAllDocuments } from "yaml"

import { FUNCTION_KIND, KIND_KIND, TRIGGER_KIND } from "@/lib/core-kinds"

import { mailLinksPlan } from "./mail-links"
import { planYaml } from "./recipes"

const input = {
  sourceKind: "providers.substrate.reamde.dev/google/gmailmessage",
  keyword: "movie",
  packageName: "movienight",
}

describe("shortlist from mail", () => {
  it("accepts a late message body and ignores changes to labels", () => {
    const { trigger } = mailLinksPlan(input)
    const { record } = trigger.data.properties.source
    expect(trigger.kind).toBe(TRIGGER_KIND)
    expect(record.kinds).toEqual([input.sourceKind])
    expect(record.ops).toEqual(["create", "update"])
    expect(record).not.toHaveProperty("fromStart")
    expect(record).not.toHaveProperty("coalesce")
    expect(record.when).toContain(
      '("subject" in change.changed || "body" in change.changed)'
    )
    expect(record.when).toContain('record.properties["subject"].matches(')
    expect(record.when).not.toContain('record.properties["body"].matches(')
  })

  it("installs a single local collection owned by the source message", () => {
    const plan = mailLinksPlan(input)
    const { declarations, resultKind, trigger } = plan
    expect(resultKind).toBe("~/movienight/shortlistentry")
    const [, kind, fn] = declarations
    expect(kind.kind).toBe(KIND_KIND)
    expect(kind.metadata.id).toBe(resultKind)
    expect(kind.data).toHaveProperty("properties", {
      subject: { type: "string" },
      links: { type: "url", repeated: true },
      source: { type: "reference", mustExist: true, onDelete: "cascade" },
      done: { type: "bool" },
    })
    expect(fn.kind).toBe(FUNCTION_KIND)
    expect(fn.data).toHaveProperty("permissions", { writes: [resultKind] })
    expect(trigger.data.properties.callable).toBe(
      `${FUNCTION_KIND}/${fn.metadata.id}`
    )
    const docs = parseAllDocuments(planYaml(plan))
    expect(docs.map((d) => d.toJS() as unknown)).toEqual([
      ...declarations,
      trigger,
    ])
  })

  it("keeps search text out of Python and never rewrites a message's entry", () => {
    const { declarations } = mailLinksPlan(input)
    expect(
      mailLinksPlan({ ...input, keyword: 'book"); print("oops' }).declarations
    ).toEqual(declarations)
    const fn = declarations[2]
    expect(fn.data).toHaveProperty(
      "source",
      expect.stringContaining("host.ids.minted(source)")
    )
    expect(fn.data).toHaveProperty(
      "source",
      expect.stringContaining('if_version=0, on_conflict="yield"')
    )
  })
})
