import { Link, useParams, useSearch } from "@tanstack/react-router"
import {
  CheckIcon,
  MessageSquareIcon,
  MicIcon,
  MicOffIcon,
  PhoneIcon,
  PhoneOffIcon,
  RefreshCwIcon,
  SendIcon,
  SparklesIcon,
  XIcon,
} from "lucide-react"
import { useEffect, useRef, useState } from "react"

import { AgentMark } from "@/components/agent/agent-mark"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Button } from "@/components/ui/button"
import {
  ConsoleVoiceClient,
  fetchConsoleVoiceCapabilities,
  type ConsoleVoiceAgentCapability,
  type ConsoleVoicePhase,
  type ConsoleVoiceSnapshot,
} from "@/lib/voice-client"

const INITIAL_SNAPSHOT: ConsoleVoiceSnapshot = {
  phase: "idle",
  muted: false,
  epoch: 1,
  playedMs: 0,
  audioLevel: 0,
  resumed: false,
  mossTools: [],
  pendingApprovals: [],
  transcript: [],
}

const PHASE_LABEL: Record<ConsoleVoicePhase, string> = {
  idle: "Ready",
  connecting: "Connecting…",
  listening: "Listening",
  thinking: "Thinking",
  working: "Moss is working",
  speaking: "Speaking",
  approval: "Needs approval",
  error: "Connection error",
}

export function VoicePage() {
  const params: { agent?: string } = useParams({ strict: false })
  const search: { thread?: string } = useSearch({ strict: false })
  const routeAgent = params.agent
  const routeThread = search.thread

  const [capabilities, setCapabilities] = useState<
    ConsoleVoiceAgentCapability[]
  >([])
  const [selectedAgent, setSelectedAgent] = useState<string>(routeAgent ?? "")
  const [capError, setCapError] = useState<string>()
  const [snap, setSnap] = useState<ConsoleVoiceSnapshot>(INITIAL_SNAPSHOT)
  const [textDraft, setTextDraft] = useState("")
  const clientRef = useRef<ConsoleVoiceClient | null>(null)
  const transcriptEndRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let cancelled = false
    void fetchConsoleVoiceCapabilities().then(
      (agents) => {
        if (cancelled) return
        setCapError(undefined)
        setCapabilities(agents)
        setSelectedAgent((cur) => {
          if (routeAgent && agents.some((a) => a.agent === routeAgent)) {
            return routeAgent
          }
          if (cur && agents.some((a) => a.agent === cur)) return cur
          const moss = agents.find((a) => a.name === "moss")
          return moss?.agent ?? agents[0]?.agent ?? ""
        })
      },
      (err) => {
        if (cancelled) return
        setCapError(err instanceof Error ? err.message : String(err))
      }
    )
    return () => {
      cancelled = true
    }
  }, [routeAgent])

  useEffect(() => {
    transcriptEndRef.current?.scrollIntoView({ behavior: "smooth" })
  }, [snap.transcript.length])

  useEffect(() => {
    return () => {
      void clientRef.current?.stop()
    }
  }, [])

  const active = capabilities.find((a) => a.agent === selectedAgent)
  const inSession = snap.phase !== "idle" && snap.phase !== "error"

  async function startSession(newThread = false) {
    if (!selectedAgent) return
    await clientRef.current?.stop()
    setSnap(INITIAL_SNAPSHOT)
    const client = new ConsoleVoiceClient({
      agent: selectedAgent,
      threadId: newThread ? undefined : routeThread,
      newThread,
      onStateChange: (next) => setSnap(next),
    })
    clientRef.current = client
    try {
      await client.start()
    } catch {
      // Snapshot updated to error.
    }
  }

  async function stopSession() {
    await clientRef.current?.stop()
    clientRef.current = null
  }

  function submitText(e: React.FormEvent) {
    e.preventDefault()
    if (!textDraft.trim() || !clientRef.current) return
    clientRef.current.sendText(textDraft)
    setTextDraft("")
  }

  const orbScale =
    snap.phase === "idle" || snap.muted
      ? 1
      : 1 + Math.min(0.28, snap.audioLevel * 0.28)

  return (
    <DocPage>
      <PageHeader
        title={active ? `Talk to ${active.name}` : "Live Voice"}
        glyph={
          selectedAgent ? <AgentMark id={selectedAgent} size="lg" /> : undefined
        }
        meta={
          <span className="text-muted-foreground">
            {active
              ? `${active.voice} · ${active.model} (${active.source || "no key"})`
              : "Full-duplex bidirectional voice session sharing your chat thread."}
          </span>
        }
        actions={
          <div className="flex items-center gap-2">
            {snap.threadId && (
              <Button
                size="sm"
                variant="outline"
                render={
                  <Link to="/agents" search={{ thread: snap.threadId }}>
                    <MessageSquareIcon />
                    Open in Chat
                  </Link>
                }
              />
            )}
            {capabilities.length > 0 && (
              <select
                aria-label="Select voice agent"
                disabled={inSession}
                value={selectedAgent}
                onChange={(e) => setSelectedAgent(e.target.value)}
                className="rounded-md border border-input bg-background px-2.5 py-1.5 text-sm"
              >
                {capabilities.map((cap) => (
                  <option key={cap.agent} value={cap.agent}>
                    {cap.name}
                  </option>
                ))}
              </select>
            )}
          </div>
        }
      />

      <div className="mt-6 flex flex-col items-center gap-6">
        <button
          type="button"
          onClick={
            snap.phase === "speaking"
              ? () => clientRef.current?.bargeIn()
              : undefined
          }
          className="relative flex size-44 items-center justify-center rounded-full focus:outline-none"
          aria-label={PHASE_LABEL[snap.phase]}
        >
          <span
            className="pointer-events-none absolute inset-0 rounded-full bg-violet-500/20 blur-2xl transition-transform duration-150"
            style={{ transform: `scale(${(orbScale * 1.15).toFixed(3)})` }}
          />
          <span
            className="pointer-events-none absolute inset-3 rounded-full bg-gradient-to-tr from-violet-500 to-indigo-500 opacity-85 shadow-xl transition-transform duration-100"
            style={{ transform: `scale(${orbScale.toFixed(3)})` }}
          />
          <span className="pointer-events-none relative text-xs font-medium tracking-wide text-white/95">
            {snap.muted && snap.phase === "listening"
              ? "Muted"
              : PHASE_LABEL[snap.phase]}
          </span>
        </button>

        {capError && (
          <div className="w-full max-w-xl rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-2 text-sm text-destructive">
            {capError}
          </div>
        )}

        {active && !active.ready && (
          <div className="w-full max-w-xl rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-2 text-sm text-amber-800 dark:text-amber-300">
            {active.problem ||
              "Add a Gemini key on Providers to start live voice."}
          </div>
        )}

        {snap.error && (
          <div className="w-full max-w-xl rounded-lg border border-destructive/40 bg-destructive/10 px-4 py-2 text-sm text-destructive">
            {snap.error}
          </div>
        )}

        {snap.mossSummary && (
          <div className="inline-flex items-center gap-2 rounded-full border border-amber-500/35 bg-amber-500/10 px-4 py-1.5 text-xs font-medium text-amber-800 dark:text-amber-300">
            <SparklesIcon className="size-3.5" />
            <span>Moss is working: {snap.mossSummary}</span>
          </div>
        )}

        {snap.pendingApprovals.map((appr) => (
          <div
            key={appr.id}
            className="flex w-full max-w-xl items-center justify-between gap-3 rounded-xl border border-amber-500/40 bg-amber-500/10 px-4 py-3"
          >
            <div className="text-sm">
              <div className="font-medium">{appr.summary}</div>
              <div className="text-xs text-muted-foreground">
                Say &ldquo;Yes, approve&rdquo; or choose below
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-2">
              <Button
                size="sm"
                onClick={() =>
                  clientRef.current?.decideApproval(
                    appr.id,
                    appr.kind,
                    "approve"
                  )
                }
              >
                <CheckIcon />
                Approve
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  clientRef.current?.decideApproval(appr.id, appr.kind, "deny")
                }
              >
                <XIcon />
                Deny
              </Button>
            </div>
          </div>
        ))}

        <div className="max-h-72 w-full max-w-xl overflow-y-auto rounded-xl border bg-card p-4">
          {snap.transcript.length === 0 ? (
            <p className="text-center text-sm text-muted-foreground">
              {inSession
                ? "Speak normally — live captions and replies appear here."
                : "Start Voice to resume today's daily thread or start a new one."}
            </p>
          ) : (
            <div className="flex flex-col gap-2 text-sm">
              {snap.transcript.map((item) => (
                <div
                  key={item.id}
                  className={
                    item.role === "user"
                      ? "self-end rounded-xl bg-primary px-3 py-1.5 text-primary-foreground"
                      : item.role === "system"
                        ? "self-center text-xs text-muted-foreground"
                        : "self-start rounded-xl bg-muted px-3 py-1.5"
                  }
                >
                  {item.text}
                </div>
              ))}
              <div ref={transcriptEndRef} />
            </div>
          )}
        </div>

        {inSession && (
          <form
            onSubmit={submitText}
            className="flex w-full max-w-xl items-center gap-2"
          >
            <input
              type="text"
              value={textDraft}
              onChange={(e) => setTextDraft(e.target.value)}
              placeholder="Send a quiet note into the live conversation…"
              className="flex-1 rounded-full border border-input bg-background px-4 py-2 text-sm"
            />
            <Button type="submit" size="icon" aria-label="Send note">
              <SendIcon />
            </Button>
          </form>
        )}

        <div className="flex items-center gap-3">
          {!inSession ? (
            <>
              <Button
                disabled={!active?.ready}
                onClick={() => void startSession(false)}
              >
                <PhoneIcon />
                Start Voice
              </Button>
              <Button
                variant="outline"
                disabled={!active?.ready}
                onClick={() => void startSession(true)}
              >
                <RefreshCwIcon />
                New thread
              </Button>
            </>
          ) : (
            <>
              <Button
                variant="outline"
                onClick={() => clientRef.current?.setMuted(!snap.muted)}
              >
                {snap.muted ? <MicOffIcon /> : <MicIcon />}
                {snap.muted ? "Unmute" : "Mute"}
              </Button>
              {snap.phase === "speaking" && (
                <Button
                  variant="outline"
                  onClick={() => clientRef.current?.bargeIn()}
                >
                  Interrupt
                </Button>
              )}
              <Button variant="destructive" onClick={() => void stopSession()}>
                <PhoneOffIcon />
                End
              </Button>
            </>
          )}
        </div>
      </div>
    </DocPage>
  )
}
