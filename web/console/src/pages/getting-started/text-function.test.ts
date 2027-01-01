import { describe, expect, it } from "vitest"
import { parseAllDocuments } from "yaml"

import { FUNCTION_KIND, PACKAGE_KIND } from "@/lib/core-kinds"

import { planYaml } from "./recipes"
import { textFunctionPlan } from "./text-function"

const draft = { package: "tidy", name: "cleanlist", unique: false, sort: false }

function source(options: {
  contains?: string
  unique?: boolean
  sort?: boolean
}) {
  const plan = textFunctionPlan({ ...draft, ...options })
  return parseAllDocuments(planYaml(plan))[1].getIn(["data", "source"])
}

describe("list cleaning function", () => {
  it("offers a local, read-only tool with one required text argument and no grants", () => {
    const plan = textFunctionPlan(draft)
    expect(plan.tool).toBe("~/tidy/cleanlist")
    const [pkg, fn] = plan.declarations
    expect(pkg.kind).toBe(PACKAGE_KIND)
    expect(pkg.metadata.id).toBe("~/tidy")
    expect(fn).toMatchObject({
      kind: FUNCTION_KIND,
      metadata: { id: plan.tool },
      data: {
        runtime: "python",
        effect: "read",
        offer: { agents: true },
        arguments: [{ name: "text", type: "string", required: true }],
        returns: [{ name: "text", type: "string" }],
      },
    })
    expect(fn.data).not.toHaveProperty("permissions")
    expect(
      parseAllDocuments(planYaml(plan)).map((doc) => doc.toJS() as unknown)
    ).toEqual([pkg, fn])
  })

  it("only includes the selected steps in the Python shown for review", () => {
    expect(source({})).toBe(String.raw`def main(input, host):
    lines = [line.strip() for line in input["args"]["text"].splitlines()]
    lines = [line for line in lines if line]
    return {"output": {"text": "\n".join(lines)}}
`)
    expect(source({ sort: true })).not.toContain("dict.fromkeys")
    expect(source({ unique: true })).not.toContain("lines.sort")
    expect(
      source({ contains: "Straße.*", unique: true, sort: true })
    ).toContain(
      `phrase = "Straße.*".casefold()
    lines = [line for line in lines if phrase in line.casefold()]
    lines = list(dict.fromkeys(lines))
    lines.sort(key=str.casefold)`
    )
  })

  it("treats quotes, punctuation and backslashes as literal text outside the tool card", () => {
    const contains = '"; raise Exception("ignored") #\\🦊'
    const { declarations } = textFunctionPlan({ ...draft, contains })
    expect(declarations[1].data).toHaveProperty(
      "description",
      expect.not.stringContaining(contains)
    )
    expect(source({ contains })).toContain(
      `phrase = ${JSON.stringify(contains)}.casefold()`
    )
  })

  it.each([
    { package: "~/tidy" },
    { name: "clean/list" },
    { package: "a".repeat(40), name: "b".repeat(24) },
    { contains: "" },
    { contains: "x\npass" },
    { contains: "x\u202ey" },
    { contains: "\ud800" },
    { contains: "a".repeat(201) },
    { source: "pass" },
    { permissions: { network: true } },
  ])("rejects an invalid proposal %j", (change) => {
    expect(() => textFunctionPlan({ ...draft, ...change })).toThrow()
  })
})
