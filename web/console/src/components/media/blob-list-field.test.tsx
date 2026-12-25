// @vitest-environment jsdom
/** Several files on one property: added in the order they were chosen, moved,
 * removed, refused by type, and tried again after a failure. */

import { useState } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

const store = vi.hoisted(() => ({ put: vi.fn() }))
vi.mock("@/lib/api/blobs", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api/blobs")>()),
  putBlob: store.put,
}))

import { BlobListField } from "./blob-list-field"
import type { PropSpec } from "@/lib/record-schema"
import { uploadsSettled, uploadsUnfinished } from "@/lib/uploads"

const digest = (name: string) =>
  `blob-sha256-${[...name]
    .map((c) => c.charCodeAt(0).toString(16))
    .join("")
    .padEnd(64, "0")}`
const file = (name: string, type = "application/pdf") =>
  new File([name], name, { type })

const spec = (mediaTypes?: string[]) =>
  ({
    name: "files",
    label: "Files",
    kind: "blobref",
    repeated: true,
    mediaTypes,
  }) as PropSpec

let held = ""
function Form({ mediaTypes }: { mediaTypes?: string[] }) {
  const [value, setValue] = useState("")
  return (
    <BlobListField
      id="files"
      label="Files"
      spec={spec(mediaTypes)}
      value={value}
      onChange={(next) => {
        held = next
        setValue(next)
      }}
    />
  )
}
const mount = (mediaTypes?: string[]) =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Form mediaTypes={mediaTypes} />
    </QueryClientProvider>
  )
const add = (...files: File[]) =>
  fireEvent.drop(screen.getByRole("group", { name: "Files" }), {
    dataTransfer: { files, types: ["Files"] },
  })
const names = () => held.split("\n").filter(Boolean)

beforeEach(() => {
  held = ""
  store.put.mockReset()
  store.put.mockImplementation((f: File) =>
    Promise.resolve({ digest: digest(f.name), size: f.size, status: "stored" })
  )
})
afterEach(() => {
  cleanup()
  expect(uploadsUnfinished()).toBeUndefined()
})

describe("a list of files", () => {
  it("adds them in order, then moves and removes them", async () => {
    mount()
    add(file("a.pdf"), file("b.pdf"), file("c.pdf"))
    await waitFor(() =>
      expect(names()).toEqual(["a.pdf", "b.pdf", "c.pdf"].map(digest))
    )
    fireEvent.click(screen.getByRole("button", { name: "Move c.pdf up" }))
    expect(names()).toEqual(["a.pdf", "c.pdf", "b.pdf"].map(digest))
    fireEvent.click(screen.getByRole("button", { name: "Remove a.pdf" }))
    expect(names()).toEqual(["c.pdf", "b.pdf"].map(digest))
    expect(
      screen.getByRole("button", { name: "Move c.pdf up" })
    ).toHaveProperty("disabled", true)
  })

  it("does not send a file of a type the property does not take", async () => {
    mount(["image/*"])
    add(file("a.pdf"), file("b.png", "image/png"))
    await waitFor(() => expect(names()).toEqual([digest("b.png")]))
    expect(store.put).toHaveBeenCalledTimes(1)
    expect(screen.getByRole("alert").textContent).toContain(
      "This property takes image/*, and this file is application/pdf."
    )
  })

  it("keeps the save waiting for a file that failed until it is sent", async () => {
    store.put.mockRejectedValueOnce(new Error("network error"))
    mount()
    add(file("a.pdf"))
    expect(await uploadsSettled()).toMatch(/did not upload/)
    expect((await screen.findByRole("alert")).textContent).toContain(
      "network error"
    )
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    await waitFor(() => expect(names()).toEqual([digest("a.pdf")]))
  })

  it("adds nothing once the form is gone", async () => {
    let stored: (v: unknown) => void = () => {}
    store.put.mockReturnValue(new Promise((done) => (stored = done)))
    mount()
    add(file("a.pdf"))
    cleanup()
    expect(uploadsUnfinished()).toBeUndefined()
    stored({ digest: digest("a.pdf"), size: 5, status: "stored" })
    await Promise.resolve()
    expect(names()).toEqual([])
  })
})
