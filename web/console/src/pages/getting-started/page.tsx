import { useEffect, useState } from "react"
import { hashKey, useMutation, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"

import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { PropertyChoice } from "@/components/record/property-choice"
import { Button, buttonVariants } from "@/components/ui/button"
import { splitKind } from "@/lib/api/http"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { createRecord, recordWriteReaches } from "@/lib/api/records"
import { sessionRequest } from "@/lib/api/session"
import type { KindInfo } from "@/lib/api/types"
import { ASSISTANT_AGENT, KIND_KIND } from "@/lib/core-kinds"
import { kindPurpose } from "@/lib/definition"
import { displayPlural } from "@/lib/kind-names"
import { serverAssignsID } from "@/lib/record-yaml"
import { gettingStartedRoute } from "@/router"

import { AssistantSetup } from "./AssistantSetup"
import { Build } from "./build"
import { Checklist } from "./checklist"
import { PrimitiveIcon } from "./primitive-icon"
import { Example } from "./preview"
import { collectionPlan, courseSections, recipes, type Plan } from "./recipes"
import { guideTitle, isCourse, isProject } from "@/lib/guide-steps"
import { useProgress } from "./progress"

const starters = recipes
  .filter((r) => r.action === "collection" || r.action === "link")
  .map((r) => collectionPlan(r, r.action === "link" ? r.reference : undefined))

// The owner may have changed a starter since applying it. Compare the whole
// field declarations, including any new requirements or managed properties.
function matchesExample(kind: KindInfo, plan: Plan) {
  const declaration = plan.declarations.find((doc) => doc.kind === KIND_KIND)
  return (
    kind.identity === plan.resultKind &&
    kindPurpose(kind) === "primary" &&
    serverAssignsID(kind) &&
    !kind.definition.traits &&
    !!declaration?.data.properties &&
    hashKey([kind.definition.properties]) ===
      hashKey([declaration.data.properties])
  )
}

function recordSelection(local: KindInfo[], selected?: string, draft?: Plan) {
  const chosen = local.find((kind) => kind.identity === selected)
  // Never redirect a stale link to a different collection.
  if (selected && !chosen) return {}
  for (const plan of draft ? [draft, ...starters] : starters) {
    const kind = chosen ?? local.find((k) => k.identity === plan.resultKind)
    if (kind && matchesExample(kind, plan)) return { kind: kind.identity, plan }
  }
  return { kind: (chosen ?? local[0])?.identity }
}

function AddRecord({ kind, plan }: { kind: string; plan?: Plan }) {
  const client = useQueryClient()
  const params = splitKind(kind)
  const { authority, pkg, name } = params
  // AddRecord is keyed by kind. Retrying here after a lost reply must
  // recover the original example, even though the server assigns its id.
  const [exampleKey] = useState(() =>
    crypto.getRandomValues(new Uint32Array(4)).join(".")
  )
  const sample = useMutation({
    mutationFn: async (snapshot: Plan) => {
      const session = sessionRequest()
      const kinds = await client.fetchQuery({
        ...kindsQueryOptions,
        staleTime: 0,
      })
      session.check()
      if (
        !snapshot.example ||
        snapshot.reference ||
        !kinds.some((k) => matchesExample(k, snapshot))
      )
        throw new Error(
          "This collection has changed. Add your own record instead."
        )
      return createRecord(
        authority,
        pkg,
        name,
        {
          properties: Object.fromEntries(
            snapshot.example.fields.map((f) => [f.name, f.example])
          ),
        },
        exampleKey
      )
    },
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
              new record form to link the two records.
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
                onClick={() => sample.mutate(plan)}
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
  const { step, lesson, kind: selected } = gettingStartedRoute.useSearch()
  const navigate = useNavigate()
  const { status, registry, kinds, local, done } = useProgress()
  const learning = isCourse(step)
  const level = courseSections.find((s) => s.step === step)
  const building = isProject(step)
  const [plan, setPlan] = useState<Plan>()
  const [justSaved, setJustSaved] = useState(false)
  const { kind, plan: example } =
    step === "record" ? recordSelection(local, selected, plan) : {}
  // A direct visit from Home starts without a choice. Pin the selection so a
  // registry refresh cannot silently change where the next record will go.
  useEffect(() => {
    if (!selected && kind)
      void navigate({
        to: "/getting-started",
        search: { step: "record", kind },
        replace: true,
        resetScroll: false,
      })
  }, [selected, kind, navigate])
  const current =
    learning || building
      ? step
      : step === "record" || step === "build"
        ? step
        : "assistant"
  function go(next: string, lesson?: string, kind?: string) {
    void navigate({
      to: "/getting-started",
      search: { step: next, lesson, kind },
    })
  }
  return (
    <DocPage className="pb-16">
      <PageHeader
        title={guideTitle(step)}
        glyph={
          building ? (
            <span aria-hidden className="text-xl">
              ✨
            </span>
          ) : undefined
        }
        description={
          learning
            ? lesson && level?.lessons.some((r) => r.id === lesson)
              ? level.title + " lesson"
              : "Pick a lesson to try in your repository."
            : undefined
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
      {!learning && !building && (
        <div className="my-6 overflow-hidden rounded-surface border">
          <Checklist current={current} {...done} />
        </div>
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
            <h2 className="text-lg font-semibold">
              {status.ready
                ? "Moss model and budget"
                : "Connect a model to Moss"}
            </h2>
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
                go("record", undefined, chosen.resultKind)
              }}
            />
          </>
        ) : (
          <>
            <h2 className="flex items-center gap-2 text-lg font-semibold">
              <PrimitiveIcon type="record" /> Save a record
            </h2>
            <p>A record is one item in your collection.</p>
            {selected && !kind && (
              <p role="alert">
                That collection is unavailable. Choose another collection or
                build one.
              </p>
            )}
            {local.length > 1 || (!kind && local.length > 0) ? (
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
                  value={kind ?? ""}
                  onChange={(value) => go("record", undefined, value)}
                />
              </div>
            ) : null}
            {kind ? (
              <AddRecord
                key={kind}
                kind={kind}
                plan={registry.isError ? undefined : example}
              />
            ) : (
              !selected && (
                <p>Build a collection first, then save a record in it.</p>
              )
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
          <details className="mt-7 border-t pt-4 text-[13px] leading-relaxed text-muted-foreground">
            <summary className="mb-1 cursor-pointer font-medium text-foreground">
              Which kinds are mine?
            </summary>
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
          </details>
        )}
      </div>
    </DocPage>
  )
}
