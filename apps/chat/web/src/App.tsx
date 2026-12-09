import { useSubstrate } from "@substrate/react"
import {
  Check,
  Mic,
  MicOff,
  Phone,
  PhoneOff,
  RefreshCw,
  Send,
  Sparkles,
  X,
} from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { VoiceOrb } from "./components/VoiceOrb"
import {
  fetchVoiceCapabilities,
  VoiceClient,
  type VoiceClientSnapshot,
} from "./voice/client"
import type { VoiceAgentCapability } from "./voice/protocol"

const INITIAL_SNAPSHOT: VoiceClientSnapshot = {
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

export function App() {
  const { session, signOut } = useSubstrate()
  const [agents, setAgents] = useState<VoiceAgentCapability[]>([])
  const [selectedAgent, setSelectedAgent] = useState<string>("")
  const [capError, setCapError] = useState<string>()
  const [snap, setSnap] = useState<VoiceClientSnapshot>(INITIAL_SNAPSHOT)
  const [textDraft, setTextDraft] = useState("")
  const clientRef = useRef<VoiceClient | null>(null)
  const transcriptEndRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let cancelled = false
    void fetchVoiceCapabilities(session.server, session.token).then(
      (caps) => {
        if (cancelled) return
        setCapError(undefined)
        setAgents(caps.agents)
        setSelectedAgent((cur) => {
          if (cur && caps.agents.some((a) => a.agent === cur)) return cur
          const moss = caps.agents.find((a) => a.name === "moss")
          return moss?.agent ?? caps.agents[0]?.agent ?? ""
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
  }, [session.server, session.token])

  useEffect(() => {
    transcriptEndRef.current?.scrollIntoView({ behavior: "smooth" })
  }, [snap.transcript.length])

  useEffect(() => {
    return () => {
      void clientRef.current?.stop()
    }
  }, [])

  const activeCapability = agents.find((a) => a.agent === selectedAgent)
  const inSession = snap.phase !== "idle" && snap.phase !== "error"

  async function startCall(newThread = false) {
    if (!selectedAgent) return
    await clientRef.current?.stop()
    setSnap(INITIAL_SNAPSHOT)
    const client = new VoiceClient({
      baseUrl: session.server,
      token: session.token,
      agent: selectedAgent,
      newThread,
      onStateChange: (next) => setSnap(next),
    })
    clientRef.current = client
    try {
      await client.start()
    } catch {
      // Snapshot already transitioned to error.
    }
  }

  async function endCall() {
    await clientRef.current?.stop()
    clientRef.current = null
  }

  function handleSendText(e: React.FormEvent) {
    e.preventDefault()
    if (!textDraft.trim() || !clientRef.current) return
    clientRef.current.sendText(textDraft)
    setTextDraft("")
  }

  return (
    <div className="flex min-h-dvh flex-col bg-neutral-50 text-neutral-950 dark:bg-neutral-950 dark:text-neutral-50">
      <header className="flex items-center justify-between border-b border-neutral-200 px-4 py-3 dark:border-neutral-800">
        <div className="flex items-center gap-3">
          <span className="font-semibold">Substrate Chat</span>
          <span className="rounded-full bg-neutral-200 px-2.5 py-0.5 text-xs text-neutral-700 dark:bg-neutral-800 dark:text-neutral-300">
            {session.repository}
          </span>
        </div>
        <div className="flex items-center gap-2">
          {agents.length > 0 && (
            <select
              aria-label="Voice agent"
              disabled={inSession}
              value={selectedAgent}
              onChange={(e) => setSelectedAgent(e.target.value)}
              className="rounded-lg border border-neutral-300 bg-white px-2.5 py-1.5 text-sm dark:border-neutral-700 dark:bg-neutral-900"
            >
              {agents.map((a) => (
                <option key={a.agent} value={a.agent}>
                  {a.name} ({a.source || "unconfigured"})
                </option>
              ))}
            </select>
          )}
          <button
            type="button"
            onClick={() => void signOut()}
            className="rounded-lg px-2.5 py-1.5 text-xs text-neutral-500 hover:bg-neutral-200 dark:hover:bg-neutral-800"
          >
            Sign out
          </button>
        </div>
      </header>

      <main className="mx-auto flex w-full max-w-2xl flex-1 flex-col justify-between gap-6 px-4 py-6">
        <div className="flex flex-col items-center gap-3 pt-4">
          <VoiceOrb
            phase={snap.phase}
            audioLevel={snap.audioLevel}
            muted={snap.muted}
            onTap={
              snap.phase === "speaking"
                ? () => clientRef.current?.bargeIn()
                : undefined
            }
          />

          {snap.threadId && (
            <div className="text-xs text-neutral-500 dark:text-neutral-400">
              {snap.resumed ? "Resumed daily thread" : "Thread"} ·{" "}
              <span className="font-mono">{snap.threadId}</span>
            </div>
          )}

          {capError && (
            <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2 text-sm text-rose-600 dark:text-rose-400">
              {capError}
            </div>
          )}

          {activeCapability && !activeCapability.ready && (
            <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2 text-center text-sm text-amber-700 dark:text-amber-300">
              {activeCapability.problem ||
                "Configure a Gemini API key or operator default to start live voice."}
            </div>
          )}

          {snap.error && (
            <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 px-4 py-2 text-sm text-rose-600 dark:text-rose-400">
              {snap.error}
            </div>
          )}

          {snap.mossSummary && (
            <div className="flex items-center gap-2 rounded-full border border-amber-400/30 bg-amber-400/10 px-4 py-1.5 text-xs font-medium text-amber-700 dark:text-amber-300">
              <Sparkles className="size-3.5" />
              <span>Moss is working: {snap.mossSummary}</span>
              {snap.mossTools.length > 0 && (
                <span className="font-mono opacity-80">
                  ({snap.mossTools[snap.mossTools.length - 1]?.tool})
                </span>
              )}
            </div>
          )}

          {snap.pendingApprovals.map((appr) => (
            <div
              key={appr.id}
              className="flex w-full items-center justify-between gap-3 rounded-2xl border border-amber-500/35 bg-amber-500/10 px-4 py-3"
            >
              <div className="text-sm">
                <div className="font-medium text-amber-900 dark:text-amber-200">
                  {appr.summary}
                </div>
                <div className="text-xs text-amber-700/80 dark:text-amber-300/80">
                  Say &ldquo;Yes, approve&rdquo; or &ldquo;No, deny&rdquo;
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                <button
                  type="button"
                  onClick={() =>
                    clientRef.current?.decideApproval(
                      appr.id,
                      appr.kind,
                      "approve"
                    )
                  }
                  className="inline-flex items-center gap-1 rounded-full bg-emerald-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-700"
                >
                  <Check className="size-3.5" />
                  Approve
                </button>
                <button
                  type="button"
                  onClick={() =>
                    clientRef.current?.decideApproval(
                      appr.id,
                      appr.kind,
                      "deny"
                    )
                  }
                  className="inline-flex items-center gap-1 rounded-full bg-neutral-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-neutral-800"
                >
                  <X className="size-3.5" />
                  Deny
                </button>
              </div>
            </div>
          ))}
        </div>

        <section
          aria-label="Live transcript"
          className="max-h-64 flex-1 overflow-y-auto rounded-2xl border border-neutral-200 bg-white/70 p-4 backdrop-blur-sm dark:border-neutral-800 dark:bg-neutral-900/60"
        >
          {snap.transcript.length === 0 ? (
            <p className="text-center text-sm text-neutral-400">
              {inSession
                ? "Speak naturally — live captions appear here."
                : "Press Start Voice to begin talking."}
            </p>
          ) : (
            <div className="flex flex-col gap-2.5 text-sm">
              {snap.transcript.map((item) => (
                <div
                  key={item.id}
                  className={
                    item.role === "user"
                      ? "self-end rounded-2xl bg-(--sx-accent) px-3.5 py-2 text-white"
                      : item.role === "system"
                        ? "self-center text-xs text-neutral-500"
                        : "self-start rounded-2xl bg-neutral-200/80 px-3.5 py-2 text-neutral-900 dark:bg-neutral-800 dark:text-neutral-100"
                  }
                >
                  <span>{item.text}</span>
                  {item.interrupted && (
                    <span className="ml-2 text-[10px] tracking-wide uppercase opacity-60">
                      interrupted
                    </span>
                  )}
                </div>
              ))}
              <div ref={transcriptEndRef} />
            </div>
          )}
        </section>

        <div className="flex flex-col gap-3 pb-2">
          {inSession && (
            <form onSubmit={handleSendText} className="flex items-center gap-2">
              <input
                type="text"
                value={textDraft}
                onChange={(e) => setTextDraft(e.target.value)}
                placeholder="Type a note or silent command into the voice session…"
                className="flex-1 rounded-full border border-neutral-300 bg-white px-4 py-2 text-sm dark:border-neutral-700 dark:bg-neutral-900"
              />
              <button
                type="submit"
                aria-label="Send message"
                className="inline-flex size-9 items-center justify-center rounded-full bg-neutral-900 text-white dark:bg-neutral-100 dark:text-neutral-900"
              >
                <Send className="size-4" />
              </button>
            </form>
          )}

          <div className="flex items-center justify-center gap-3">
            {!inSession ? (
              <>
                <button
                  type="button"
                  disabled={!activeCapability?.ready}
                  onClick={() => void startCall(false)}
                  className="inline-flex items-center gap-2 rounded-full bg-(--sx-accent) px-6 py-3 text-sm font-medium text-white shadow-lg transition hover:opacity-95 disabled:opacity-40"
                >
                  <Phone className="size-4" />
                  Start Voice
                </button>
                <button
                  type="button"
                  disabled={!activeCapability?.ready}
                  onClick={() => void startCall(true)}
                  title="Start a fresh chat thread instead of resuming today's daily thread"
                  className="inline-flex items-center gap-1.5 rounded-full border border-neutral-300 px-4 py-3 text-sm font-medium hover:bg-neutral-100 disabled:opacity-40 dark:border-neutral-700 dark:hover:bg-neutral-800"
                >
                  <RefreshCw className="size-4" />
                  New thread
                </button>
              </>
            ) : (
              <>
                <button
                  type="button"
                  onClick={() => clientRef.current?.setMuted(!snap.muted)}
                  aria-label={
                    snap.muted ? "Unmute microphone" : "Mute microphone"
                  }
                  className="inline-flex size-12 items-center justify-center rounded-full border border-neutral-300 bg-white shadow-sm hover:bg-neutral-100 dark:border-neutral-700 dark:bg-neutral-900 dark:hover:bg-neutral-800"
                >
                  {snap.muted ? (
                    <MicOff className="size-5 text-rose-500" />
                  ) : (
                    <Mic className="size-5" />
                  )}
                </button>
                {snap.phase === "speaking" && (
                  <button
                    type="button"
                    onClick={() => clientRef.current?.bargeIn()}
                    className="rounded-full border border-neutral-300 px-4 py-2.5 text-xs font-medium hover:bg-neutral-100 dark:border-neutral-700 dark:hover:bg-neutral-800"
                  >
                    Interrupt
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => void endCall()}
                  aria-label="End voice session"
                  className="inline-flex items-center gap-2 rounded-full bg-rose-600 px-6 py-3 text-sm font-medium text-white shadow-lg hover:bg-rose-700"
                >
                  <PhoneOff className="size-4" />
                  End
                </button>
              </>
            )}
          </div>
        </div>
      </main>
    </div>
  )
}
