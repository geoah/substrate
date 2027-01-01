import { useEffect, useState, type ReactNode } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"

import { CopyButton } from "@/components/identity/copy-button"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { capWords } from "@/lib/agent-runs"
import { splitKind } from "@/lib/api/http"
import { displayName, displayPlural } from "@/lib/kind-names"
import { TRIGGER_KIND } from "@/lib/core-kinds"

import { applyPlan, checkPlan } from "./apply-plan"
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

export function Example({ plan }: { plan: Plan }) {
  const { example, reference } = plan
  if (!example) return null
  return (
    <div className="overflow-hidden rounded-lg border">
      <table className="w-full table-fixed text-left text-sm wrap-anywhere">
        <caption className="sr-only">Example record</caption>
        <thead className="bg-panel text-xs text-muted-foreground">
          <tr>
            <th className="w-1/3 px-3 py-2 font-medium">Field</th>
            <th className="w-1/4 py-2 font-medium">Type</th>
            <th className="px-3 py-2 font-medium">Example</th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {example.fields.map((f) => (
            <tr key={f.name}>
              <th className="px-3 py-2 font-medium first-letter:uppercase">
                {f.name.replace(/([A-Z])/g, " $1").toLowerCase()}
              </th>
              <td className="text-muted-foreground">
                {
                  {
                    string: "Text",
                    float: "Number",
                    int: "Whole number",
                    date: "Date",
                    bool: "Yes or no",
                  }[f.type]
                }
              </td>
              <td className="px-3 py-2">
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
              <th className="px-3 py-2 font-medium first-letter:uppercase">
                {reference.property}
              </th>
              <td className="text-muted-foreground">Reference</td>
              <td className="px-3 py-2">{reference.example}</td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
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
        <p role="status">
          Your function is ready. Ask Moss to use it on a list in a new chat.
        </p>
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
        <p role="status">
          Your {plan.agent.label} is ready. Start a chat to try it.
        </p>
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
      <p role="status" className="font-medium">
        Created the {displayPlural(plan.resultKind)} collection.
      </p>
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
  return (
    <div className="min-w-0 space-y-4 text-sm">
      <Tabs defaultValue="visual" className="min-w-0 gap-3">
        <TabsList aria-label="Review changes">
          <TabsTrigger value="visual">Preview</TabsTrigger>
          <TabsTrigger value="yaml">YAML & commands</TabsTrigger>
        </TabsList>
        <TabsContent value="visual" className="min-w-0 space-y-3">
          {children}
          {plan.agent && (
            <>
              <p>
                Creates a {plan.agent.label} with the chat model{" "}
                <code className="wrap-anywhere">{plan.agent.model}</code> and
                its own {capWords(plan.agent.cents)} daily budget. It has no
                tools to look up or change records.
              </p>
              <blockquote className="rounded-lg bg-panel p-3 wrap-anywhere">
                {plan.agent.prompt}
              </blockquote>
            </>
          )}
          {plan.cleanup && (
            <div className="space-y-2 wrap-anywhere">
              <p>
                Creates <code>{plan.tool}</code> for agents to use on a list of
                text.
              </p>
              <ol className="list-decimal space-y-1 pl-5">
                <li>Trim each line and discard blank lines.</li>
                {plan.cleanup.contains && (
                  <li>
                    Keep lines containing “{plan.cleanup.contains}”, ignoring
                    case.
                  </li>
                )}
                {plan.cleanup.unique && (
                  <li>Keep the first copy of each identical line.</li>
                )}
                <li>
                  {plan.cleanup.sort
                    ? "Sort alphabetically, ignoring case."
                    : "Keep the original order."}
                </li>
              </ol>
              <p>
                The function works only on the text it receives. It has no
                record or network access.
              </p>
            </div>
          )}
          {plan.example && plan.resultKind && (
            <>
              <p>
                Creates <strong>{displayPlural(plan.resultKind)}</strong> in
                your repository. The{" "}
                <strong>{displayName(plan.resultKind)}</strong> kind defines the
                fields for every record in this collection.
              </p>
              <Example plan={plan} />
              <p className="text-muted-foreground">
                {plan.reference && (
                  <>
                    A reference points to a record in{" "}
                    <strong>{displayPlural(plan.reference.target)}</strong>, so
                    several records can point to the same item.{" "}
                  </>
                )}
                {plan.reference
                  ? `Add your own ${displayName(plan.resultKind).toLowerCase()} after applying.`
                  : "Apply creates an empty collection. You can save this example or add your own record next."}
              </p>
            </>
          )}
        </TabsContent>
        <TabsContent value="yaml" className="min-w-0 space-y-3">
          <p>
            Apply here or save this as <code>recipe.yaml</code> and use the CLI
            in the same repository.
          </p>
          <Snippet
            title="recipe.yaml"
            text={planYaml(
              triggerOnly && plan.trigger
                ? { declarations: [], trigger: plan.trigger }
                : plan
            )}
          />
          <Snippet
            title="CLI command"
            text="substratectl apply -f recipe.yaml"
          />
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
        <Button
          disabled={apply.isPending || problem !== ""}
          onClick={() => apply.mutate()}
        >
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
