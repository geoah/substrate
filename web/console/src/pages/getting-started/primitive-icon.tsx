import {
  BotIcon,
  BoxIcon,
  BracesIcon,
  CpuIcon,
  FileTextIcon,
  KeyRoundIcon,
  Link2Icon,
  PackageIcon,
  PlugIcon,
  Table2Icon,
  WalletIcon,
  WorkflowIcon,
  ZapIcon,
  type LucideIcon,
} from "lucide-react"

import { HUE_CLASSES, type KindHue } from "@/lib/kind-glyph"
import { cn } from "@/lib/utils"

// These name concepts in the guide. A specific collection still uses KindGlyph.
const marks = {
  kind: [BoxIcon, "blue"],
  record: [FileTextIcon, "teal"],
  reference: [Link2Icon, "pink"],
  view: [Table2Icon, "teal"],
  agent: [BotIcon, "purple"],
  function: [BracesIcon, "purple"],
  trigger: [ZapIcon, "orange"],
  automation: [WorkflowIcon, "orange"],
  provider: [PlugIcon, "green"],
  model: [CpuIcon, "blue"],
  secret: [KeyRoundIcon, "brown"],
  budget: [WalletIcon, "green"],
  package: [PackageIcon, "brown"],
} as const satisfies Record<string, readonly [LucideIcon, KindHue]>

export type Primitive = keyof typeof marks

export function PrimitiveIcon({
  type,
  className,
}: {
  type: Primitive
  className?: string
}) {
  const [Icon, hue] = marks[type]
  return (
    <span
      aria-hidden
      className={cn(
        "inline-grid size-8 shrink-0 place-items-center rounded-lg",
        HUE_CLASSES[hue].tile,
        className
      )}
    >
      <Icon className="size-4" />
    </span>
  )
}
