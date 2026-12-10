import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"

import { cn } from "@/lib/utils"

const calloutVariants = cva("border", {
  variants: {
    tone: {
      neutral: "border-border bg-panel text-muted-foreground",
      accent: "border-primary/35 bg-primary-soft text-foreground",
      ok: "border-ok/30 bg-ok-soft text-foreground",
      warn: "border-warning/30 bg-warn-soft text-foreground",
      bad: "border-destructive/30 bg-bad-soft text-destructive",
    },
    size: {
      default: "rounded-lg px-3.5 py-2.5 text-[13px]",
      compact: "rounded-md px-2.5 py-1.5 text-[12.5px]",
    },
  },
  defaultVariants: {
    tone: "neutral",
    size: "default",
  },
})

export function Callout({
  tone = "neutral",
  size = "default",
  className,
  role,
  ...props
}: React.ComponentProps<"div"> & VariantProps<typeof calloutVariants>) {
  return (
    <div
      data-slot="callout"
      data-tone={tone}
      role={role ?? (tone === "bad" ? "alert" : undefined)}
      className={cn(calloutVariants({ tone, size, className }))}
      {...props}
    />
  )
}
