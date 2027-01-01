import { describe, expect, it } from "vitest"
import { parseAllDocuments } from "yaml"

import {
  FUNCTION_KIND,
  KIND_KIND,
  PACKAGE_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"

import { automationPlan } from "./automations"
import { mailLinksPlan } from "./mail-links"
import { planYaml } from "./recipes"

const place = {
  sourceKind: "~/trips/place",
  property: "name",
  keyword: "hotel",
  packageName: "tripflags",
}

const mail = {
  mail: true,
  sourceKind: "providers.substrate.reamde.dev/google/gmailmessage",
  property: "subject",
  keyword: "invoice",
  packageName: "bills",
}

// Decode the CEL string. For the subset used by these guards, RE2's
// leading case flag corresponds to i on a Unicode JavaScript regexp.
function matcher(when: string) {
  const encoded = when.match(/\.matches\((.*)\)$/)?.[1]
  if (!encoded) throw new Error("Expected a text guard")
  const pattern = JSON.parse(encoded) as string
  expect(pattern.startsWith("(?i)")).toBe(true)
  return new RegExp(pattern.slice(4), "iu")
}

describe("Gmail subject lessons", () => {
  it.each([
    ["book", "Book club", "booking"],
    ["book", "Re: [BOOK]", "Facebook"],
    ["book", "book", "ébook"],
    ["book", "book-club", "book_2"],
    ["book", "📝 book!", "book2"],
    ["book", "Book?", "book\u0301"],
    ["paid invoice", "Re: PAID Invoice 12", "unpaid invoice"],
    ["βιβλίο", "«ΒΙΒΛΊΟ»", "βιβλίοθήκη"],
    ["C++", "C++!", "C++17"],
    ["[v2].*", "[v2].* update", "v2 update"],
  ])("matches the literal %s in %s but skips %s", (keyword, yes, no) => {
    for (const build of [automationPlan, mailLinksPlan]) {
      const { trigger } = build({ ...mail, keyword })
      const guard = matcher(trigger.data.properties.source.record.when)
      expect(guard.test(yes)).toBe(true)
      expect(guard.test(no)).toBe(false)
    }
  })

  it("preserves substring matching for local fields including a field named subject", () => {
    for (const property of ["name", "subject"]) {
      const { trigger } = automationPlan({
        ...place,
        property,
        keyword: "book",
      })
      expect(
        matcher(trigger.data.properties.source.record.when).test("Booking")
      ).toBe(true)
    }
  })

  it.each([
    [mail, "Invoice follow-up"],
    [{ ...mail, keyword: " INVOICE " }, "Invoice follow-up"],
    [{ ...mail, keyword: "quote" }, "Mail follow-up"],
    [{ ...mail, packageName: "other" }, "Mail follow-up"],
    [place, "Follow-up"],
  ] as const)("labels the collection for %j", (input, singular) => {
    expect(automationPlan(input).declarations[1].data).toHaveProperty("label", {
      singular,
      plural: singular + "s",
    })
  })
})

describe("follow-up automations", () => {
  it.each([place, mail])(
    "watches new and changed $sourceKind records",
    (input) => {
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
    }
  )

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
