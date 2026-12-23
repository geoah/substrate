// @vitest-environment jsdom
/** Which approvals a chat shows below its transcript. A reply that streams in
 * asks on every token, so the same ones are the same set, and no card is
 * drawn again for it. */

import { renderHook } from "@testing-library/react"
import { expect, it } from "vitest"

import { useApprovalsBelow } from "./approvals-below"

const quiet = { open: ["a"], named: ["b"], busy: false }

function follow(initialProps: Parameters<typeof useApprovalsBelow>[0]) {
  const { result, rerender } = renderHook(useApprovalsBelow, { initialProps })
  return {
    sets: () => result.current,
    words: () => ({
      below: [...result.current.below].join(" "),
      kept: [...result.current.kept].join(" "),
    }),
    rerender,
  }
}

it("keeps its sets while nothing about them changes", () => {
  const { sets, words, rerender } = follow(quiet)
  expect(words()).toEqual({ below: "a b", kept: "" })
  const before = sets()
  rerender({ open: ["a"], named: ["b", "a"], busy: true })
  expect(sets().below).toBe(before.below)
  rerender({ open: ["a", "c"], named: ["b"], busy: true })
  expect(sets().below).not.toBe(before.below)
})

it("keeps an ended one of the run that goes on, until a row names it or the run is over", () => {
  const { words, rerender } = follow({ ...quiet, busy: true })
  expect(words().kept).toBe("a")
  rerender({ open: [], named: ["b"], busy: true })
  expect(words()).toEqual({ below: "b", kept: "a" })
  rerender({ open: ["c"], named: ["b", "a"], busy: true })
  expect(words()).toEqual({ below: "c b a", kept: "c" })
  rerender({ open: [], named: ["b", "a"], busy: false })
  expect(words()).toEqual({ below: "b a", kept: "" })
  // The next run starts with none.
  rerender({ open: [], named: ["b"], busy: true })
  expect(words().kept).toBe("")
})
