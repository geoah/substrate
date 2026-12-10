import { beforeAll, describe, expect, it } from "vitest"
import { LIBRARY_IDS, loadLibrary } from "../runtime"
import {
  APP_KIND,
  BUILDER_AGENT_ID,
  declarationMatches,
  PACKAGE_ID,
  packageDocuments,
} from "./index"

describe("~/apps", () => {
  beforeAll(async () => {
    await Promise.all(LIBRARY_IDS.map((id) => loadLibrary(id)))
  }, 30_000)

  it("declares its package first, then the app and draft kinds, the chooser and a builder per library, all under ~", async () => {
    const docs = await packageDocuments()
    expect(docs.map((d) => d.metadata.id)).toEqual([
      PACKAGE_ID,
      APP_KIND,
      "~/apps/draft",
      "~/apps/chooser",
      BUILDER_AGENT_ID,
      "~/apps/dashboards",
    ])
    for (const doc of docs) {
      expect(doc.data.authority).toBe("~")
      expect(doc.data.package).toBe("apps")
    }
    const app = docs[1].data
    expect(app.purpose).toBe("internal")
    expect(app.displayTemplate).toBe("{name}")
    const props = app.properties as Record<string, { required?: boolean }>
    expect(
      Object.keys(props)
        .filter((k) => props[k].required)
        .sort()
    ).toEqual(["library", "libraryVersion", "name", "program"])
  })

  it("keeps a builder's draft beside the app, internal and one text long", async () => {
    const draft = (await packageDocuments())[2].data
    expect(draft.purpose).toBe("internal")
    // The server's edit tool takes a string, text or markdown property.
    expect(draft.properties).toEqual({
      program: expect.objectContaining({ type: "text", required: true }),
    })
  })

  it("matches a stored declaration by content, the server's keys aside", async () => {
    const doc = (await packageDocuments())[1]
    const stored = {
      ...JSON.parse(JSON.stringify(doc.data)),
      version: 7,
      source: "installed",
      title: "app",
    }
    expect(declarationMatches(doc, stored)).toBe(true)
    const changed = JSON.parse(JSON.stringify(stored))
    changed.properties.name.description = "something else"
    expect(declarationMatches(doc, changed)).toBe(false)
    const dropped = JSON.parse(JSON.stringify(stored))
    delete dropped.properties.icon
    expect(declarationMatches(doc, dropped)).toBe(false)
  })
})
