/** The retry policy every console query follows: a busy server's 503 is
 * asked again twice after the Retry-After it names, a re-derivation never,
 * a refused key never, a set-aside repository never, and a definitive
 * refusal never. */

import { describe, expect, it } from "vitest"

import { retryDelay, retryRead } from "./retry"
import { ApiError } from "./types"

const busy = new ApiError("unavailable", "busy", 503, [], [], 2)
const rederiving = new ApiError(
  "unavailable",
  "re-deriving",
  503,
  [],
  [],
  30,
  "observed_rederiving"
)
const refusedKey = new ApiError(
  "unavailable",
  "OpenAI refused this key (401).",
  503,
  [],
  [],
  1,
  "key_refused"
)
const setAside = new ApiError(
  "unavailable",
  "the server found ada.example.com damaged when it started",
  503,
  [],
  [],
  300,
  "set_aside"
)
const invalid = new ApiError("validation", "no", 422, ["aggregate.range: no"])
const offline = new ApiError("network", "offline", 0)

describe("retryRead", () => {
  it("asks a busy server again twice, then stops", () => {
    expect(retryRead(0, busy)).toBe(true)
    expect(retryRead(1, busy)).toBe(true)
    expect(retryRead(2, busy)).toBe(false)
  })

  it("never asks again while the server re-derives, or after a definitive refusal", () => {
    expect(retryRead(0, rederiving)).toBe(false)
    expect(retryRead(0, invalid)).toBe(false)
  })

  it("never asks again for a repository the server set aside", () => {
    expect(retryRead(0, setAside)).toBe(false)
  })

  it("never asks again after the vendor refused the key, however short the Retry-After", () => {
    expect(retryRead(0, refusedKey)).toBe(false)
  })

  it("never waits out a long Retry-After, such as a restart's 30 seconds", () => {
    const restart = new ApiError("unavailable", "restart", 503, [], [], 30)
    expect(retryRead(0, restart)).toBe(false)
    const brief = new ApiError("unavailable", "busy", 503, [], [], 5)
    expect(retryRead(0, brief)).toBe(true)
  })

  it("asks again after transport trouble", () => {
    expect(retryRead(0, offline)).toBe(true)
    expect(retryRead(2, new TypeError("Load failed"))).toBe(true)
    expect(retryRead(3, offline)).toBe(false)
    expect(retryRead(0, new TypeError("fetch failed"))).toBe(true)
  })
})

describe("retryDelay", () => {
  it("waits the Retry-After the server named, else backs off", () => {
    expect(retryDelay(0, busy)).toBe(2000)
    expect(retryDelay(0, offline)).toBe(1000)
    expect(retryDelay(2, offline)).toBe(4000)
    expect(retryDelay(9, offline)).toBe(30_000)
  })
})
