import { useRef } from "react"
import { useMutation, useQuery } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { acknowledgeRelease, getReleaseNotes } from "@/lib/api/auth"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { getTokenId } from "@/lib/api/session"
import type { ServerRelease } from "@/lib/api/types"

// Check once on entry to the signed-in shell, including a restored session.
// Neither a page change nor refocusing the window should interrupt a task.
export function ReleaseNotesDialog() {
  const title = useRef<HTMLHeadingElement>(null)
  const discovery = useQuery(discoveryQueryOptions)
  const tokenId = getTokenId()
  const { data } = useQuery({
    queryKey: ["release-notes", tokenId],
    queryFn: getReleaseNotes,
    enabled: hasFeature(discovery.data, "auth", 6),
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })
  const save = useMutation({ mutationFn: acknowledgeRelease })
  if (!data?.releases.length || save.isSuccess) return null

  return (
    <Dialog defaultOpen>
      <DialogContent
        initialFocus={title}
        className="flex max-h-[min(80dvh,44rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl"
      >
        <DialogHeader className="gap-1 border-b px-5 py-4 pr-12">
          <DialogTitle
            ref={title}
            tabIndex={-1}
            className="text-lg font-semibold outline-none"
          >
            What’s new in Substrate
          </DialogTitle>
          <DialogDescription>
            Updates from v{data.since} to v{data.through}
          </DialogDescription>
        </DialogHeader>
        <div
          role="region"
          aria-label="Release notes"
          tabIndex={0}
          className="min-h-0 divide-y overflow-y-auto overscroll-contain px-5 outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
        >
          {groupChanges(data.releases).map(([scope, changes]) => (
            <section key={scope} className="py-4">
              <h3 className="mb-2 text-base font-semibold wrap-anywhere">
                {scope}
              </h3>
              <ul className="space-y-2">
                {changes.map(({ label, text }, index) => (
                  <li
                    key={index}
                    className="grid grid-cols-[3rem_1fr] gap-2 leading-relaxed"
                  >
                    <span
                      className={
                        label === "Added"
                          ? "font-medium text-ok"
                          : "font-medium text-muted-foreground"
                      }
                    >
                      {label}
                    </span>{" "}
                    <span className="wrap-anywhere">{text}</span>
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
        <DialogFooter className="m-0 shrink-0 sm:items-center">
          {save.isError && (
            <p role="alert" className="mr-auto text-sm text-destructive">
              Couldn’t mark these updates as read. Try again.
            </p>
          )}
          <Button
            className="min-w-20"
            disabled={save.isPending}
            onClick={() => {
              // A different person may have signed in in another tab.
              if (tokenId !== getTokenId()) {
                window.location.reload()
                return
              }
              save.mutate({ version: data.through })
            }}
          >
            {save.isPending ? "Saving…" : "OK"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function scopeTitle(scope: string) {
  return scope
    .split(",")
    .map((name) => {
      if (/^(api|cli|llm|mcp|ui)$/.test(name)) return name.toUpperCase()
      return name.charAt(0).toUpperCase() + name.slice(1)
    })
    .join(", ")
}

function groupChanges(releases: ServerRelease[]) {
  const groups = new Map<string, { label: string; text: string }[]>()
  // Keep the server's newest-first order within each category.
  for (const category of ["added", "fixed"] as const) {
    const label = category === "added" ? "Added" : "Fixed"
    for (const release of releases) {
      for (const change of release[category] ?? []) {
        const scope = change.scope ? scopeTitle(change.scope) : "General"
        const items = groups.get(scope) ?? []
        items.push({ label, text: change.text })
        groups.set(scope, items)
      }
    }
  }
  return [...groups].sort(([a], [b]) => a.localeCompare(b, "en"))
}
