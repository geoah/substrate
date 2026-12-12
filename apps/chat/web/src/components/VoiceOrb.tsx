import type { VoicePhase } from "@substrate/client"
import { useEffect, useState } from "react"

const PHASE_PALETTE: Record<
  VoicePhase,
  { core: string; halo: string; label: string }
> = {
  idle: {
    core: "from-violet-500/80 to-indigo-600/80",
    halo: "bg-violet-500/20",
    label: "Ready",
  },
  connecting: {
    core: "from-violet-400 to-indigo-500",
    halo: "bg-violet-400/25",
    label: "Connecting…",
  },
  listening: {
    core: "from-violet-500 to-fuchsia-500",
    halo: "bg-violet-500/30",
    label: "Listening",
  },
  thinking: {
    core: "from-indigo-500 to-purple-500",
    halo: "bg-indigo-500/30",
    label: "Thinking",
  },
  working: {
    core: "from-amber-400 to-orange-500",
    halo: "bg-amber-400/30",
    label: "Working",
  },
  speaking: {
    core: "from-emerald-400 to-violet-500",
    halo: "bg-emerald-400/35",
    label: "Speaking",
  },
  approval: {
    core: "from-amber-400 to-rose-500",
    halo: "bg-amber-400/35",
    label: "Needs approval",
  },
  error: {
    core: "from-rose-500 to-red-600",
    halo: "bg-rose-500/30",
    label: "Connection issue",
  },
}

export function VoiceOrb(props: {
  phase: VoicePhase
  readLevel: () => number
  muted: boolean
  onTap?: () => void
}) {
  const palette = PHASE_PALETTE[props.phase]
  const [meter, setMeter] = useState(0)
  const { readLevel } = props
  const active =
    props.phase === "speaking" || (!props.muted && props.phase === "listening")
  useEffect(() => {
    if (
      !active ||
      window.matchMedia("(prefers-reduced-motion: reduce)").matches
    )
      return
    const tick = window.setInterval(() => setMeter(readLevel()), 50)
    return () => window.clearInterval(tick)
  }, [active, readLevel])
  const level = active ? meter : 0
  const levelScale = 1 + Math.min(0.28, level * 0.28)
  const haloScale = 1.18 + Math.min(0.45, level * 0.45)

  return (
    <div className="flex flex-col items-center gap-4 select-none">
      <button
        type="button"
        onClick={props.onTap}
        disabled={!props.onTap}
        aria-label={
          props.phase === "speaking" ? "Interrupt speaker" : palette.label
        }
        className="relative flex size-48 items-center justify-center rounded-full focus:outline-none focus-visible:ring-2 focus-visible:ring-(--sx-accent)"
      >
        <span
          className={`pointer-events-none absolute inset-0 rounded-full blur-2xl transition-transform duration-150 ${palette.halo}`}
          style={{ transform: `scale(${haloScale.toFixed(3)})` }}
        />
        <span
          className={`pointer-events-none absolute inset-3 rounded-full bg-gradient-to-tr opacity-85 shadow-2xl transition-transform duration-100 motion-reduce:animate-none! ${palette.core}`}
          style={{
            transform: `scale(${levelScale.toFixed(3)})`,
            animation:
              props.phase === "thinking" || props.phase === "working"
                ? "voice-spin-slow 5s linear infinite"
                : "voice-breathe 3.2s ease-in-out infinite",
          }}
        />
        <span className="pointer-events-none absolute inset-8 rounded-full bg-white/15 backdrop-blur-md" />
      </button>
      <div
        role="status"
        className="text-sm font-medium tracking-wide text-neutral-600 dark:text-neutral-300"
      >
        {props.muted && props.phase === "listening" ? "Muted" : palette.label}
      </div>
    </div>
  )
}
