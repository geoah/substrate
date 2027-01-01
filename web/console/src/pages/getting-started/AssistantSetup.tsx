import { useId, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { writeError } from "@/components/property-sheet/use-record-patch"
import { PropertyChoice } from "@/components/record/property-choice"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { secretProperties, useSavedSecrets } from "@/hooks/use-saved-secrets"
import { capInputText, parseCapDollars } from "@/lib/agent-runs"
import { providerEndpoint, saveAgentOverride } from "@/lib/api/agents"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import {
  createRecord,
  patchRecord,
  recordWriteReaches,
} from "@/lib/api/records"
import { sessionRequest } from "@/lib/api/session"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  AGENT_OVERRIDE_KIND,
  ASSISTANT_AGENT,
  CORE_AUTHORITY,
  LLM_MODEL_KIND,
  LLM_PACKAGE_NAME,
  MODEL_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { modelTitle, rowOffers, servedModels } from "@/lib/llm-models"
import { modelName, modelWhoseKey } from "@/lib/operator-defaults"
import { NOTHING_TYPED, writes, type SecretChoice } from "@/lib/secret-choice"

import { useAssistantStatus } from "./use-assistant-status"

type SetupProps = { onComplete: () => void }

export function AssistantSetup({ onComplete }: SetupProps) {
  const status = useAssistantStatus()
  const [revision, setRevision] = useState(0)
  if (status.error)
    return (
      <p role="alert" className="text-sm text-destructive">
        {status.error}{" "}
        <Button variant="link" onClick={() => void status.retry()}>
          Try again
        </Button>
      </p>
    )
  if (status.pending)
    return (
      <p role="status" className="text-sm text-muted-foreground">
        Checking Moss’s settings…
      </p>
    )
  return (
    <SetupForm
      key={revision}
      status={status}
      onComplete={onComplete}
      reload={() => setRevision((v) => v + 1)}
    />
  )
}

function validEndpoint(value: string) {
  try {
    const url = new URL(value.trim())
    return (
      url.protocol === "https:" &&
      !url.username &&
      !url.password &&
      !url.search &&
      !url.hash
    )
  } catch {
    return false
  }
}

function validRate(value: string) {
  return (
    /^\d+(\.\d+)?$/.test(value.trim()) &&
    Number.isFinite(Number(value)) &&
    Number(value) > 0
  )
}

const CUSTOM = "@custom"

function SetupField({
  label,
  value,
  onChange,
  ...props
}: {
  label: string
  value: string
  onChange: (value: string) => void
  type?: "url"
  inputMode?: "decimal"
  placeholder?: string
}) {
  const id = useId()
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input
        id={id}
        value={value}
        required
        spellCheck={false}
        autoCapitalize="none"
        onChange={(e) => onChange(e.target.value)}
        {...props}
      />
    </Field>
  )
}

function SetupForm({
  status,
  onComplete,
  reload,
}: SetupProps & {
  status: ReturnType<typeof useAssistantStatus>
  reload: () => void
}) {
  const id = useId()
  const client = useQueryClient()
  const saved = useSavedSecrets()
  const { keys, models, runs } = status
  const providers = keys.rows ?? []
  // Hold the records the edit started from, including their versions.
  const [held] = useState(status.held)
  const [row, setRow] = useState<SubstrateRecord | undefined>(
    () =>
      (runs?.canRun && status.row) ||
      providers.find((r) => keys.keyOf(r).state === "on") ||
      status.row ||
      providers[0]
  )
  const [choice, setChoice] = useState<SecretChoice>(NOTHING_TYPED)
  const [modelId, setModelId] = useState("")
  const [cap, setCap] = useState(() =>
    status.cents === undefined
      ? ""
      : capInputText({ state: "set", cents: status.cents })
  )
  const [name, setName] = useState("")
  const [endpoint, setEndpoint] = useState("")
  const [model, setModel] = useState("")
  const [input, setInput] = useState("")
  const [output, setOutput] = useState("")
  const [replace, setReplace] = useState(false)
  const [conflict, setConflict] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const key = row && keys.keyOf(row)
  const offers =
    row && key
      ? rowOffers(
          row,
          models.filter((r) => r.properties.live !== true),
          servedModels(key)
        ).filter((o) => o.record)
      : []
  const preferred = runs?.runsOn?.entries.find(
    (e) => e.facts?.row === row?.id && offers.some((o) => o.record?.id === e.id)
  )
  const selected = modelId || preferred?.id || offers[0]?.record?.id
  const offer = offers.find((o) => o.record?.id === selected)
  const operator = key?.source === "operator"
  // An alert on a run can mark an otherwise valid key as needing attention.
  const shared = key?.source === "own"
  const needsKey = !operator && (!shared || replace)
  const newModel = !offers.length && !operator
  const providerName = row ? modelName(row) : name.trim()
  const parsed = parseCapDollars(cap)
  const capError =
    "error" in parsed
      ? parsed.error
      : parsed.cents === 0
        ? "Moss needs a budget above zero to run."
        : null
  const base = row ? providerEndpoint(row) : endpoint.trim()
  const origin = URL.canParse(base) ? new URL(base).origin : null

  function problemForSelection() {
    if (shared && !replace && key.state === "setup")
      return "Check this provider’s settings or replace the key before continuing."
    if (operator && !offer)
      return "This provider can’t serve a chat model right now. Choose another provider."
    if (!operator && base === "missing baseURL")
      return "Set the base URL in Providers first."
    if (!row && (!name.trim() || !validEndpoint(endpoint)))
      return "Enter a name and an HTTPS base URL without credentials or a query."
    if (
      !row &&
      providers.some(
        (r) => modelName(r).toLowerCase() === name.trim().toLowerCase()
      )
    )
      return "That provider name is taken. Choose it above or give the new provider another name."
    if (newModel && (!model.trim() || !validRate(input) || !validRate(output)))
      return "Enter the model ID and both prices so Moss can track its spending."
    if (!newModel && !operator && !offer?.price)
      return "This model has no prices for tracking a budget. Choose a priced model."
    return capError
  }
  const problem = problemForSelection()
  const missingKey = needsKey && !writes(choice)
  const blocked =
    !!problem || missingKey || saving || conflict || !!status.refreshError
  const unchanged =
    !error &&
    status.ready &&
    status.modelId === selected &&
    !needsKey &&
    "cents" in parsed &&
    status.cents === parsed.cents

  async function save(form: HTMLFormElement) {
    if (blocked || !("cents" in parsed)) return
    const session = sessionRequest()
    if (!session.active()) return
    if (unchanged) return onComplete()
    setSaving(true)
    setError(null)
    let provider = row
    let chosen = selected
    let progress = ""
    try {
      if (needsKey) {
        // Never put key material in the query client's mutation cache.
        const secret = await saved.settle(
          choice,
          `${providerName} API key`,
          setChoice
        )
        if (!secret) throw new Error("Enter an API key.")
        if ("value" in secret) setChoice(NOTHING_TYPED)
        else if (secret.made) progress = "Your key was saved in Secrets. "
        session.check()
        const properties = secretProperties("apiKey", secret)
        provider = row
          ? await patchRecord(
              CORE_AUTHORITY,
              LLM_PACKAGE_NAME,
              "provider",
              row.id,
              { ifVersion: row.version, properties }
            )
          : await createRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", {
              properties: {
                label: providerName,
                baseURL: endpoint.trim(),
                wire: "openai",
                ...properties,
              },
            })
        setRow(provider)
        setReplace(false)
        setChoice(NOTHING_TYPED)
        progress = "Your provider key was saved. "
      }
      session.check()
      if (!provider) throw new Error("Choose a provider.")
      if (newModel) {
        const created = await createRecord(
          CORE_AUTHORITY,
          LLM_PACKAGE_NAME,
          "model",
          {
            properties: {
              provider: { ref: `${MODEL_PROVIDER_KIND}/${provider.id}` },
              model: model.trim(),
              pricing: { inputPer1M: input.trim(), outputPer1M: output.trim() },
            },
          }
        )
        chosen = created.id
        setModelId(chosen)
        progress = "Your provider and model were saved. "
      }
      session.check()
      if (!chosen) throw new Error("Choose a chat model.")
      const properties = {
        model: { ref: `${LLM_MODEL_KIND}/${chosen}` },
        spendCentsPerDay: parsed.cents,
      }
      if (held) {
        await patchRecord(
          CORE_AUTHORITY,
          LLM_PACKAGE_NAME,
          "agentoverride",
          held.id,
          { ifVersion: held.version, properties }
        )
      } else {
        await saveAgentOverride(ASSISTANT_AGENT, undefined, properties)
      }
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === "conflict") {
        setConflict(true)
        setError(
          progress +
            "These settings changed while you were editing. Discard this draft and review the latest settings before saving again."
        )
      } else {
        setError(progress + writeError(failure))
      }
      return
    } finally {
      if (session.active())
        await client.invalidateQueries({
          predicate: (q) =>
            recordWriteReaches(
              q.queryKey,
              AGENT_OVERRIDE_KIND,
              held?.id ?? ""
            ) ||
            (needsKey &&
              (recordWriteReaches(
                q.queryKey,
                MODEL_PROVIDER_KIND,
                provider?.id ?? ""
              ) ||
                q.queryKey[0] === operatorDefaultsQueryOptions.queryKey[0])) ||
            (newModel &&
              recordWriteReaches(q.queryKey, LLM_MODEL_KIND, chosen ?? "")),
        })
      setSaving(false)
    }
    if (form.isConnected && session.active()) onComplete()
  }

  return (
    <form
      className="@container flex max-w-xl min-w-0 flex-col gap-4 text-sm wrap-anywhere"
      onSubmit={(e) => {
        e.preventDefault()
        void save(e.currentTarget)
      }}
    >
      <p className="text-muted-foreground">
        Moss is your built-in agent. It uses a provider’s chat model to answer
        you and work with your records.
      </p>
      <fieldset
        disabled={saving}
        className="grid min-w-0 gap-3 @sm:grid-cols-2"
      >
        <Field className="min-w-0">
          <FieldLabel htmlFor={id + "-provider"}>AI provider</FieldLabel>
          <PropertyChoice
            id={id + "-provider"}
            label="AI provider"
            choices={[
              ...providers.map((r) => ({
                value: r.id,
                label: modelName(r),
                hint: keys.keyOf(r).state === "on" ? "Connected" : undefined,
              })),
              { value: CUSTOM, label: "OpenAI-compatible provider…" },
            ]}
            value={row?.id ?? CUSTOM}
            showValues={false}
            disabled={saving}
            onChange={(next) => {
              setRow(providers.find((r) => r.id === next))
              setReplace(false)
              setChoice(NOTHING_TYPED)
              setModelId("")
              setModel("")
              setInput("")
              setOutput("")
              if (!conflict) setError(null)
            }}
          />
        </Field>
        {newModel ? (
          <SetupField label="Chat model ID" value={model} onChange={setModel} />
        ) : (
          <Field className="min-w-0">
            <FieldLabel htmlFor={id + "-model"}>Chat model</FieldLabel>
            <PropertyChoice
              id={id + "-model"}
              label="Chat model"
              disabled={saving}
              choices={offers.flatMap((o) =>
                o.record
                  ? [{ value: o.record.id, label: modelTitle(o.record) }]
                  : []
              )}
              value={selected ?? ""}
              showValues={false}
              onChange={setModelId}
            />
          </Field>
        )}
        {!row && (
          <>
            <SetupField
              label="Provider name"
              value={name}
              onChange={setName}
              placeholder="DeepSeek"
            />
            <SetupField
              label="API base URL"
              type="url"
              value={endpoint}
              onChange={(next) => {
                if (
                  origin &&
                  (!URL.canParse(next) || new URL(next).origin !== origin)
                )
                  setChoice(NOTHING_TYPED)
                setEndpoint(next)
              }}
              placeholder="https://example.com/v1"
            />
          </>
        )}
        {newModel && (
          <>
            <SetupField
              label="Input (USD per 1M tokens)"
              inputMode="decimal"
              value={input}
              onChange={setInput}
            />
            <SetupField
              label="Output (USD per 1M tokens)"
              inputMode="decimal"
              value={output}
              onChange={setOutput}
            />
          </>
        )}
      </fieldset>
      {key?.message && (
        <p className="text-sm text-destructive" role="alert">
          {key.message}
        </p>
      )}
      {shared && (
        <label className="flex items-center gap-2">
          <input
            type="checkbox"
            className="size-4 shrink-0"
            checked={replace}
            disabled={saving}
            onChange={(e) => {
              setReplace(e.target.checked)
              setChoice(NOTHING_TYPED)
            }}
          />
          Replace the API key for all agents using {providerName}
        </label>
      )}
      {needsKey ? (
        <SecretPicker
          id={id + "-key"}
          label="API key"
          saved={saved}
          choice={choice}
          onChange={setChoice}
          proposed={`${providerName} API key`}
          required
          disabled={saving}
          help={
            origin && (row || validEndpoint(endpoint))
              ? `Substrate stores your key encrypted. Calls go to ${origin} and are billed to your account.`
              : "Substrate stores your key encrypted. The provider bills your account for calls."
          }
        />
      ) : (
        key && (
          <p className="text-muted-foreground">
            {modelWhoseKey(key, keys.words)}
          </p>
        )
      )}
      <Field>
        <FieldLabel htmlFor={id + "-cap"}>Moss’s daily budget (USD)</FieldLabel>
        <div className="flex flex-wrap items-center gap-3">
          <Input
            id={id + "-cap"}
            inputMode="decimal"
            value={cap}
            required
            disabled={saving}
            className="w-24 tabular-nums"
            aria-invalid={!!cap && !!capError}
            onChange={(e) => setCap(e.target.value)}
          />
          <span className="min-w-40 flex-1 text-[13px] text-muted-foreground">
            Limits what Moss can spend in any 24 hours.
          </span>
        </div>
      </Field>
      {status.refreshError && (
        <p role="alert" className="text-sm text-destructive">
          Couldn’t refresh your settings. {status.refreshError}{" "}
          <Button
            type="button"
            variant="link"
            onClick={() => void status.retry()}
          >
            Try again
          </Button>
        </p>
      )}
      {(error || (problem && (!missingKey || (!!row && !newModel)))) && (
        <p role="alert" className="text-sm text-destructive">
          {error ?? problem}
        </p>
      )}
      <div>
        {conflict ? (
          <Button
            type="button"
            disabled={saving || !!status.refreshError}
            onClick={reload}
          >
            Reload saved settings
          </Button>
        ) : (
          <Button type="submit" disabled={blocked}>
            {saving && <Spinner />}
            {unchanged ? "Continue" : "Save and continue"}
          </Button>
        )}
      </div>
    </form>
  )
}
