import { useEffect, useRef, useState, type ReactNode } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ArrowRightIcon, ShieldCheckIcon } from "lucide-react"

import { CopyButton } from "@/components/identity/copy-button"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { capWords } from "@/lib/agent-runs"
import { splitKind } from "@/lib/api/http"
import { propertyLabel } from "@/lib/grid-values"
import { displayName, displayPlural } from "@/lib/kind-names"
import { TRIGGER_KIND } from "@/lib/core-kinds"

import { applyPlan, checkPlan } from "./apply-plan"
import { PrimitiveIcon } from "./primitive-icon"
import { planYaml, type Plan } from "./recipes"

export function Snippet({ title, text }: { title: string; text: string }) {
  return (
    <div className="min-w-0 rounded-lg border bg-panel">
      <div className="flex items-center justify-between border-b px-3 py-1.5 text-xs text-muted-foreground">
        {title}
        <CopyButton value={text} label={`Copy ${title}`} />
      </div>
      <pre
        aria-label={title}
        tabIndex={0}
        className="max-h-72 overflow-auto p-3 text-[12.5px] leading-relaxed"
      >
        <code>{text}</code>
      </pre>
    </div>
  )
}

export function PreviewTitle({
  type,
  title,
  detail,
}: {
  type: "view" | "agent" | "function"
  title: string
  detail: ReactNode
}) {
  return (
    <div className="flex min-w-0 items-center gap-2.5 wrap-anywhere">
      <PrimitiveIcon type={type} />
      <div className="min-w-0">
        <h3 className="font-semibold">{title}</h3>
        <div className="text-[13px] text-muted-foreground">{detail}</div>
      </div>
    </div>
  )
}

const fieldTypes = {
  string: "Text",
  float: "Number",
  int: "Whole number",
  date: "Date",
  bool: "Yes or no",
}

export function Example({ plan }: { plan: Plan }) {
  const { example, reference, resultKind } = plan
  if (!example || !resultKind) return null
  return (
    <div className="overflow-hidden rounded-surface border">
      <table className="w-full table-fixed text-left text-sm wrap-anywhere">
        <caption className="sr-only">Example record</caption>
        <thead className="border-b bg-panel">
          <tr>
            <th scope="col" className="w-[45%] p-3">
              <span className="flex items-center gap-2 font-semibold">
                <PrimitiveIcon type="kind" />
                <span>{displayName(resultKind)} kind</span>
              </span>
            </th>
            <th scope="col" className="border-l p-3">
              <span className="flex items-center gap-2 font-semibold">
                <PrimitiveIcon type="record" />
                Example record
              </span>
            </th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {example.fields.map((f) => (
            <tr key={f.name}>
              <th scope="row" className="px-3 py-2 font-medium">
                <span className="flex flex-col sm:flex-row sm:items-baseline sm:justify-between sm:gap-2">
                  {propertyLabel(f.name)}
                  <span className="text-xs font-normal text-muted-foreground">
                    {fieldTypes[f.type]}
                  </span>
                </span>
              </th>
              <td className="border-l px-3 py-2">
                {typeof f.example === "boolean"
                  ? f.example
                    ? "Yes"
                    : "No"
                  : f.example}
              </td>
            </tr>
          ))}
          {reference && (
            <tr>
              <th scope="row" className="px-3 py-2 font-medium">
                {propertyLabel(reference.property)}
                <span className="block text-xs font-normal text-muted-foreground">
                  Reference to {displayPlural(reference.target)}
                </span>
              </th>
              <td className="border-l px-3 py-2">
                <span className="flex items-center gap-2">
                  <PrimitiveIcon
                    type="reference"
                    className="size-6 rounded-md [&_svg]:size-3.5"
                  />
                  {reference.example}
                </span>
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  )
}

function AgentPreview({ agent }: { agent: NonNullable<Plan["agent"]> }) {
  return (
    <div className="divide-y overflow-hidden rounded-surface border wrap-anywhere">
      <div className="bg-panel p-3">
        <PreviewTitle
          type="agent"
          title={agent.label.charAt(0).toUpperCase() + agent.label.slice(1)}
          detail="Chat agent · No record access"
        />
      </div>
      <div className="flex flex-wrap gap-x-5 gap-y-2 p-3 text-[13px]">
        <span className="flex min-w-0 items-center gap-2">
          <PrimitiveIcon type="model" className="size-6 rounded-md" />
          <span className="sr-only">Model</span>
          <code>{agent.model}</code>
        </span>
        <span className="flex items-center gap-2">
          <PrimitiveIcon type="budget" className="size-6 rounded-md" />
          {capWords(agent.cents)} daily budget
        </span>
      </div>
      <div className="space-y-1 p-3">
        <h4 className="text-xs font-medium text-muted-foreground">
          Instructions
        </h4>
        <blockquote className="whitespace-pre-wrap">{agent.prompt}</blockquote>
      </div>
    </div>
  )
}

export function FunctionPreview({ plan }: { plan: Plan }) {
  const { cleanup, tool } = plan
  if (!cleanup || !tool) return null
  // Use the list in the lesson so a reader can try this example in chat.
  const input = ["  Pear", "Apple", "Pear"]
  const match = cleanup.contains?.toLowerCase()
  let output = input
    .map((line) => line.trim())
    .filter((line) => !match || line.toLowerCase().includes(match))
  if (cleanup.unique) output = [...new Set(output)]
  if (cleanup.sort) output.sort()
  return (
    <div className="divide-y overflow-hidden rounded-surface border wrap-anywhere">
      <div className="bg-panel p-3">
        <PreviewTitle
          type="function"
          title="List cleanup function"
          detail={<code>{tool}</code>}
        />
      </div>
      <div className="grid grid-cols-[1fr_auto_1fr] items-center gap-3 px-3 py-2.5">
        <div>
          <h4 className="mb-1 text-xs font-medium text-muted-foreground">
            Input
          </h4>
          <pre className="text-[13px]">{input.join("\n")}</pre>
        </div>
        <ArrowRightIcon aria-hidden className="size-4 text-muted-foreground" />
        <div className="self-start">
          <h4 className="mb-1 text-xs font-medium text-muted-foreground">
            Output
          </h4>
          {output.length ? (
            <pre className="text-[13px]">{output.join("\n")}</pre>
          ) : (
            <span className="text-[13px] text-muted-foreground">
              No matching lines
            </span>
          )}
        </div>
      </div>
      <div className="space-y-2 p-3 text-[13px]">
        <p>
          Trim lines and skip blanks.{" "}
          {cleanup.contains &&
            `Keep “${cleanup.contains}” matches, ignoring case. `}
          {cleanup.unique ? "Remove exact duplicates." : "Keep duplicates."}{" "}
          {cleanup.sort
            ? "Sort A to Z, ignoring case."
            : "Keep the original order."}
        </p>
        <p className="flex items-center gap-1.5 text-muted-foreground">
          <ShieldCheckIcon aria-hidden className="size-3.5 shrink-0" />
          No record or network access
        </p>
      </div>
    </div>
  )
}

export function ResultStatus({ children }: { children: ReactNode }) {
  const status = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (document.activeElement === document.body) status.current?.focus()
  }, [])
  return (
    <p ref={status} role="status" tabIndex={-1} className="outline-none">
      {children}
    </p>
  )
}

function Result({
  plan,
  addRecord,
}: {
  plan: Plan
  addRecord: (plan: Plan) => void
}) {
  if (plan.tool)
    return (
      <div className="space-y-2">
        <ResultStatus>
          Your function is ready. Open the tool to try it or ask Moss to use it
          in chat.
        </ResultStatus>
        <Link
          className="text-primary-text hover:underline"
          to="/tools/$authority/$pkg/$name"
          params={splitKind(plan.tool)}
        >
          Open {plan.tool}
        </Link>
      </div>
    )
  if (plan.agent)
    return (
      <div className="space-y-3">
        <ResultStatus>
          Your {plan.agent.label} is ready. Start a chat to try it.
        </ResultStatus>
        <Link
          className="text-primary-text hover:underline"
          to="/agents"
          search={{ agent: plan.agent.id }}
        >
          Start a chat
        </Link>
      </div>
    )
  if (!plan.resultKind) return null
  return (
    <div className="space-y-3">
      <ResultStatus>
        <span className="font-medium">
          Created the {displayPlural(plan.resultKind)} collection.
        </span>
      </ResultStatus>
      {plan.trigger ? (
        <p>
          New matches will appear here.{" "}
          <Link
            className="text-primary-text hover:underline"
            to="/data/$authority/$pkg/$name/$id"
            params={{
              ...splitKind(TRIGGER_KIND),
              id: plan.trigger.metadata.id,
            }}
          >
            Open the trigger
          </Link>{" "}
          to pause it.
        </p>
      ) : (
        <Button onClick={() => addRecord(plan)}>Add a record</Button>
      )}
      <Link
        className="block text-primary-text hover:underline"
        to="/data/$authority/$pkg/$name"
        params={splitKind(plan.resultKind)}
      >
        Open {displayPlural(plan.resultKind)}
      </Link>
    </div>
  )
}

/** One immutable snapshot drives the review, YAML and writes. The user can
 * return to the inputs before applying, never edit a half-applied plan. */
export function Preview({
  plan,
  onApplied,
  children,
  setGuard,
  revise,
  resume = false,
  back,
  addRecord,
}: {
  plan: Plan
  onApplied?: () => void
  revise?: boolean
  resume?: boolean
  children?: ReactNode
  setGuard: (guard: "applying" | "partial" | "idle") => void
  back: (hint?: string) => void
  addRecord: (plan: Plan) => void
}) {
  const client = useQueryClient()
  const [installed, setInstalled] = useState(false)
  // Run the server preview on the exact snapshot. Recheck at commit too.
  const [problem, setProblem] = useState<string | null>(null)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    let active = true
    void checkPlan(plan, resume).then(
      () => {
        if (active) setProblem("")
      },
      (error: Error) => {
        if (active) setProblem(error.message)
      }
    )
    return () => {
      active = false
    }
  }, [plan, attempt, resume])
  const apply = useMutation({
    mutationFn: async () => {
      setGuard("applying")
      let committed = installed
      try {
        await applyPlan(
          plan,
          installed,
          () => {
            committed = true
            setInstalled(true)
          },
          resume && !installed
        )
        onApplied?.()
        setGuard("idle")
      } catch (error) {
        setGuard(committed ? "partial" : "idle")
        throw error
      }
    },
    onSettled: async () => {
      await Promise.all(
        ["registry", "records", "triggers"].map((key) =>
          client.invalidateQueries({ queryKey: [key] })
        )
      )
    },
  })
  if (apply.isSuccess) return <Result plan={plan} addRecord={addRecord} />
  const triggerOnly = resume || installed
  const canApply = problem === "" && !apply.isPending
  const offerCommand = canApply && !apply.isError
  return (
    <div className="min-w-0 space-y-4 text-sm">
      <Tabs defaultValue="visual" className="min-w-0 gap-3">
        <TabsList aria-label="Review changes">
          <TabsTrigger value="visual">Preview</TabsTrigger>
          <TabsTrigger value="yaml">YAML & commands</TabsTrigger>
        </TabsList>
        <TabsContent value="visual" className="min-w-0 space-y-3">
          {children}
          {plan.agent && <AgentPreview agent={plan.agent} />}
          {plan.cleanup && <FunctionPreview plan={plan} />}
          {plan.example && plan.resultKind && (
            <>
              <Example plan={plan} />
              <p className="text-[13px] text-muted-foreground">
                Apply creates an empty{" "}
                <strong>{displayPlural(plan.resultKind)}</strong> collection.{" "}
                {plan.reference
                  ? `Choose a record from ${displayPlural(plan.reference.target)} when you add one.`
                  : "You can save this example next."}
              </p>
            </>
          )}
        </TabsContent>
        <TabsContent value="yaml" className="min-w-0 space-y-3">
          {offerCommand && (
            <p>
              Apply here or save this as <code>recipe.yaml</code> and use the
              CLI in the same repository.
            </p>
          )}
          <Snippet
            title="recipe.yaml"
            text={planYaml(
              triggerOnly && plan.trigger
                ? { declarations: [], trigger: plan.trigger }
                : plan
            )}
          />
          {offerCommand && (
            <Snippet
              title="CLI command"
              text="substratectl apply -f recipe.yaml"
            />
          )}
        </TabsContent>
      </Tabs>
      <p className="text-[13px] text-muted-foreground">
        {triggerOnly ? "Installed package " : "New package "}
        <code className="wrap-anywhere">
          {plan.declarations[0].metadata.id}
        </code>{" "}
        · Yours to edit
      </p>
      {problem && (
        <p role="alert" className="text-destructive">
          {problem}{" "}
          <Button
            variant="link"
            onClick={() => {
              setProblem(null)
              setAttempt((n) => n + 1)
            }}
          >
            Check again
          </Button>
        </p>
      )}
      {apply.isError && (
        <div role="alert" className="text-destructive">
          {installed && (
            <p>
              The collection and function were created. The trigger couldn’t be
              confirmed. Retry to create just the trigger.
            </p>
          )}
          <p>{apply.error.message}</p>
        </div>
      )}
      <div className="flex flex-wrap gap-2">
        <Button disabled={!canApply} onClick={() => apply.mutate()}>
          {problem === null
            ? "Checking…"
            : apply.isPending
              ? "Applying…"
              : installed
                ? "Retry trigger"
                : resume
                  ? "Enable trigger"
                  : plan.trigger
                    ? "Apply and enable"
                    : "Apply"}
        </Button>
        {!installed && (
          <Button
            variant="outline"
            disabled={apply.isPending}
            onClick={() =>
              back(
                problem
                  ? "Please revise the proposal to address this preview issue: " +
                      problem
                  : undefined
              )
            }
          >
            {revise
              ? "Revise with Moss"
              : plan.example
                ? "Change package name"
                : "Edit details"}
          </Button>
        )}
      </div>
    </div>
  )
}
