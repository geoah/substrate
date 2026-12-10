// @vitest-environment jsdom
/** Tools list page: filterable row list grouped by who uses/runs each tool,
 * matching the Providers list UI, with zero-match clear action and technical-mode
 * function refs. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import type { ReactNode } from "react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import type { ToolsModel } from "@/components/tools/use-tools"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import type { SubstrateRecord } from "@/lib/api/types"
import type { Tool } from "@/lib/tools"

vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    children: ReactNode
  } & React.AnchorHTMLAttributes<HTMLAnchorElement>) => (
    <a
      href={to}
      data-to={to}
      data-params={JSON.stringify(params ?? {})}
      {...rest}
    >
      {children}
    </a>
  ),
}))

let modelState: ToolsModel

vi.mock("@/components/tools/use-tools", () => ({
  useTools: () => modelState,
  agentName: (ref: string) => ref.split("/").pop() ?? ref,
}))

import { ToolsPage } from "./tools"

function fakeTool(ref: string, over: Partial<Tool> = {}): Tool {
  const [authority, pkg, name] = ref.split("/")
  return {
    ref,
    authority,
    pkg,
    name,
    record: {
      id: ref,
      kind: "substrate.reamde.dev/core/function",
      version: 1,
      properties: {},
    } as unknown as SubstrateRecord,
    runtime: "python",
    description: `${name} description.`,
    origin: { kind: "yours" },
    uses: [],
    triggers: [],
    arguments: [],
    returns: [],
    ...over,
  }
}

function renderTools(technical = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const prefs: ConsolePreferencesContextValue = {
    preferences: {
      collapsed: [],
      favorites: [],
      sidebarOpen: true,
      views: [],
      ...DEFAULT_SETTINGS,
      technicalDetails: technical,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
  return render(
    <QueryClientProvider client={client}>
      <ConsolePreferencesContext.Provider value={prefs}>
        <ToolsPage />
      </ConsolePreferencesContext.Provider>
    </QueryClientProvider>
  )
}

describe("ToolsPage", () => {
  afterEach(() => {
    cleanup()
  })

  beforeEach(() => {
    modelState = {
      tools: [
        fakeTool("~/prep/playbookscan", {
          description: "Scans enabled playbooks and queues attachments.",
          uses: [
            {
              agent: "substrate.reamde.dev/assistant/moss",
              name: "playbookscan",
            },
          ],
        }),
        fakeTool("providers.substrate.reamde.dev/google/gmailsync", {
          description: "Fetches recent email threads from Google.",
          origin: {
            kind: "provider",
            bundle: "providers.substrate.reamde.dev/google",
            provider: {
              key: "google",
              name: "Google",
              letter: "G",
              color: "#4285F4",
            },
          },
          triggers: [
            {
              id: "google-gmail-hourly",
              enabled: true,
              source: { arm: "schedule", recurrence: "FREQ=HOURLY" },
            },
          ],
        }),
      ],
      isPending: false,
      error: undefined,
      label: (ref) => ref,
      runsOf: () => [],
      waitingFor: () => undefined,
      usageOf: () => ({ count: 4 }),
      accountsOf: () => [],
      agentsById: new Map(),
    }
  })

  it("renders groups as filterable row lists and supports clearing empty filters", () => {
    renderTools(false)

    expect(
      screen.getByRole("heading", { name: "Tools your agents use" })
    ).toBeTruthy()
    expect(screen.getByRole("heading", { name: "Syncs" })).toBeTruthy()
    expect(screen.getAllByRole("listitem")).toHaveLength(2)

    const filterInput = screen.getByLabelText("Filter tools")
    fireEvent.change(filterInput, { target: { value: "playbook" } })
    expect(screen.getAllByRole("listitem")).toHaveLength(1)
    expect(screen.getByText("Playbookscan")).toBeTruthy()
    expect(screen.queryByText("Google Gmail sync")).toBeNull()

    fireEvent.change(filterInput, { target: { value: "does-not-exist" } })
    expect(screen.getByText('No tools match "does-not-exist".')).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Clear filter" }))
    expect(screen.getAllByRole("listitem")).toHaveLength(2)
  })

  it("shows full function references in technical mode", () => {
    renderTools(true)
    const rows = screen.getAllByRole("listitem")
    expect(within(rows[0]).getByText("~/prep/playbookscan")).toBeTruthy()
  })
})
