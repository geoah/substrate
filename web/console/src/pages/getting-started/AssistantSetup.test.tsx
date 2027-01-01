// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { expectNoTrace } from "@/hooks/use-secret-mutation.test-fixtures"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { clearSession, saveSession } from "@/lib/api/session"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_KIND,
  AGENT_OVERRIDE_KIND,
  ASSISTANT_AGENT,
  LLM_MODEL_KIND,
  MODEL_PROVIDER_KIND,
} from "@/lib/core-kinds"

import { AssistantSetup } from "./AssistantSetup"
import { useAssistantStatus } from "./use-assistant-status"

vi.mock("@tanstack/react-router", async (load) => ({
  ...(await load<typeof import("@tanstack/react-router")>()),
  Link: () => null,
}))

const agent = { ref: `${AGENT_KIND}/${ASSISTANT_AGENT}` }
const chat = { ref: `${LLM_MODEL_KIND}/chat` }
const other = { ref: `${LLM_MODEL_KIND}/other` }
const key = "fake-provider-key"

function record(
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    kind,
    id,
    properties,
    version: 7,
    createdAt: "",
    updatedAt: "",
    labels: {},
  }
}

function Summary() {
  const status = useAssistantStatus()
  return <output>{status.ready ? status.modelId : "waiting"}</output>
}

async function openSetup({
  override,
  operator,
  refuseFirstOverride,
  conflict,
  attention,
  secrets,
}: {
  override?: Record<string, unknown>
  operator?: boolean
  refuseFirstOverride?: boolean
  conflict?: boolean
  attention?: boolean
  secrets?: boolean
} = {}) {
  await saveSession("test_token", "mine", "test_id")
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const done = vi.fn()
  const provider = { ref: `${MODEL_PROVIDER_KIND}/openai` }
  const pricing = { inputPer1M: "1", outputPer1M: "5" }
  const rows = [
    record(MODEL_PROVIDER_KIND, "openai", {
      wire: "openai",
      baseURL: "https://example.com/v1",
      ...(override && !operator
        ? { apiKeyFrom: { ref: "substrate.reamde.dev/core/secret/saved" } }
        : {}),
    }),
    record(LLM_MODEL_KIND, "chat", {
      provider,
      model: "m1",
      label: "First model",
      pricing,
    }),
    record(LLM_MODEL_KIND, "other", {
      provider,
      model: "m2",
      label: "Other model",
      pricing,
    }),
    record(LLM_MODEL_KIND, "voice", {
      provider,
      model: "audio",
      pricing,
      live: true,
    }),
  ]
  if (override)
    rows.push(record(AGENT_OVERRIDE_KIND, "settings", { agent, ...override }))
  const writes: unknown[] = []
  const faults = { offline: false }
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const path = decodeURIComponent(url)
    if (path.startsWith("/.well-known/"))
      return Response.json({
        features: secrets ? [{ name: "secrets", revision: 1 }] : [],
      })
    if (path.endsWith(agent.ref))
      return Response.json(
        record(AGENT_KIND, ASSISTANT_AGENT, {
          runsOn: [chat],
          budgets: { spendCentsPerDay: 300 },
        })
      )
    if (path.endsWith("/operator/defaults")) {
      if (faults.offline)
        return Response.json(
          { error: { code: "internal", message: "Unavailable." } },
          { status: 500 }
        )
      if (attention)
        return Response.json({
          items: [
            {
              id: "llm/openai",
              source: "own",
              readiness: "failing",
              message: "A previous run timed out.",
            },
          ],
        })
      return Response.json({
        items: operator
          ? [
              {
                id: "llm/openai",
                source: "operator",
                readiness: "ready",
                models: ["m2"],
              },
            ]
          : [],
      })
    }
    if (init.method === "GET") {
      const filter = JSON.parse(
        new URL(url, "http://localhost").searchParams.get("filter")!
      )
      return Response.json({
        records: rows.filter((r) => filter.kinds.includes(r.kind)),
        head: 1,
        generation: "g",
      })
    }
    const body = JSON.parse(String(init.body))
    writes.push(body)
    if (path.endsWith("/core/secret/openai-api-key")) {
      const secret = record(
        "substrate.reamde.dev/core/secret",
        "openai-api-key",
        { displayName: body.properties.displayName, value: "redacted" }
      )
      rows.push(secret)
      return Response.json(secret)
    }
    if (refuseFirstOverride && body.kind === AGENT_OVERRIDE_KIND) {
      refuseFirstOverride = false
      return Response.json(
        { error: { code: "internal", message: "Try again." } },
        { status: 500 }
      )
    }
    const item =
      rows.find((r) => path.endsWith(`${r.kind}/${r.id}`)) ??
      record(body.kind, "new", {})
    if (conflict && item.kind === AGENT_OVERRIDE_KIND) {
      conflict = false
      item.version++
      item.properties.spendCentsPerDay = 180
      return Response.json(
        { error: { code: "conflict", message: "Version changed." } },
        { status: 409 }
      )
    }
    if (!rows.includes(item)) rows.push(item)
    Object.assign(item.properties, body.properties)
    if (item.properties.apiKey) item.properties.apiKey = "redacted"
    item.version++
    return Response.json(item)
  })
  render(
    <QueryClientProvider client={client}>
      <Summary />
      <AssistantSetup onComplete={done} />
    </QueryClientProvider>
  )
  const submit = await screen.findByRole<HTMLButtonElement>("button", {
    name: /continue/i,
  })
  return { client, done, submit, writes, faults }
}

function fill(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

describe("setting up Moss", () => {
  it("uses a chat model and positive cap, and never puts key material into the mutation cache", async () => {
    const { client, done, submit, writes } = await openSetup()
    expect(screen.getByDisplayValue("3.00")).toBeTruthy()
    expect(submit.disabled).toBe(true)
    fill("API key", key)
    fill(/daily budget/, "0")
    expect(submit.disabled).toBe(true)
    fill(/daily budget/, "2.75")
    fireEvent.click(screen.getByLabelText("Chat model"))
    const option = await screen.findByRole("option", { name: "Other model" })
    expect(screen.queryByText("audio")).toBeNull()
    fireEvent.click(option)
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toEqual([
      { ifVersion: 7, properties: { apiKey: key } },
      {
        kind: AGENT_OVERRIDE_KIND,
        properties: { agent, model: other, spendCentsPerDay: 275 },
      },
    ])
    expect(await screen.findByText("other")).toBeTruthy()
    expectNoTrace(client, key)
  })

  it("sends a new saved key only to Secrets, and gives the provider a reference", async () => {
    const { client, done, submit, writes } = await openSetup({ secrets: true })
    fill("API key", key)
    await screen.findByLabelText(/Save it in Secrets, to use/)
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes[0]).toEqual({
      ifVersion: 0,
      properties: { displayName: "OpenAI API key", value: key },
    })
    expect(writes[1]).toEqual({
      ifVersion: 7,
      properties: {
        apiKeyFrom: "substrate.reamde.dev/core/secret/openai-api-key",
      },
    })
    expect(JSON.stringify(writes.slice(1))).not.toContain(key)
    expect(
      JSON.stringify(
        client
          .getQueryCache()
          .getAll()
          .map((q) => q.state.data)
      )
    ).not.toContain(key)
    expectNoTrace(client, key)
  })

  it("reuses a saved key and edits only the two settings under the original version", async () => {
    const { done, submit, writes } = await openSetup({
      override: {
        voice: "voice",
        autonomy: "ask",
        model: other,
        spendCentsPerDay: 80,
      },
    })
    expect(await screen.findByText("other")).toBeTruthy()
    expect(screen.queryByLabelText("API key")).toBeNull()
    expect(screen.getByDisplayValue("0.80")).toBeTruthy()
    fill(/daily budget/, "1")
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toEqual([
      { ifVersion: 7, properties: { model: other, spendCentsPerDay: 100 } },
    ])
  })

  it("preserves a draft during a failed background read and retries without erasing the key", async () => {
    const { client, faults, submit } = await openSetup()
    fill("API key", key)
    fill(/daily budget/, "1.36")
    faults.offline = true
    await act(async () => {
      await client.invalidateQueries({
        queryKey: operatorDefaultsQueryOptions.queryKey,
      })
    })
    expect(await screen.findByText(/Couldn’t refresh/)).toBeTruthy()
    expect(screen.getByDisplayValue(key)).toBeTruthy()
    expect(submit.disabled).toBe(true)
    faults.offline = false
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
    await waitFor(() => expect(submit.disabled).toBe(false))
    expect(screen.getByDisplayValue("1.36")).toBeTruthy()
    expect(screen.getByDisplayValue(key)).toBeTruthy()
  })

  it("keeps a shared key on a provider with an alert unless the owner chooses replacement", async () => {
    const { done, submit, writes } = await openSetup({
      override: { model: chat },
      attention: true,
    })
    expect(await screen.findByText("A previous run timed out.")).toBeTruthy()
    expect(screen.queryByLabelText("API key")).toBeNull()
    expect(submit.disabled).toBe(false)
    const replace = screen.getByRole("checkbox", {
      name: /Replace the API key for all agents/,
    })
    fireEvent.click(replace)
    expect(submit.disabled).toBe(true)
    fill("API key", key)
    fireEvent.click(replace)
    fill(/daily budget/, "1")
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toEqual([
      { ifVersion: 7, properties: { model: chat, spendCentsPerDay: 100 } },
    ])
  })

  it("requires a fresh review and a new submit after a version conflict", async () => {
    const { done, submit, writes } = await openSetup({
      override: { model: chat },
      conflict: true,
    })
    fill(/daily budget/, "1")
    fireEvent.click(submit)
    const reload = await screen.findByRole<HTMLButtonElement>("button", {
      name: "Reload saved settings",
    })
    await waitFor(() => expect(reload.disabled).toBe(false))
    fireEvent.click(reload)
    expect(await screen.findByDisplayValue("1.80")).toBeTruthy()
    expect(done).not.toHaveBeenCalled()
    expect(writes).toHaveLength(1)
    fill(/daily budget/, "2")
    fireEvent.click(screen.getByRole("button", { name: "Save and continue" }))
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes[1]).toEqual({
      ifVersion: 8,
      properties: { model: chat, spendCentsPerDay: 200 },
    })
  })

  it("leaves a working configuration untouched when continuing", async () => {
    const { done, submit, writes } = await openSetup({
      override: { model: chat },
    })
    fireEvent.click(submit)
    expect(done).toHaveBeenCalledOnce()
    expect(writes).toEqual([])
  })

  it("offers only a model the operator serves and leaves their key alone", async () => {
    const { done, submit, writes } = await openSetup({ operator: true })
    expect(screen.getByLabelText("Chat model").textContent).toContain(
      "Other model"
    )
    expect(screen.queryByLabelText("API key")).toBeNull()
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toEqual([
      {
        kind: AGENT_OVERRIDE_KIND,
        properties: { agent, model: other, spendCentsPerDay: 300 },
      },
    ])
    expect(await screen.findByText("other")).toBeTruthy()
  })

  it("resumes after a partial failure without sending the provider key again", async () => {
    const { done, submit, writes } = await openSetup({
      refuseFirstOverride: true,
    })
    fill("API key", key)
    fireEvent.click(submit)
    expect((await screen.findByRole("alert")).textContent).toMatch(
      /provider key was saved/
    )
    expect(done).not.toHaveBeenCalled()
    await waitFor(() => expect(submit.disabled).toBe(false))
    expect(screen.queryByLabelText("API key")).toBeNull()
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toHaveLength(3)
    expect(writes[2]).toEqual(writes[1])
  })

  it("shows the custom destination and clears the key when that destination changes", async () => {
    await openSetup()
    fireEvent.click(screen.getByLabelText("AI provider"))
    fireEvent.click(
      await screen.findByRole("option", { name: /OpenAI-compatible/ })
    )
    fill("API base URL", "https://first.example/v1")
    fill("API key", key)
    expect(
      screen.getByText(/Calls go to https:\/\/first\.example/)
    ).toBeTruthy()
    fill("API base URL", "https://first.example/v2")
    expect(screen.getByDisplayValue(key)).toBeTruthy()
    fill("API base URL", "https://second.example/v1")
    expect(screen.queryByDisplayValue(key)).toBeNull()
    expect(
      screen.getByText(/Calls go to https:\/\/second\.example/)
    ).toBeTruthy()
  })

  it("clears keys on provider change, creates an independent endpoint, then prices and selects its model", async () => {
    const { done, submit, writes } = await openSetup()
    fill("API key", "do-not-transfer")
    fireEvent.click(screen.getByLabelText("AI provider"))
    fireEvent.click(
      await screen.findByRole("option", { name: /OpenAI-compatible/ })
    )
    expect(screen.queryByDisplayValue("do-not-transfer")).toBeNull()
    fill("API key", key)
    fill("Provider name", "My gateway")
    fill("Chat model ID", "example/chat")
    fill("API base URL", "https://example.com/v1?apiKey=bad")
    fill(/^Input/, "1.5")
    fill(/^Output/, "2")
    expect(submit.disabled).toBe(true)
    fill("API base URL", "https://example.com/v1")
    fireEvent.click(submit)
    await waitFor(() => expect(done).toHaveBeenCalledOnce())
    expect(writes).toEqual([
      {
        kind: MODEL_PROVIDER_KIND,
        properties: {
          label: "My gateway",
          wire: "openai",
          baseURL: "https://example.com/v1",
          apiKey: key,
        },
      },
      {
        kind: LLM_MODEL_KIND,
        properties: {
          provider: { ref: `${MODEL_PROVIDER_KIND}/new` },
          model: "example/chat",
          pricing: { inputPer1M: "1.5", outputPer1M: "2" },
        },
      },
      {
        kind: AGENT_OVERRIDE_KIND,
        properties: {
          agent,
          model: { ref: `${LLM_MODEL_KIND}/new` },
          spendCentsPerDay: 300,
        },
      },
    ])
    expect(await screen.findByText("new")).toBeTruthy()
  })
})
