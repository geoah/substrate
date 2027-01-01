import { useEffect, useRef, useState } from "react"
import { Link, useBlocker } from "@tanstack/react-router"
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"

import { TakeButton } from "@/components/providers/bundle-actions"
import { useProviders } from "@/components/providers/use-providers"
import { PropertyChoice } from "@/components/record/property-choice"
import { Button, buttonVariants } from "@/components/ui/button"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Input } from "@/components/ui/input"
import { Textarea } from "@/components/ui/textarea"
import { scrollIntoPage } from "@/hooks/use-page-scroll"
import { parseCapDollars } from "@/lib/agent-runs"
import { splitKind } from "@/lib/api/http"
import type { KindInfo } from "@/lib/api/types"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { displayPlural } from "@/lib/kind-names"
import { bundleParams } from "@/lib/providers"

import { automationPlan } from "./automations"
import { fieldHistoryPlan } from "./field-history"
import { isProject } from "@/lib/guide-steps"
import type { useAssistantStatus } from "./use-assistant-status"
import { mailLinksPlan } from "./mail-links"
import { ViewRecipe } from "./view-recipe"
import { Workshop } from "./workshop"
import { watchFields } from "./watch-fields"
import { Preview } from "./preview"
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
  return (
    <div className="space-y-3">
      <ol className="list-decimal space-y-2 pl-5">
        {recipe.steps.map((step) => (
          <li key={step}>{step}</li>
        ))}
      </ol>
      {entry.standing.tone === "add" ? (
        <TakeButton
          row={entry.row}
          chain={data.chains(entry.row)}
          name={entry.info.name}
          label={`Add ${entry.info.name}`}
          variant="default"
        />
      ) : (
        <>
          <p>{entry.standing.line}</p>
          <Link
            className={buttonVariants()}
            to="/providers/$authority/$pkg"
            params={bundleParams(recipe.provider)}
          >
            Open provider setup
          </Link>
          <Link
            className="ml-3 text-primary-text hover:underline"
            to="/data/$authority/$pkg/$name"
            params={splitKind(recipe.source)}
          >
            View {displayPlural(recipe.source)}
          </Link>
          {recipe.chat &&
            (model ? (
              <Link
                className="block text-primary-text hover:underline"
                to="/agents"
                search={{ agent: ASSISTANT_AGENT }}
              >
                Start a chat with Moss
              </Link>
            ) : (
              <SetupLink />
            ))}
        </>
      )}
    </div>
  )
}

function SetupLink() {
  return (
    <p>
      <Link
        className="text-primary-text hover:underline"
        to="/getting-started"
        search={{ step: "assistant" }}
      >
        Set up Moss
      </Link>{" "}
      to use a model here. You can also build a collection from a beginner
      recipe without a key.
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
  context,
  choose,
  back,
  setGuard,
}: {
  recipe: Recipe
  context: Context
  choose: (recipe: Recipe) => void
  setGuard: (guard: Guard) => void
  back: () => void
}) {
  const { kinds, local, model, addRecord } = context
  const [pkg, setPkg] = useState("package" in recipe ? recipe.package : "")
  const [prompt, setPrompt] = useState(
    recipe.action === "agent" ? recipe.prompt : ""
  )
  const [cap, setCap] = useState("1.00")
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
  if (recipe.action === "view")
    return <ViewRecipe local={local} setGuard={setGuard} />
  if (recipe.action === "provider")
    return <ProviderRecipe recipe={recipe} model={model} />
  if (recipe.action === "agent" && !model) return <SetupLink />
  const existingKind = existingCollection(recipe, local)
  if (!plan && !customize && existingKind) {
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
    (local.find((k) => k.identity === (target || ref.target)) ??
      local.find((k) => k.name === ref.target.split("/").pop()) ??
      local[0])
  const link =
    ref && chosen
      ? {
          ...ref,
          target: chosen.identity,
          example: chosen.name === "place" ? ref.example : "An existing record",
        }
      : ref
  const source = recipe.action === "watch" ? recipe.source : undefined
  const needs = link?.target ?? source
  if (needs && !kinds.some((k) => k.identity === needs)) {
    const prerequisite = recipes.find((r) =>
      r.action === "provider"
        ? r.source === needs
        : r.action === "collection" && `~/${r.package}/${r.name}` === needs
    )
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
        . This recipe needs that collection.
      </p>
    )
  }
  const fields = recipe.action === "watch" && !source ? watchFields(local) : []
  const selected =
    fields.find((f) => f.value === field) ??
    fields.find((f) =>
      f.value.endsWith(
        recipe.action === "watch" && recipe.history ? "#reason" : "#name"
      )
    ) ??
    fields[0]
  const [watchKind, property] =
    source && recipe.action === "watch"
      ? [source, recipe.property]
      : (selected?.value ?? "").split("#")
  if (recipe.action === "watch" && !watchKind)
    return (
      <p>
        Build a collection with a text field first.{" "}
        <Button variant="link" onClick={back}>
          Browse recipes
        </Button>
      </p>
    )

  if (plan)
    return (
      <Preview
        plan={plan}
        setGuard={setGuard}
        addRecord={addRecord}
        back={() => setPlan(undefined)}
      >
        {plan.agent && (
          <>
            <p>
              Creates a writing coach with the chat model{" "}
              <code className="wrap-anywhere">{model}</code> and its own US$
              {cap} daily budget. It has no tools to look up or change records.
            </p>
            <blockquote className="rounded-lg bg-panel p-3 wrap-anywhere">
              {prompt}
            </blockquote>
          </>
        )}
        {plan.watch && recipe.action === "watch" && (
          <WatchSummary
            watch={plan.watch}
            history={recipe.history}
            mail={!!source}
            extractLinks={recipe.extractLinks}
          />
        )}
      </Preview>
    )

  function review() {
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
          setPlan({ ...builder({ ...watch, packageName: pkg }), watch })
          break
        }
      }
      setError("")
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const existing = kinds.find((k) => k.authority === "~" && k.package === pkg)
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        review()
      }}
    >
      {link && (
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
            value={link.target}
            onChange={setTarget}
          />
        </div>
      )}
      {recipe.action === "agent" && (
        <>
          <label className="block">
            Instructions
            <Textarea
              className="mt-1"
              required
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
            />
          </label>
          <label className="block">
            Daily budget (USD)
            <Input
              className="mt-1 block w-32"
              required
              inputMode="decimal"
              value={cap}
              onChange={(e) => setCap(e.target.value)}
            />
          </label>
        </>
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
          A package groups related kinds, functions and agents. Each recipe
          starts a new one.
        </p>
        {existing && (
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
        )}
      </div>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <Button disabled={!!existing} type="submit">
        Review changes
      </Button>
    </form>
  )
}

type Guard = "idle" | "applying" | "partial"

type ListProps = {
  local: KindInfo[]
  choose: (recipe: Recipe) => void
}

function RecipeList({
  lessons,
  local,
  choose,
  starter,
}: ListProps & { lessons: Recipe[]; starter?: boolean }) {
  return (
    <ol className="divide-y border-y">
      {lessons.map((r, index) => (
        <li key={r.id}>
          <button
            type="button"
            className="flex w-full cursor-pointer items-center gap-3 rounded-sm py-3 text-left hover:bg-hover"
            onClick={() => choose(r)}
          >
            {!starter && (
              <span className="w-5 text-center text-sm text-muted-foreground tabular-nums">
                {index + 1}
              </span>
            )}
            <span className="flex-1">
              <span className="block font-medium">{r.title}</span>
              <span className="mt-0.5 block text-[13px] text-muted-foreground">
                {existingCollection(r, local)
                  ? "Collection ready · Open or add a record"
                  : r.description}
              </span>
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

function LessonHeading({ title }: { title: string }) {
  const heading = useLessonHeading(title, true)
  return (
    <h2
      ref={heading}
      tabIndex={-1}
      className="text-lg font-semibold outline-none"
    >
      {title}
    </h2>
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
  const { step, local, model, addRecord, navigate, lesson, assistantStatus } =
    context
  const workshop = isProject(step)
  const starter = step === "build" || !step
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
          <div hidden={!!proposal}>
            <Workshop
              local={local}
              model={model}
              initialAction={step}
              onStarted={setStarted}
              navigate={navigate}
              onPlan={setProposal}
            />
          </div>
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
                back={() => setProposal(undefined)}
                revise
              >
                {proposal.watch && <WatchSummary watch={proposal.watch} />}
              </Preview>
            )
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
          <LessonHeading title={recipe.title} />
          {!starter && recipe.lesson && <p>{recipe.lesson}</p>}
          <Configure
            key={recipe.title}
            recipe={recipe}
            context={context}
            choose={setRecipe}
            setGuard={setGuard}
            back={() => setRecipe(undefined)}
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
                Use a new <strong>kind</strong> when you want the same fields on
                every item. Start with an example or{" "}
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
              local={local}
              choose={setRecipe}
              starter
            />
          ) : (
            <LessonSections step={step} local={local} choose={setRecipe} />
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
          title="Leave this recipe?"
          consequence={
            guard === "partial"
              ? "Your collection and function will stay. Leave now and you’ll lose the option to retry the trigger here."
              : guard === "applying"
                ? "Wait for the changes to finish before leaving."
                : "Your planning chat stays in Agents. Leaving discards the draft and any unsent answers."
          }
          confirm="Leave recipe"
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
  mail,
  extractLinks,
  history,
}: {
  history?: boolean
  watch: NonNullable<Plan["watch"]>
  mail?: boolean
  extractLinks?: boolean
}) {
  if (history)
    return (
      <div className="space-y-2 wrap-anywhere">
        <p>
          A <strong>trigger</strong> watches <strong>{watch.property}</strong>{" "}
          in {displayPlural(watch.sourceKind)}. A <strong>function</strong>{" "}
          saves the text, record version and a link to the original in
          Snapshots.
        </p>
        <p>
          Only new records and changes to this field count. Rapid edits may
          share a snapshot. Permanently removing the original also removes its
          snapshots.
        </p>
        <p>
          Apply creates the collection and function, then enables the trigger.
          It uses no AI.
        </p>
      </div>
    )
  return (
    <div className="space-y-2 wrap-anywhere">
      <p>
        A <strong>trigger</strong> watches new records in{" "}
        <strong>{displayPlural(watch.sourceKind)}</strong> and changes to{" "}
        <strong>{watch.property}</strong>
        {extractLinks ? " or the message body" : ""}. It runs a{" "}
        <strong>function</strong> when {watch.property} contains “
        {watch.keyword.trim()}”.
      </p>
      {extractLinks ? (
        <p>
          The function saves up to ten distinct HTTPS links per message in one
          shortlist entry. It skips messages without links. Permanently removing
          the source message also removes its entry. These links are unverified.
        </p>
      ) : (
        <p>
          The function saves the matching text and a link to the record in
          Follow-ups. Each record gets at most one follow-up.
        </p>
      )}
      <p>
        Apply creates the collection and function first, then enables the
        trigger. It skips unchanged records, uses no AI and sends no mail.
      </p>
      {mail && (
        <p>
          Wait for the initial sync to finish first. Mail still being imported,
          including sent mail, can match.
        </p>
      )}
    </div>
  )
}
