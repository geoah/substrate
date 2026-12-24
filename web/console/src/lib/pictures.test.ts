import { describe, expect, it } from "vitest"

import { maybePicture, pictureType } from "./pictures"

const bytes = (text: string) =>
  Uint8Array.from(text, (c) => c.charCodeAt(0)).buffer

describe("which files are drawn", () => {
  it.each([
    ["\x89PNG\r\n\x1a\n....", "image/png"],
    ["\xff\xd8\xff\xe0", "image/jpeg"],
    ["GIF89a..", "image/gif"],
    ["RIFF\x01\x02\x03\x04WEBPVP8 ", "image/webp"],
    ["\0\0\0\x1cftypavif\0\0\0\0mif1", "image/avif"],
    ["\0\0\0\x1cftypmif1\0\0\0\0avifmiaf", "image/avif"],
    ["\0\0\0\x18ftypheic\0\0\0\0mif1heic", undefined],
    ['<svg xmlns="http://www.w3.org/2000/svg"/>', undefined],
    ["%PDF-1.7", undefined],
    ["", undefined],
  ])("%j is %s", (head, type) => {
    expect(pictureType(bytes(head))).toBe(type)
  })

  it("asks for the bytes only of a file that may be one", () => {
    expect(maybePicture({ mediaType: "image/png" })).toBe(true)
    expect(maybePicture({})).toBe(true)
    expect(maybePicture({ mediaType: "image/svg+xml" })).toBe(false)
    expect(maybePicture({ mediaType: "application/pdf" })).toBe(false)
  })
})
