import { expect, it } from "vitest"

import type { SubstrateRecord } from "./api/types"
import {
  changesCheckout,
  repositoryFields,
  repositoryProperties,
} from "./repository-form"

const row = (properties: Record<string, unknown>) =>
  ({ id: "r", version: 3, properties }) as unknown as SubstrateRecord

it("takes a GitHub link and writes only what was filled in", () => {
  expect(
    repositoryProperties({
      ...repositoryFields(),
      address: " https://github.com/example/shop.git ",
      setupCommand: "npm ci\n",
      setupInputs: "package-lock.json\n\n mise.toml ",
      setupMinutes: "45",
    })
  ).toEqual({
    label: "example/shop",
    repository: "example/shop",
    base: "main",
    directory: ".",
    setupCommand: "npm ci",
    setupInputs: ["package-lock.json", "mise.toml"],
    setupMinutes: 45,
  })
})

it("writes only what was changed, and removes what was emptied", () => {
  const saved = row({
    label: "Shop",
    repository: "example/shop",
    base: "main",
    directory: "web",
    setup: "Read the guide",
    setupCommand: "npm ci\n",
    checkCommand: "npm test",
    setupMinutes: 20,
  })
  expect(repositoryProperties(repositoryFields(saved), saved)).toEqual({})
  expect(
    repositoryProperties(
      { ...repositoryFields(saved), checkCommand: "", setupMinutes: "" },
      saved
    )
  ).toEqual({ checkCommand: null, setupMinutes: null })
})

it("knows a change of the code from a change of a command", () => {
  const saved = row({
    label: "example/shop",
    repository: "example/shop",
    base: "main",
    directory: ".",
  })
  const fields = repositoryFields(saved)
  const link = "https://github.com/example/shop"
  expect(changesCheckout({ ...fields, address: link }, saved)).toBe(false)
  expect(changesCheckout({ ...fields, checkCommand: "x" }, saved)).toBe(false)
  expect(changesCheckout({ ...fields, base: "next" }, saved)).toBe(true)
  const folder = { ...fields, scope: "folder" as const, directory: "web" }
  expect(changesCheckout(folder, saved)).toBe(true)
  // The name follows the address unless it was given one.
  expect(
    repositoryProperties({ ...fields, address: "example/store" }, saved)
  ).toEqual({ label: "example/store", repository: "example/store" })
})

it.each([
  [{ address: "shop" }, /owner\/name/],
  [{ base: " " }, /branch/],
  [{ setupMinutes: "0" }, /1 to 180/],
  [{ scope: "folder" as const, directory: "../up" }, /relative folder/],
])("refuses %o", (part, message) => {
  expect(() =>
    repositoryProperties({
      ...repositoryFields(),
      address: "example/shop",
      ...part,
    })
  ).toThrow(message)
})
