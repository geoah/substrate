import { useEffect, useRef, useState } from "react"
import { useMutation } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { PropertyChoice } from "@/components/record/property-choice"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { ToolbarToggle } from "@/components/ui/toolbar-toggle"
import type { KindInfo } from "@/lib/api/types"
import { displayPlural } from "@/lib/kind-names"

import type { Plan } from "./recipes"
import { AssistantSetup } from "./AssistantSetup"
import { InvalidPlanReply } from "./planning-chat"
import { watchFields } from "./watch-fields"
import { consult, type Project, type Step } from "./workshop-plan"
import { WorkshopSummary } from "./workshop-summary"

const actions = [
  {
    action: "collection",
    title: "Create a kind",
    example:
      "I lend tools to friends. I want to track who has each tool and when it’s due back.",
  },
  {
    action: "view",
    title: "Create a view",
    example: "Show only the details I need when checking recent entries.",
  },
  {
    action: "function",
    title: "Create a function",
    example:
      "I paste reading lists from friends. Remove repeats and sort the titles alphabetically.",
  },
  {
    action: "watch",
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
  revisionHint,
  onStarted,
  navigate,
  onPlan,
}: {
  local: KindInfo[]
  model?: string
  initialAction?: Project["action"]
  reviewing?: boolean
  revisionHint?: string
  onStarted?: (started: boolean) => void
  navigate?: (step: string) => void
  onPlan: (plan: Plan) => void
}) {
  const [settingUp, setSettingUp] = useState(false)
  const [action, setAction] = useState(initialAction)
  const [target, setTarget] = useState("")
  const [goal, setGoal] = useState("")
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

  return (
    <>
      <form
        className="space-y-4 text-sm"
        onSubmit={(event) => {
          event.preventDefault()
          send()
        }}
      >
        {!step ? (
          <>
            <div
              className="flex flex-wrap gap-2"
              role="group"
              aria-label="Project"
            >
              {actions.map((item) => (
                <ToolbarToggle
                  key={item.action}
                  disabled={busy}
                  active={item.action === action}
                  onClick={() => {
                    if (action !== item.action) {
                      if (navigate) navigate(item.action)
                      else reset(item.action)
                    }
                  }}
                >
                  {item.title}
                </ToolbarToggle>
              ))}
            </div>
            {action === "function" && (
              <p>
                This project builds a <strong>list cleaner</strong> an agent can
                call. It trims each line and drops blank lines. You can also
                filter by one phrase, remove duplicates and sort alphabetically.
              </p>
            )}
            {action === "watch" && (
              <p>
                This project saves a <strong>linked follow-up</strong> when a
                new or edited text field contains one phrase. It runs on future
                changes and sends no messages.
              </p>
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
              <>
                {needsSource && (
                  <div className="space-y-1">
                    <label className="font-medium" htmlFor="workshop-source">
                      {label}
                    </label>
                    <PropertyChoice
                      id="workshop-source"
                      label={label}
                      disabled={busy}
                      choices={fields}
                      value={selected?.value ?? ""}
                      onChange={(value) => {
                        if (chat.isError) chat.reset()
                        setTarget(value)
                      }}
                    />
                    {action === "view" && (
                      <p className="text-muted-foreground">
                        Pick columns, a sort order and an optional filter. A
                        saved view leaves your records unchanged.
                      </p>
                    )}
                  </div>
                )}
                <div className="space-y-2">
                  <label className="block font-medium" htmlFor="workshop-goal">
                    What would you like to build?
                  </label>
                  <Textarea
                    id="workshop-goal"
                    className="min-h-24"
                    placeholder={
                      actions.find((a) => a.action === action)?.example
                    }
                    required
                    maxLength={1600}
                    value={goal}
                    disabled={busy}
                    onChange={(e) => changeGoal(e.target.value)}
                  />
                  {action === "collection" && (
                    <div className="flex flex-wrap items-center gap-1 text-[13px] text-muted-foreground">
                      Try an example
                      {Object.entries(ideas).map(([name, text]) => (
                        <Button
                          key={name}
                          type="button"
                          variant="link"
                          className="min-h-9 px-2"
                          disabled={busy}
                          onClick={() => changeGoal(text)}
                        >
                          {name}
                        </Button>
                      ))}
                    </div>
                  )}
                </div>
                <p className="text-muted-foreground">
                  Moss can read your records and uses your model budget in a
                  saved chat. It asks two questions, then one more pair if
                  needed. You review every change before applying it.
                </p>
              </>
            )}
          </>
        ) : (
          <>
            <div className="flex items-start justify-between gap-3">
              <p className="wrap-anywhere whitespace-pre-wrap">{goal}</p>
              <Button
                type="button"
                variant="link"
                disabled={busy}
                className="h-auto p-0"
                onClick={() => reset(action)}
              >
                Start over
              </Button>
            </div>
            {questions && (
              <div key={questions.round} className="space-y-3">
                {questions.round === 2 && (
                  <dl className="space-y-2 border-l-2 pl-3 wrap-anywhere">
                    {questions.answered.map(({ question, answer }) => (
                      <div key={question}>
                        <dt className="text-muted-foreground">{question}</dt>
                        <dd>{answer}</dd>
                      </div>
                    ))}
                  </dl>
                )}
                <p role="status" className="wrap-anywhere">
                  <strong>Moss</strong> · {questions.ask.summary}
                </p>
                {questions.ask.questions.map((question, index) => (
                  <label
                    key={index}
                    className="block space-y-1 font-medium wrap-anywhere"
                  >
                    {question}
                    <Input
                      className="font-normal"
                      maxLength={600}
                      disabled={busy}
                      value={answers[index] ?? ""}
                      onChange={(e) => {
                        const next = [...answers]
                        next[index] = e.target.value
                        setAnswers(next)
                      }}
                    />
                  </label>
                ))}
                <p className="text-muted-foreground">
                  {questions.round === 2 &&
                    "These are the last two questions. "}
                  Leave either answer blank for Moss to choose.
                </p>
              </div>
            )}
            {proposal && !reviewing && (
              <section
                aria-label="Current proposal"
                className="space-y-2 border-y py-3 wrap-anywhere"
              >
                <h3 className="font-medium">Current proposal</h3>
                <WorkshopSummary plan={proposal} kind={kind} />
              </section>
            )}
            {proposal && (
              <label className="block space-y-2 font-medium">
                What would you like to change?
                <Textarea
                  className="font-normal"
                  maxLength={1600}
                  value={revision}
                  disabled={busy}
                  onChange={(e) => setRevision(e.target.value)}
                />
              </label>
            )}
            {!project && (
              <p role="alert">
                This collection or field is no longer available. Start over to
                choose another.
              </p>
            )}
          </>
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
        {!missing && model && !settingUp && (
          <div className="flex flex-wrap gap-2">
            <Button type="submit" disabled={!canSend}>
              {busy
                ? stopping
                  ? "Stopping…"
                  : "Planning…"
                : proposal
                  ? "Revise proposal"
                  : questions
                    ? answers.some((a) => a?.trim())
                      ? "Send answers"
                      : "Let Moss choose"
                    : "Plan with Moss"}
            </Button>
            {busy && (
              <Button
                type="button"
                variant="outline"
                disabled={stopping}
                onClick={() => {
                  setStopping(true)
                  abort.current?.abort()
                }}
              >
                Cancel
              </Button>
            )}
            {proposal && (
              <Button
                type="button"
                variant="outline"
                disabled={busy || !project}
                onClick={() => onPlan(proposal)}
              >
                Review again
              </Button>
            )}
          </div>
        )}
      </form>
      {!missing && !model && !settingUp && (
        <Button className="mt-3" onClick={() => setSettingUp(true)}>
          Set up Moss to continue
        </Button>
      )}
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
