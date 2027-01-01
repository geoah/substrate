import { useMemo, useState } from "react"
import { Link } from "@tanstack/react-router"
import { ChevronDownIcon, ChevronRightIcon } from "lucide-react"

import { OverviewCards } from "@/components/home/overview-cards"
import { NeedsAttention } from "@/components/home/needs-attention"
import { DocPage } from "@/components/identity/page-layout"
import { PageHeader } from "@/components/identity/page-header"
import { Button } from "@/components/ui/button"
import { getRepository } from "@/lib/api/session"
import { collectionGroups } from "@/lib/collections"

import { Checklist } from "./getting-started/checklist"
import { PrimitiveIcon } from "./getting-started/primitive-icon"
import { useProgress } from "./getting-started/progress"
import { courseSections } from "./getting-started/recipes"

const projects = [
  ["collection", "kind", "Create a kind", "Track books, recipes or trips."],
  ["view", "view", "Create a view", "Filter and sort a collection."],
  [
    "function",
    "function",
    "Create a function",
    "Build a tool to clean up lists.",
  ],
  [
    "watch",
    "automation",
    "Create an automation",
    "Flag a phrase in your records.",
  ],
] as const

function LearningSections() {
  return (
    <section className="min-w-0">
      <h2 className="mb-2 text-[17px] font-semibold tracking-tight">
        Learn by doing
      </h2>
      {courseSections.map(({ title, step, lessons }) => (
        <section
          key={step}
          aria-labelledby={`home-${step}`}
          className="border-t py-3 text-sm"
        >
          <h3 id={`home-${step}`}>
            <Link
              to="/getting-started"
              search={{ step }}
              className="flex items-center gap-2 font-medium hover:underline"
            >
              {title}
              <ChevronRightIcon className="size-4 text-faint" aria-hidden />
            </Link>
          </h3>
          <ul className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-[13px]">
            {lessons.map((r) => (
              <li key={r.id}>
                <Link
                  to="/getting-started"
                  search={{ step, lesson: r.id }}
                  className="inline-flex min-h-6 items-center text-primary-text hover:underline [@media(pointer:coarse)]:min-h-10"
                >
                  {r.shortTitle ?? r.title}
                </Link>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </section>
  )
}

function Projects() {
  return (
    <section className="min-w-0 self-start rounded-xl border border-kind-purple-fg/15 bg-kind-purple-bg/30 px-4 pt-3.5 pb-1">
      <h2 className="flex items-center gap-2 text-[17px] font-semibold tracking-tight">
        <span aria-hidden>✨</span> Build with Moss
      </h2>
      <p className="mt-1 text-[13px] text-muted-foreground">
        Describe an idea in chat. Review it before you apply.
      </p>
      <ul className="mt-2 divide-y divide-kind-purple-fg/10">
        {projects.map(([step, type, label, detail]) => (
          <li key={step}>
            <Link
              to="/getting-started"
              search={{ step }}
              className="-mx-2 flex items-center gap-3 rounded-lg px-2 py-2.5 text-sm hover:bg-kind-purple-bg/70"
            >
              <PrimitiveIcon type={type} />
              <span className="flex-1">
                <span className="block font-medium">{label}</span>
                <span className="mt-0.5 block text-[13px] text-muted-foreground">
                  {detail}
                </span>
              </span>
              <ChevronRightIcon className="size-4 text-faint" aria-hidden />
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}

function GettingStarted({
  progress,
}: {
  progress: ReturnType<typeof useProgress>
}) {
  const { done, count, pending, error, refreshError, retry } = progress
  const key = "substrate.guide.collapsed." + getRepository()
  const [collapsed, setCollapsed] = useState<boolean | undefined>(() => {
    try {
      const choice = localStorage.getItem(key)
      return choice === null ? undefined : choice === "yes"
    } catch {
      return undefined
    }
  })
  const hidden = collapsed ?? count === 3
  function toggle() {
    setCollapsed(!hidden)
    try {
      if (hidden && count < 3) localStorage.removeItem(key)
      else localStorage.setItem(key, hidden ? "no" : "yes")
    } catch {
      // The page still remembers the choice until the next visit.
    }
  }
  return (
    <section className="mt-7">
      <div className="mb-2 flex min-h-7 items-center gap-2 [@media(pointer:coarse)]:min-h-10">
        <h2 className="text-[17px] font-semibold tracking-tight">
          Getting started
        </h2>
        {error ? null : pending ? (
          <span role="status" className="text-[13px] text-muted-foreground">
            Checking progress…
          </span>
        ) : (
          <>
            <span className="text-[13px] text-muted-foreground">
              {count} of 3
            </span>
            <Button
              className="ml-auto text-muted-foreground"
              size="sm"
              variant="ghost"
              aria-expanded={!hidden}
              onClick={toggle}
            >
              {hidden ? "Show" : "Hide"}
              <ChevronDownIcon
                aria-hidden
                className={hidden ? "" : "rotate-180"}
              />
            </Button>
          </>
        )}
      </div>
      {(error || refreshError) && (
        <p role="alert" className="text-sm wrap-anywhere">
          {error || "Couldn’t refresh progress."}{" "}
          <Button variant="link" size="sm" onClick={() => void retry()}>
            Try again
          </Button>
          {error && (
            <Link
              className="text-primary-text hover:underline"
              to="/getting-started"
            >
              Open guide
            </Link>
          )}
        </p>
      )}
      {!pending && !error && !hidden && (
        <div className="overflow-hidden rounded-surface border">
          <Checklist {...done} />
        </div>
      )}
    </section>
  )
}

export function HomePage() {
  const progress = useProgress()
  const { registry } = progress
  const groups = useMemo(
    () => (registry.data ? collectionGroups(registry.data) : undefined),
    [registry.data]
  )
  return (
    <DocPage className="pb-16">
      <PageHeader title="Home" />
      <div className="mt-4">
        <OverviewCards groups={groups} />
      </div>
      <NeedsAttention />
      <GettingStarted key={getRepository()} progress={progress} />
      <div className="mt-7 grid gap-x-9 gap-y-6 md:grid-cols-2">
        <LearningSections />
        <Projects />
      </div>
    </DocPage>
  )
}
