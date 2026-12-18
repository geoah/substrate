import { afterEach, describe, expect, it, vi } from "vitest"

import {
  bootstrapNativeShell,
  changeServer,
  checkForUpdates,
  nativeShell,
  substrateHostname,
  substrateOrigin,
} from "./shell"

const browser = {
  location: {
    origin: "https://substrate.example.com",
    hostname: "substrate.example.com",
  },
} as unknown as Window

const inShell = {
  ...browser,
  location: { origin: "substrate://console", hostname: "console" },
  substrateShell: { platform: "macos", server: "https://ada.example.net:8443" },
} as unknown as Window

describe("shell", () => {
  it("reads the substrate off the page's own origin in a browser", () => {
    expect(nativeShell(browser)).toBeUndefined()
    expect(substrateOrigin(browser)).toBe("https://substrate.example.com")
    expect(substrateHostname(browser)).toBe("substrate.example.com")
  })

  it("reads the substrate the shell names, never the bundle's origin", () => {
    expect(nativeShell(inShell)?.platform).toBe("macos")
    expect(substrateOrigin(inShell)).toBe("https://ada.example.net:8443")
    expect(substrateHostname(inShell)).toBe("ada.example.net")
  })

  it("asks the shell for its server picker, and is quiet without one", () => {
    const postMessage = vi.fn()
    changeServer({
      webkit: { messageHandlers: { substrateShell: { postMessage } } },
    })
    expect(postMessage).toHaveBeenCalledWith({ type: "changeServer" })
    expect(() => changeServer({})).not.toThrow()
  })

  it("asks the shell to check for updates, and is quiet without one", () => {
    const postMessage = vi.fn()
    checkForUpdates({
      webkit: { messageHandlers: { substrateShell: { postMessage } } },
    })
    expect(postMessage).toHaveBeenCalledWith({ type: "checkForUpdates" })
    expect(() => checkForUpdates({})).not.toThrow()
  })
})

describe("bootstrapNativeShell", () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
  })

  it("loads and freezes shell info and session on substrate://console", async () => {
    const postMessage = vi.fn().mockResolvedValue({
      platform: "macos",
      server: "https://ada.example.net:8443",
      version: "1.0.0",
      updates: true,
      appStore: false,
      session: {
        secret: "substrate_tok_bridge",
        repository: "ada.example.net",
        tokenId: "tok-bridge",
      },
    })
    const win = {
      location: { protocol: "substrate:", host: "console" },
      webkit: { messageHandlers: { substrateShell: { postMessage } } },
    }
    const info = await bootstrapNativeShell(win)
    expect(postMessage).toHaveBeenCalledWith({ type: "bootstrap" })
    expect(info?.server).toBe("https://ada.example.net:8443")
    expect(info?.session?.secret).toBe("substrate_tok_bridge")
    expect(Object.isFrozen(info)).toBe(true)
    expect(Object.isFrozen(info?.session)).toBe(true)
  })

  it("populates nativeShell and shellSession when bootstrapped on globalThis", async () => {
    vi.resetModules()
    const fresh = await import("./shell")
    const postMessage = vi.fn().mockResolvedValue({
      platform: "ios",
      server: "https://substrate.example.com",
      session: {
        secret: "substrate_tok_global",
        repository: "ada.example.com",
        tokenId: "tok-global",
      },
    })
    vi.stubGlobal("location", { protocol: "substrate:", host: "console" })
    vi.stubGlobal("webkit", {
      messageHandlers: { substrateShell: { postMessage } },
    })
    await fresh.bootstrapNativeShell()
    expect(fresh.nativeShell(globalThis)?.server).toBe(
      "https://substrate.example.com"
    )
    expect(fresh.shellSession(globalThis)?.secret).toBe("substrate_tok_global")
  })

  it("refuses to call the bridge outside substrate://console", async () => {
    for (const loc of [
      { protocol: "https:", host: "substrate.example.com" },
      { protocol: "data:", host: "" },
      { protocol: "substrate:", host: "evil" },
    ]) {
      const postMessage = vi.fn()
      const info = await bootstrapNativeShell({
        location: loc,
        webkit: { messageHandlers: { substrateShell: { postMessage } } },
      })
      expect(info).toBeUndefined()
      expect(postMessage).not.toHaveBeenCalled()
    }
  })

  it("returns undefined when the bridge rejects", async () => {
    const postMessage = vi.fn().mockRejectedValue(new Error("forbidden"))
    const info = await bootstrapNativeShell({
      location: { protocol: "substrate:", host: "console" },
      webkit: { messageHandlers: { substrateShell: { postMessage } } },
    })
    expect(info).toBeUndefined()
  })
})
