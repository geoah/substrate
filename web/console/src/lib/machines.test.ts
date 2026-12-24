import { describe, expect, it } from "vitest"

import {
  authorizeKeyCommand,
  environmentNeeds,
  environmentSecrets,
  environmentStanding,
  fingerprintCommand,
  hostKeyFingerprint,
  machineHardware,
  machineRuntimes,
  machineStanding,
  preparationReport,
  sameSettings,
  secretsWords,
  WORK_TOOLS,
} from "./machines"
import { sandboxAction } from "./sandbox"

const row = (properties: Record<string, unknown>) => ({ properties })
const GB = 1024 ** 3

it("gives a new grant what a helper’s work needs, each with a name", () => {
  expect(WORK_TOOLS).toContain("workspace_take")
  expect(WORK_TOOLS.filter((tool) => !sandboxAction(tool))).toEqual([])
})

describe("how a machine stands", () => {
  it.each([
    [{ enabled: true, status: "connected" }, "Connected"],
    [{ enabled: true, status: "confirm" }, "Confirm its key"],
    [{ enabled: true, status: "error" }, "Not connected"],
    [{ enabled: true, status: "waiting" }, "Waiting"],
    [{ enabled: true }, "Waiting"],
    [{ enabled: false, status: "connected" }, "Paused"],
    // The server keeps ‘waiting’ for a machine that will call again.
    [
      { connect: "agent", enabled: true, status: "waiting", lastSeen: "2030" },
      "Not connected",
    ],
    [
      { connect: "ssh", enabled: true, status: "waiting", lastSeen: "2030" },
      "Waiting",
    ],
  ])("%o is %s", (properties, word) => {
    expect(machineStanding(row(properties)).word).toBe(word)
  })

  it("names its hardware and leaves out what it has not reported", () => {
    const machine = { cpus: 8, memoryBytes: 16 * GB, diskFreeBytes: 40 * GB }
    expect(machineHardware(row({ machine }))).toBe(
      "8 processors, 16 GB memory, 40 GB free"
    )
    expect(
      machineHardware(row({ machine: { cpus: 1, diskFreeBytes: 1536 * GB } }))
    ).toBe("1 processor, 1.5 TB free")
    expect(machineHardware(row({}))).toBe("")
  })

  it("lists what can run there in one order, with the machine's reasons", () => {
    const runtimes = [
      { name: "host", available: true },
      { name: "docker", available: false, detail: "Docker is not running." },
      { name: "other", available: true },
    ]
    expect(
      machineRuntimes(row({ machine: { runtimes } })).map((r) => [
        r.id,
        r.available,
        r.detail,
      ])
    ).toEqual([
      ["docker", false, "Docker is not running."],
      ["host", true, ""],
    ])
  })
})

describe("how an environment stands", () => {
  it.each([
    [{ enabled: true, status: "preparing" }, "Preparing"],
    [{ enabled: true, status: "ready" }, "Ready"],
    [{ enabled: true, status: "failed" }, "Failed"],
    [{ enabled: true, status: "unreachable" }, "Not reachable"],
    [{ enabled: true }, "Waiting"],
    [{ enabled: false, status: "ready" }, "Paused"],
  ])("%o is %s", (properties, word) => {
    const on = row({ enabled: true })
    expect(environmentStanding(row(properties), on).word).toBe(word)
  })

  it("is paused while its machine is", () => {
    const env = row({ enabled: true, status: "ready" })
    expect(environmentStanding(env, row({ enabled: false })).word).toBe(
      "Paused"
    )
  })

  it("needs its owner as the server says, and only then", () => {
    const on = row({ enabled: true })
    const env = (needs?: unknown, status = "ready") =>
      row({ enabled: true, status, needs })
    expect(environmentStanding(env(["token"]), on).word).toBe("Needs you")
    expect(environmentStanding(env([]), on).word).toBe("Ready")
    expect(environmentStanding(env(["token"], "failed"), on).word).toBe(
      "Failed"
    )
    expect(environmentNeeds(env(["token", "variables"]))).toEqual([
      "variables",
      "token",
    ])
    expect(environmentNeeds(env())).toEqual([])
  })

  it("knows which of its settings hold secrets", () => {
    const from = "substrate.reamde.dev/core/secret/shop"
    expect(
      environmentSecrets(row({ variables: [{ name: "A", value: "1" }] }))
    ).toEqual([])
    const all = environmentSecrets(
      row({ variables: [{ name: "A", from }], checkoutTokenFrom: from })
    )
    expect(secretsWords([all])).toBe("its variables and its key or token")
    expect(secretsWords([["token"]])).toBe("its key or token")
    expect(secretsWords([["token"], ["variables"]])).toBe(
      "their variables and their keys or tokens"
    )
  })

  it("parts the reason of a failure from the output after it", () => {
    const statusDetail =
      "The setup command ended with code 1.\n\nline 1\n\nline 2"
    expect(preparationReport(row({ status: "failed", statusDetail }))).toEqual({
      reason: "The setup command ended with code 1.",
      output: "line 1\n\nline 2",
    })
    expect(
      preparationReport(row({ status: "preparing", statusDetail: "Cloning" }))
    ).toEqual({ reason: "Cloning", output: "" })
  })

  it("takes a new status for no change of the settings", () => {
    const a = row({ label: "Shop", network: true, status: "preparing" })
    const b = row({
      network: true,
      label: "Shop",
      status: "ready",
      needs: ["variables"],
      commit: "a",
    })
    expect(sameSettings(a, b)).toBe(true)
    expect(sameSettings(a, row({ ...b.properties, network: false }))).toBe(
      false
    )
  })
})

describe("the keys of a machine", () => {
  it("prints a host key's fingerprint as ssh-keygen does", async () => {
    // From `ssh-keygen -lf` on this public key.
    const key =
      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcH"
    expect(await hostKeyFingerprint(key)).toBe(
      "SHA256:gNSIRW+2Iyiuvsdp/bgjy38bvWHw6wQm3tuoXrl3WjQ"
    )
    expect(await hostKeyFingerprint("ssh-ed25519 not*base64")).toBe("")
    expect(await hostKeyFingerprint("")).toBe("")
  })

  it("looks up the kind of key that was shown", () => {
    expect(fingerprintCommand("ssh-ed25519 AAAA")).toContain("_ed25519_")
    expect(fingerprintCommand("ecdsa-sha2-nistp256 AAAA")).toContain("_ecdsa_")
    expect(fingerprintCommand("ssh-rsa AAAA")).toContain("_rsa_")
  })

  it("keeps a public key inside its quotes", () => {
    const command = authorizeKeyCommand("ssh-ed25519 AAAA a'; rm -rf ~; '\n")
    expect(command.split("'")).toHaveLength(3)
  })
})
