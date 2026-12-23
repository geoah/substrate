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

const PROVIDERS = [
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
  {
    id: "openai",
    label: "OpenAI",
    wire: "openailive",
    defaultModel: "gpt-live-1.2",
    defaultVoice: "marin",
    models: ["gpt-live-1.2", "gpt-live-1.1"],
    voices: ["alloy", "cedar", "marin"],
    source: "seed",
    ready: true,
  },
]

function optionLabels(select: HTMLSelectElement): string[] {
  return Array.from(select.options).map((o) => o.textContent ?? "")
}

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
        const provId = provRef?.split("/").pop() ?? "gemini"
        const prov = PROVIDERS.find((p) => p.id === provId) ?? PROVIDERS[0]
        return json(200, {
          agents: [
            {
              agent: MOSS,
              name: "moss",
              provider: prov.id,
              wire: prov.wire,
              model:
                (held?.properties.voiceModel as string | undefined) ??
                prov.defaultModel,
              voice:
                (held?.properties.voice as string | undefined) ??
                prov.defaultVoice,
              mode:
                (held?.properties.voiceMode as string | undefined) ??
                "dualbrain",
              source: "owner",
              ready: true,
            },
          ],
          providers: PROVIDERS,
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

  it("picks an OpenAI Live model and voice from the provider's lists", async () => {
    mount()
    await waitFor(() => expect(screen.getByText("Gemini")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Change" }))

    const providerSelect = screen.getByLabelText<HTMLSelectElement>(
      "Live voice provider"
    )
    expect(optionLabels(providerSelect)).toContain("OpenAI (OpenAI Live)")
    fireEvent.change(providerSelect, { target: { value: "openai" } })

    const modelSelect = screen.getByLabelText<HTMLSelectElement>("Live model")
    expect(modelSelect.tagName).toBe("SELECT")
    expect(modelSelect.value).toBe("gpt-live-1.2")
    expect(optionLabels(modelSelect)).toEqual([
      "gpt-live-1.2 (default)",
      "gpt-live-1.1",
    ])

    const voiceSelect =
      screen.getByLabelText<HTMLSelectElement>("Synthetic voice")
    expect(voiceSelect.tagName).toBe("SELECT")
    expect(voiceSelect.value).toBe("marin")
    expect(optionLabels(voiceSelect)).toEqual([
      "Provider default (marin)",
      "alloy",
      "cedar",
      "marin",
    ])

    fireEvent.change(modelSelect, { target: { value: "gpt-live-1.1" } })
    fireEvent.change(voiceSelect, { target: { value: "cedar" } })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))

    await waitFor(() => {
      expect(writes[0]).toMatchObject({
        method: "POST",
        body: {
          properties: {
            voiceProvider: { ref: "substrate.reamde.dev/llm/provider/openai" },
            voiceModel: "gpt-live-1.1",
            voice: "cedar",
          },
        },
      })
    })
    await waitFor(() => {
      expect(screen.getByText("(OpenAI Live)")).toBeTruthy()
      expect(screen.getByText("cedar")).toBeTruthy()
    })
  })

  it("saves the provider default voice as no voice", async () => {
    mount()
    await waitFor(() => expect(screen.getByText("Gemini")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.change(screen.getByLabelText("Live voice provider"), {
      target: { value: "openai" },
    })
    fireEvent.change(screen.getByLabelText("Synthetic voice"), {
      target: { value: "" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => expect(writes).toHaveLength(1))
    // A create leaves a cleared property out rather than writing null.
    const props = (writes[0].body as { properties: Record<string, unknown> })
      .properties
    expect(props.voiceModel).toBe("gpt-live-1.2")
    expect(props.voice ?? null).toBeNull()
  })

  it("keeps a stored model and voice the provider does not list", async () => {
    overrides = [
      {
        kind: "substrate.reamde.dev/llm/agentoverride",
        id: "av-1",
        version: 1,
        labels: {},
        createdAt: "",
        updatedAt: "",
        properties: {
          agent: { ref: MOSS_REF },
          voiceProvider: { ref: "substrate.reamde.dev/llm/provider/openai" },
          voiceModel: "gpt-live-preview",
          voice: "my-clone",
          voiceMode: "direct",
        },
      },
    ]
    mount()
    await waitFor(() => expect(screen.getByText("my-clone")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Change" }))

    const modelSelect = screen.getByLabelText<HTMLSelectElement>("Live model")
    expect(modelSelect.value).toBe("gpt-live-preview")
    expect(optionLabels(modelSelect)).toEqual([
      "gpt-live-1.2 (default)",
      "gpt-live-1.1",
      "gpt-live-preview",
    ])
    const voiceSelect =
      screen.getByLabelText<HTMLSelectElement>("Synthetic voice")
    expect(voiceSelect.value).toBe("my-clone")
    expect(optionLabels(voiceSelect)).toContain("my-clone")

    fireEvent.click(screen.getByRole("button", { name: "Save" }))
    await waitFor(() => {
      expect(writes[0]).toMatchObject({
        method: "PATCH",
        path: "av-1",
        body: {
          properties: { voiceModel: "gpt-live-preview", voice: "my-clone" },
        },
      })
    })
  })

  it("falls back to a free-text voice for a provider that lists none", async () => {
    mount()
    await waitFor(() => expect(screen.getByText("Gemini")).toBeTruthy())
    fireEvent.click(screen.getByRole("button", { name: "Change" }))
    fireEvent.change(screen.getByLabelText("Live voice provider"), {
      target: { value: "soniox" },
    })
    const voiceInput =
      screen.getByLabelText<HTMLInputElement>("Synthetic voice")
    expect(voiceInput.tagName).toBe("INPUT")
    expect(voiceInput.value).toBe("Emma")
    expect(
      screen.getByText(/This provider lists no voices/, { exact: false })
    ).toBeTruthy()
  })
})
