import { describe, expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import {
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { wouldTake } from "@/lib/taken-secrets"

const record = (
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord => ({
  id,
  kind,
  version: 1,
  labels: {},
  createdAt: "",
  updatedAt: "",
  properties,
})
const machine = `${ENVIRONMENT_PROVIDER_KIND}/build`
const env = (id: string, more: Record<string, unknown> = {}) =>
  record(ENVIRONMENT_KIND, id, {
    environmentProvider: { ref: machine },
    codeRepository: { ref: `${CODE_REPOSITORY_KIND}/shop` },
    variables: [{ name: "API_KEY", from: { ref: "secret/x" } }],
    checkoutToken: "sealed",
    ...more,
  })
const repository = record(CODE_REPOSITORY_KIND, "shop", {
  setupCommand: "make",
  base: "main",
})
const included = {
  [machine]: record(ENVIRONMENT_PROVIDER_KIND, "build", { connect: "agent" }),
}
const ofRepository = (
  properties: Record<string, unknown>,
  environments = [env("a")],
  providers: Record<string, SubstrateRecord> = included
) =>
  wouldTake(
    { kind: CODE_REPOSITORY_KIND, id: "shop", via: "reference" },
    repository,
    properties,
    environments,
    providers
  ).map(({ env: { id }, what }) => [id, ...what])
const ofEnvironment = (properties: Record<string, unknown>) =>
  wouldTake(
    { kind: ENVIRONMENT_KIND, id: "a", via: "reference" },
    env("a"),
    properties,
    [env("a"), env("b")],
    included
  ).map(({ env: { id }, what }) => [id, ...what])

describe("wouldTake", () => {
  it("names the variables for another command, and the token too for another branch", () => {
    expect(ofRepository({ setupCommand: "make all" })).toEqual([
      ["a", "variables"],
    ])
    expect(ofRepository({ base: "next" })).toEqual([
      ["a", "variables", "token"],
    ])
  })

  it("names an environment alone for another image, packages or network", () => {
    for (const change of [
      { image: "example/image:2" },
      { packages: ["git"] },
      { network: true },
    ])
      expect(ofEnvironment(change)).toEqual([["a", "variables"]])
    expect(ofEnvironment({ network: false, memoryGiB: 4 })).toEqual([])
  })

  it("names none where nothing is taken", () => {
    expect(ofRepository({ setupCommand: "make" })).toEqual([])
    expect(ofRepository({ label: "Other" })).toEqual([])
    const change = { setupCommand: "make all" }
    expect(
      ofRepository(change, [
        env("plain", { variables: [{ name: "MODE", value: "test" }] }),
        env("lost", { needs: ["variables"] }),
        env("other", {
          codeRepository: { ref: `${CODE_REPOSITORY_KIND}/docs` },
        }),
      ])
    ).toEqual([])
    const worker = {
      [machine]: record(ENVIRONMENT_PROVIDER_KIND, "build", {
        connect: "worker",
      }),
    }
    expect(ofRepository(change, [env("a")], worker)).toEqual([])
  })
})
