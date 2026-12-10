/** Tools: everything that can act on your data besides you, in one
 * filterable row list per group — the tools your agents use, the syncs your
 * providers run, anything nobody uses yet, and (in everyday mode) the ones
 * built into substrate. */

import { useMemo, useState } from "react"
import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, PlusIcon } from "lucide-react"

import { IdText } from "@/components/identity/id-text"
import { OriginMark } from "@/components/identity/origin-mark"
import { PageHeader } from "@/components/identity/page-header"
import { TablePage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { SectionFilter } from "@/components/providers/section-filter"
import { AddSampleDialog } from "@/components/samples/add-sample-dialog"
import { ToolTile } from "@/components/tools/tool-marks"
import {
  agentName,
  useTools,
  type ToolsModel,
} from "@/components/tools/use-tools"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { splitKind } from "@/lib/api/http"
import { matchesSectionFilter } from "@/lib/mcp-providers"
import {
  cadenceSummary,
  groupTools,
  listWords,
  toolDescription,
  toolName,
  toolStatus,
  type Tool,
} from "@/lib/tools"

const LIST = "divide-y overflow-hidden rounded-surface border bg-background"

export function ToolsPage() {
  const model = useTools()
  const [technical] = useTechnicalDetails()
  const [filter, setFilter] = useState("")
  const [adding, setAdding] = useState(false)

  const groups = useMemo(
    () => groupTools(model.tools, technical),
    [model.tools, technical]
  )

  const filteredGroups = useMemo(() => {
    if (!filter.trim()) return groups
    return groups
      .map((g) => ({
        ...g,
        tools: g.tools.filter((t) =>
          matchesSectionFilter(filter, [
            toolName(t),
            toolDescription(t),
            t.pkg,
            t.ref,
            ...t.uses.map((u) => agentName(u.agent)),
          ])
        ),
      }))
      .filter((g) => g.tools.length > 0)
  }, [groups, filter])

  return (
    <TablePage className="pb-16">
      <PageHeader
        title="Tools"
        description="Everything that can act on your data besides you. Each one says exactly what it can see, what it can change and when it runs."
        actions={
          <Button variant="outline" onClick={() => setAdding(true)}>
            <PlusIcon />
            Add tools
          </Button>
        }
      />
      {model.isPending ? (
        <div className="mt-8 flex flex-col gap-1.5">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-[68px] rounded-surface" />
          ))}
        </div>
      ) : model.error ? (
        <p className="mt-8 text-sm text-destructive">
          Couldn’t load your tools. Check your connection and reload the page.
        </p>
      ) : !groups.length ? (
        <p className="mt-8 text-sm text-faint">
          Nothing can act on your data yet. Tools arrive with the providers and
          samples you add.
        </p>
      ) : (
        <>
          <SectionFilter
            value={filter}
            onChange={setFilter}
            placeholder="Filter tools by name, description, package, or id"
            label="Filter tools"
            className="mt-6 mb-0"
          />
          {filteredGroups.length === 0 ? (
            <div className="mt-4 flex items-center justify-between gap-3 rounded-surface border bg-background px-4 py-5 text-[13px] text-muted-foreground">
              <span>No tools match "{filter}".</span>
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
            filteredGroups.map((g) => (
              <section key={g.key} aria-labelledby={`tools-${g.key}`}>
                <SectionHead
                  id={`tools-${g.key}`}
                  title={g.title}
                  hint={g.hint}
                />
                <ul className={LIST}>
                  {g.tools.map((t) => (
                    <ToolRow
                      key={t.ref}
                      tool={t}
                      model={model}
                      technical={technical}
                    />
                  ))}
                </ul>
              </section>
            ))
          )}
        </>
      )}
      <AddSampleDialog
        plane="functions"
        open={adding}
        onOpenChange={setAdding}
      />
    </TablePage>
  )
}

function ToolRow({
  tool,
  model,
  technical,
}: {
  tool: Tool
  model: ToolsModel
  technical: boolean
}) {
  const { authority, pkg, name } = splitKind(tool.ref)
  const status = toolStatus(tool, model.runsOf(tool)[0], {
    waitingFor: model.waitingFor(tool),
    usage: model.usageOf(tool),
  })
  const users = [...new Set(tool.uses.map((u) => agentName(u.agent)))]
  return (
    <li
      data-slot="tool-card"
      className="group relative flex cursor-pointer items-start gap-3 px-4 py-3 transition-colors hover:bg-hover"
    >
      <ToolTile tool={tool.ref} />
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
          <Link
            to="/tools/$authority/$pkg/$name"
            params={{ authority, pkg, name }}
            className="font-semibold outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring/50 focus-visible:after:ring-inset"
          >
            {toolName(tool)}
          </Link>
        </div>
        <p className="text-[13px] text-muted-foreground">
          {toolDescription(tool)}
        </p>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12.5px] text-faint">
          <OriginMark origin={tool.origin} className="text-muted-foreground" />
          <span aria-hidden>·</span>
          <span>
            {users.length
              ? `Used by ${listWords(users)}`
              : cadenceSummary(tool, model.label)}
          </span>
        </div>
        {technical && <IdText value={tool.ref} />}
      </div>
      <div className="flex shrink-0 items-center gap-2 self-center">
        {status && <Pill tone={status.tone}>{status.label}</Pill>}
        <ChevronRightIcon
          aria-hidden
          className="size-4 text-faint transition-transform group-hover:translate-x-0.5 group-hover:text-muted-foreground"
        />
      </div>
    </li>
  )
}
