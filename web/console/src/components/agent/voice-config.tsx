/** One agent's live voice configuration on its page: shows which live
 * provider, model, voice, and dual-brain/direct mode it uses for real-time
 * speech, and lets the owner switch them via an `llm/agentoverride` override
 * without modifying the shipped agent declaration. */

import { useState } from "react"
import type { VoiceProviderCapability } from "@substrate/client"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { EmptyValue } from "@/components/identity/empty-value"
import { Facts } from "@/components/identity/facts"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Segmented } from "@/components/ui/segmented"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { providerName } from "@/lib/agent-chat"
import {
  agentOverrideQueryOptions,
  heldAgentOverride,
  saveAgentOverride,
  voiceCapabilitiesQueryOptions,
} from "@/lib/api/agents"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { LLM_PACKAGE } from "@/lib/core-kinds"

type VoiceMode = "dualbrain" | "direct"

const MODE_OPTIONS: readonly { value: VoiceMode; label: string }[] = [
  { value: "dualbrain", label: "Dual-brain" },
  { value: "direct", label: "Direct" },
]

function wireLabel(wire: string | undefined): string {
  switch (wire) {
    case "sonioxomnio":
      return "Soniox Omnio"
    case "geminilive":
      return "Gemini Live"
    case "openailive":
      return "OpenAI Live"
    case "openairealtime":
      return "OpenAI Realtime"
    default:
      return wire || "live"
  }
}

const SELECT_CLASS =
  "w-full rounded-md border bg-background px-2.5 py-1.5 text-base sm:text-sm"

/** The provider's list, deduplicated, with the stored value appended when the
 * list lacks it, so a custom value stays selectable instead of being dropped
 * on the next save. */
function listed(values: readonly string[], current: string): string[] {
  const out = Array.from(new Set(values.filter((v) => v.trim() !== "")))
  const held = current.trim()
  if (held && !out.includes(held)) out.push(held)
  return out
}

function providerIdFromRecord(record: SubstrateRecord | undefined): string {
  const path = readReference(record?.properties.voiceProvider)?.path
  if (!path) return ""
  const prefix = `${LLM_PACKAGE}/provider/`
  return path.startsWith(prefix) ? path.slice(prefix.length) : path
}

function stringProp(
  obj: Record<string, unknown> | undefined,
  key: string
): string {
  const val = obj?.[key]
  return typeof val === "string" ? val.trim() : ""
}

function hasVoiceOverride(record: SubstrateRecord | undefined) {
  return ["voiceProvider", "voiceModel", "voice", "voiceMode"].some(
    (key) => record?.properties[key] != null
  )
}

export function AgentVoiceConfig({
  agentId,
  name,
  declared,
}: {
  agentId: string
  name: string
  declared: Record<string, unknown>
}) {
  const overrideQuery = useQuery(agentOverrideQueryOptions(agentId))
  const capsQuery = useQuery(voiceCapabilitiesQueryOptions())
  const [editing, setEditing] = useState(false)

  const records = overrideQuery.data ?? []
  const held = heldAgentOverride(records, agentId)
  const cap = capsQuery.data?.agents.find((a) => a.agent === agentId)
  const providers = capsQuery.data?.providers ?? []

  const declaredProvider = stringProp(declared, "provider") || "gemini"
  const declaredModel = stringProp(declared, "model")
  const declaredVoice = stringProp(declared, "voice") || "Aoede"
  const declaredMode: VoiceMode =
    stringProp(declared, "mode") === "direct" ? "direct" : "dualbrain"

  const heldProvider = providerIdFromRecord(held)
  const heldModel = stringProp(held?.properties, "voiceModel")
  const heldVoice = stringProp(held?.properties, "voice")
  const heldModeRaw = stringProp(held?.properties, "voiceMode")

  const activeProvider = cap?.provider || heldProvider || declaredProvider
  const activeModel = cap?.model || heldModel || declaredModel
  const activeVoice = cap?.voice || heldVoice || declaredVoice
  const activeMode: VoiceMode =
    (cap?.mode || heldModeRaw || declaredMode) === "direct"
      ? "direct"
      : "dualbrain"

  const activeProvInfo = providers.find((p) => p.id === activeProvider)
  const providerDisplay = activeProvInfo?.label || providerName(activeProvider)
  const wireDisplay = wireLabel(cap?.wire || activeProvInfo?.wire)

  return (
    <>
      <SectionHead
        title="Live voice"
        hint="real-time speech provider, model, and voice"
        actions={
          !editing && (
            <Button
              variant="outline"
              size="sm"
              disabled={
                !overrideQuery.isSuccess ||
                capsQuery.isPending ||
                records.length > 1
              }
              onClick={() => setEditing(true)}
            >
              Change
            </Button>
          )
        }
      />
      {editing ? (
        <VoiceEditor
          agentId={agentId}
          name={name}
          held={held}
          providers={providers}
          initialProvider={activeProvider}
          initialModel={activeModel}
          initialVoice={activeVoice}
          initialMode={activeMode}
          onDone={() => setEditing(false)}
        />
      ) : (
        <Facts
          rows={[
            [
              "Provider",
              overrideQuery.isPending && !cap ? (
                <span className="text-faint">Reading…</span>
              ) : (
                <span className="flex flex-wrap items-center gap-2">
                  <span>{providerDisplay}</span>
                  <span className="text-[12px] text-muted-foreground">
                    ({wireDisplay})
                  </span>
                </span>
              ),
            ],
            [
              "Live model",
              activeModel ? (
                <span className="font-mono text-[13px]">{activeModel}</span>
              ) : (
                <EmptyValue>Provider default</EmptyValue>
              ),
            ],
            [
              "Synthetic voice",
              activeVoice || <EmptyValue>Provider default</EmptyValue>,
            ],
            ["Mode", activeMode === "direct" ? "Direct" : "Dual-brain"],
            ...(cap
              ? ([
                  [
                    "Status",
                    <span className="flex flex-wrap items-center gap-2">
                      <Pill tone={cap.ready ? "ok" : "bad"}>
                        {cap.ready ? "Ready" : "Unavailable"}
                      </Pill>
                      {!cap.ready && cap.problem && (
                        <span className="text-[12.5px] text-muted-foreground">
                          {cap.problem}
                        </span>
                      )}
                    </span>,
                  ],
                ] as Array<[string, React.ReactNode]>)
              : []),
          ]}
        />
      )}
      {!editing && (
        <div className="mt-2 flex flex-col gap-0.5 text-[12.5px] text-faint">
          {hasVoiceOverride(held) ? (
            <p>
              Overridden by you for live voice chats, replacing what the agent
              declares.
            </p>
          ) : (
            <p>Declared by the agent.</p>
          )}
          {records.length > 1 && (
            <p>
              {records.length} overrides name this agent. Resolve duplicate
              records before editing.
            </p>
          )}
        </div>
      )}
    </>
  )
}

function VoiceEditor({
  agentId,
  name,
  held,
  providers,
  initialProvider,
  initialModel,
  initialVoice,
  initialMode,
  onDone,
}: {
  agentId: string
  name: string
  held: SubstrateRecord | undefined
  providers: readonly VoiceProviderCapability[]
  initialProvider: string
  initialModel: string
  initialVoice: string
  initialMode: VoiceMode
  onDone: () => void
}) {
  const queryClient = useQueryClient()
  const [provider, setProvider] = useState(initialProvider)
  const [model, setModel] = useState(initialModel)
  const [voice, setVoice] = useState(initialVoice)
  const [mode, setMode] = useState<VoiceMode>(initialMode)

  const selectedProv = providers.find((p) => p.id === provider)
  const modelOptions = listed(
    [
      ...(selectedProv?.defaultModel ? [selectedProv.defaultModel] : []),
      ...(selectedProv?.models ?? []),
    ],
    model
  )
  const providerVoices = selectedProv?.voices ?? []
  const voiceOptions = listed(providerVoices, voice)

  const reread = async () => {
    await Promise.all([
      queryClient.invalidateQueries({
        queryKey: agentOverrideQueryOptions(agentId).queryKey,
      }),
      queryClient.invalidateQueries({
        queryKey: voiceCapabilitiesQueryOptions().queryKey,
      }),
    ])
  }

  const save = useMutation({
    mutationFn: () =>
      saveAgentOverride(agentId, held, {
        voiceProvider: { ref: `${LLM_PACKAGE}/provider/${provider.trim()}` },
        voiceModel: model.trim() || null,
        voice: voice.trim() || null,
        voiceMode: mode,
      }),
    onSuccess: () => {
      toast.add({
        type: "success",
        title: `Live voice settings updated for ${name}.`,
      })
      void reread()
      onDone()
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Saving live voice settings failed",
        description: err.message,
      })
      void reread()
    },
  })

  const reset = useMutation({
    mutationFn: () =>
      saveAgentOverride(agentId, held, {
        voiceProvider: null,
        voiceModel: null,
        voice: null,
        voiceMode: null,
      }),
    onSuccess: () => {
      toast.add({
        type: "success",
        title: `${name} now uses its declared live voice settings.`,
      })
      void reread()
      onDone()
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Resetting live voice settings failed",
        description: err.message,
      })
      void reread()
    },
  })

  const busy = save.isPending || reset.isPending
  const hasProviderInList = providers.some((p) => p.id === provider)

  const onProviderChange = (nextId: string) => {
    setProvider(nextId)
    const nextProv = providers.find((p) => p.id === nextId)
    if (nextProv) {
      setModel(nextProv.defaultModel || nextProv.models?.[0] || "")
      setVoice(nextProv.defaultVoice || "")
    }
  }

  return (
    <form
      aria-label="Live voice settings"
      className="mt-2 flex max-w-lg flex-col gap-3 rounded-lg border bg-card p-4"
      onSubmit={(e) => {
        e.preventDefault()
        if (provider.trim()) save.mutate()
      }}
    >
      <Field>
        <FieldLabel htmlFor="agent-voice-provider">Provider</FieldLabel>
        <select
          id="agent-voice-provider"
          aria-label="Live voice provider"
          className={SELECT_CLASS}
          value={provider}
          disabled={busy}
          onChange={(e) => onProviderChange(e.target.value)}
        >
          {!hasProviderInList && provider && (
            <option value={provider}>{providerName(provider)}</option>
          )}
          {providers.map((p) => (
            <option key={p.id} value={p.id}>
              {p.label} ({wireLabel(p.wire)}){p.ready ? "" : " — unavailable"}
            </option>
          ))}
        </select>
        {selectedProv && !selectedProv.ready && selectedProv.problem && (
          <FieldDescription className="text-destructive">
            {selectedProv.problem}
          </FieldDescription>
        )}
      </Field>

      <Field>
        <FieldLabel htmlFor="agent-voice-model">Live model</FieldLabel>
        <select
          id="agent-voice-model"
          aria-label="Live model"
          className={`${SELECT_CLASS} font-mono`}
          value={model}
          disabled={busy}
          onChange={(e) => setModel(e.target.value)}
        >
          {!model.trim() && <option value="">Provider default</option>}
          {modelOptions.map((m) => (
            <option key={m} value={m}>
              {m === selectedProv?.defaultModel ? `${m} (default)` : m}
            </option>
          ))}
        </select>
        <FieldDescription>
          The models this provider offers for live speech.
        </FieldDescription>
      </Field>

      <Field>
        <FieldLabel htmlFor="agent-voice-name">Synthetic voice</FieldLabel>
        {providerVoices.length > 0 ? (
          <select
            id="agent-voice-name"
            aria-label="Synthetic voice"
            className={SELECT_CLASS}
            value={voice}
            disabled={busy}
            onChange={(e) => setVoice(e.target.value)}
          >
            <option value="">
              {selectedProv?.defaultVoice
                ? `Provider default (${selectedProv.defaultVoice})`
                : "Provider default"}
            </option>
            {voiceOptions.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        ) : (
          <Input
            id="agent-voice-name"
            value={voice}
            placeholder={selectedProv?.defaultVoice || "Provider default"}
            disabled={busy}
            onChange={(e) => setVoice(e.target.value)}
          />
        )}
        <FieldDescription>
          {providerVoices.length > 0
            ? "The voices this provider lists. Provider default leaves the choice to the provider."
            : "This provider lists no voices: type a name it accepts, or leave blank for its default."}
        </FieldDescription>
      </Field>

      <Field>
        <FieldLabel>Mode</FieldLabel>
        <Segmented
          label="Live voice mode"
          value={mode}
          options={MODE_OPTIONS}
          onChange={setMode}
        />
      </Field>

      <div className="mt-1 flex flex-wrap items-center gap-2">
        <Button type="submit" size="sm" disabled={busy || !provider.trim()}>
          {save.isPending && <Spinner className="size-3" />}
          Save
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={busy}
          onClick={onDone}
        >
          Cancel
        </Button>
        {hasVoiceOverride(held) && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="ml-auto text-muted-foreground"
            disabled={busy}
            onClick={() => reset.mutate()}
          >
            {reset.isPending && <Spinner className="size-3" />}
            Reset to default
          </Button>
        )}
      </div>
    </form>
  )
}
