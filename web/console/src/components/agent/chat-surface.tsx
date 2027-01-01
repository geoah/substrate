import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

/** The owner's words stay plain text in both full chat and guided projects. */
export function UserBubble({
  children,
  waiting = false,
}: {
  children: ReactNode
  waiting?: boolean
}) {
  return (
    <div
      data-slot="user-message"
      data-queued={waiting ? "" : undefined}
      className={cn(
        "max-w-[85%] self-end rounded-2xl rounded-br-md border border-border/90 bg-secondary px-4 py-2.5 text-[14.5px] leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap shadow-[0_1px_1px_rgba(0,0,0,0.02)] sm:max-w-[75%]",
        waiting &&
          "max-w-full border-dashed border-border-strong bg-transparent text-muted-foreground"
      )}
    >
      {children}
    </div>
  )
}

export function ComposerFrame({
  children,
  variant,
}: {
  children: ReactNode
  variant: "landing" | "docked"
}) {
  return (
    <div
      className={cn(
        "@container flex flex-col gap-2 rounded-2xl border border-border-strong bg-background transition-shadow focus-within:border-ring/60 focus-within:ring-2 focus-within:ring-ring/15",
        variant === "landing"
          ? "px-4 py-3 shadow-card"
          : "px-3.5 py-2.5 shadow-[0_1px_3px_rgba(0,0,0,0.04)]"
      )}
    >
      {children}
    </div>
  )
}
