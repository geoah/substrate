import { useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { useModelKeys } from "@/hooks/use-model-keys"
import { agentName, agentPurpose } from "@/lib/agent-chat"
import {
  HOST_FUNCTION_ASK,
  HOST_FUNCTION_EDIT,
  HOST_FUNCTION_QUERY,
  HOST_FUNCTION_WAIT,
} from "@/lib/agent-grants"
import { agentsQueryOptions, llmModelsQueryOptions } from "@/lib/api/agents"
import { applyVocabulary } from "@/lib/api/kinds"
import { recordsQueryOptions } from "@/lib/api/records"
import type { SubstrateRecord } from "@/lib/api/types"
import { AGENT_KIND, PACKAGE_KIND } from "@/lib/core-kinds"
import {
  agentRunsOn,
  modelAvailable,
  modelFacts,
  rowName,
  runsOnValue,
} from "@/lib/llm-models"

const SLUG_RE = /^[a-z][a-z0-9]*$/
const REASONING_EFFORTS = [
  "none",
  "minimal",
  "low",
  "medium",
  "high",
  "xhigh",
  "max",
] as const

const DUPLICABLE_AGENT_KEYS = [
  "description",
  "prompt",
  "provider",
  "model",
  "providerInput",
  "models",
  "runsOn",
  "params",
  "tools",
  "toolsFrom",
  "subagents",
  "budgets",
  "permissions",
  "hiddenFromChat",
  "resume",
  "purpose",
  "compaction",
  "context",
  "voice",
] as const

const CODING_TEMPLATE = {
  description:
    "Writes, tests, and iterates on code and pull requests in authorized repositories and sandboxes.",
  prompt:
    "You are an engineering assistant working inside the owner's substrate. " +
    "First inspect session context and call workspace_status on your sandbox environment. " +
    "Read and search existing code thoroughly before editing, run targeted verification commands, " +
    "record evidence in workspace_checkpoint, and inspect workspace_diff before publishing or replying.",
  purpose: "primary" as const,
}

function defaultCopySlug(source?: SubstrateRecord): string {
  if (!source) return ""
  const last = source.id.split("/").pop() ?? "agent"
  const clean = last.toLowerCase().replace(/[^a-z0-9]/g, "")
  const base = /^[a-z]/.test(clean) ? clean : `a${clean}`
  return `${base}copy`
}

function initialPkg(source?: SubstrateRecord): string {
  if (
    source &&
    typeof source.properties.authority === "string" &&
    source.properties.authority === "~" &&
    typeof source.properties.package === "string" &&
    SLUG_RE.test(source.properties.package)
  ) {
    return source.properties.package
  }
  return "custom"
}

export function AgentCreateDialog({
  open,
  onOpenChange,
  source,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  source?: SubstrateRecord
  onCreated?: (agentId: string) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <AgentCreateForm
          key={source?.id ?? "new"}
          source={source}
          onClose={() => onOpenChange(false)}
          onCreated={onCreated}
        />
      )}
    </Dialog>
  )
}

function AgentCreateForm({
  source,
  onClose,
  onCreated,
}: {
  source?: SubstrateRecord
  onClose: () => void
  onCreated?: (agentId: string) => void
}) {
  const client = useQueryClient()
  const packages = useQuery(
    recordsQueryOptions({ kinds: [PACKAGE_KIND], first: 200 })
  )
  const existingAgents = useQuery(agentsQueryOptions())
  const modelsRead = useQuery(llmModelsQueryOptions())
  const keys = useModelKeys()

  const sourceRunsOn = source ? (agentRunsOn(source) ?? []) : []
  const sourceParams =
    source &&
    typeof source.properties.params === "object" &&
    source.properties.params !== null
      ? (source.properties.params as Record<string, unknown>)
      : undefined

  const [preset, setPreset] = useState<"coding" | "blank">(
    source ? "blank" : "coding"
  )
  const [pkg, setPkg] = useState(() => initialPkg(source))
  const [slug, setSlug] = useState(() => defaultCopySlug(source))
  const [description, setDescription] = useState(() =>
    source
      ? typeof source.properties.description === "string"
        ? source.properties.description
        : ""
      : CODING_TEMPLATE.description
  )
  const [prompt, setPrompt] = useState(() =>
    source
      ? typeof source.properties.prompt === "string"
        ? source.properties.prompt
        : ""
      : CODING_TEMPLATE.prompt
  )
  const [purpose, setPurpose] = useState<"primary" | "supporting">(() =>
    source
      ? agentPurpose(source) === "supporting"
        ? "supporting"
        : "primary"
      : CODING_TEMPLATE.purpose
  )
  const [modelRecordId, setModelRecordId] = useState(
    () => sourceRunsOn[0] ?? ""
  )
  const [reasoningEffort, setReasoningEffort] = useState(() =>
    typeof sourceParams?.reasoningEffort === "string"
      ? sourceParams.reasoningEffort
      : source
        ? ""
        : "medium"
  )

  const liveModels = (modelsRead.data?.records ?? [])
    .filter((r) => !r.deletedAt && r.properties.live !== true)
    .map((r) => {
      const facts = modelFacts(r)
      const avail = modelAvailable(facts.row, facts.model, {
        rows: keys.rows,
        keyOf: keys.keyOf,
      })
      return {
        id: r.id,
        label: facts.label || facts.model,
        providerLabel: rowName(keys.rows, facts.row),
        available: avail.available,
      }
    })

  const effectiveModelId =
    modelRecordId ||
    (!source && liveModels.length > 0
      ? (liveModels.find((m) => m.available)?.id ?? liveModels[0].id)
      : "")

  const cleanPkg = pkg.trim().toLowerCase()
  const cleanSlug = slug.trim().toLowerCase()
  const fullId =
    cleanPkg && cleanSlug ? `~/${cleanPkg}/${cleanSlug}` : "~/<pkg>/<name>"
  const pkgValid = SLUG_RE.test(cleanPkg)
  const slugValid = SLUG_RE.test(cleanSlug)
  const alreadyExists = Boolean(
    existingAgents.data?.records.some((r) => r.id === fullId)
  )

  const submit = useMutation({
    mutationFn: async () => {
      const data: Record<string, unknown> = source
        ? Object.fromEntries(
            DUPLICABLE_AGENT_KEYS.flatMap((key) =>
              key in source.properties ? [[key, source.properties[key]]] : []
            )
          )
        : preset === "coding"
          ? {
              tools: [
                { function: HOST_FUNCTION_QUERY },
                { function: HOST_FUNCTION_ASK },
                { function: HOST_FUNCTION_WAIT },
                { function: HOST_FUNCTION_EDIT },
              ],
              toolsFrom: [{ functions: "*" }, { mcp: "*" }],
              permissions: { reads: { kinds: ["*"] }, writes: ["*"] },
              budgets: {
                maxTurns: 32,
                maxToolCalls: 96,
                toolTimeoutSeconds: 180,
                highEffortMaxTurns: 64,
                highEffortMaxToolCalls: 256,
                maxParallelTools: 4,
                depth: 2,
                deadlineSeconds: 600,
              },
            }
          : {
              tools: [{ function: HOST_FUNCTION_QUERY }],
              permissions: { reads: { kinds: ["*"] } },
            }

      data.authority = "~"
      data.package = cleanPkg
      data.description = description.trim()
      data.prompt = prompt.trim()
      data.purpose = purpose
      if (effectiveModelId) {
        delete data.provider
        delete data.model
        delete data.providerInput
        delete data.models
        const tail = sourceRunsOn.filter((id) => id !== effectiveModelId)
        data.runsOn = runsOnValue([effectiveModelId, ...tail].slice(0, 8))
      }
      const nextParams: Record<string, unknown> =
        typeof data.params === "object" && data.params !== null
          ? { ...(data.params as Record<string, unknown>) }
          : {}
      if (reasoningEffort) nextParams.reasoningEffort = reasoningEffort
      else delete nextParams.reasoningEffort
      if (Object.keys(nextParams).length > 0) data.params = nextParams
      else delete data.params

      const packageId = `~/${cleanPkg}`
      const hasPackage = Boolean(
        packages.data?.records.some((r) => r.id === packageId)
      )
      const docs: Array<Record<string, unknown>> = []
      if (!hasPackage) {
        docs.push({
          kind: PACKAGE_KIND,
          metadata: { id: packageId },
          data: { authority: "~", package: cleanPkg },
        })
      }
      docs.push({
        kind: AGENT_KIND,
        metadata: { id: fullId },
        data,
      })
      await applyVocabulary(docs)
      return fullId
    },
    onSuccess: async (agentId) => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["records"] }),
        client.invalidateQueries({ queryKey: ["registry"] }),
      ])
      onClose()
      onCreated?.(agentId)
    },
  })

  const canSubmit =
    pkgValid &&
    slugValid &&
    !alreadyExists &&
    description.trim().length > 0 &&
    prompt.trim().length > 0 &&
    Boolean(
      effectiveModelId ||
      source?.properties.provider ||
      source?.properties.providerInput
    ) &&
    !submit.isPending

  return (
    <DialogContent className="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>
          {source ? `Duplicate ${agentName(source.id)}` : "New agent"}
        </DialogTitle>
        <DialogDescription>
          Create a custom agent stored in your local workspace namespace (
          {fullId}).
        </DialogDescription>
      </DialogHeader>
      <form
        className="space-y-3"
        onSubmit={(event) => {
          event.preventDefault()
          if (canSubmit) submit.mutate()
        }}
      >
        {!source && (
          <label className="block space-y-1 text-sm">
            <span>Template</span>
            <select
              aria-label="Template"
              className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
              value={preset}
              onChange={(event) => {
                const next = event.target.value === "blank" ? "blank" : "coding"
                setPreset(next)
                if (next === "coding") {
                  if (!description.trim())
                    setDescription(CODING_TEMPLATE.description)
                  if (!prompt.trim()) setPrompt(CODING_TEMPLATE.prompt)
                }
              }}
            >
              <option value="coding">Coding assistant</option>
              <option value="blank">Blank agent</option>
            </select>
          </label>
        )}

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="block space-y-1 text-sm">
            <span>Package</span>
            <Input
              aria-label="Package"
              placeholder="custom"
              value={pkg}
              onChange={(event) => setPkg(event.target.value)}
            />
          </label>
          <label className="block space-y-1 text-sm">
            <span>Agent name</span>
            <Input
              aria-label="Agent name"
              placeholder="reviewer"
              value={slug}
              onChange={(event) => setSlug(event.target.value)}
            />
          </label>
        </div>
        {((pkg && !pkgValid) || (slug && !slugValid) || alreadyExists) && (
          <p className="text-[12.5px] text-destructive" role="alert">
            {alreadyExists
              ? `${fullId} already exists.`
              : "Package and name must start with a lowercase letter and contain only lowercase letters and digits."}
          </p>
        )}

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <label className="block space-y-1 text-sm">
            <span>Role</span>
            <select
              aria-label="Role"
              className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
              value={purpose}
              onChange={(event) =>
                setPurpose(
                  event.target.value === "supporting" ? "supporting" : "primary"
                )
              }
            >
              <option value="primary">Primary (chat)</option>
              <option value="supporting">Supporting (sub-agent)</option>
            </select>
          </label>
          <label className="block space-y-1 text-sm">
            <span>Reasoning effort</span>
            <select
              aria-label="Reasoning effort"
              className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
              value={reasoningEffort}
              onChange={(event) => setReasoningEffort(event.target.value)}
            >
              <option value="">Provider default</option>
              {REASONING_EFFORTS.map((level) => (
                <option key={level} value={level}>
                  {level}
                </option>
              ))}
            </select>
          </label>
        </div>

        <label className="block space-y-1 text-sm">
          <span>Model</span>
          <select
            aria-label="Model"
            className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
            value={effectiveModelId}
            onChange={(event) => setModelRecordId(event.target.value)}
          >
            {Boolean(
              source &&
              (source.properties.provider || source.properties.providerInput)
            ) && <option value="">Keep source model</option>}
            {!source && liveModels.length === 0 && (
              <option value="">No model records loaded</option>
            )}
            {liveModels.map((m) => (
              <option key={m.id} value={m.id}>
                {m.label} ({m.providerLabel})
                {m.available === false ? " — needs API key" : ""}
              </option>
            ))}
          </select>
        </label>

        <label className="block space-y-1 text-sm">
          <span>Description</span>
          <Input
            aria-label="Description"
            placeholder="What this agent is for"
            value={description}
            onChange={(event) => setDescription(event.target.value)}
          />
        </label>

        <label className="block space-y-1 text-sm">
          <span>System prompt</span>
          <Textarea
            aria-label="System prompt"
            rows={5}
            value={prompt}
            onChange={(event) => setPrompt(event.target.value)}
          />
        </label>

        {submit.error && (
          <p className="text-[13px] text-destructive" role="alert">
            {submit.error.message}
          </p>
        )}

        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={!canSubmit}>
            {submit.isPending
              ? "Creating…"
              : source
                ? "Create copy"
                : "Create agent"}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
