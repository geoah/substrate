import { Link } from "@tanstack/react-router"
import { CheckIcon, ChevronRightIcon } from "lucide-react"

import { cn } from "@/lib/utils"

const steps = [
  ["assistant", "Set up Moss, your assistant"],
  ["build", "Build a collection"],
  ["record", "Save a record"],
] as const

export function Checklist({
  current,
  assistant,
  collection = false,
  record = false,
}: {
  current?: string
  assistant: boolean
  collection?: boolean
  record?: boolean
}) {
  const done = [assistant, collection, record]
  return (
    <ol
      aria-label="Getting started"
      className={cn(
        "divide-y divide-border",
        current && "sm:flex sm:divide-x sm:divide-y-0"
      )}
    >
      {steps.map(([step, label], index) => {
        const active = current === step
        return (
          <li key={step} className="min-w-0 sm:flex-1">
            <Link
              to="/getting-started"
              search={{ step }}
              aria-current={active ? "step" : undefined}
              className={cn(
                "flex h-full items-center gap-2.5 px-3 py-3 text-[13px] font-medium hover:bg-hover",
                active && "bg-primary-soft text-primary-text"
              )}
            >
              <span
                className={cn(
                  "grid size-5 shrink-0 place-content-center rounded-full border text-xs tabular-nums",
                  active && "border-primary bg-primary text-primary-foreground",
                  done[index] && "border-transparent bg-ok-soft text-ok"
                )}
              >
                {done[index] ? (
                  <>
                    <CheckIcon className="size-3.5" aria-hidden />
                    <span className="sr-only">Complete</span>
                  </>
                ) : (
                  index + 1
                )}
              </span>
              <span>{label}</span>
              {!current && (
                <ChevronRightIcon
                  className="ml-auto size-4 text-faint"
                  aria-hidden
                />
              )}
            </Link>
          </li>
        )
      })}
    </ol>
  )
}
