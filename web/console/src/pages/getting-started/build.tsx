import { useEffect, useRef, useState } from "react"
import { Link, useBlocker } from "@tanstack/react-router"
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"

import { TakeButton } from "@/components/providers/bundle-actions"
import { ProviderLogo } from "@/components/providers/provider-marks"
import { useProviders } from "@/components/providers/use-providers"
import { PropertyChoice } from "@/components/record/property-choice"
import { Button, buttonVariants } from "@/components/ui/button"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { scrollIntoPage } from "@/hooks/use-page-scroll"
import { parseCapDollars } from "@/lib/agent-runs"
import { splitKind } from "@/lib/api/http"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { displayPlural } from "@/lib/kind-names"
import { bundleParams } from "@/lib/providers"

import { automationPlan } from "./automations"
import { AutomationFlow } from "./automation-flow"
import { fieldHistoryPlan } from "./field-history"
import { textFunctionPlan } from "./text-function"
import { AssistantSetup } from "./AssistantSetup"
import { isProject } from "@/lib/guide-steps"
import type { useAssistantStatus } from "./use-assistant-status"
import { mailLinksPlan } from "./mail-links"
import { ViewRecipe } from "./view-recipe"
import { Workshop } from "./workshop"
import { watchFields } from "./watch-fields"
import { Preview } from "./preview"
import { PrimitiveIcon, PrimitivePills } from "./primitive-icon"
import type { Primitive } from "./primitives"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { ExistingResource } from "./existing-resource"
import {
  lessonProgress,
  lessonResource,
  useLessonResults,
  watchResult,
} from "./lesson-state"
import {
  coachPlan,
  courseSections,
  collectionPlan,
  recipes,
  type Plan,
  type Recipe,
} from "./recipes"

type Context = {
  step?: string
  lesson?: string
  navigate?: (step: string, lesson?: string) => void
  assistantStatus?: ReturnType<typeof useAssistantStatus>
  kinds: KindInfo[]
  local: KindInfo[]
  model?: string
  addRecord: (plan: Plan) => void
}

function ProviderRecipe({
  recipe,
  model,
}: {
  model?: string
  recipe: Extract<Recipe, { action: "provider" }>
}) {
  const data = useProviders()
  const entry = data.providers.find((p) => p.row.id === recipe.provider)
  if (data.error)
    return (
      <p role="alert">
        {data.error.message}{" "}
        <Button variant="link" onClick={data.refetch}>
          Try again
        </Button>
      </p>
    )
  if (data.pending) return <p role="status">Checking available providers…</p>
  if (!entry) return <p>This provider isn’t available on this server.</p>
  const adding = entry.standing.tone === "add"
  return (
    <div className="@container space-y-4">
      <ol aria-label="Provider setup" className="space-y-3">
        {recipe.steps.map((step, index) => (
          <li key={step} className="flex items-start gap-2.5">
            <span
              aria-hidden
              className="grid size-5 shrink-0 place-content-center rounded-full border text-xs font-medium tabular-nums"
            >
              {index + 1}
            </span>
            {step}
          </li>
        ))}
      </ol>
      <div className="flex flex-wrap items-center gap-3 border-t pt-4">
        <ProviderLogo info={entry.info} />
        <div className="min-w-0 flex-1">
          <p className="font-medium">{entry.info.name}</p>
          {!adding && (
            <p className="text-[13px] text-muted-foreground">
              {entry.standing.line}
            </p>
          )}
        </div>
        {adding ? (
          <TakeButton
            row={entry.row}
            chain={data.chains(entry.row)}
            name={entry.info.name}
            label={`Add ${entry.info.name}`}
            variant="default"
            className="h-8 w-full text-sm @sm:w-auto"
          />
        ) : (
          <Link
            className={buttonVariants({ className: "w-full @sm:w-auto" })}
            to="/providers/$authority/$pkg"
            params={bundleParams(recipe.provider)}
          >
            Open provider setup
          </Link>
        )}
      </div>
      {!adding && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
          <Link
            className={buttonVariants({ variant: "link", className: "px-0" })}
            to="/data/$authority/$pkg/$name"
            params={splitKind(recipe.source)}
          >
            View {displayPlural(recipe.source)}
          </Link>
          {recipe.chat &&
            (model ? (
              <Link
                className={buttonVariants({
                  variant: "link",
                  className: "px-0",
                })}
                to="/agents"
                search={{ agent: ASSISTANT_AGENT }}
              >
                Start a chat with Moss
              </Link>
            ) : (
              <SetupLink />
            ))}
        </div>
      )}
    </div>
  )
}

function SetupLink() {
  const [setup, setSetup] = useState(false)
  if (setup)
    return (
      <div className="space-y-3">
        <AssistantSetup onComplete={() => setSetup(false)} />
        <Button variant="outline" onClick={() => setSetup(false)}>
          Back to lesson
        </Button>
      </div>
    )
  return (
    <p>
      <button
        className="cursor-pointer text-primary-text hover:underline"
        onClick={() => setSetup(true)}
      >
        Set up Moss
      </button>{" "}
      to use a model here. You can also build a collection from a beginner
      lesson without a key.
    </p>
  )
}

function wordInput(pkg: string) {
  return /^[a-z][a-z0-9]{0,39}$/.test(pkg)
}

function existingCollection(recipe: Recipe, local: KindInfo[]) {
  if (recipe.action !== "collection" && recipe.action !== "link") return
  return local.find((k) => k.identity === `~/${recipe.package}/${recipe.name}`)
}

function Configure({
  recipe,
  rows,
  context,
  choose,
  setGuard,
}: {
  recipe: Recipe
  rows: SubstrateRecord[]
  context: Context
  choose: (recipe: Recipe) => void
  setGuard: (guard: Guard) => void
}) {
  const { kinds, local, model, addRecord } = context
  const [pkg, setPkg] = useState("package" in recipe ? recipe.package : "")
  const [prompt, setPrompt] = useState(
    recipe.action === "agent" ? recipe.prompt : ""
  )
  const [cap, setCap] = useState("1.00")
  const [unique, setUnique] = useState(true)
  const [sort, setSort] = useState(true)
  const [keyword, setKeyword] = useState(
    recipe.action === "watch" ? (recipe.keyword ?? "") : ""
  )
  const [field, setField] = useState("")
  const [target, setTarget] = useState("")
  const [customize, setCustomize] = useState(false)
  const [plan, setPlan] = useState<Plan | undefined>(() =>
    recipe.action === "collection" && !local.some((k) => k.package === pkg)
      ? collectionPlan(recipe)
      : undefined
  )
  const [error, setError] = useState("")
  // Keep the reviewed snapshot mounted even when a background refresh
  // changes the model or the list of available source fields.
  if (plan)
    return (
      <Preview
        plan={plan}
        resume={plan.resume}
        setGuard={setGuard}
        addRecord={addRecord}
        back={() => setPlan(undefined)}
      >
        {plan.watch && recipe.action === "watch" && (
          <WatchSummary
            watch={plan.watch}
            plan={plan}
            resume={plan.resume}
            history={recipe.history}
            mail={!!recipe.source}
            extractLinks={recipe.extractLinks}
          />
        )}
      </Preview>
    )

  if (recipe.action === "view")
    return <ViewRecipe local={local} setGuard={setGuard} />
  if (recipe.action === "provider")
    return <ProviderRecipe recipe={recipe} model={model} />
  const ready = lessonResource(recipe, rows)
  if (!customize && ready)
    return (
      <ExistingResource
        record={ready}
        customize={() => {
          setCustomize(true)
          setPkg("")
        }}
      />
    )
  if (recipe.action === "agent" && !model) return <SetupLink />
  const existingKind = existingCollection(recipe, local)
  if (!customize && existingKind) {
    const params = splitKind(existingKind.identity)
    return (
      <div className="space-y-3">
        <p>
          Your {displayPlural(existingKind)} collection is ready. Open it or add
          a new record.
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <Link
            className={buttonVariants()}
            to="/data/$authority/$pkg/$name"
            params={params}
          >
            Open {displayPlural(existingKind)}
          </Link>
          <Link
            className="text-primary-text hover:underline"
            to="/data/$authority/$pkg/$name/new"
            params={params}
          >
            Add a record
          </Link>
          <Button variant="link" onClick={() => setCustomize(true)}>
            Use a different package
          </Button>
        </div>
      </div>
    )
  }
  const ref = recipe.action === "link" ? recipe.reference : undefined
  const chosen =
    ref &&
    (target
      ? local.find((k) => k.identity === target)
      : (local.find((k) => k.identity === ref.target) ??
        local.find((k) => k.name === ref.target.split("/").pop())))
  const link =
    ref && chosen
      ? {
          ...ref,
          target: chosen.identity,
          property:
            chosen.name === splitKind(ref.target).name
              ? ref.property
              : recipe.action === "link" &&
                  recipe.fields.some((f) => f.name === chosen.name)
                ? "related"
                : chosen.name,
          example:
            chosen.name === splitKind(ref.target).name
              ? ref.example
              : "An existing record",
        }
      : undefined
  const source = recipe.action === "watch" ? recipe.source : undefined
  const needs = ref?.target ?? source
  const prerequisite =
    needs &&
    recipes.find((r) =>
      r.action === "provider"
        ? r.source === needs
        : r.action === "collection" && `~/${r.package}/${r.name}` === needs
    )
  if (
    needs &&
    !(ref && local.length) &&
    !kinds.some((k) => k.identity === needs)
  ) {
    return (
      <p>
        Start with{" "}
        {prerequisite ? (
          <button
            className="cursor-pointer text-primary-text hover:underline"
            onClick={() => choose(prerequisite)}
          >
            {prerequisite.title}
          </button>
        ) : (
          displayPlural(needs)
        )}
        . This lesson uses that collection.
      </p>
    )
  }
  const fields = recipe.action === "watch" && !source ? watchFields(local) : []
  const preferred =
    recipe.action === "watch" && recipe.history ? "#reason" : "#name"
  const selected = field
    ? fields.find((f) => f.value === field)
    : (fields.find((f) => f.value === "~/trips/place" + preferred) ??
      fields.find((f) => f.value.endsWith(preferred)) ??
      fields[0])
  const [watchKind, property] =
    source && recipe.action === "watch"
      ? [source, recipe.property]
      : (selected?.value ?? "").split("#")
  if (recipe.action === "watch" && !source && !fields.length)
    return (
      <p>
        Build a collection with a text field first.{" "}
        <Link
          className="text-primary-text hover:underline"
          to="/getting-started"
          search={{ step: "build" }}
        >
          Choose an example
        </Link>
      </p>
    )

  const needsChoice =
    (ref && !link) || (recipe.action === "watch" && !watchKind)
  function review() {
    if (needsChoice) return
    if (!wordInput(pkg))
      return setError(
        "Use up to 40 lowercase letters and digits, starting with a letter."
      )
    try {
      switch (recipe.action) {
        case "collection":
        case "link":
          setPlan(collectionPlan({ ...recipe, package: pkg }, link))
          break
        case "agent": {
          const budget = parseCapDollars(cap)
          if ("error" in budget) return setError(budget.error)
          if (!budget.cents || !prompt.trim() || !model)
            return setError("Provide instructions and a budget above zero.")
          setPlan(
            coachPlan(
              { ...recipe, package: pkg },
              model,
              prompt.trim(),
              budget.cents
            )
          )
          break
        }
        case "function": {
          const cleanup = {
            package: pkg,
            name: recipe.name,
            unique,
            sort,
            ...(keyword.trim() && { contains: keyword.trim() }),
          }
          setPlan({ ...textFunctionPlan(cleanup), cleanup })
          break
        }
        case "watch": {
          const watch = {
            sourceKind: watchKind,
            property: property ?? "",
            keyword,
          }
          const builder = recipe.history
            ? fieldHistoryPlan
            : recipe.extractLinks
              ? mailLinksPlan
              : automationPlan
          const input = { ...watch, packageName: pkg, mail: !!recipe.source }
          setPlan({ ...builder(input), watch, resume: canResume })
          break
        }
      }
      setError("")
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const existing = kinds.find((k) => k.authority === "~" && k.package === pkg)
  const canResume =
    recipe.action === "watch" &&
    kinds.some((k) => k.identity === `~/${pkg}/${watchResult(recipe)}`)
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        review()
      }}
    >
      {ref && (
        <div className="space-y-1">
          <label htmlFor="reference-target">Collection to link to</label>
          <PropertyChoice
            id="reference-target"
            label="Collection to link to"
            choices={local.map((k) => ({
              value: k.identity,
              label: displayPlural(k),
              hint: k.identity,
            }))}
            value={link?.target ?? ""}
            onChange={setTarget}
          />
          {!link && prerequisite && (
            <p>
              <button
                type="button"
                className="cursor-pointer text-primary-text hover:underline"
                onClick={() => choose(prerequisite)}
              >
                Create {displayPlural(ref.target)}
              </button>{" "}
              or choose a collection for the reference.
            </p>
          )}
        </div>
      )}
      {recipe.action === "agent" && (
        <>
          <label className="block font-medium">
            Instructions
            <Textarea
              className="mt-1 font-normal"
              required
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
            />
          </label>
          <label className="block font-medium">
            Daily budget (USD)
            <Input
              className="mt-1 block w-32 font-normal"
              required
              inputMode="decimal"
              value={cap}
              onChange={(e) => setCap(e.target.value)}
            />
          </label>
        </>
      )}
      {recipe.action === "function" && (
        <fieldset className="space-y-3">
          <legend className="mb-2 font-medium">List cleanup</legend>
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              className="size-4"
              checked={unique}
              onChange={(e) => setUnique(e.target.checked)}
            />
            Remove duplicate lines
          </label>
          <label className="flex items-center gap-2">
            <input
              type="checkbox"
              className="size-4"
              checked={sort}
              onChange={(e) => setSort(e.target.checked)}
            />
            Sort alphabetically
          </label>
          <label className="block">
            Keep lines containing this phrase (optional)
            <Input
              className="mt-1"
              maxLength={200}
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
            />
          </label>
        </fieldset>
      )}
      {recipe.action === "watch" && (
        <>
          {!source && (
            <div className="space-y-1">
              <label htmlFor="watched-field">Field to watch</label>
              <PropertyChoice
                id="watched-field"
                choices={fields}
                label="Field to watch"
                value={selected?.value ?? ""}
                onChange={setField}
              />
              {!selected && (
                <p role="alert">
                  That field is no longer available. Choose another field.
                </p>
              )}
            </div>
          )}
          {!recipe.history && (
            <label className="block">
              Text to match
              <Input
                required
                className="mt-1"
                maxLength={100}
                value={keyword}
                onChange={(e) => setKeyword(e.target.value)}
              />
            </label>
          )}
        </>
      )}
      {(recipe.action === "collection" || recipe.action === "link") && (
        <p className="text-muted-foreground">{recipe.description}</p>
      )}
      <div className="space-y-1.5">
        <label className="block font-medium" htmlFor="new-package">
          Package name
        </label>
        <Input
          className="max-w-xs"
          id="new-package"
          value={pkg}
          onChange={(e) => setPkg(e.target.value)}
          required
        />
        <p className="text-[13px] text-muted-foreground">
          A package groups related kinds, functions and agents. Each lesson
          starts a new one.
        </p>
        {canResume ? (
          <p>
            This collection exists. Review the trigger to finish setup.
            Substrate checks the saved function and leaves it unchanged.
          </p>
        ) : (
          existing && (
            <p>
              This package is already in use. Choose a different name or{" "}
              <Link
                className="text-primary-text hover:underline"
                to="/data/$authority/$pkg"
                params={{ authority: existing.authority, pkg }}
              >
                open this package
              </Link>
              .
            </p>
          )
        )}
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <Button
        disabled={(!!existing && !canResume) || !!needsChoice}
        type="submit"
      >
        {canResume ? "Review trigger" : "Review changes"}
      </Button>
    </form>
  )
}

type Guard = "idle" | "applying" | "partial"

type ListProps = {
  local: KindInfo[]
  kinds?: KindInfo[]
  rows?: SubstrateRecord[]
  choose: (recipe: Recipe) => void
}

const concepts = {
  collection: "kind",
  link: "reference",
  provider: "provider",
  function: "function",
  view: "view",
  watch: "trigger",
  agent: "agent",
} satisfies Record<Recipe["action"], Primitive>

function LessonMark({ recipe }: { recipe: Recipe }) {
  return recipe.action === "collection" ? (
    <KindGlyph
      kind={`~/${recipe.package}/${recipe.name}`}
      size="md"
      className="size-8"
    />
  ) : (
    <PrimitiveIcon type={concepts[recipe.action]} />
  )
}

function RecipeList({
  lessons,
  starter = false,
  local,
  kinds = [],
  rows = [],
  choose,
}: ListProps & { lessons: Recipe[]; starter?: boolean }) {
  return (
    <ol className="@container divide-y border-y">
      {lessons.map((r) => (
        <li key={r.id}>
          <button
            type="button"
            aria-labelledby={`title-${r.id}`}
            aria-describedby={
              `summary-${r.id}` +
              (!starter && r.topics ? ` topics-${r.id}` : "")
            }
            className="flex w-full cursor-pointer items-center gap-3 rounded-sm py-3 text-left hover:bg-hover"
            onClick={() => choose(r)}
          >
            <LessonMark recipe={r} />
            <span className="flex min-w-0 flex-1 flex-col gap-x-3 gap-y-1.5 @xl:flex-row @xl:items-center">
              <span className="flex-1">
                <span id={`title-${r.id}`} className="block font-medium">
                  {r.title}
                </span>
                <span
                  id={`summary-${r.id}`}
                  className="mt-0.5 block text-[13px] text-muted-foreground"
                >
                  {existingCollection(r, local)
                    ? "Collection ready · Open or add a record"
                    : lessonProgress(r, kinds, rows)}
                </span>
              </span>
              {!starter && r.topics && (
                <PrimitivePills id={`topics-${r.id}`} topics={r.topics} />
              )}
            </span>
            <ChevronRightIcon aria-hidden className="size-4 text-faint" />
          </button>
        </li>
      ))}
    </ol>
  )
}

// The guide changes its search parameters within a single shell page. Place
// the reader at the lesson title or back at the section they came from.
function useLessonHeading(destination: string | undefined, atTop: boolean) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    const target = heading.current
    if (!target) return
    target.focus({ preventScroll: true })
    const page = atTop && target.closest('[data-slot="doc-page"]')
    scrollIntoPage(page || target, { block: "start" })
  }, [destination, atTop])
  return heading
}

function LessonHeading({
  recipe,
  starter,
}: {
  recipe: Recipe
  starter: boolean
}) {
  const { title } = recipe
  const heading = useLessonHeading(title, true)
  const topics = !starter && recipe.topics
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
      <h2
        ref={heading}
        tabIndex={-1}
        aria-describedby={topics ? "lesson-topics" : undefined}
        className="flex items-center gap-2.5 text-lg font-semibold outline-none"
      >
        <LessonMark recipe={recipe} />
        {title}
      </h2>
      {topics && <PrimitivePills id="lesson-topics" topics={topics} />}
    </div>
  )
}

function LessonSections({ step, ...list }: ListProps & { step?: string }) {
  const heading = useLessonHeading(step, step === "beginner")
  return (
    <div className="space-y-7">
      {courseSections.map((section) => (
        <section key={section.step} aria-labelledby={`lessons-${section.step}`}>
          <div className="mb-2 flex items-baseline gap-2">
            <h2
              id={`lessons-${section.step}`}
              tabIndex={-1}
              ref={step === section.step ? heading : undefined}
              className="scroll-mt-6 text-[17px] font-semibold tracking-tight outline-none focus:text-primary-text"
            >
              {section.title}
            </h2>
            <span className="text-[13px] text-muted-foreground">
              {section.lessons.length} lessons
            </span>
          </div>
          <RecipeList lessons={section.lessons} {...list} />
        </section>
      ))}
    </div>
  )
}

export function Build(context: Context) {
  const [guard, setGuard] = useState<Guard>("idle")
  const [started, setStarted] = useState(false)
  const [applied, setApplied] = useState(false)
  const protect = guard !== "idle" || (started && !applied)
  const blocker = useBlocker({
    disabled: !protect,
    shouldBlockFn: () => true,
    enableBeforeUnload: protect,
    withResolver: true,
  })
  const [selected, setSelected] = useState<Recipe>()
  const [proposal, setProposal] = useState<Plan>()
  const [revisionHint, setRevisionHint] = useState<string>()
  const { step, local, model, addRecord, navigate, lesson, assistantStatus } =
    context
  const workshop = isProject(step)
  const starter = step === "build" || !step
  const rows = useLessonResults(!starter && !workshop)
  const [projectKey, setProjectKey] = useState(0)
  const lessons = starter
    ? recipes.filter((r) => r.action === "collection")
    : (courseSections.find((section) => section.step === step)?.lessons ?? [])
  const recipe = navigate ? lessons.find((r) => r.id === lesson) : selected
  function setRecipe(next?: Recipe) {
    if (!navigate) return setSelected(next)
    const nextStep =
      next && !lessons.includes(next)
        ? next.level.toLowerCase()
        : (step ?? "build")
    navigate(nextStep, next?.id)
  }
  if (
    workshop ||
    recipe?.action === "agent" ||
    (recipe?.action === "provider" && recipe.chat)
  ) {
    if (assistantStatus?.pending)
      return <p role="status">Checking Moss’s settings…</p>
    if (assistantStatus?.error)
      return (
        <p role="alert">
          {assistantStatus.error}{" "}
          <Button variant="link" onClick={() => void assistantStatus.retry()}>
            Try again
          </Button>
        </p>
      )
  }

  return (
    <>
      {workshop ? (
        <>
          <Workshop
            key={projectKey}
            reviewing={!!proposal}
            applied={applied}
            revisionHint={revisionHint}
            local={local}
            model={model}
            initialAction={step}
            onStarted={setStarted}
            navigate={navigate}
            onPlan={(next) => {
              setRevisionHint(undefined)
              setProposal(next)
            }}
          />
          {proposal?.view ? (
            <>
              {!applied && (
                <Button
                  variant="ghost"
                  disabled={guard === "applying"}
                  onClick={() => setProposal(undefined)}
                >
                  <ChevronLeftIcon />
                  Revise with Moss
                </Button>
              )}
              <ViewRecipe
                local={local}
                initial={proposal.view}
                onApplied={() => setApplied(true)}
                setGuard={setGuard}
              />
            </>
          ) : (
            proposal && (
              <Preview
                plan={proposal}
                onApplied={() => setApplied(true)}
                addRecord={addRecord}
                setGuard={setGuard}
                back={(hint) => {
                  setRevisionHint(hint)
                  setProposal(undefined)
                }}
                revise
              >
                {proposal.watch && (
                  <WatchSummary watch={proposal.watch} plan={proposal} />
                )}
              </Preview>
            )
          )}
          {applied && (
            <Button
              variant="outline"
              onClick={() => {
                setStarted(false)
                setApplied(false)
                setProposal(undefined)
                setProjectKey((n) => n + 1)
              }}
            >
              Start another project
            </Button>
          )}
        </>
      ) : recipe ? (
        <div className="space-y-4 text-sm">
          <Button
            variant="ghost"
            size="sm"
            className="-ml-2"
            disabled={guard === "applying"}
            onClick={() => setRecipe(undefined)}
          >
            <ChevronLeftIcon />
            {starter ? "All examples" : "All lessons"}
          </Button>
          <LessonHeading recipe={recipe} starter={starter} />
          {!starter && recipe.lesson && <p>{recipe.lesson}</p>}
          <Configure
            key={recipe.title}
            rows={rows}
            recipe={recipe}
            context={context}
            choose={setRecipe}
            setGuard={setGuard}
          />
          {!starter && recipe.practice && (
            <div className="space-y-1 rounded-lg bg-panel p-3">
              <h3 className="font-medium">Try it yourself</h3>
              <p>{recipe.practice}</p>
            </div>
          )}
        </div>
      ) : (
        <>
          {starter && (
            <>
              <h2 className="text-lg font-semibold">
                What would you like to keep track of?
              </h2>
              <p>
                A <strong>kind</strong> defines the fields each record shares.
                Pick one or{" "}
                <Link
                  className="text-primary-text hover:underline"
                  to="/getting-started"
                  search={{ step: "collection" }}
                >
                  describe your idea to Moss
                </Link>
                .
              </p>
            </>
          )}
          {starter ? (
            <RecipeList
              lessons={lessons}
              starter
              local={local}
              choose={setRecipe}
            />
          ) : (
            <LessonSections
              step={step}
              local={local}
              kinds={context.kinds}
              rows={rows}
              choose={setRecipe}
            />
          )}
          {starter && (
            <Link
              className="block text-primary-text hover:underline"
              to="/getting-started"
              search={{ step: "beginner" }}
            >
              Learn to connect accounts and tools
            </Link>
          )}
        </>
      )}
      {blocker.status === "blocked" && (
        <ConfirmDialog
          title={workshop ? "Leave this project?" : "Leave this lesson?"}
          consequence={
            guard === "partial"
              ? "Your collection and function will stay. The trigger couldn’t be confirmed. Leaving closes this draft."
              : guard === "applying"
                ? "Wait for the changes to finish before leaving."
                : "Leaving discards your project draft and any unsent answers. Saved chats stay in Agents."
          }
          confirm={workshop ? "Leave project" : "Leave lesson"}
          disabled={guard === "applying"}
          onConfirm={() => {
            blocker.proceed()
            setGuard("idle")
            setStarted(false)
          }}
          onClose={() => blocker.reset()}
        />
      )}
    </>
  )
}

function WatchSummary({
  watch,
  plan,
  resume,
  mail,
  extractLinks,
  history,
}: {
  history?: boolean
  resume?: boolean
  watch: NonNullable<Plan["watch"]>
  plan: Plan
  mail?: boolean
  extractLinks?: boolean
}) {
  const label = plan.declarations.find((d) => d.metadata.id === plan.resultKind)
    ?.data.label as { plural: string } | undefined
  return (
    <div className="min-w-0 space-y-3">
      <AutomationFlow
        watch={watch}
        target={label?.plural}
        history={history}
        mail={mail}
        extractLinks={extractLinks}
      />
      <div className="space-y-1 text-[13px] leading-5 text-muted-foreground">
        {mail && (
          <p>
            Wait for the first sync to finish. Imported mail, including sent
            mail, can match.
          </p>
        )}
        {extractLinks && (
          <p>
            Check links before opening them. Permanently deleting the email
            removes its entry.
          </p>
        )}
        {history && (
          <p>Permanently deleting the original removes its snapshots.</p>
        )}
        <p>
          {resume && <strong>Only the trigger will be enabled. </strong>}
          This automation uses no AI and sends no mail.
        </p>
      </div>
    </div>
  )
}
