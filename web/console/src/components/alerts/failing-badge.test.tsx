// @vitest-environment jsdom
/** The failing badge on an agent's, a tool's or a provider's page: nothing
 * while the page's triggers are healthy, and a labeled "Failing" pill with
 * how long and which triggers while one of them fails. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { FailingBadge } from "./failing-badge"
import { triggerStatusesQueryOptions } from "@/lib/api/sync"
import type { TriggerStatus } from "@/lib/api/types"

beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.reject(new Error("offline")))
  )
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const BOOM = "widgets.test.dev/widgets/boom"

function status(
  id: string,
  health: string,
  failingSince?: string
): TriggerStatus {
  return {
    id,
    kind: "record",
    callable: BOOM,
    enabled: true,
    head: 10,
    parked: 3,
    pending: 0,
    inFlight: 0,
    health,
    failingSince,
  }
}

function renderBadge(statuses: TriggerStatus[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(triggerStatusesQueryOptions.queryKey, statuses)
  return render(
    <QueryClientProvider client={client}>
      <FailingBadge callables={[BOOM]} />
    </QueryClientProvider>
  )
}

describe("FailingBadge", () => {
  it("renders nothing while the page's triggers are healthy", () => {
    const { container } = renderBadge([status("on-boom", "ok")])
    expect(container.textContent).toBe("")
  })

  it("shows a hold separately from a failure and only for the page’s callables", () => {
    renderBadge([
      {
        ...status("waiting", "ok"),
        parked: 0,
        held: "raw message",
        limitKind: "shared_requests",
        retryAt: "2099-12-19T00:00:00Z",
      },
      { ...status("cap", "ok"), held: "Owner’s cap reached" },
      { ...status("own", "ok"), held: "raw cap", limitKind: "agent_cap" },
      { ...status("unrelated", "ok"), callable: "other", held: "hidden" },
      { ...status("cleared", "ok"), limitKind: "concurrent" },
    ])
    expect(screen.getAllByText("On hold")).toHaveLength(3)
    expect(screen.getByText("waiting")).toBeTruthy()
    expect(
      screen.getByText(/shared daily request limit.*resets on/)
    ).toBeTruthy()
    expect(screen.getByText("Owner’s cap reached")).toBeTruthy()
    expect(
      screen.getByText(/The agent has reached its daily spend cap/)
    ).toBeTruthy()
    expect(
      screen.queryByText(/raw message|raw cap|Failing|unrelated|cleared/)
    ).toBeNull()
  })

  it("shows the pill, how long it has failed and the trigger, each labeled", () => {
    const since = new Date(Date.now() - 3 * 60 * 60_000).toISOString()
    renderBadge([status("on-boom", "failing", since)])
    expect(screen.getByText("Failing")).toBeTruthy()
    expect(screen.getByText("Since")).toBeTruthy()
    const age = screen.getByText("3h ago")
    expect(age.getAttribute("title")).toBe(since)
    expect(screen.getByText("Trigger")).toBeTruthy()
    expect(screen.getByText("on-boom")).toBeTruthy()
  })

  it("lists every failing trigger under a plural label", () => {
    const since = new Date(Date.now() - 2 * 60 * 60_000).toISOString()
    renderBadge([
      status("on-boom", "failing", since),
      status("on-boom-hourly", "failing", since),
    ])
    expect(screen.getByText("Triggers")).toBeTruthy()
    expect(screen.getByText("on-boom, on-boom-hourly")).toBeTruthy()
  })
})
