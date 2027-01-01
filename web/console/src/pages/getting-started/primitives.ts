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

import type { KindHue } from "@/lib/kind-glyph"

// These name concepts in the guide. A specific collection still uses KindGlyph.
export const marks = {
  kind: { icon: BoxIcon, hue: "blue", label: "Kinds" },
  record: { icon: FileTextIcon, hue: "teal", label: "Records" },
  reference: { icon: Link2Icon, hue: "pink", label: "References" },
  view: { icon: Table2Icon, hue: "teal", label: "Views" },
  agent: { icon: BotIcon, hue: "purple", label: "Agents" },
  function: { icon: BracesIcon, hue: "purple", label: "Functions" },
  trigger: { icon: ZapIcon, hue: "orange", label: "Triggers" },
  automation: { icon: WorkflowIcon, hue: "orange", label: "Automations" },
  provider: { icon: PlugIcon, hue: "green", label: "Providers" },
  model: { icon: CpuIcon, hue: "blue", label: "Models" },
  secret: { icon: KeyRoundIcon, hue: "brown", label: "Secrets" },
  budget: { icon: WalletIcon, hue: "green", label: "Budgets" },
  package: { icon: PackageIcon, hue: "brown", label: "Packages" },
} as const satisfies Record<
  string,
  { icon: LucideIcon; hue: KindHue; label: string }
>

export type Primitive = keyof typeof marks
