import { expect, it } from "vitest"

import {
  refusedRow,
  takesVariables,
  variableProblems,
  variableRows,
  type VariableRow,
} from "@/lib/environment-variables"
import { NOTHING_TYPED } from "@/lib/secret-choice"

const base = {
  kind: "k",
  id: "shop",
  labels: {},
  version: 1,
  createdAt: "",
  updatedAt: "",
}
const text = (key: number, name: string, value = ""): VariableRow => ({
  key,
  name,
  kind: "text",
  text: value,
  secret: NOTHING_TYPED,
})
const problem = (row: VariableRow) => variableProblems([row]).get(row.key)

it("reads text and saved secrets off an environment", () => {
  const rows = variableRows({
    ...base,
    properties: {
      variables: [
        { name: "NODE_ENV", value: "test" },
        {
          name: "NPM_TOKEN",
          from: { ref: "substrate.reamde.dev/core/secret/npm-token" },
        },
      ],
    },
  })
  expect(rows.map((r) => [r.name, r.kind, r.text, r.secret])).toEqual([
    ["NODE_ENV", "text", "test", NOTHING_TYPED],
    ["NPM_TOKEN", "secret", "", { from: "saved", id: "npm-token" }],
  ])
})

it("refuses the names and values the server refuses", () => {
  expect(problem(text(1, "PATH", "/usr/bin"))).toBeUndefined()
  expect(problem(text(1, "_a1"))).toBeUndefined()
  for (const name of [
    "",
    "1A",
    "A-B",
    "A B",
    "HOME",
    "_",
    "IFS",
    "OPTIND",
    "SUBSTRATE_ROOM",
  ])
    expect(problem(text(1, name)), name).toBeTruthy()
  expect(problem(text(1, "A", "a\0b"))).toBeTruthy()
  expect(problem({ ...text(1, "A"), kind: "secret" })).toMatch(/secret/)
  const typed = (value: string) => ({ ...NOTHING_TYPED, value })
  const secret = (value: string) =>
    problem({ ...text(1, "A"), kind: "secret", secret: typed(value) })
  for (const short of ["demo-12", "demonstration", " demo-12 \n"])
    expect(secret(short), short).toMatch(
      /^The secret value of A cannot be told/
    )
  for (const good of ["demo-123", "é".repeat(16)])
    expect(secret(good), good).toBeUndefined()
  const twice = variableProblems([text(1, "A"), text(2, "A")])
  expect([twice.get(1), twice.get(2)]).toEqual([
    undefined,
    "A is in the list twice.",
  ])
})

it("holds the list to its number and size", () => {
  const many = (n: number) =>
    Array.from({ length: n }, (_, i) => text(i, `V${i}`))
  expect(variableProblems(many(64)).size).toBe(0)
  expect(variableProblems(many(65)).get("")).toBeTruthy()
  expect(
    variableProblems([text(1, "A", "é".repeat(17 * 1024))]).get("")
  ).toBeTruthy()
})

it("puts a refusal of the server beside its row", () => {
  const rows = [text(1, "NODE_ENV"), text(2, "NPM_TOKEN")]
  expect(refusedRow(rows, "variables[1]: no such secret")?.key).toBe(2)
  expect(refusedRow(rows, "NODE_ENV is reserved")?.key).toBe(1)
  expect(refusedRow(rows, "too many variables")).toBeUndefined()
})

it("knows a worker that takes variables by its tools", () => {
  const worker = (schema: Record<string, unknown>) => ({
    ...base,
    properties: {
      discoveredTools: [{ name: "a" }, { name: "b", inputSchema: schema }],
    },
  })
  expect(takesVariables(worker({ "x-substrate-variables": true }))).toBe(true)
  expect(takesVariables(worker({}))).toBe(false)
  expect(takesVariables({ ...base, properties: {} })).toBe(false)
})
