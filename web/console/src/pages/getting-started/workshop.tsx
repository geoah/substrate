import { useEffect, useRef, useState } from "react"
import { useMutation } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { PropertyChoice } from "@/components/record/property-choice"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { UserBubble } from "@/components/agent/chat-surface"
import { MessageText } from "@/components/agent/message-text"
import { ArrowUpIcon, RotateCcwIcon } from "lucide-react"
import { ToolbarToggle } from "@/components/ui/toolbar-toggle"
import type { KindInfo } from "@/lib/api/types"
import { displayPlural } from "@/lib/kind-names"

import type { Plan } from "./recipes"
import { AssistantSetup } from "./AssistantSetup"
import { InvalidPlanReply } from "./planning-chat"
import { watchFields } from "./watch-fields"
import { answersFor, consult, type Project, type Step } from "./workshop-plan"
import { PrimitiveIcon } from "./primitive-icon"
import {
  EarlierMessages,
  MossTurn,
  PlanningInput,
  PlanningStatus,
  type Exchange,
} from "./workshop-chat"
import { WorkshopSummary } from "./workshop-summary"

const actions = [
  {
    action: "collection",
    icon: "kind",
    label: "Kind",
    title: "Create a kind",
    example:
      "I lend tools to friends. I want to track who has each tool and when it’s due back.",
  },
  {
    action: "view",
    icon: "view",
    label: "View",
    title: "Create a view",
    example: "Show only the details I need when checking recent entries.",
  },
  {
    action: "function",
    icon: "function",
    label: "Function",
    title: "Create a function",
    example:
      "I paste reading lists from friends. Remove repeats and sort the titles alphabetically.",
  },
  {
    action: "watch",
    icon: "automation",
    label: "Automation",
    title: "Create an automation",
    example: "Flag mentions of upcoming renewals so I can follow up.",
  },
] as const
const ideas = {
  Books:
    "I want to remember books I’ve read, what I thought of them and what to read next.",
  Recipes:
    "I want a collection of favorite recipes with prep time, ingredients and notes on what I’d change.",
  "Travel logs":
    "I want to record each place I visit, when I went and what I’d recommend to friends.",
}

export function Workshop({
  local,
  model,
  initialAction = "collection",
  reviewing = false,
  applied = false,
  revisionHint,
  onStarted,
  navigate,
  onPlan,
}: {
  local: KindInfo[]
  model?: string
  initialAction?: Project["action"]
  reviewing?: boolean
  applied?: boolean
  revisionHint?: string
  onStarted?: (started: boolean) => void
  navigate?: (step: string) => void
  onPlan: (plan: Plan) => void
}) {
  const [settingUp, setSettingUp] = useState(false)
  const [action, setAction] = useState(initialAction)
  const [target, setTarget] = useState("")
  const [goal, setGoal] = useState("")
  const [exchanges, setExchanges] = useState<Exchange[]>([])
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const firstAnswer = useRef<HTMLInputElement>(null)
  const reviewPrompt = useRef<HTMLParagraphElement>(null)
  const conversation = useRef<HTMLDivElement>(null)
  const [answers, setAnswers] = useState(["", ""])
  const [edit, setRevision] = useState<string>()
  const revision = edit ?? revisionHint ?? ""
  const [step, setStep] = useState<Step>()
  const [stopping, setStopping] = useState(false)
  const abort = useRef<AbortController | null>(null)
  useEffect(() => () => abort.current?.abort(), [])
  const chat = useMutation({ mutationFn: consult, retry: false })
  const busy = chat.isPending
  const proposal = step && "plan" in step ? step.plan : undefined
  const questions = step && "ask" in step ? step : undefined
  const pending = questions
    ? answersFor(questions, answers)
    : proposal
      ? revision.trim()
      : undefined
  useEffect(() => {
    if (busy || (!step && !chat.isError)) return
    // A turn replaces the focused control. Leave focus alone if the user
    // moved elsewhere while waiting for Moss.
    if (document.activeElement !== document.body) return
    conversation.current?.scrollIntoView?.({ block: "nearest" })
    const next = firstAnswer.current ?? reviewPrompt.current ?? inputRef.current
    next?.focus()
  }, [step, reviewing, busy, chat.isError])

  function changeGoal(value: string) {
    if (chat.isError) chat.reset()
    setGoal(value)
    onStarted?.(!!value.trim())
  }

  function reset(next: Project["action"]) {
    onStarted?.(false)
    setAction(next)
    setTarget("")
    setGoal("")
    setExchanges([])
    setStep(undefined)
    setAnswers(["", ""])
    setRevision(undefined)
    chat.reset()
  }

  const fields =
    action === "watch"
      ? watchFields(local)
      : action !== "view"
        ? []
        : local.map((k) => ({
            value: k.identity,
            label: displayPlural(k),
            hint: k.identity,
          }))
  const selected =
    fields.find((f) => f.value === target) ??
    (!target && fields.length === 1 ? fields[0] : undefined)
  const [sourceKind, property] = (selected?.value ?? "").split("#")
  const kind = local.find((k) => k.identity === sourceKind)
  const project: Project | undefined =
    action === "collection" || action === "function"
      ? { action }
      : !kind
        ? undefined
        : action === "watch"
          ? { action, sourceKind, property }
          : { action, kind }
  const needsSource = action === "view" || action === "watch"
  const missing = needsSource && !fields.length
  const label = action === "watch" ? "Field to watch" : "Collection"
  const canSend =
    !!project &&
    !!model &&
    !settingUp &&
    !busy &&
    !!(proposal ? revision : goal).trim()

  function send() {
    if (!canSend || !model || !project || abort.current) return
    if (selected && !target) setTarget(selected.value)
    abort.current = new AbortController()
    onStarted?.(true)
    chat.mutate(
      {
        project,
        goal,
        model,
        previous: step,
        answers,
        revision,
        correction:
          chat.error instanceof InvalidPlanReply ? chat.error : undefined,
        signal: abort.current.signal,
      },
      {
        onSuccess(next) {
          if (pending) setExchanges((prev) => [...prev, pending])
          setStep(next)
          setAnswers(["", ""])
          setRevision(undefined)
          if ("plan" in next) onPlan(next.plan)
        },
        onSettled() {
          abort.current = null
          setStopping(false)
        },
      }
    )
  }

  const history = <EarlierMessages exchanges={exchanges} />
  const active = actions.find((item) => item.action === action)!
  if (applied) return null
  return (
    <>
      <form
        className="flex min-w-0 flex-col gap-5 text-sm"
        onSubmit={(event) => {
          event.preventDefault()
          send()
        }}
      >
        {!step && !busy ? (
          <>
            <div
              className="grid grid-cols-2 gap-1.5 sm:grid-cols-4"
              role="group"
              aria-label="Project"
            >
              {actions.map((item) => (
                <ToolbarToggle
                  key={item.action}
                  aria-label={item.title}
                  className="h-11 justify-start gap-2 border-transparent px-2 text-sm hover:bg-hover aria-pressed:border-primary/25"
                  active={item.action === action}
                  onClick={() => {
                    if (action !== item.action) {
                      if (navigate) navigate(item.action)
                      else reset(item.action)
                    }
                  }}
                >
                  <PrimitiveIcon
                    type={item.icon}
                    className="size-6 rounded-md"
                  />
                  {item.label}
                </ToolbarToggle>
              ))}
            </div>
            <MossTurn>
              {action === "collection" && (
                <p>
                  What would you like to keep track of? I’ll help you choose the
                  fields for each record.
                </p>
              )}
              {action === "function" && (
                <p>
                  Let’s make a <strong>list cleaner</strong>. Should it sort
                  lines, filter them or remove duplicates?
                </p>
              )}
              {action === "watch" && (
                <p>
                  I can save a <strong>linked follow-up</strong> when a phrase
                  appears in a new or edited record. What should I look for?
                </p>
              )}
              {action === "view" && (
                <p>Which records and columns should this view show?</p>
              )}
              {missing ? (
                <p>
                  <Link
                    className="text-primary-text hover:underline"
                    to="/getting-started"
                    search={{ step: "build" }}
                  >
                    Create a collection
                  </Link>{" "}
                  {action === "watch"
                    ? "with a text field to watch first."
                    : "first, then choose how to display it."}
                </p>
              ) : (
                action === "collection" && (
                  <div className="flex flex-wrap gap-2 pt-1">
                    {Object.entries(ideas).map(([name, text]) => (
                      <Button
                        key={name}
                        type="button"
                        size="sm"
                        variant="outline"
                        className="min-h-8 rounded-full px-3 [@media(pointer:coarse)]:min-h-10"
                        onClick={() => {
                          changeGoal(text)
                          inputRef.current?.focus()
                        }}
                      >
                        {name}
                      </Button>
                    ))}
                  </div>
                )
              )}
            </MossTurn>
            {needsSource && !missing && (
              <div className="space-y-1">
                <label className="font-medium" htmlFor="workshop-source">
                  {label}
                </label>
                <PropertyChoice
                  id="workshop-source"
                  label={label}
                  choices={fields}
                  value={selected?.value ?? ""}
                  onChange={(value) => {
                    if (chat.isError) chat.reset()
                    setTarget(value)
                  }}
                />
              </div>
            )}
          </>
        ) : (
          <div
            className="flex min-w-0 flex-col gap-4"
            ref={conversation}
            aria-label="Planning chat"
            role="region"
          >
            <div className="flex items-center justify-between gap-2 text-[13px] text-muted-foreground">
              <span className="flex min-w-0 items-center gap-2 wrap-anywhere">
                <PrimitiveIcon type={active.icon} className="size-6" />
                {active.label}
                {selected && " · " + selected.label}
              </span>
              {!reviewing && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={busy}
                  onClick={() => reset(action)}
                >
                  <RotateCcwIcon aria-hidden />
                  Start over
                </Button>
              )}
            </div>
            <UserBubble>{goal}</UserBubble>
            {proposal && exchanges.length ? (
              <details className="text-[13px] text-muted-foreground">
                <summary className="cursor-pointer hover:text-foreground">
                  Questions and revisions
                </summary>
                <div className="mt-3 flex flex-col gap-3 text-sm text-foreground">
                  {history}
                </div>
              </details>
            ) : (
              history
            )}
            {busy ? (
              <>
                {pending && <EarlierMessages exchanges={[pending]} />}
                <PlanningStatus
                  stopping={stopping}
                  stop={() => {
                    setStopping(true)
                    abort.current?.abort()
                  }}
                />
              </>
            ) : questions ? (
              <MossTurn key={questions.round}>
                <div role="status">
                  <MessageText text={questions.ask.summary} />
                </div>
                <div className="mt-3 space-y-3 rounded-xl border bg-panel p-3 text-sm sm:p-4">
                  {questions.ask.questions.map((question, index) => (
                    <label
                      key={index}
                      className="block space-y-1.5 font-medium wrap-anywhere"
                    >
                      <span>{question}</span>
                      <Input
                        ref={index === 0 ? firstAnswer : undefined}
                        className="bg-background font-normal"
                        maxLength={600}
                        value={answers[index] ?? ""}
                        onChange={(e) => {
                          const next = [...answers]
                          next[index] = e.target.value
                          setAnswers(next)
                        }}
                      />
                    </label>
                  ))}
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[13px] text-muted-foreground">
                      {questions.round === 2 ? "Final questions. " : ""}Leave
                      blank for Moss to choose.
                    </span>
                    <Button type="submit" disabled={!canSend}>
                      {answers.some((a) => a.trim())
                        ? "Send answers"
                        : "Let Moss choose"}
                      <ArrowUpIcon aria-hidden />
                    </Button>
                  </div>
                </div>
              </MossTurn>
            ) : (
              proposal && (
                <MossTurn>
                  {reviewing ? (
                    <p
                      tabIndex={-1}
                      ref={reviewPrompt}
                      className="outline-none"
                    >
                      Here’s my proposal. You can review it or ask for changes.
                    </p>
                  ) : (
                    <section
                      aria-label="Current proposal"
                      className="space-y-2 text-sm wrap-anywhere"
                    >
                      <h3 className="font-medium">Current proposal</h3>
                      <WorkshopSummary plan={proposal} kind={kind} />
                    </section>
                  )}
                </MossTurn>
              )
            )}
            {!project && !reviewing && (
              <p role="alert">
                This collection or field is no longer available. Start over to
                choose another.
              </p>
            )}
          </div>
        )}
        {chat.error?.message === "Draft canceled." ? (
          <p role="status">{chat.error.message}</p>
        ) : (
          chat.isError && (
            <p role="alert" className="wrap-anywhere text-destructive">
              {chat.error.message}
            </p>
          )
        )}
        {!busy && !reviewing && !questions && !missing && !settingUp && (
          <>
            <PlanningInput
              revision={!!proposal}
              value={proposal ? revision : goal}
              onChange={proposal ? setRevision : changeGoal}
              placeholder={
                proposal ? "What would you like to change?" : active.example
              }
              inputRef={inputRef}
              canSend={canSend}
              canReview={!!project}
              review={proposal ? () => onPlan(proposal) : undefined}
              configure={model ? undefined : () => setSettingUp(true)}
            />
            {!step && (
              <p className="-mt-2 text-[13px] text-muted-foreground">
                Moss can read your records. This chat is saved and uses your
                model budget. Only you can apply changes.
              </p>
            )}
          </>
        )}
      </form>
      {settingUp && (
        <div className="mt-5 space-y-3 border-t pt-5">
          <h2 className="font-semibold">Set up Moss to plan this project</h2>
          <AssistantSetup onComplete={() => setSettingUp(false)} />
          <Button variant="outline" onClick={() => setSettingUp(false)}>
            Back to project
          </Button>
        </div>
      )}
    </>
  )
}
