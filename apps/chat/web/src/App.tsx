import { useSubstrate } from "@substrate/react"
import {
  Bell,
  BellOff,
  Check,
  Mic,
  MicOff,
  Phone,
  PhoneOff,
  RefreshCw,
  Send,
  LoaderCircle,
  X,
} from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"
import { VoiceOrb } from "./components/VoiceOrb"
import {
  fetchVoiceCapabilities,
  visibleVoiceWork,
  INITIAL_VOICE_SNAPSHOT,
  VoiceClient,
  type VoiceAgentCapability,
  type VoiceWork,
} from "@substrate/client"

function workLabel(work: VoiceWork): string {
  if ("summary" in work) return work.summary
  switch (work.tool) {
    case "query":
      return "Looking through your records…"
    case "neighborhood":
      return "Checking related records…"
    case "list_pending_approvals":
      return "Checking pending approvals…"
    default:
      return "Running a device action…"
  }
}

export function App() {
  const { session, client: api, signOut } = useSubstrate()
  const [agents, setAgents] = useState<VoiceAgentCapability[]>([])
  const [selectedAgent, setSelectedAgent] = useState<string>("")
  const [capError, setCapError] = useState<string>()
  const [snap, setSnap] = useState(INITIAL_VOICE_SNAPSHOT)
  const [textDraft, setTextDraft] = useState("")
  const clientRef = useRef<VoiceClient | null>(null)
  const readLevel = useCallback(
    () => clientRef.current?.getSnapshot().audioLevel ?? 0,
    []
  )
  const transcriptEndRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let cancelled = false
    void fetchVoiceCapabilities(api).then(
      (caps) => {
        if (cancelled) return
        setCapError(undefined)
        setAgents(caps)
        setSelectedAgent((cur) => {
          if (cur && caps.some((a) => a.agent === cur)) return cur
          const moss = caps.find((a) => a.name === "moss")
          return moss?.agent ?? caps[0]?.agent ?? ""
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
  }, [api])

  useEffect(() => {
    transcriptEndRef.current?.scrollIntoView({ behavior: "smooth" })
  }, [snap.transcript.length])

  useEffect(() => {
    return () => {
      const client = clientRef.current
      clientRef.current = null
      void client?.stop()
    }
  }, [api])

  const activeCapability = agents.find((a) => a.agent === selectedAgent)
  const inSession = snap.phase !== "idle" && snap.phase !== "error"

  async function startCall(newThread = false) {
    if (!selectedAgent) return
    await clientRef.current?.stop()
    setSnap(INITIAL_VOICE_SNAPSHOT)
    const client = new VoiceClient({
      client: api,
      agent: selectedAgent,
      newThread,
      onStateChange: (next) => {
        if (clientRef.current === client) setSnap(next)
      },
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
    if (clientRef.current.sendText(textDraft)) setTextDraft("")
  }

  return (
    <div className="flex min-h-dvh flex-col bg-neutral-50 text-neutral-950 dark:bg-neutral-950 dark:text-neutral-50">
      <header className="flex flex-wrap items-center justify-between gap-2 border-b border-neutral-200 px-4 py-3 dark:border-neutral-800">
        <div className="flex min-w-0 items-center gap-3">
          <span className="shrink-0 font-semibold">Substrate Chat</span>
          <span className="truncate rounded-full bg-neutral-200 px-2.5 py-0.5 text-xs text-neutral-700 dark:bg-neutral-800 dark:text-neutral-300">
            {session.repository}
          </span>
        </div>
        <div className="flex min-w-0 items-center gap-2">
          {agents.length > 0 && (
            <select
              aria-label="Voice agent"
              disabled={inSession}
              value={selectedAgent}
              onChange={(e) => setSelectedAgent(e.target.value)}
              className="min-w-0 rounded-lg border border-neutral-300 bg-white px-2.5 py-1.5 text-sm dark:border-neutral-700 dark:bg-neutral-900"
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
            className="shrink-0 rounded-lg px-2.5 py-1.5 text-xs text-neutral-500 hover:bg-neutral-200 dark:hover:bg-neutral-800"
          >
            Sign out
          </button>
        </div>
      </header>

      <main className="mx-auto flex w-full max-w-2xl min-w-0 flex-1 flex-col justify-between gap-6 px-4 py-6">
        <div className="flex flex-col items-center gap-3 pt-4">
          <VoiceOrb
            phase={snap.phase}
            readLevel={readLevel}
            muted={snap.muted}
            onTap={
              snap.phase === "speaking"
                ? () => clientRef.current?.bargeIn()
                : undefined
            }
          />

          {snap.threadId && (
            <p className="text-xs text-neutral-600 dark:text-neutral-400">
              {snap.resumed
                ? "Continuing today’s conversation"
                : "Saved in Chat"}
            </p>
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

          {inSession && snap.work.length > 0 && (
            <div
              role="status"
              className="flex w-full flex-col items-center gap-1 text-sm"
            >
              {visibleVoiceWork(snap.work).map((work) => (
                <span
                  key={JSON.stringify([
                    work.callId,
                    "tool" in work ? work.toolCallId : null,
                  ])}
                  className="flex max-w-full items-center gap-2"
                >
                  <LoaderCircle
                    aria-hidden="true"
                    className="size-4 shrink-0 motion-safe:animate-spin"
                  />
                  <span className="min-w-0 [overflow-wrap:anywhere]">
                    {workLabel(work)}
                  </span>
                </span>
              ))}
            </div>
          )}
          {snap.notice && inSession && (
            <div className="flex max-w-full items-center gap-2 text-sm text-neutral-600 dark:text-neutral-300">
              <span role="status" className="min-w-0 [overflow-wrap:anywhere]">
                {snap.notice}
              </span>
              <button
                type="button"
                onClick={() => clientRef.current?.dismissNotice()}
                className="p-2 underline"
              >
                Dismiss
              </button>
            </div>
          )}

          {inSession &&
            snap.pendingApprovals.map((appr) => (
              <div
                key={appr.id}
                className="flex w-full flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-500/35 bg-amber-500/10 px-4 py-3"
              >
                <div className="min-w-0 flex-1 basis-48 text-sm [overflow-wrap:anywhere]">
                  <div className="font-medium text-amber-900 dark:text-amber-200">
                    {appr.summary}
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
                    {appr.kind.endsWith("/approval") ? "Approve" : "Yes"}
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
                    {appr.kind.endsWith("/approval") ? "Deny" : "No"}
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
                  <span className="[overflow-wrap:anywhere] whitespace-pre-wrap">
                    {item.text}
                  </span>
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
                aria-label="Message"
                placeholder="Speak or type a message…"
                className="min-w-0 flex-1 rounded-full border border-neutral-300 bg-white px-4 py-2 text-sm dark:border-neutral-700 dark:bg-neutral-900"
              />
              <button
                type="submit"
                aria-label="Send message"
                disabled={!textDraft.trim() || !snap.sessionId}
                className="inline-flex size-10 shrink-0 items-center justify-center rounded-full bg-neutral-900 text-white disabled:opacity-40 dark:bg-neutral-100 dark:text-neutral-900"
              >
                <Send className="size-4" />
              </button>
            </form>
          )}

          <div className="flex flex-wrap items-center justify-center gap-3">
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
                {snap.proactive && (
                  <button
                    type="button"
                    aria-label="Speak background updates during this session"
                    aria-pressed={snap.proactiveSpeech}
                    title={
                      snap.proactiveSpeech
                        ? "Silence background updates"
                        : "Speak background updates during this session"
                    }
                    onClick={() =>
                      clientRef.current?.setProactiveSpeech(
                        !snap.proactiveSpeech
                      )
                    }
                    className="inline-flex size-12 items-center justify-center rounded-full border border-neutral-300 hover:bg-neutral-100 dark:border-neutral-700 dark:hover:bg-neutral-800"
                  >
                    {snap.proactiveSpeech ? (
                      <Bell className="size-5" />
                    ) : (
                      <BellOff className="size-5" />
                    )}
                  </button>
                )}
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
