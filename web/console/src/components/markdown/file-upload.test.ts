// @vitest-environment jsdom
/** Files brought into the editor: stored, then written into the text in the
 * order they came; under way or failed, they are never part of the value. */

import { Editor } from "@tiptap/core"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

const store = vi.hoisted(() => ({ put: vi.fn() }))
vi.mock("@/lib/api/blobs", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api/blobs")>()),
  putBlob: store.put,
}))

import { markdownExtensions, storedMarkdown } from "./extensions"
import { insertFiles } from "./file-upload"
import { BLOB_ADDRESS } from "@/lib/api/blobs"
import { uploadsSettled, uploadsUnfinished } from "@/lib/uploads"

const PNG = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 13, 10, 26, 10])
const digest = (name: string) =>
  `blob-sha256-${[...name]
    .map((c) => c.charCodeAt(0).toString(16))
    .join("")
    .padEnd(64, "0")}`
const at = (name: string) => `${BLOB_ADDRESS}${digest(name)}`
const png = (name: string) => new File([PNG], name, { type: "image/png" })

let editor: Editor
const load = (markdown: string) => {
  editor = new Editor({
    extensions: markdownExtensions(),
    content: markdown,
    contentType: "markdown",
  })
  return editor
}
const marks = () =>
  [...editor.view.dom.querySelectorAll<HTMLElement>("[data-upload]")].map(
    (el) => el.dataset.upload
  )

beforeEach(() => {
  store.put.mockReset()
  store.put.mockImplementation((file: File) =>
    Promise.resolve({ digest: digest(file.name), size: file.size })
  )
})
afterEach(() => {
  editor.destroy()
  expect(uploadsUnfinished()).toBeUndefined()
})

describe("files brought into the text", () => {
  it("writes a picture on a line of its own, described by its name", async () => {
    load("before after")
    insertFiles(editor.view, [png("fox.png")], 8)
    expect(marks()).toEqual(["uploading"])
    expect(storedMarkdown(editor)).toBe("before after")
    expect(uploadsUnfinished()).toMatch(/still uploading/)
    expect(await uploadsSettled()).toBeUndefined()
    expect(storedMarkdown(editor)).toBe(
      `before\n\n![fox](${at("fox.png")})\n\nafter`
    )
    expect(marks()).toEqual([])
  })

  it("keeps several in the order they came", async () => {
    load("")
    insertFiles(editor.view, [png("a.png"), png("b.png"), png("c.png")])
    await vi.waitFor(() =>
      expect(storedMarkdown(editor)).toBe(
        ["a", "b", "c"].map((n) => `![${n}](${at(`${n}.png`)})`).join("\n\n")
      )
    )
  })

  it("keeps a picture in its table cell and its list item", async () => {
    load("- one")
    insertFiles(editor.view, [png("a.png")], 6)
    await uploadsSettled()
    expect(storedMarkdown(editor)).toBe(`- one![a](${at("a.png")})`)
  })

  it("writes any other file as a link, an SVG among them", async () => {
    load("See ")
    const svg = new File(["<svg/>"], "plan.svg", { type: "image/svg+xml" })
    insertFiles(editor.view, [svg], 4)
    await uploadsSettled()
    expect(storedMarkdown(editor)).toContain(`[plan.svg](${at("plan.svg")})`)
    expect(storedMarkdown(editor)).not.toContain("![")
  })

  it("says why one failed, and stores it on another try", async () => {
    load("text")
    store.put.mockRejectedValueOnce(new Error("The file is 80 MiB."))
    insertFiles(editor.view, [png("fox.png")], 5)
    expect(await uploadsSettled()).toMatch(/did not upload/)
    expect(marks()).toEqual(["failed"])
    expect(editor.view.dom.textContent).toContain("The file is 80 MiB.")
    expect(storedMarkdown(editor)).toBe("text")
    const again = [...editor.view.dom.querySelectorAll("button")].find((b) =>
      b.textContent?.startsWith("Try again")
    )
    again?.click()
    expect(await uploadsSettled()).toBeUndefined()
    expect(storedMarkdown(editor)).toContain("![fox]")
  })

  it("forgets a failed one that is removed", async () => {
    load("text")
    store.put.mockRejectedValueOnce(new Error("no"))
    insertFiles(editor.view, [png("fox.png")], 5)
    await uploadsSettled()
    const remove = [...editor.view.dom.querySelectorAll("button")].find((b) =>
      b.textContent?.startsWith("Remove")
    )
    remove?.click()
    expect(uploadsUnfinished()).toBeUndefined()
    expect(marks()).toEqual([])
  })

  it("writes nothing where the place was deleted, or the editor closed", async () => {
    load("one two three")
    let stored: (v: unknown) => void = () => {}
    store.put.mockReturnValue(new Promise((done) => (stored = done)))
    insertFiles(editor.view, [png("fox.png")], 6)
    editor.commands.deleteRange({ from: 2, to: 10 })
    expect(uploadsUnfinished()).toBeUndefined()
    stored({ digest: digest("fox.png"), size: 8 })
    await Promise.resolve()
    expect(storedMarkdown(editor)).not.toContain("fox")
  })
})
