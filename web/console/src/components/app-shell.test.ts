/** The shell's crumbs: every page the router serves reads as where it sits,
 * in everyday words by default and as the reference in technical mode, and a
 * parent crumb links back to a route that exists. */

import { describe, expect, it } from "vitest"

import { seedActors } from "@/lib/actors.test-fixtures"

import { crumbsFor, pageContainerOverflow, pageTitle } from "./app-shell"

describe("crumbsFor", () => {
  it("names the fixed pages", () => {
    expect(crumbsFor("/")).toEqual([{ label: "Home" }])
    expect(crumbsFor("/sandboxes")).toEqual([
      { label: "Sandboxes", stage: "alpha" },
    ])
    expect(crumbsFor("/data")).toEqual([{ label: "All data" }])
    expect(crumbsFor("/history")).toEqual([{ label: "History" }])
    expect(crumbsFor("/changelog")).toEqual([{ label: "History" }])
    expect(crumbsFor("/settings")).toEqual([{ label: "Settings" }])
    expect(crumbsFor("/account/tokens")).toEqual([{ label: "Settings" }])
    expect(crumbsFor("/tools")).toEqual([{ label: "Tools" }])
    expect(crumbsFor("/providers")).toEqual([{ label: "Providers" }])
    expect(crumbsFor("/agents")).toEqual([{ label: "Agents", stage: "beta" }])
    expect(crumbsFor("/scheduled")).toEqual([
      { label: "Scheduled", stage: "beta" },
    ])
    expect(crumbsFor("/observations")).toEqual([{ label: "Observations" }])
  })

  it("keeps AI assistants and other Settings sub-pages under Settings", () => {
    expect(crumbsFor("/settings/sessions")).toEqual([
      { label: "Settings", to: "/settings" },
      { label: "Sessions" },
    ])
    expect(pageTitle(crumbsFor("/settings/sessions"))).toBe(
      "Sessions · Settings"
    )
    expect(crumbsFor("/settings/apps")).toEqual([
      { label: "Settings", to: "/settings" },
      { label: "Apps" },
    ])
    expect(pageTitle(crumbsFor("/settings/apps"))).toBe("Apps · Settings")
    expect(crumbsFor("/settings/assistants")).toEqual([
      { label: "Settings", to: "/settings" },
      { label: "AI assistants" },
    ])
    expect(pageTitle(crumbsFor("/settings/assistants"))).toBe(
      "AI assistants · Settings"
    )
    expect(crumbsFor("/settings/developer")).toEqual([
      { label: "Settings", to: "/settings" },
      { label: "Developer" },
    ])
    expect(pageTitle(crumbsFor("/settings/developer"))).toBe(
      "Developer · Settings"
    )
  })

  it("keeps Your name under Settings", () => {
    expect(crumbsFor("/settings/name")).toEqual([
      { label: "Settings", to: "/settings" },
      { label: "Your name" },
    ])
    expect(pageTitle(crumbsFor("/settings/name"))).toBe("Your name · Settings")
  })

  it("keeps the timeline under Observations", () => {
    expect(crumbsFor("/observations/timeline")).toEqual([
      { label: "Observations", to: "/observations" },
      { label: "Timeline" },
    ])
    expect(pageTitle(crumbsFor("/observations/timeline"))).toBe(
      "Timeline · Observations"
    )
  })

  it("reads a record in everyday words: its package, its collection, the record", () => {
    expect(crumbsFor("/data/a.example.com/tasks/task/t1")).toEqual([
      { label: "Tasks", to: "/data/a.example.com/tasks" },
      {
        label: "Tasks",
        kind: "a.example.com/tasks/task",
        to: "/data/a.example.com/tasks/task",
      },
      {
        label: "Untitled task",
        record: { kind: "a.example.com/tasks/task", id: "t1" },
      },
    ])
  })

  it("reads a provider's collection as coming from it", () => {
    const [from, contacts] = crumbsFor(
      "/data/providers.substrate.reamde.dev/google/contact"
    )
    expect(from).toEqual({
      label: "From Google",
      to: "/data/providers.substrate.reamde.dev/google",
      provider: "google",
    })
    expect(contacts).toMatchObject({ label: "Contacts" })
    expect(contacts.to).toBeUndefined()
  })

  it("reads a catalogue's collection under its package, the machinery under Substrate", () => {
    expect(crumbsFor("/data/substrate.reamde.dev/health/workout")[0]).toEqual({
      label: "Health",
      to: "/data/substrate.reamde.dev/health",
    })
    expect(crumbsFor("/data/substrate.reamde.dev/core/token")[0]).toEqual({
      label: "Substrate",
      to: "/data/substrate.reamde.dev",
    })
  })

  it("reads an owner-data kind of core as its own collection, with no package crumb", () => {
    expect(
      crumbsFor(
        "/data/substrate.reamde.dev/core/contact/0jv3q8m2x4b6c9d1e5f7g0h2k4"
      )
    ).toEqual([
      {
        label: "Contacts",
        kind: "substrate.reamde.dev/core/contact",
        to: "/data/substrate.reamde.dev/core/contact",
      },
      {
        label: "Untitled contact",
        record: {
          kind: "substrate.reamde.dev/core/contact",
          id: "0jv3q8m2x4b6c9d1e5f7g0h2k4",
        },
      },
    ])
  })

  it("spells the reference segment by segment in technical mode", () => {
    expect(crumbsFor("/data/a.example.com/tasks/task/t1", true)).toEqual([
      { label: "a.example.com", to: "/data/a.example.com", mono: true },
      { label: "tasks", to: "/data/a.example.com/tasks", mono: true },
      {
        label: "task",
        kind: "a.example.com/tasks/task",
        mono: true,
        to: "/data/a.example.com/tasks/task",
      },
      {
        label: "t1",
        mono: true,
        record: { kind: "a.example.com/tasks/task", id: "t1" },
      },
    ])
  })

  it("links the record back from its edit page", () => {
    const crumbs = crumbsFor("/data/a.example.com/tasks/task/t1/edit")
    expect(crumbs.at(-2)?.to).toBe("/data/a.example.com/tasks/task/t1")
    expect(crumbs.at(-1)).toEqual({ label: "Edit" })
    expect(crumbsFor("/data/a.example.com/tasks/task/new").at(-1)).toEqual({
      label: "New task",
    })
  })

  it("reads a provider and a tool under their pages", () => {
    expect(
      crumbsFor("/providers/providers.substrate.reamde.dev/google")
    ).toEqual([
      { label: "Providers", to: "/providers" },
      { label: "Google", provider: "google" },
    ])
    expect(
      crumbsFor("/providers/providers.substrate.reamde.dev/google", true)
    ).toEqual([
      { label: "Providers", to: "/providers" },
      { label: "providers.substrate.reamde.dev/google", mono: true },
    ])
    expect(crumbsFor("/tools/a.example.com/notes/stats")).toEqual([
      { label: "Tools", to: "/tools" },
      { label: "Stats" },
    ])
    expect(crumbsFor("/tools/a.example.com/notes/savenote")).toEqual([
      { label: "Tools", to: "/tools" },
      { label: "Save note" },
    ])
    expect(
      crumbsFor("/tools/providers.substrate.reamde.dev/google/synccontacts")
    ).toEqual([
      { label: "Tools", to: "/tools" },
      { label: "Google Contacts sync" },
    ])
  })

  it("reads an actor under History, by name unless technical", () => {
    seedActors()
    expect(crumbsFor("/actors/act-person")).toEqual([
      { label: "History", to: "/history" },
      { label: "You" },
    ])
    expect(crumbsFor("/actors/act-person", true)).toEqual([
      { label: "History", to: "/history" },
      { label: "act-person", mono: true },
    ])
  })

  it("keeps an authority and a package page under All data, in words", () => {
    expect(crumbsFor("/data/a.example.com")).toEqual([
      { label: "All data", to: "/data" },
      { label: "a.example.com" },
    ])
    expect(crumbsFor("/data/a.example.com/tasks")).toEqual([
      { label: "All data", to: "/data" },
      { label: "a.example.com", to: "/data/a.example.com" },
      { label: "Tasks package" },
    ])
    expect(crumbsFor("/data/providers.substrate.reamde.dev/google")).toEqual([
      { label: "All data", to: "/data" },
      {
        label: "From providers",
        to: "/data/providers.substrate.reamde.dev",
      },
      { label: "Google", provider: "google" },
    ])
  })

  it("spells an authority and a package as themselves in technical mode", () => {
    expect(crumbsFor("/data/a.example.com/tasks", true)).toEqual([
      { label: "All data", to: "/data" },
      { label: "a.example.com", to: "/data/a.example.com", mono: true },
      { label: "tasks", mono: true },
    ])
  })
})

describe("pageTitle", () => {
  it("names the page, then what it sits in", () => {
    expect(pageTitle(crumbsFor("/settings"))).toBe("Settings")
    expect(
      pageTitle(crumbsFor("/providers/providers.substrate.reamde.dev/google"))
    ).toBe("Google · Providers")
    expect(
      pageTitle(
        crumbsFor("/data/a.example.com/tasks/task/t1"),
        "Test the landing page"
      )
    ).toBe("Test the landing page · Tasks")
    expect(
      pageTitle(crumbsFor("/data/substrate.reamde.dev/health/workout"))
    ).toBe("Workouts · Health")
  })

  it("reads an untitled record, and a page the shell does not know", () => {
    expect(pageTitle(crumbsFor("/data/a.example.com/tasks/task/t1"))).toBe(
      "Untitled task · Tasks"
    )
    expect(pageTitle(crumbsFor("/nowhere"))).toBe("Substrate")
  })
})

describe("pageContainerOverflow", () => {
  it("clips the outer page container on /agents while keeping other routes scrollable", () => {
    expect(pageContainerOverflow("/agents")).toBe("overflow-hidden")
    expect(pageContainerOverflow("/agents/")).toBe("overflow-hidden")
    expect(pageContainerOverflow("/agents/helper")).toBe("overflow-auto")
    expect(pageContainerOverflow("/data")).toBe("overflow-auto")
    expect(pageContainerOverflow("/")).toBe("overflow-auto")
  })
})
