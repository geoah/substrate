// @vitest-environment jsdom
/** A standard collection's update, pause and removal live on its All data page
 * (decision record 0238): Providers lists no standard collection, so the
 * update its publisher ships is offered here, or why it is blocked. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import type { BundleUpgrade } from "@/lib/api/types"
import type { BundleRow } from "@/lib/bundles"

import { StandardPackageSection } from "./standard-package"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
  useNavigate: () => vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const ID = "substrate.reamde.dev/clinical"

function row(upgrade?: BundleUpgrade): BundleRow {
  return {
    key: ID,
    id: ID,
    name: "clinical",
    authority: "substrate.reamde.dev",
    package: "clinical",
    installed: true,
    keptBy: "publisher",
    requires: [],
    upgrade,
    catalog: {
      id: ID,
      name: "clinical",
      authority: "substrate.reamde.dev",
      package: "clinical",
      description: "Your medical record.",
      version: 3,
      keptBy: "publisher",
      brings: ["collections"],
      installed: true,
      upgrade,
      closure: {
        kinds: null,
        traits: null,
        functions: null,
        agents: null,
        mappings: null,
        triggers: null,
        records: null,
      },
    },
    status: {
      id: ID,
      name: "clinical",
      authority: "substrate.reamde.dev",
      package: "clinical",
      installed: true,
      enabled: true,
      version: 2,
      accounts: 0,
      functions: 0,
      kinds: 12,
      liveRecords: 40,
    },
  }
}

function mount(r: BundleRow) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <StandardPackageSection row={r} name="Clinical package" />
    </QueryClientProvider>
  )
}

it("says who keeps it up to date, and offers the update it ships", () => {
  mount(row({ available: true, from: 2, to: 3, work: 0, lossy: false }))
  expect(
    screen.getByText(/substrate\.reamde\.dev keeps this package up to date/)
  ).toBeTruthy()
  expect(screen.getByRole("button", { name: "Update" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Pause" })).toBeTruthy()
  expect(screen.getByRole("button", { name: /Remove/ })).toBeTruthy()
})

it("offers no update where there is none", () => {
  mount(row())
  expect(screen.queryByRole("button", { name: "Update" })).toBeNull()
  expect(screen.getByRole("button", { name: "Pause" })).toBeTruthy()
})

// The records in a standard collection are the owner's own, not copies an
// account brought in, so Remove says they go with it.
it("says Remove deletes the records in its collections, yours included", async () => {
  // The list it is drawn from counts no further than one record, so the
  // question names a number only once the package's own status has answered.
  let answer: (response: Response) => void = () => {}
  const fetched = vi.fn<typeof fetch>(
    () => new Promise((resolve) => (answer = resolve))
  )
  vi.stubGlobal("fetch", fetched)
  const listed = row()
  listed.status = { ...listed.status!, liveRecords: 1 }
  mount(listed)
  expect(fetched).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole("button", { name: /Remove/ }))
  const dialog = screen.getByRole("dialog")
  expect(
    within(dialog).getByText(
      /deletes every record in Clinical package’s collections, yours included/
    )
  ).toBeTruthy()
  await waitFor(() => expect(fetched).toHaveBeenCalledTimes(1))
  expect(String(fetched.mock.calls[0][0])).toBe(
    `/api/v1/substrate.reamde.dev/core/bundle/${encodeURIComponent(ID)}/status`
  )
  answer(Response.json({ ...listed.status, liveRecords: 40 }))
  expect(
    await within(dialog).findByText(
      /deletes the 40 records in Clinical package’s collections, yours included/
    )
  ).toBeTruthy()
  expect(within(dialog).queryByText(/Your own records stay/)).toBeNull()
})
