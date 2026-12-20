// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { clearSession, saveSession } from "@/lib/api/session"

import { AgentVoiceConfig } from "./voice-config"

const MOSS = "substrate.reamde.dev/assistant/moss"
const MOSS_REF = `substrate.reamde.dev/core/agent/${MOSS}`
const AGENT_VOICE_PATH = "/api/v1/substrate.reamde.dev/llm/agentoverride/"

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status })
}

describe("AgentVoiceConfig", () => {
  const fetchMock = vi.fn<typeof fetch>()
  let overrides: {
    kind: string
    id: string
    version: number
    labels: Record<string, string>
    createdAt: string
    updatedAt: string
    properties: Record<string, unknown>
  }[]
  const writes: { method: string; path: string; body?: unknown }[] = []

  beforeEach(async () => {
    vi.stubGlobal("fetch", fetchMock)
    clearSession()
    await saveSession("substrate_tok_current", "geoah", "tok-1")
    overrides = []
    writes.length = 0

    fetchMock.mockImplementation(async (url, init) => {
      const method = init?.method ?? "GET"
      const path = String(url)
      const body = init?.body ? JSON.parse(String(init.body)) : undefined

      if (path === "/api/v1/voice" && method === "GET") {
        const held = overrides[0]
        const provRef = (
          held?.properties.voiceProvider as { ref?: string } | undefined
        )?.ref
        const provId = provRef?.endsWith("/soniox") ? "soniox" : "gemini"
        return json(200, {
          agents: [
            {
              agent: MOSS,
              name: "moss",
              provider: provId,
              wire: provId === "soniox" ? "sonioxomnio" : "geminilive",
              model:
                (held?.properties.voiceModel as string | undefined) ??
                (provId === "soniox" ? "omnio-v1" : "gemini-4-live"),
              voice:
                (held?.properties.voice as string | undefined) ??
                (provId === "soniox" ? "Emma" : "Aoede"),
              mode:
                (held?.properties.voiceMode as string | undefined) ??
                "dualbrain",
              source: "owner",
              ready: true,
            },
          ],
          providers: [
            {
              id: "gemini",
              label: "Gemini",
              wire: "geminilive",
              defaultModel: "gemini-4-live",
              defaultVoice: "Aoede",
              models: ["gemini-4-live"],
              source: "owner",
              ready: true,
            },
            {
              id: "soniox",
              label: "Soniox",
              wire: "sonioxomnio",
              defaultModel: "omnio-v1",
              defaultVoice: "Emma",
              models: ["omnio-v1"],
              source: "owner",
              ready: true,
            },
          ],
        })
      }

      if (path.startsWith("/api/v1/records") && method === "GET") {
        return json(200, { records: overrides, head: 1, generation: "g" })
      }

      if (path === "/api/v1/records" && method === "POST") {
        writes.push({ method, path, body })
        const rec = {
          kind: "substrate.reamde.dev/llm/agentoverride",
          id: "av-1",
          version: 1,
          labels: {},
          createdAt: "",
          updatedAt: "",
          properties: body.properties as Record<string, unknown>,
        }
        overrides = [rec]
        return json(200, rec)
      }

      if (path.startsWith(AGENT_VOICE_PATH)) {
        const id = decodeURIComponent(path.slice(AGENT_VOICE_PATH.length))
        writes.push({ method, path: id, body })
        if (method === "PATCH" && overrides[0]?.id === id) {
          overrides[0] = {
            ...overrides[0],
            version: overrides[0].version + 1,
            properties: {
              ...overrides[0].properties,
              ...(body.properties as Record<string, unknown>),
            },
          }
          return json(200, overrides[0])
        }
        if (method === "DELETE") {
          overrides = overrides.filter((r) => r.id !== id)
          return json(200, {})
        }
      }

      return json(404, { error: { code: "not_found", message: "not found" } })
    })
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  function mount() {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    return render(
      <QueryClientProvider client={qc}>
        <AgentVoiceConfig
          agentId={MOSS}
          name="Moss"
          declared={{
            provider: "gemini",
            model: "gemini-4-live",
            voice: "Aoede",
            mode: "dualbrain",
          }}
        />
      </QueryClientProvider>
    )
  }

  it("shows declared settings, saves a Soniox override, updates it, and resets to default", async () => {
    mount()

    await waitFor(() => {
      expect(screen.getByText("Gemini")).toBeTruthy()
      expect(screen.getByText("Aoede")).toBeTruthy()
      expect(screen.getByText("Ready")).toBeTruthy()
      expect(screen.getByText("Declared by the agent.")).toBeTruthy()
    })

    fireEvent.click(screen.getByRole("button", { name: "Change" }))

    const select = screen.getByLabelText<HTMLSelectElement>(
      "Live voice provider"
    )
    fireEvent.change(select, { target: { value: "soniox" } })

    const modelInput = screen.getByLabelText<HTMLInputElement>("Live model")
    const voiceInput =
      screen.getByLabelText<HTMLInputElement>("Synthetic voice")
    expect(modelInput.value).toBe("omnio-v1")
    expect(voiceInput.value).toBe("Emma")

    fireEvent.click(screen.getByRole("button", { name: "Save" }))

    await waitFor(() => {
      expect(writes).toHaveLength(1)
      expect(writes[0]).toMatchObject({
        method: "POST",
        path: "/api/v1/records",
        body: {
          properties: {
            agent: { ref: MOSS_REF },
            voiceProvider: { ref: "substrate.reamde.dev/llm/provider/soniox" },
            voiceModel: "omnio-v1",
            voice: "Emma",
            voiceMode: "dualbrain",
          },
        },
      })
    })

    await waitFor(() => {
      expect(screen.getByText("Soniox")).toBeTruthy()
      expect(screen.getByText("Emma")).toBeTruthy()
    })

    // Reset only voice fields, leaving the chat model and caps intact.
    overrides[0].properties.spendCentsPerDay = 500
    overrides[0].properties.model = {
      ref: "substrate.reamde.dev/llm/model/anthropic:claude-sonnet-5-5",
    }
    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.change(screen.getByLabelText("Synthetic voice"), {
      target: { value: "Marcus" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))

    await waitFor(() => {
      expect(writes).toHaveLength(2)
      expect(writes[1]).toMatchObject({
        method: "PATCH",
        path: "av-1",
      })
    })

    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.click(screen.getByRole("button", { name: "Reset to default" }))

    await waitFor(() => {
      expect(writes).toHaveLength(3)
      expect(overrides[0].properties.spendCentsPerDay).toBe(500)
      expect(overrides[0].properties.model).toBeTruthy()
      expect(writes[2]).toMatchObject({
        method: "PATCH",
        path: "av-1",
        body: {
          properties: {
            voiceProvider: null,
            voiceModel: null,
            voice: null,
            voiceMode: null,
          },
        },
      })
    })
  })
})
