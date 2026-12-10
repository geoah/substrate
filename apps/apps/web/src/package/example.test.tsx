import { SubstrateClient } from "@substrate/client"
import { act } from "react"
import { createRoot, type Root } from "react-dom/client"
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest"
// eslint-disable-next-line no-restricted-imports -- apps-web does not depend on @substrate/testing, and adding it would change the lockfile
import { FakeSubstrate, until } from "../../../../kit/web/testing/src/index"
import { AppRenderer, createToolProvider, loadLibrary } from "../runtime"
import { KIND_KIND } from "../runtime/declarations"
import { BOOKS_EXAMPLE } from "./builder"

// The app builder's worked example, used as a person uses it, over a fake
// substrate. A builder copies what the example does, so what it does wrong
// is done wrong in every app: these are the ways it once did.

const BOOK = "~/library/book"

let fake: FakeSubstrate
let host: HTMLDivElement
// A sheet is drawn in the page's body, outside the renderer's own element,
// so what is drawn is looked for in the page.
const page = document.body
let root: Root

;(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true

beforeAll(async () => {
  await loadLibrary("openui-intelligent")
}, 30_000)

beforeEach(async () => {
  fake = new FakeSubstrate()
  // The fake answers every read and every write to a record it is given
  // the id of. A create under an id the server picks is answered here.
  let made = 0
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const asked = input instanceof Request ? input : new Request(input, init)
      if (
        asked.method !== "POST" ||
        new URL(asked.url).pathname !== "/api/v1/records"
      )
        return fake.fetch(input, init)
      const body = (await asked.clone().json()) as {
        kind: string
        properties: Record<string, unknown>
      }
      const record = fake.seed(body.kind, `made-${++made}`, body.properties)
      return new Response(JSON.stringify(record), {
        status: 201,
        headers: { "content-type": "application/json" },
      })
    }
  )
  vi.stubGlobal(
    "matchMedia",
    (query: string) =>
      ({
        matches: false,
        media: query,
        addEventListener() {},
        removeEventListener() {},
        addListener() {},
        removeListener() {},
      }) as unknown as MediaQueryList
  )
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  fake.seed(KIND_KIND, BOOK, {
    properties: {
      name: { type: "string" },
      author: { type: "string" },
      cover: { type: "url" },
      status: {
        type: "enum",
        values: [{ value: "want" }, { value: "reading" }, { value: "read" }],
      },
      rating: { type: "int" },
      finishedDate: { type: "date" },
      notes: { type: "text" },
      tags: { type: "string", repeated: true },
    },
  })
  fake.seed(BOOK, "b1", {
    name: "Piranesi",
    author: "Susanna Clarke",
    status: "reading",
    rating: 4,
    tags: ["fantasy"],
  })
  fake.seed(BOOK, "b2", {
    name: "Kindred",
    author: "Octavia E. Butler",
    status: "read",
    finishedDate: "2026-09-08",
  })
  host = document.createElement("div")
  document.body.append(host)
  root = createRoot(host)
  const client = new SubstrateClient(fake.origin, "tok")
  await act(async () => {
    root.render(
      <AppRenderer
        program={BOOKS_EXAMPLE}
        toolProvider={createToolProvider(client)}
      />
    )
  })
  await waitFor(() => rows().length === 2, "the two books")
})

afterEach(async () => {
  await act(async () => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

async function waitFor(check: () => boolean, what: string) {
  await act(async () => {
    await until(check, 3000, what)
  })
}

const all = <T extends Element>(selector: string) => [
  ...page.querySelectorAll<T>(selector),
]
const rows = () => all<HTMLElement>(".sa-records .sa-record")
/** A button, tab or radio by the words on it or its label. */
const control = (name: string, within: ParentNode = page) =>
  [
    ...within.querySelectorAll<HTMLElement>("button, [role=tab], [role=radio]"),
  ].find(
    (el) =>
      el.textContent?.trim() === name || el.getAttribute("aria-label") === name
  )
const press = (name: string, within?: ParentNode) =>
  act(async () => {
    const el = control(name, within)
    if (!el) throw new Error(`nothing to press named ${name}`)
    el.click()
  })
/** A screen of the bar, whose tab may carry a count after its name. */
const screen = (name: string) =>
  act(async () =>
    all<HTMLElement>('.sa-dock [role="tab"]')
      .find((t) => t.textContent?.startsWith(name))!
      .click()
  )
const sheet = () => page.querySelector<HTMLElement>(".sa-dialog-sheet")
const openBook = async (name: string) => {
  await act(async () =>
    rows()
      .find((r) => r.textContent?.includes(name))!
      .querySelector<HTMLButtonElement>(".sa-record-tap")!
      .click()
  )
  await waitFor(
    () => sheet()?.querySelector(".sa-rating") != null,
    `the sheet of ${name}`
  )
}
const field = (placeholder: string) =>
  page.querySelector<HTMLInputElement>(`input[placeholder="${placeholder}"]`)!
function type(input: HTMLInputElement, value: string) {
  Object.getOwnPropertyDescriptor(
    HTMLInputElement.prototype,
    "value"
  )!.set!.call(input, value)
  input.dispatchEvent(new Event("input", { bubbles: true }))
}

describe("the worked example, in use", () => {
  it("shows a book's own rating from the Reading screen", async () => {
    await screen("Reading")
    await waitFor(
      () => rows().length === 1 && rows()[0].textContent.includes("Piranesi"),
      "what is being read"
    )
    await openBook("Piranesi")
    expect(sheet()!.querySelectorAll(".sa-star-on")).toHaveLength(4)
  })

  it("opens an empty form for a new book after an edit was cancelled", async () => {
    await openBook("Piranesi")
    await press("Edit", sheet()!)
    await waitFor(
      () => field("The book's title")?.value === "Piranesi",
      "the form, filled"
    )
    expect(page.querySelector(".sa-dialog-title")?.textContent).toBe(
      "Edit the book"
    )
    expect(all(".sa-tag-text").map((t) => t.textContent)).toEqual(["fantasy"])
    await press("Cancel")
    await press("Add a book")
    await waitFor(
      () =>
        page.querySelector(".sa-dialog-title")?.textContent === "Add a book",
      "the form, for a new book"
    )
    expect(field("The book's title").value).toBe("")
    expect(all(".sa-tag-text")).toHaveLength(0)
  })

  it("asks before it deletes, and then does", async () => {
    await openBook("Kindred")
    await press("Delete", sheet()!)
    expect(sheet()!.textContent).toContain("Delete this book?")
    expect(fake.live(BOOK, "b2")).toBeDefined()
    await press("Keep", sheet()!)
    expect(sheet()!.textContent).not.toContain("Delete this book?")
    await press("Delete", sheet()!)
    await press("Delete", sheet()!)
    await waitFor(() => !fake.live(BOOK, "b2"), "the delete")
    // The sheet closed and the list followed, with no query run by hand.
    await waitFor(
      () => sheet() === null && rows().length === 1,
      "the list without it"
    )
  })

  it("adds a book with its tags as a list, and the list shows it by itself", async () => {
    await press("Add a book")
    await waitFor(() => field("The book's title") != null, "the form")
    await act(async () => type(field("The book's title"), "Exhalation"))
    const tags = page.querySelector<HTMLInputElement>(".sa-tags-input")!
    await act(async () => type(tags, "short stories"))
    await act(async () => {
      tags.dispatchEvent(
        new KeyboardEvent("keydown", {
          key: "Enter",
          bubbles: true,
          cancelable: true,
        })
      )
    })
    // What other books are tagged with is offered.
    await press("fantasy")
    await press("Add the book")
    await waitFor(() => rows().length === 3, "the new book in the list")
    const added = [...fake.records.values()].find(
      (r) => r.kind === BOOK && r.properties.name === "Exhalation"
    )
    expect(added?.properties.tags).toEqual(["short stories", "fantasy"])
    expect(added?.properties.status).toBe("want")
  })

  it("keeps a sheet open over a refused write and says why in it", async () => {
    await openBook("Piranesi")
    // The record goes while its sheet is open: the write has nothing to change.
    fake.records.get(`${BOOK}/b1`)!.deletedAt = "2026-11-24T00:00:00Z"
    await act(async () =>
      sheet()!
        .querySelector<HTMLButtonElement>('[aria-label="2 of 5"]')!
        .click()
    )
    await waitFor(
      () => sheet()?.querySelector(".sa-dialog-refusal") != null,
      "the refusal, in the sheet"
    )
    expect(sheet()!.querySelector(".sa-dialog-refusal")!.textContent).toContain(
      "That change wasn't saved"
    )
  })
})
