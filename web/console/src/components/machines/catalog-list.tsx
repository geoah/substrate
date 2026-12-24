/** A list of machines, repositories or environments: one row each, which
 * opens its page, with how it stands and one line about it. */

import type { ReactNode } from "react"
import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, PlusIcon } from "lucide-react"

import { Pill } from "@/components/identity/pill"
import { RowList } from "@/components/providers/provider-marks"
import { buttonVariants } from "@/components/ui/button"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import type { Standing } from "@/lib/machines"

type RowPage =
  | "/sandboxes/machines/$id"
  | "/sandboxes/repositories/$id/edit"
  | "/sandboxes/environments/$id"

export interface CatalogRow {
  id: string
  label: string
  standing?: Standing
  /** One line each, under the name. */
  lines: ReactNode[]
}

export function CatalogRows({
  to,
  rows,
  className,
}: {
  to: RowPage
  rows: readonly CatalogRow[]
  className?: string
}) {
  return (
    <RowList className={className}>
      {rows.map((row) => (
        <Link
          key={row.id}
          to={to}
          params={{ id: row.id }}
          className="flex items-center gap-3 bg-background px-4 py-3 text-sm outline-none hover:bg-hover focus-visible:bg-hover"
        >
          <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
            <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
              <span className="font-medium">{row.label}</span>
              {row.standing && (
                <Pill tone={row.standing.tone} live={row.standing.live}>
                  {row.standing.word}
                </Pill>
              )}
            </span>
            {row.lines.map(
              (line, index) =>
                line && (
                  <span
                    key={index}
                    className="mt-0.5 block text-[13px] text-muted-foreground"
                  >
                    {line}
                  </span>
                )
            )}
          </span>
          <ChevronRightIcon
            aria-hidden
            className="size-4 shrink-0 text-faint"
          />
        </Link>
      ))}
    </RowList>
  )
}

type NextPage =
  | "/sandboxes/machines/new"
  | "/sandboxes/repositories/new"
  | "/sandboxes/environments/new"

/** An empty list, which says what comes first and leads there. */
export function EmptyCatalog({
  icon,
  title,
  children,
  to,
  action,
}: {
  icon: ReactNode
  title: string
  children: ReactNode
  to: NextPage
  action: string
}) {
  return (
    <Empty className="mt-6 rounded-surface border py-10">
      <EmptyHeader>
        <EmptyMedia variant="icon">{icon}</EmptyMedia>
        <EmptyTitle>{title}</EmptyTitle>
        <EmptyDescription>{children}</EmptyDescription>
      </EmptyHeader>
      <EmptyContent>
        <Link className={buttonVariants({ size: "sm" })} to={to}>
          <PlusIcon /> {action}
        </Link>
      </EmptyContent>
    </Empty>
  )
}
