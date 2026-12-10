import { useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { PlusIcon, ServerIcon, XIcon } from "lucide-react"

import { IdText } from "@/components/identity/id-text"
import {
  useRecordPatch,
  writeError,
} from "@/components/property-sheet/use-record-patch"
import { Button } from "@/components/ui/button"
import { ChoiceList, type ChoiceOption } from "@/components/ui/choice-list"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover"
import { Segmented } from "@/components/ui/segmented"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { agentMCPFrom, agentName, type AgentMCPFrom } from "@/lib/agent-chat"
import { mcpServersQueryOptions } from "@/lib/api/mcp"
import type { SubstrateRecord } from "@/lib/api/types"
import { mcpServerDetails, mcpServerStanding } from "@/lib/mcp-providers"

const MODE_OPTIONS = [
  { value: "readonly", label: "Read-only" },
  { value: "full", label: "Full server policy" },
] as const

function isReadOnlyEntry(entry: AgentMCPFrom): boolean {
  return (
    Array.isArray(entry.effect) &&
    entry.effect.length === 1 &&
    entry.effect[0] === "read"
  )
}

function entryEffectLabel(entry: AgentMCPFrom): string {
  if (!entry.effect || entry.effect.length === 0) {
    return "Full server policy"
  }
  if (isReadOnlyEntry(entry)) {
    return "Read-only"
  }
  return entry.effect.join(", ")
}

function nonMCPToolsFrom(agent: SubstrateRecord): unknown[] {
  const raw = agent.properties.toolsFrom
  if (!Array.isArray(raw)) return []
  return raw.filter((item) => {
    if (!item || typeof item !== "object" || Array.isArray(item)) return false
    const mcp = (item as Record<string, unknown>).mcp
    return !(typeof mcp === "string" && mcp)
  })
}

function buildToolsFromPayload(
  nonMcp: readonly unknown[],
  mcpEntries: readonly AgentMCPFrom[]
): unknown[] | null {
  const serialized = mcpEntries.map((entry) => ({
    mcp: entry.mcp,
    ...(entry.tools?.length ? { tools: entry.tools } : {}),
    ...(entry.effect?.length ? { effect: entry.effect } : {}),
  }))
  const combined = [...nonMcp, ...serialized]
  return combined.length > 0 ? combined : null
}

function MCPChip({
  entry,
  label,
  technical,
  disabled,
  onToggleEffect,
  onRemove,
}: {
  entry: AgentMCPFrom
  label: string
  technical: boolean
  disabled: boolean
  onToggleEffect: () => void
  onRemove: () => void
}) {
  const readOnly = isReadOnlyEntry(entry)
  return (
    <li className="inline-flex max-w-full min-w-0 items-center gap-1.5 rounded-md border bg-muted/40 py-0.5 pr-1 pl-2 text-[12.5px]">
      <ServerIcon aria-hidden className="size-3.5 shrink-0 text-faint" />
      <span className="truncate font-medium">{label}</span>
      {technical && entry.mcp !== "*" && <IdText value={entry.mcp} />}
      {entry.tools?.length ? (
        <span className="truncate text-[11.5px] text-muted-foreground">
          ({entry.tools.join(", ")})
        </span>
      ) : null}
      <button
        type="button"
        disabled={disabled}
        onClick={onToggleEffect}
        aria-label={`Toggle ${label} access level (${entryEffectLabel(entry)})`}
        title={
          readOnly
            ? "Switch to full server policy"
            : "Restrict to read-only MCP tools"
        }
        className="hit-area rounded px-1.5 py-0.5 text-[11.5px] text-muted-foreground transition-colors hover:bg-background hover:text-foreground disabled:opacity-50"
      >
        {entryEffectLabel(entry)}
      </button>
      <button
        type="button"
        aria-label={`Remove ${label}`}
        disabled={disabled}
        onClick={onRemove}
        className="hit-area inline-flex size-5 shrink-0 items-center justify-center rounded-sm text-faint hover:bg-background hover:text-foreground disabled:opacity-50"
      >
        <XIcon className="size-3" />
      </button>
    </li>
  )
}

export function MCPAccessEditor({
  agent,
  layout = "rows",
}: {
  agent: SubstrateRecord
  /** `rows` beside a label column (the agent page), `stacked` under a small
   * heading (the chat panel). */
  layout?: "rows" | "stacked"
}) {
  const [technical] = useTechnicalDetails()
  const [open, setOpen] = useState(false)
  const [newMode, setNewMode] = useState<"readonly" | "full">("readonly")
  const [confirming, setConfirming] = useState<{
    removedLabels: string[]
    nextEntries: AgentMCPFrom[]
    version: number
  }>()

  const serversQuery = useQuery(mcpServersQueryOptions())
  const patch = useRecordPatch(agent, confirming?.version ?? agent.version)

  const held = useMemo(() => agentMCPFrom(agent), [agent])
  const nonMcp = useMemo(() => nonMCPToolsFrom(agent), [agent])

  const serversById = useMemo(() => {
    const map = new Map<string, { label: string; standingPill: string }>()
    for (const srv of serversQuery.data?.records ?? []) {
      const d = mcpServerDetails(srv)
      const st = mcpServerStanding(srv)
      map.set(srv.id, { label: d.label, standingPill: st.pill })
    }
    return map
  }, [serversQuery.data?.records])

  const labelFor = (selector: string): string => {
    if (selector === "*") return "All MCP servers"
    return serversById.get(selector)?.label ?? selector
  }

  const options = useMemo<ChoiceOption[]>(() => {
    const out: ChoiceOption[] = [
      {
        value: "*",
        label: "All MCP servers",
        hint: "Every connected MCP server",
      },
    ]
    const seen = new Set<string>(["*"])
    for (const srv of serversQuery.data?.records ?? []) {
      const d = mcpServerDetails(srv)
      const st = mcpServerStanding(srv)
      out.push({
        value: srv.id,
        label: d.label,
        hint: st.pill,
      })
      seen.add(srv.id)
    }
    for (const entry of held) {
      if (!seen.has(entry.mcp)) {
        out.push({
          value: entry.mcp,
          label: entry.mcp,
          hint: "Configured selector",
        })
        seen.add(entry.mcp)
      }
    }
    return out
  }, [serversQuery.data?.records, held])

  const commitEntries = (nextEntries: AgentMCPFrom[]) => {
    patch.mutate({
      toolsFrom: buildToolsFromPayload(nonMcp, nextEntries),
    })
  }

  const handleToggleEffect = (index: number) => {
    const next = held.map((entry, idx) => {
      if (idx !== index) return entry
      if (isReadOnlyEntry(entry)) {
        return {
          mcp: entry.mcp,
          ...(entry.tools?.length ? { tools: entry.tools } : {}),
        }
      }
      return { ...entry, effect: ["read"] }
    })
    commitEntries(next)
  }

  const askRevoke = (nextEntries: AgentMCPFrom[], removed: AgentMCPFrom[]) => {
    setOpen(false)
    patch.reset()
    setConfirming({
      removedLabels: removed.map((e) => labelFor(e.mcp)),
      nextEntries,
      version: agent.version,
    })
  }

  const handleChoiceChange = (nextValues: string[]) => {
    const heldSet = new Set(held.map((e) => e.mcp))
    const nextSet = new Set(nextValues)
    const removed = held.filter((e) => !nextSet.has(e.mcp))
    const added = nextValues.filter((v) => !heldSet.has(v))

    const kept = held.filter((e) => nextSet.has(e.mcp))
    const appended: AgentMCPFrom[] = added.map((mcp) =>
      newMode === "readonly" ? { mcp, effect: ["read"] } : { mcp }
    )
    const nextEntries = [...kept, ...appended]

    if (removed.length > 0 && added.length === 0) {
      askRevoke(nextEntries, removed)
      return
    }
    commitEntries(nextEntries)
  }

  const selectedValues = held.map((e) => e.mcp)
  const labelId = `mcp-access-${agent.id}`
  const displayAgentName = agentName(agent.id)

  const content = (
    <div className="flex min-w-0 flex-col gap-1.5">
      <ul
        aria-labelledby={labelId}
        className="flex flex-wrap items-center gap-1.5"
      >
        {held.length === 0 && (
          <li className="py-1 text-[13px] text-muted-foreground">
            No MCP access. This agent cannot call remote MCP servers.
          </li>
        )}
        {held.map((entry, idx) => (
          <MCPChip
            key={`${entry.mcp}-${idx}`}
            entry={entry}
            label={labelFor(entry.mcp)}
            technical={technical}
            disabled={patch.isPending}
            onToggleEffect={() => handleToggleEffect(idx)}
            onRemove={() =>
              askRevoke(
                held.filter((_, i) => i !== idx),
                [entry]
              )
            }
          />
        ))}
        <li>
          <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger
              render={
                <Button
                  size="xs"
                  variant="ghost"
                  className="text-muted-foreground"
                  disabled={patch.isPending}
                />
              }
            >
              <PlusIcon />
              Add MCP access
            </PopoverTrigger>
            <PopoverContent align="start" className="w-80 p-2">
              <div className="mb-2 flex items-center justify-between gap-2 border-b pb-2">
                <span className="text-[12px] text-muted-foreground">
                  Grant as
                </span>
                <Segmented
                  label="MCP access level"
                  value={newMode}
                  options={MODE_OPTIONS}
                  onChange={setNewMode}
                />
              </div>
              <ChoiceList
                label="MCP servers"
                heading="MCP servers"
                multiple
                filter
                showValues={false}
                options={options}
                selected={selectedValues}
                onChange={handleChoiceChange}
              />
            </PopoverContent>
          </Popover>
        </li>
      </ul>
      {patch.error && !confirming && (
        <p role="alert" className="text-[12.5px] text-destructive">
          {writeError(patch.error)}
        </p>
      )}
      {confirming && (
        <ConfirmDialog
          title="Remove MCP access?"
          consequence={`${displayAgentName} will lose access to ${confirming.removedLabels.join(", ")}.`}
          confirm="Remove access"
          destructive
          pending={patch.isPending}
          error={patch.error ? writeError(patch.error) : undefined}
          onConfirm={() =>
            patch.mutate(
              {
                toolsFrom: buildToolsFromPayload(
                  nonMcp,
                  confirming.nextEntries
                ),
              },
              { onSuccess: () => setConfirming(undefined) }
            )
          }
          onClose={() => {
            patch.reset()
            setConfirming(undefined)
          }}
        />
      )}
    </div>
  )

  if (layout === "stacked") {
    return (
      <section
        data-slot="mcp-access-editor"
        className="flex flex-col gap-1.5 text-[13px]"
      >
        <h3 id={labelId} className="text-[11.5px] font-medium text-faint">
          MCP servers
        </h3>
        {content}
      </section>
    )
  }

  return (
    <div
      data-slot="mcp-access-editor"
      className="grid grid-cols-[minmax(96px,120px)_minmax(0,1fr)] gap-x-3 gap-y-1 border-t py-2 sm:grid-cols-[minmax(120px,170px)_minmax(0,1fr)]"
    >
      <div className="flex flex-col pt-1">
        <span id={labelId} className="text-[13.5px] text-muted-foreground">
          MCP servers
        </span>
        <span className="text-[12px] text-faint">
          remote tools this agent may call
        </span>
      </div>
      {content}
    </div>
  )
}
