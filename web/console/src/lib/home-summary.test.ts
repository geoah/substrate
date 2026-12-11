import { describe, expect, it } from "vitest"

import type { BundleStatus, KindInfo } from "@/lib/api/types"
import { collectionGroups } from "@/lib/collections"
import {
  dataSummary,
  homeSections,
  namesSummary,
  providersSummary,
} from "./home-summary"

function status(over: Partial<BundleStatus>): BundleStatus {
  return {
    id: "providers.substrate.reamde.dev/google",
    name: "google",
    authority: "providers.substrate.reamde.dev",
    package: "google",
    installed: true,
    enabled: true,
    accounts: 0,
    functions: 4,
    kinds: 14,
    liveRecords: 0,
    provider: true,
    ...over,
  }
}

describe("providersSummary", () => {
  it("counts providers and leaves samples, standard collections and add-ons out", () => {
    const summary = providersSummary([
      status({ accounts: 1 }),
      status({
        id: "~/tasks",
        authority: "~",
        package: "tasks",
        provider: false,
      }),
      status({
        id: "substrate.reamde.dev/clinical",
        authority: "substrate.reamde.dev",
        package: "clinical",
        provider: false,
      }),
      status({
        id: "providers.substrate.reamde.dev/slacklive",
        package: "slacklive",
        addonFor: "providers.substrate.reamde.dev/slack",
      }),
    ])
    expect(summary).toEqual({ big: "1 in use", sub: "1 connected" })
  })

  it("summarizes disconnected providers and AI models concisely", () => {
    expect(
      providersSummary(
        [
          status({ accounts: 1 }),
          status({ id: "providers.substrate.reamde.dev/linear", accounts: 0 }),
          status({
            id: "providers.substrate.reamde.dev/notion",
            setup: [{ code: "missing", message: "no config" }],
          }),
        ],
        ["OpenAI", "Anthropic"]
      )
    ).toEqual({
      big: "5 in use",
      sub: "1 connected · 2 need attention · 2 AI models",
    })
    expect(providersSummary([], ["OpenAI"])).toEqual({
      big: "1 in use",
      sub: "1 AI model",
    })
  })

  it("invites a first provider when there is none", () => {
    expect(providersSummary([]).big).toBe("None in use")
  })
})

describe("dataSummary and namesSummary", () => {
  it("reads counts in words", () => {
    expect(dataSummary(12, 2)).toEqual({
      big: "12 collections",
      sub: "yours and from 2 providers",
    })
    expect(dataSummary(1, 0)).toEqual({ big: "1 collection", sub: "all yours" })
    expect(namesSummary(["a", "b", "c"])).toBe("a, b and c")
    expect(namesSummary(["a", "b", "c", "d", "e"])).toBe("a, b and 3 more")
  })
})

function kind(identity: string): KindInfo {
  const [authority, pkg, name] = identity.split("/")
  return { identity, authority, package: pkg, name } as unknown as KindInfo
}

describe("homeSections", () => {
  const yours = [
    kind("~/tasks/task"),
    kind("~/tasks/project"),
    kind("~/people/person"),
    kind("~/notes/note"),
  ]
  const google = ["calendarevent", "contact", "gmailthread"].map((n) =>
    kind(`providers.substrate.reamde.dev/google/${n}`)
  )

  it("ranks yours together across packages, then each provider under its own heading", () => {
    const sections = homeSections(
      collectionGroups([...yours, ...google]),
      () => true
    )
    expect(sections.map((s) => s.label)).toEqual(["Your data", "From Google"])
    expect(sections[1].provider?.key).toBe("google")
    expect(sections[1].kinds).toHaveLength(3)
  })

  it("leads with the collections that hold something", () => {
    const sections = homeSections(
      collectionGroups(yours),
      (k) => k.name === "task"
    )
    expect(sections[0].kinds[0].name).toBe("task")
  })

  it("keeps to the cap, yours taking their share first", () => {
    const sections = homeSections(
      collectionGroups([...yours, ...google]),
      () => true,
      5,
      4
    )
    expect(sections.map((s) => s.kinds.length)).toEqual([4, 1])
  })

  it("returns every primary collection when cap is Infinity", () => {
    const sections = homeSections(
      collectionGroups([...yours, ...google]),
      () => true,
      Infinity,
      Infinity
    )
    expect(sections.map((s) => s.kinds.length)).toEqual([4, 3])
  })
})
