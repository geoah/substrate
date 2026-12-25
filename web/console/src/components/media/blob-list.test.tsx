// @vitest-environment jsdom
/** Files as a table cell and a record page read them, before any bytes. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

vi.mock("@/lib/api/blobs", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/lib/api/blobs")>()),
  fetchBlob: () => new Promise(() => {}),
}))

import { BlobCell, BlobList } from "./blob-list"
import type { BlobInfo } from "@/lib/api/types"

const blob = (name: string, mediaType: string, size = 1024): BlobInfo => ({
  digest: `blob-sha256-${name.length.toString(16).padStart(64, "0")}`,
  name,
  mediaType,
  size,
  status: "stored",
})
const show = (ui: React.ReactNode) =>
  render(
    <QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>
  )

afterEach(cleanup)

describe("a table cell of files", () => {
  it("draws the first pictures and counts the rest", () => {
    const names = ["1.png", "22.jpg", "333.webp", "4444.gif"]
    show(
      <BlobCell
        blobs={[
          blob("plan.pdf", "application/pdf"),
          ...names.map((n) => blob(n, "image/png")),
        ]}
      />
    )
    expect(
      screen.getAllByRole("img").map((el) => el.getAttribute("aria-label"))
    ).toEqual(names.slice(0, 3))
    expect(screen.getByText("+2")).toBeTruthy()
  })

  it("names the first file where none is a picture", () => {
    show(
      <BlobCell
        blobs={[
          blob("logo.svg", "image/svg+xml"),
          blob("plan.pdf", "application/pdf"),
        ]}
      />
    )
    expect(screen.queryByRole("img")).toBeNull()
    expect(screen.getByText("logo.svg")).toBeTruthy()
    expect(screen.getByText("+1")).toBeTruthy()
  })
})

it("reads a list as tiles that open and names that download", () => {
  show(
    <BlobList
      blobs={[
        blob("fox.png", "image/png"),
        blob("huge.png", "image/png", 40 << 20),
        blob("plan.pdf", "application/pdf"),
      ]}
    />
  )
  expect(
    screen.getAllByRole("button").map((b) => b.ariaLabel ?? b.textContent)
  ).toEqual(["Open fox.png full size", "Download", "Download"])
})
