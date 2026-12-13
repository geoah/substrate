import { useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, PlusIcon } from "lucide-react"

import { IdText } from "@/components/identity/id-text"
import { StageTag } from "@/components/nav/stage-tag"
import { stageNote } from "@/lib/stage"
import { SectionHead } from "@/components/identity/section-head"
import {
  ProviderLogo,
  StandingPill,
} from "@/components/providers/provider-marks"
import { SectionFilter } from "@/components/providers/section-filter"
import { Button, buttonVariants } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { mcpPresetsQueryOptions, mcpServersQueryOptions } from "@/lib/api/mcp"
import { recordPath } from "@/lib/api/records"
import type { MCPPreset, SubstrateRecord } from "@/lib/api/types"
import { MCP_SERVER_KIND } from "@/lib/core-kinds"
import {
  matchesSectionFilter,
  mcpBrandInfo,
  mcpServerDetails,
  mcpServerStanding,
} from "@/lib/mcp-providers"
import { cn } from "@/lib/utils"

const LIST = "divide-y overflow-hidden rounded-surface border bg-background"

interface MCPListRow {
  key: string
  record?: SubstrateRecord
  preset?: MCPPreset
  presetId: string
  name: string
  description: string
  idText: string
  to: "/providers/mcp/$id" | "/providers/mcp/new"
  params?: { id: string }
  search?: { preset?: string }
}

function MCPRow({ row, technical }: { row: MCPListRow; technical: boolean }) {
  const sandbox = row.presetId === "sandbox"
  const standing = mcpServerStanding(row.record, row.preset)
  const info = mcpBrandInfo(row.presetId, row.name)
  const details = row.record ? mcpServerDetails(row.record) : undefined

  const lineToneClass =
    standing.tone === "attention"
      ? "text-destructive"
      : standing.tone === "setup"
        ? "text-warning"
        : standing.tone === "on"
          ? "text-ok"
          : "text-muted-foreground"

  return (
    <li
      data-slot="mcp-server-card"
      className="group relative flex cursor-pointer items-start gap-3 px-4 py-3 transition-colors hover:bg-hover"
    >
      <ProviderLogo info={info} />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          {row.to === "/providers/mcp/$id" && row.params ? (
            <Link
              to="/providers/mcp/$id"
              params={row.params}
              className="font-semibold outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring/50 focus-visible:after:ring-inset"
            >
              {row.name}
              {sandbox && (
                <span className="sr-only"> ({stageNote("alpha")})</span>
              )}
            </Link>
          ) : (
            <Link
              to="/providers/mcp/new"
              search={row.search ?? {}}
              className="font-semibold outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring/50 focus-visible:after:ring-inset"
            >
              {row.name}
              {sandbox && (
                <span className="sr-only"> ({stageNote("alpha")})</span>
              )}
            </Link>
          )}
          {sandbox && <StageTag stage="alpha" />}
          {!sandbox && details && (
            <span className="text-[12px] [overflow-wrap:anywhere] text-faint">
              {details.url}
            </span>
          )}
        </div>
        {sandbox ? (
          <p className="text-[13px] text-muted-foreground">
            Run code in an isolated environment.
          </p>
        ) : (
          row.description && (
            <p className="text-[13px] text-muted-foreground">
              {row.description}
            </p>
          )
        )}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12.5px]">
          <span className={cn(lineToneClass, "[overflow-wrap:anywhere]")}>
            {sandbox && standing.tone === "attention"
              ? "Check the sandbox connection"
              : standing.line}
          </span>
          {technical && <IdText value={row.idText} />}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-2 self-center">
        <StandingPill standing={standing} />
        <ChevronRightIcon className="size-4 text-faint transition-colors group-hover:text-muted-foreground" />
      </div>
    </li>
  )
}

export function MCPServersSection() {
  const [technical] = useTechnicalDetails()
  const [filter, setFilter] = useState("")
  const presetsQuery = useQuery(mcpPresetsQueryOptions())
  const serversQuery = useQuery(mcpServersQueryOptions())

  const rows = useMemo<MCPListRow[]>(() => {
    const allPresets = presetsQuery.data ?? []
    const records = serversQuery.data?.records ?? []
    const curated = allPresets.filter((p) => p.id !== "custom")
    const byPreset = new Map<string, SubstrateRecord[]>()
    const customRecords: SubstrateRecord[] = []

    for (const rec of records) {
      const d = mcpServerDetails(rec)
      const matched = curated.find((p) => p.id === d.preset)
      if (matched) {
        const list = byPreset.get(matched.id) ?? []
        list.push(rec)
        byPreset.set(matched.id, list)
      } else {
        customRecords.push(rec)
      }
    }

    const out: MCPListRow[] = []
    for (const p of curated) {
      const configured = byPreset.get(p.id)
      if (configured && configured.length > 0) {
        for (const rec of configured) {
          const d = mcpServerDetails(rec)
          out.push({
            key: `record:${rec.id}`,
            record: rec,
            preset: p,
            presetId: p.id,
            name: d.label,
            description: p.description,
            idText: recordPath(MCP_SERVER_KIND, rec.id),
            to: "/providers/mcp/$id",
            params: { id: rec.id },
          })
        }
      } else {
        out.push({
          key: `preset:${p.id}`,
          preset: p,
          presetId: p.id,
          name: p.label,
          description: p.description,
          idText: p.defaultURL ?? p.id,
          to: "/providers/mcp/new",
          search: { preset: p.id },
        })
      }
    }

    for (const rec of customRecords) {
      const d = mcpServerDetails(rec)
      out.push({
        key: `record:${rec.id}`,
        record: rec,
        presetId: d.preset,
        name: d.label,
        description: `Custom ${d.transport === "sse" ? "SSE" : "Streamable HTTP"} MCP server`,
        idText: recordPath(MCP_SERVER_KIND, rec.id),
        to: "/providers/mcp/$id",
        params: { id: rec.id },
      })
    }

    return out
  }, [presetsQuery.data, serversQuery.data?.records])

  const filteredRows = useMemo(
    () =>
      rows.filter((row) =>
        matchesSectionFilter(filter, [
          row.name,
          row.description,
          row.idText,
          row.presetId,
          row.record
            ? mcpServerDetails(row.record).url
            : row.preset?.defaultURL,
        ])
      ),
    [rows, filter]
  )

  return (
    <section aria-labelledby="mcp-servers">
      <SectionHead
        id="mcp-servers"
        title="MCP servers"
        hint="remote tools via Model Context Protocol"
        actions={
          <Link
            to="/providers/mcp/new"
            search={{}}
            className={buttonVariants({ variant: "outline", size: "sm" })}
          >
            <PlusIcon className="size-3.5" />
            Add custom MCP server
          </Link>
        }
      />

      {serversQuery.error ? (
        <div
          role="alert"
          className="rounded-surface border px-3.5 py-2.5 text-[13px] text-destructive"
        >
          MCP servers didn’t load: {serversQuery.error.message}
        </div>
      ) : serversQuery.isPending && presetsQuery.isPending ? (
        <div className="flex flex-col gap-1.5">
          {Array.from({ length: 3 }, (_, i) => (
            <Skeleton key={i} className="h-[68px] rounded-surface" />
          ))}
        </div>
      ) : (
        <>
          {rows.length > 0 && (
            <SectionFilter
              value={filter}
              onChange={setFilter}
              placeholder="Filter MCP servers by name, description, or id"
              label="Filter MCP servers"
            />
          )}
          {rows.length === 0 ? (
            <div className="rounded-surface border bg-background px-4 py-6 text-[13px] text-muted-foreground">
              No MCP servers configured yet. Add a custom MCP server to expose
              remote tools to your agents.
            </div>
          ) : filteredRows.length === 0 ? (
            <div className="flex items-center justify-between gap-3 rounded-surface border bg-background px-4 py-5 text-[13px] text-muted-foreground">
              <span>No MCP servers match "{filter}".</span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setFilter("")}
              >
                Clear filter
              </Button>
            </div>
          ) : (
            <ul className={LIST}>
              {filteredRows.map((row) => (
                <MCPRow key={row.key} row={row} technical={technical} />
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  )
}
