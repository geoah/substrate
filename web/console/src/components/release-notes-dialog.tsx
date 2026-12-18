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
          {data.releases.map((release) => (
            <section key={release.version} className="space-y-3 py-5">
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <h3 className="text-base font-semibold">v{release.version}</h3>
                <time
                  className="text-xs text-muted-foreground"
                  dateTime={release.date}
                >
                  {new Date(release.date).toLocaleDateString(undefined, {
                    dateStyle: "medium",
                    timeZone: "UTC",
                  })}
                </time>
              </div>
              <ChangeList title="Added" items={release.added} />
              <ChangeList title="Fixed" items={release.fixed} />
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

function ChangeList({ title, items }: { title: string; items?: string[] }) {
  if (!items?.length) return null
  return (
    <div>
      <h4 className="mb-1 font-medium text-muted-foreground">{title}</h4>
      <ul className="list-disc space-y-1.5 pl-5 leading-relaxed wrap-anywhere marker:text-muted-foreground">
        {items.map((item, index) => (
          <li key={index}>{item}</li>
        ))}
      </ul>
    </div>
  )
}
