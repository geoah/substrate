import { useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"

import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { PropertyChoice } from "@/components/record/property-choice"
import { Button, buttonVariants } from "@/components/ui/button"
import { splitKind } from "@/lib/api/http"
import { createRecord, recordWriteReaches } from "@/lib/api/records"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { displayPlural } from "@/lib/kind-names"
import { gettingStartedRoute } from "@/router"

import { AssistantSetup } from "./AssistantSetup"
import { Build } from "./build"
import { Checklist } from "./checklist"
import { Example } from "./preview"
import type { Plan } from "./recipes"
import { guideTitle, isCourse, isProject } from "@/lib/guide-steps"
import { useProgress } from "./progress"

function AddRecord({ kind, plan }: { kind: string; plan?: Plan }) {
  const client = useQueryClient()
  const params = splitKind(kind)
  const { authority, pkg, name } = params
  const sample = useMutation({
    mutationFn: (example: NonNullable<Plan["example"]>) =>
      createRecord(authority, pkg, name, {
        properties: Object.fromEntries(
          example.fields.map((f) => [f.name, f.example])
        ),
      }),
    onSuccess: (saved) =>
      client.invalidateQueries({
        predicate: (q) => recordWriteReaches(q.queryKey, kind, saved.id),
      }),
  })
  return (
    <>
      {sample.data ? (
        <p role="status">
          Example saved.{" "}
          <Link
            to="/data/$authority/$pkg/$name/$id"
            params={{ ...params, id: sample.data.id }}
            className="text-primary-text hover:underline"
          >
            Open the record
          </Link>
        </p>
      ) : (
        <>
          {plan?.example && <Example plan={plan} />}
          {plan?.reference && (
            <p>
              Select a record from {displayPlural(plan.reference.target)} in the
              new record form to link your visit.
            </p>
          )}
          <div className="flex flex-wrap gap-2">
            <Link
              className={buttonVariants()}
              to="/data/$authority/$pkg/$name/new"
              params={params}
            >
              Add your own record
            </Link>
            {plan?.example && !plan.reference && (
              <Button
                variant="outline"
                disabled={sample.isPending}
                onClick={() => plan.example && sample.mutate(plan.example)}
              >
                {sample.isPending ? "Saving…" : "Save example"}
              </Button>
            )}
          </div>
          {sample.isError && (
            <p role="alert" className="text-destructive">
              {sample.error.message}
            </p>
          )}
        </>
      )}
      <Link
        className="block text-primary-text hover:underline"
        to="/data/$authority/$pkg/$name"
        params={params}
      >
        Open {displayPlural(kind)}
      </Link>
    </>
  )
}

export function GettingStartedPage() {
  const { step, lesson } = gettingStartedRoute.useSearch()
  const navigate = useNavigate()
  const { status, registry, kinds, local, done } = useProgress()
  const learning = isCourse(step)
  const building = isProject(step)
  const lessons = [
    [
      "beginner",
      "Beginner",
      "Start with a collection. Then connect services that bring in data or give Moss new tools.",
    ],
    [
      "intermediate",
      "Intermediate",
      "Use references and views to organize records. Give an agent a job or run a function when something changes.",
    ],
    [
      "advanced",
      "Advanced",
      "Combine records, functions and triggers. Each lesson leaves you with a working automation.",
    ],
  ]
  const [plan, setPlan] = useState<Plan>()
  const [justSaved, setJustSaved] = useState(false)
  const [collection, setCollection] = useState("")
  const kind =
    local.find((k) => k.identity === collection)?.identity ?? local[0]?.identity
  const current =
    learning || building
      ? step
      : step === "record" || step === "build"
        ? step
        : "assistant"
  function go(next: string, lesson?: string) {
    void navigate({ to: "/getting-started", search: { step: next, lesson } })
  }
  return (
    <DocPage className="pb-16">
      <PageHeader
        title={guideTitle(step)}
        description={
          learning
            ? lessons.find((l) => l[0] === step)?.[2]
            : building
              ? "Describe a goal, answer a few questions and review what Moss suggests. You decide what to apply."
              : "Substrate keeps your data in collections. Try an example, or tell Moss what you want to build."
        }
        actions={
          <Link
            to="/"
            className={buttonVariants({
              variant: "ghost",
              size: "sm",
              className: "-ml-2.5 sm:ml-0",
            })}
          >
            Back to Home
          </Link>
        }
      />
      {learning ? (
        <nav aria-label="Lesson level" className="my-6 flex flex-wrap gap-1">
          {lessons.map(([id, label]) => (
            <Link
              key={id}
              to="/getting-started"
              search={{ step: id }}
              aria-current={step === id ? "page" : undefined}
              className={buttonVariants({
                variant: step === id ? "secondary" : "ghost",
                size: "sm",
              })}
            >
              {label}
            </Link>
          ))}
        </nav>
      ) : (
        !building && (
          <div className="my-6 overflow-hidden rounded-surface border">
            <Checklist current={current} {...done} />
          </div>
        )
      )}
      <div className="mt-5 max-w-2xl space-y-4 text-sm">
        {registry.isError && registry.data && (
          <p role="alert">
            Couldn’t refresh your collections.{" "}
            <Button variant="link" onClick={() => void registry.refetch()}>
              Try again
            </Button>
          </p>
        )}
        {current === "assistant" ? (
          <>
            <h2 className="text-lg font-semibold">Connect a model to Moss</h2>
            {status.ready && (
              <div className="space-y-2">
                <p>{status.summary}</p>
                <Link
                  to="/agents"
                  search={{ agent: ASSISTANT_AGENT }}
                  className="text-primary-text hover:underline"
                >
                  Try a chat with Moss
                </Link>
              </div>
            )}
            <AssistantSetup
              onComplete={() => {
                setJustSaved(true)
                go("build")
              }}
            />
            <Button variant="link" className="px-0" onClick={() => go("build")}>
              {status.ready ? "Browse examples" : "Try an example without AI"}
            </Button>
          </>
        ) : registry.isError && !registry.data ? (
          <p role="alert">
            {registry.error.message}{" "}
            <Button variant="link" onClick={() => void registry.refetch()}>
              Try again
            </Button>
          </p>
        ) : registry.isPending ? (
          <p role="status">Finding your collections…</p>
        ) : current !== "record" ? (
          <>
            {justSaved && current === "build" && status.ready && (
              <p className="text-muted-foreground">
                Moss is configured. Saving doesn’t test the key.{" "}
                <Link
                  className="text-primary-text hover:underline"
                  to="/agents"
                  search={{ agent: ASSISTANT_AGENT }}
                >
                  Try a chat with Moss
                </Link>
              </p>
            )}
            <Build
              key={current}
              step={current}
              lesson={lesson}
              navigate={go}
              assistantStatus={status}
              kinds={kinds}
              local={local}
              model={status.modelId}
              addRecord={(chosen) => {
                setPlan(chosen)
                setCollection(chosen.resultKind ?? "")
                go("record")
              }}
            />
          </>
        ) : (
          <>
            <h2 className="text-lg font-semibold">Save a record</h2>
            <p>
              A <strong>record</strong> is one item, like the White Tower in a
              collection of places. A <strong>reference</strong> links one
              record to another, like a visit to the place you went.
            </p>
            {kind ? (
              <>
                {local.length > 1 && (
                  <div className="space-y-1">
                    <label htmlFor="record-kind">Your collection</label>
                    <PropertyChoice
                      id="record-kind"
                      label="Your collection"
                      choices={local.map((k) => ({
                        value: k.identity,
                        label: displayPlural(k),
                        hint: k.identity,
                      }))}
                      value={kind}
                      onChange={setCollection}
                    />
                  </div>
                )}
                <AddRecord
                  key={kind}
                  kind={kind}
                  plan={kind === plan?.resultKind ? plan : undefined}
                />
              </>
            ) : (
              <p>Start by creating a place or choosing another kind.</p>
            )}
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" onClick={() => go("build")}>
                Browse examples
              </Button>
              <Button variant="outline" onClick={() => go("beginner")}>
                Continue to lessons
              </Button>
            </div>
          </>
        )}
        {(current === "build" || current === "record") && (
          <div className="mt-7 border-t pt-4 text-[13px] leading-relaxed text-muted-foreground">
            <h2 className="mb-1 font-medium text-foreground">
              Which kinds are mine?
            </h2>
            <p>
              In{" "}
              <Link className="text-primary-text hover:underline" to="/data">
                All data
              </Link>
              , look under <strong>Yours</strong> for kinds you can change.
              Their full names start with <code>~/</code>. Substrate maintains
              built-in kinds like Contact. Providers maintain the kinds they
              bring in, like email messages.
            </p>
          </div>
        )}
      </div>
    </DocPage>
  )
}
