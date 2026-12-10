import * as intelligent from "@openuidev/intelligent-ui-library"
import { createParser } from "@openuidev/lang-core"
import { act, createElement } from "react"
import { createRoot } from "react-dom/client"
import { describe, expect, it } from "vitest"
import own from "../../package.json"
import { COMPONENTS_VERSION } from "./components"
import {
  DEFAULT_LIBRARY,
  LIBRARY_IDS,
  LIBRARY_META,
  isLibraryId,
  libraryMetaOf,
  loadLibrary,
  peekLibrary,
} from "./libraries"
import { SAMPLE_PROGRAM } from "./sample"
import {
  DASHBOARD_DARK_THEME,
  DASHBOARD_LIGHT_THEME,
  INTELLIGENT_DARK_THEME,
  INTELLIGENT_LIGHT_THEME,
} from "./theme"

const installed = import.meta.glob<{ name: string; version: string }>(
  "../../node_modules/@openuidev/{react-lang,lang-core,dashboard-library,intelligent-ui-library}/package.json",
  { eager: true, import: "default" }
)

/** The components Substrate Apps adds to OpenUI's page library. */
const OWN = [
  "Tabs",
  "Tab",
  "Dialog",
  "Records",
  "RecordItem",
  "Chips",
  "Island",
  "Rating",
  "Tags",
  "Progress",
  "Facts",
  "Notice",
  "Empty",
]

describe("the component libraries", () => {
  it("are pinned exactly, at the versions installed", () => {
    const found = Object.values(installed)
    expect(found.map((p) => p.name).sort()).toEqual([
      "@openuidev/dashboard-library",
      "@openuidev/intelligent-ui-library",
      "@openuidev/lang-core",
      "@openuidev/react-lang",
    ])
    for (const pkg of found) {
      const pin = own.dependencies[pkg.name as keyof typeof own.dependencies]
      expect(pin, pkg.name).toMatch(/^\d+\.\d+\.\d+$/)
      expect(pkg.version, pkg.name).toBe(pin)
    }
    // OpenUI's default library, which apps were first built in, is gone.
    expect(own.dependencies).not.toHaveProperty("@openuidev/react-ui")
  })

  it("name the packages they are made of, and the components added, in their version", () => {
    const page = own.dependencies["@openuidev/intelligent-ui-library"]
    expect(LIBRARY_META["openui-intelligent"].version).toBe(
      `${page}+apps.${COMPONENTS_VERSION}`
    )
    expect(LIBRARY_META["openui-dashboard"].version).toBe(
      `${own.dependencies["@openuidev/dashboard-library"]}+functions.${page}+apps.${COMPONENTS_VERSION}`
    )
  })

  it("are two, each with its root, a label and a provider for its theme", async () => {
    expect(LIBRARY_IDS).toEqual(["openui-intelligent", "openui-dashboard"])
    expect(LIBRARY_IDS.map((id) => LIBRARY_META[id].root)).toEqual([
      "Col",
      "Dashboard",
    ])
    expect(LIBRARY_IDS.map((id) => LIBRARY_META[id].label)).toEqual([
      "App",
      "Dashboard",
    ])
    for (const id of LIBRARY_IDS) {
      const drawn = await loadLibrary(id)
      expect(drawn.id).toBe(id)
      expect(drawn.root in drawn.library.components, id).toBe(true)
      expect(drawn.blurb.length).toBeGreaterThan(20)
      expect(typeof drawn.Theme).toBe("function")
      expect(peekLibrary(id)).toBe(drawn)
    }
    expect(DEFAULT_LIBRARY).toBe("openui-intelligent")
  }, 30_000)

  it("applies Substrate Apps' purple accent through both OpenUI theme providers", async () => {
    expect(INTELLIGENT_LIGHT_THEME.interactiveAccentDefault).toBe("#6E56CF")
    expect(INTELLIGENT_LIGHT_THEME.textAccentPrimary).toBe("#FFFFFF")
    expect(INTELLIGENT_DARK_THEME.interactiveAccentDefault).toBe("#A594F9")
    expect(DASHBOARD_LIGHT_THEME.accent).toBe("#6E56CF")
    expect(DASHBOARD_DARK_THEME.accent).toBe("#A594F9")

    ;(
      globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
    ).IS_REACT_ACT_ENVIRONMENT = true
    const host = document.createElement("div")
    document.body.append(host)
    const root = createRoot(host)
    const dashboard = await loadLibrary("openui-dashboard")
    await act(async () => {
      root.render(
        createElement(dashboard.Theme, {
          mode: "light",
          children: createElement("div", { "data-probe": "" }),
        })
      )
    })
    const themed = host.querySelector<HTMLElement>("[style]")
    expect(themed?.getAttribute("style")).toContain("#6E56CF")
    await act(async () => root.unmount())
    host.remove()
  })

  it("add what an app over records needs to OpenUI's page library", async () => {
    const app = (await loadLibrary("openui-intelligent")).library.components
    for (const name of OWN) expect(name in app, name).toBe(true)
    // The page library's own are all still there, so a program written
    // for it alone still parses.
    for (const name of ["Col", "Grid", "Pressable", "DatePicker", "Flashcard"])
      expect(name in app, name).toBe(true)
    // Its Image is replaced by one that asks the substrate, under the
    // same name and the same arguments in the same order.
    expect(app.Image.description).toContain("through the owner's substrate")
    expect(Object.keys(app.Image.props.shape)).toEqual([
      "src",
      "alt",
      "aspectRatio",
      "radius",
      "fit",
    ])
  })

  it("let a dashboard's card hold a list of records and a notice", async () => {
    const dashboard = await loadLibrary("openui-dashboard")
    for (const name of ["Records", "RecordItem", "Image", "Notice"])
      expect(name in dashboard.library.components, name).toBe(true)
    // A dashboard changes nothing, so it gets none of what edits.
    for (const name of ["Dialog", "Tabs", "Chips", "Island", "Rating"])
      expect(name in dashboard.library.components, name).toBe(false)
    const card = dashboard
      .prompt()
      .split("\n")
      .find((line) => line.startsWith("Card("))
    expect(card).toMatch(/content: \([^)]*\| Records \| Notice\)\[\]/)
    const program = `root = Dashboard([Section("", [Row([Card("On loan", [Records([RecordItem("Dune", "Frank Herbert", [Image("", "Dune", 0.66)], "Due Nov 30")]), Notice("Three of 103", "Only books lent out are listed.")])])])])`
    const parsed = createParser(
      dashboard.library.toJSONSchema(),
      dashboard.root
    ).parse(program)
    expect(parsed.meta.errors).toEqual([])
    expect(parsed.root?.typeName).toBe("Dashboard")
  })

  it("print a bound value as a $variable in the builder's prompt", async () => {
    const text = (await loadLibrary("openui-intelligent")).prompt()
    const line = (name: string) =>
      text.split("\n").find((l) => l.startsWith(`${name}(`)) ?? ""
    expect(line("Tabs")).toContain("value?: $binding<string>")
    expect(line("Dialog")).toContain("open: $binding<boolean>")
    expect(line("Rating")).toContain("value: $binding<number>")
    expect(line("Chips")).toContain("value: $binding<string>")
  })

  it("both read the clock and group rows with OpenUI's own functions", async () => {
    for (const id of LIBRARY_IDS) {
      const functions = (await loadLibrary(id)).library.functions ?? {}
      for (const name of [
        "Today",
        "AddDays",
        "DaysBetween",
        "FormatDate",
        "Between",
        "GroupBy",
        "Bucket",
        "Plural",
      ])
        expect(name in functions, `${id} @${name}`).toBe(true)
    }
    const today = (await loadLibrary("openui-intelligent")).library.functions
      ?.Today
    expect(String(today?.fn([]))).toMatch(/^\d{4}-\d{2}-\d{2}$/)
  })

  it("give the dashboard no function whose name one of its components holds", async () => {
    // Split is a tile's chart in the dashboard library.
    const dashboard = (await loadLibrary("openui-dashboard")).library
    expect("Split" in dashboard.components).toBe(true)
    expect("Split" in (dashboard.functions ?? {})).toBe(false)
  })

  it("replace two of the page library's components argument for argument", async () => {
    // A program's arguments are positional: a replacement whose props
    // came in another order would read a stored program wrongly.
    const appLibrary = await loadLibrary("openui-intelligent")
    const app = appLibrary.library.components
    const keys = (c: { props: unknown }) =>
      Object.keys((c.props as { shape: Record<string, unknown> }).shape)
    for (const name of ["Image", "Popover"]) {
      expect(app[name], name).not.toBe(intelligent.library.components[name])
      expect(keys(app[name]), name).toEqual(
        keys(intelligent.library.components[name])
      )
    }
    // And the prompt prints the replaced Popover as the kit's own.
    const line = (text: string) =>
      text.split("\n").find((l) => l.startsWith("Popover(")) ?? ""
    expect(line(appLibrary.prompt())).toBe(line(intelligent.library.prompt()))
  })

  it("leave out what reaches a third party", async () => {
    const app = (await loadLibrary("openui-intelligent")).library.components
    expect("HtmlView" in app).toBe(false)
    expect("YouTube" in app).toBe(false)
  })

  it("draw a record that names no library with the app one, and know one that is gone", () => {
    expect(libraryMetaOf(undefined).id).toBe("openui-intelligent")
    expect(libraryMetaOf("").id).toBe("openui-intelligent")
    expect(libraryMetaOf("openui-dashboard").id).toBe("openui-dashboard")
    expect(isLibraryId("openui-intelligent")).toBe(true)
    // OpenUI's default library, which earlier builds saved apps in.
    expect(isLibraryId("openui")).toBe(false)
    expect(libraryMetaOf("openui").id).toBe("openui-intelligent")
    expect(isLibraryId(null)).toBe(false)
    // A name every object has is no library's.
    for (const inherited of ["constructor", "toString", "__proto__"]) {
      expect(isLibraryId(inherited), inherited).toBe(false)
      expect(libraryMetaOf(inherited).id).toBe("openui-intelligent")
    }
  })

  it("draw the sample of an app with no program without a problem", async () => {
    const app = await loadLibrary(DEFAULT_LIBRARY)
    const parsed = createParser(app.library.toJSONSchema(), app.root).parse(
      SAMPLE_PROGRAM
    )
    expect(parsed.meta.errors).toEqual([])
    expect(parsed.meta.unresolved).toEqual([])
    expect(parsed.meta.orphaned).toEqual([])
  })
})
