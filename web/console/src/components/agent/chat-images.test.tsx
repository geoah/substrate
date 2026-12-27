// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { ChatMessage } from "@substrate/chat"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { useState } from "react"
import { Composer } from "./composer"
import { MessageText } from "./message-text"
import { fetchBlob, fetchWebPicture, putBlob } from "@/lib/api/blobs"

const digest = "blob-sha256-" + "ab".repeat(32)
const png = new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]).buffer
vi.mock("@/lib/api/blobs", async (original) => ({
  ...(await original<typeof import("@/lib/api/blobs")>()),
  fetchBlob: vi.fn(async () => png),
  fetchWebPicture: vi.fn(async () => png),
  putBlob: vi.fn(async () => ({ digest })),
}))
vi.mock("@/components/media/use-blob-info", () => ({
  useBlobInfo: () => ({ missing: false }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function show(element: React.ReactNode) {
  vi.stubGlobal(
    "URL",
    class extends URL {
      static override createObjectURL() {
        return "blob:test"
      }
      static override revokeObjectURL() {}
    }
  )
  return render(
    <QueryClientProvider client={new QueryClient()}>
      {element}
    </QueryClientProvider>
  )
}

it("opens web and stored pictures as one gallery and resets zoom between pictures", async () => {
  const url = "https://photos.example.org/cove.png"
  show(
    <MessageText
      text={`![Cove](${url})\n\n![Screenshot](substrate://substrate.reamde.dev/core/blob/${digest})`}
    />
  )
  fireEvent.click(
    await screen.findByRole("button", { name: "Open Cove full size" })
  )
  expect(fetchWebPicture).toHaveBeenCalledWith(url, expect.anything())
  expect(fetchBlob).toHaveBeenCalledWith(digest, expect.anything())
  fireEvent.click(screen.getByRole("button", { name: "Zoom in" }))
  expect(screen.getByText("2×")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Next picture" }))
  expect(screen.getByRole("dialog", { name: "Screenshot" })).toBeTruthy()
  expect(screen.getByText("2 of 2")).toBeTruthy()
  expect(screen.getByText("Fit")).toBeTruthy()
  const viewer = screen.getByRole("dialog").querySelector("img")!
  const fingers = (x: number) => ({
    touches: [
      { clientX: 0, clientY: 10 },
      { clientX: x, clientY: 10 },
    ],
  })
  fireEvent.touchStart(viewer, fingers(50))
  fireEvent.touchMove(viewer, fingers(150))
  fireEvent.touchEnd(viewer)
  expect(screen.getByText("3×")).toBeTruthy()
})

it("keeps stored pictures and web links usable in hosts without a gallery", () => {
  const url = "https://photos.example.org/cove.png"
  render(
    <ChatMessage
      text={`![Cove](${url}) ![Screen](ref:substrate.reamde.dev/core/blob/${digest})`}
      record={({ text }) => text}
      link={({ href, text }) => <a href={href}>{text}</a>}
      picture={({ digest }) => <span>{digest}</span>}
    />
  )
  expect(screen.getByRole("link", { name: "Cove" }).getAttribute("href")).toBe(
    url
  )
  expect(screen.getByText(digest)).toBeTruthy()
  expect(screen.queryByRole("img")).toBeNull()
})

it("allows an image-only message and lets the sender remove it", async () => {
  function Draft() {
    const [images, onImages] = useState<string[]>([])
    return (
      <Composer
        images={images}
        onImages={onImages}
        value=""
        onChange={vi.fn()}
        busy={false}
        onSend={vi.fn()}
      />
    )
  }
  const { container } = show(<Draft />)
  const input = container.querySelector("input[type=file]")!
  const file = {
    name: "snapshot.png",
    type: "image/png",
    size: png.byteLength,
    slice: () => ({ arrayBuffer: async () => png }),
  }
  fireEvent.change(input, { target: { files: [file] } })
  const remove = await screen.findByRole("button", { name: "Remove picture 1" })
  expect(putBlob).toHaveBeenCalledWith(file, {
    name: "snapshot.png",
    mediaType: "image/png",
  })
  const send = screen.getByRole<HTMLButtonElement>("button", {
    name: /^Send/,
  })
  expect(send.disabled).toBe(false)
  fireEvent.click(remove)
  expect(send.disabled).toBe(true)
  fireEvent.change(input, { target: { files: Array(5).fill(file) } })
  expect(screen.getByRole("alert").textContent).toMatch(/four pictures/)
  expect(putBlob).toHaveBeenCalledTimes(1)
})

it("shares the picker and the four-picture limit with external chat hosts", async () => {
  const kit = await import("@substrate/chat")
  expect(kit.chatPictureLimit).toBe(4)
  expect(kit.pictureType(png)).toBe("image/png")
  expect(
    kit.pictureType(new TextEncoder().encode("<svg/>").buffer)
  ).toBeUndefined()
  const file = new File([png], "photo.png", { type: "image/png" })
  Object.defineProperty(file, "slice", {
    value: () => ({ arrayBuffer: async () => png }),
  })
  expect(await kit.prepareChatPicture(file)).toBe(file)
})
