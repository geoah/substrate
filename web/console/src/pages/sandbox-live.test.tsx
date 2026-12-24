// @vitest-environment jsdom
/** The pages of Sandboxes against the real watch: what the server writes
 * after a page has read and before its stream opens is heard. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  RouterProvider,
  createMemoryHistory,
  createRouter,
} from "@tanstack/react-router"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { clearSession, saveSession } from "@/lib/api/session"
import { ENVIRONMENT_KIND, ENVIRONMENT_PROVIDER_KIND } from "@/lib/core-kinds"
import { router } from "@/router"

vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

const READ_AT = 5
let machine: { status: string; statusDetail?: string }
let environment: { label: string }
let watches: (string | null)[]
let committed: { seq: number; kind: string } | undefined

/** The server. `answer` lands once a page has read everything, before its
 * stream arrives: only a stream that names an earlier position hears it. */
function serve(kinds: string[], answer: () => void) {
  const read = new Set<string>()
  committed = undefined
  watches = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      if (url.pathname.endsWith("server.json"))
        return Response.json({
          features: [
            { name: "agents", revision: 40 },
            { name: "machines", revision: 1 },
          ],
        })
      const head = committed?.seq ?? READ_AT
      if (url.searchParams.get("watch") === "1") {
        const asked = url.searchParams.get("from")
        // Every read had an older head than what the stream would begin at.
        if (!committed && kinds.every((kind) => read.has(kind))) {
          committed = { seq: READ_AT + 1, kind: kinds[0] }
          answer()
        }
        watches.push(asked)
        const from = asked === null ? READ_AT + 1 : Number(asked)
        const lines: unknown[] = [{ bookmark: from, generation: "g" }]
        if (committed && committed.seq > from)
          lines.push({
            seq: committed.seq,
            ts: "2030-01-01T10:00:00Z",
            actor: "system",
            op: "patch",
            recordId: "home",
            kind: committed.kind,
          })
        return new Response(
          new ReadableStream<Uint8Array>({
            start(controller) {
              for (const line of lines)
                controller.enqueue(
                  new TextEncoder().encode(JSON.stringify(line) + "\n")
                )
              init?.signal?.addEventListener("abort", () =>
                controller.error(new DOMException("stopped", "AbortError"))
              )
            },
          }),
          { headers: { "Content-Type": "application/x-ndjson" } }
        )
      }
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
        kinds?: string[]
      }
      const kind = filter.kinds?.[0] ?? ""
      read.add(kind)
      const row = (id: string, properties: object) => ({
        kind,
        id,
        version: 1,
        properties: structuredClone(properties),
      })
      return Response.json({
        head,
        generation: "g",
        records:
          kind === ENVIRONMENT_PROVIDER_KIND
            ? [
                row("home", {
                  label: "Home server",
                  connect: "ssh",
                  runtime: "docker",
                  enabled: true,
                  ssh: { host: "home.example.com", user: "ada" },
                  ...machine,
                }),
              ]
            : kind === ENVIRONMENT_KIND
              ? [row("shop", { runtime: "docker", ...environment })]
              : [],
      })
    }
  )
}

function open(path: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <NuqsTestingAdapter hasMemory>
      <QueryClientProvider client={client}>
        <RouterProvider
          router={createRouter({
            routeTree: router.routeTree,
            history: createMemoryHistory({ initialEntries: [path] }),
          })}
        />
      </QueryClientProvider>
    </NuqsTestingAdapter>
  )
}

beforeEach(async () => {
  await saveSession("secret", "ada.example.com", "token-1")
  machine = { status: "waiting" }
  environment = { label: "Shop" }
})
afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

it("shows a machine's answer that came between the read and the stream", async () => {
  serve([ENVIRONMENT_PROVIDER_KIND], () => {
    machine = {
      status: "error",
      statusDetail: "The machine does not accept the key for the user ada.",
    }
  })
  open("/sandboxes/machines/home")
  expect(
    await screen.findByText(/does not accept the key/, {}, { timeout: 4000 })
  ).toBeTruthy()
  expect(watches[0]).toBe(String(READ_AT))
})

it("begins every stream of a page of Sandboxes at the oldest of its reads", async () => {
  for (const path of [
    "/sandboxes/machines",
    "/sandboxes/environments",
    "/sandboxes/repositories",
    "/sandboxes",
    "/sandboxes/environments/shop/access",
  ]) {
    serve([ENVIRONMENT_KIND], () => {
      environment = { label: "Shop" }
    })
    open(path)
    await waitFor(() => expect(watches.length, path).toBeGreaterThan(0))
    expect(new Set(watches), path).toEqual(new Set([String(READ_AT)]))
    cleanup()
  }
})
