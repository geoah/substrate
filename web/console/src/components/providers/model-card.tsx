/** One AI model card on Providers: an `llm/provider` row, titled by its
 * label, saying what it gives you, whether it works (On, Set up, Needs
 * attention; a row has no off switch, so never Paused), and whose key it
 * runs on. A key the vendor refused, for chat or for search by meaning
 * through the card, Needs attention and says why in the server's words. The
 * key form opens in place: **Use your own key** over the operator's,
 * **Replace key** over your own, **Add key** where there is none, and **Use
 * _operator_’s key again** where your key replaced one the operator still
 * offers. Until the operator's read answers, or where it failed, the card
 * says so in a neutral pill and never Set up: a row with no key of its own
 * may still be the operator's. The row's record page is a Technical details
 * link only.
 *
 * Under its key, a card lists the models the row offers (lib/llm-models.ts,
 * rule A): each with its price per 1M tokens, its window, and whether the
 * price is the row's own or its model record's. A row's own entry that wins
 * over a record pricing the model differently says so, and offers to drop
 * the entry so the record prices it. A row the operator serves lists the
 * operator's models, whose prices stay on the server.
 *
 * A seeded row the person deleted is an Add card, which writes the row back
 * from the seed's fields with no key: the seed is create-only and never
 * brings a deleted row back on its own. */

import { useEffect, useRef, useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import {
  ChevronRightIcon,
  KeyRoundIcon,
  RefreshCwIcon,
  ShieldCheckIcon,
  UnplugIcon,
} from "lucide-react"

import { IdText } from "@/components/identity/id-text"
import { Pill, type PillTone } from "@/components/identity/pill"
import {
  ModelKeyForm,
  type KeyFormMode,
} from "@/components/providers/model-key-form"
import { ProviderLogo } from "@/components/providers/provider-marks"
import { writeError } from "@/components/property-sheet/use-record-patch"
import { Button } from "@/components/ui/button"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { providerInfo } from "@/lib/actor-identity"
import { scrollIntoPage } from "@/hooks/use-page-scroll"
import { parseSubstrateOAuthMessage } from "@/lib/api/bundles"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import {
  disconnectLLMProvider,
  discoverLLMProviderModels,
  startLLMProviderOAuth,
  verifyLLMProvider,
} from "@/lib/api/llm-providers"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { patchRecord, putRecord, recordWriteReaches } from "@/lib/api/records"
import type { LLMProviderVerify, SubstrateRecord } from "@/lib/api/types"
import {
  PRICE_SOURCE_WORDS,
  modelTitle,
  priceWords,
  pricingWithout,
  windowWords,
  type ModelOffer,
} from "@/lib/llm-models"
import { LLM_PROVIDER_SEED } from "@/lib/llm-provider-seed"
import {
  LLM_PROVIDER_KIND,
  billingModeLabel,
  cardState,
  modelName,
  modelWhoseKey,
  providerAccountLabel,
  providerAuthType,
  providerBillingMode,
  providerOAuthSession,
  type ModelKey,
  type ModelState,
  type OperatorWords,
} from "@/lib/operator-defaults"
import { USD } from "@/lib/money"
import { cn } from "@/lib/utils"

const STATE: Record<ModelState, { word: string; tone: PillTone }> = {
  on: { word: "On", tone: "ok" },
  setup: { word: "Set up", tone: "warn" },
  attention: { word: "Needs attention", tone: "bad" },
  checking: { word: "Checking", tone: "neutral" },
  unchecked: { word: "Couldn’t check", tone: "neutral" },
}

/** The element id a card is scrolled to by: `?model=<row id>`. */
function modelCardId(rowId: string): string {
  return `model-${rowId}`
}

function invalidates(client: ReturnType<typeof useQueryClient>, id: string) {
  return client.invalidateQueries({
    predicate: (q) =>
      recordWriteReaches(q.queryKey, LLM_PROVIDER_KIND, id) ||
      q.queryKey[0] === operatorDefaultsQueryOptions.queryKey[0],
  })
}

function CardShell({
  rowId,
  focused,
  children,
}: {
  rowId: string
  focused?: boolean
  children: React.ReactNode
}) {
  const ref = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (focused) scrollIntoPage(ref.current, { block: "center" })
  }, [focused])
  return (
    <li
      ref={ref}
      id={modelCardId(rowId)}
      data-slot="model-card"
      data-focused={focused || undefined}
      className={cn(
        "scroll-mt-6 transition-colors",
        focused && "bg-primary/5 ring-2 ring-primary/25 ring-inset"
      )}
    >
      {children}
    </li>
  )
}

function Title({ rowId, name }: { rowId: string; name: string }) {
  return (
    <>
      <ProviderLogo info={providerInfo(rowId)} />
      <h3 className="min-w-0 flex-1 truncate font-semibold">{name}</h3>
    </>
  )
}

/** The record page of one row: technical mode only. */
function RecordLink({ id }: { id: string }) {
  return (
    <Link
      to="/data/$authority/$pkg/$name/$id"
      params={{
        authority: CORE_AUTHORITY,
        pkg: LLM_PACKAGE_NAME,
        name: "provider",
        id,
      }}
      className="text-[12.5px] text-primary-text underline-offset-2 hover:underline"
    >
      Open record
    </Link>
  )
}

function UseOperatorAgain({
  row,
  name,
  words,
}: {
  row: SubstrateRecord
  name: string
  words: OperatorWords
}) {
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const clear = useMutation({
    mutationFn: () =>
      patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", row.id, {
        properties: { apiKey: null },
        ifVersion: row.version,
      }),
    onSuccess: async () => {
      setOpen(false)
      await invalidates(client, row.id)
    },
  })
  return (
    <>
      <Button variant="ghost" size="sm" onClick={() => setOpen(true)}>
        Use {words.possessive} key again
      </Button>
      <ConfirmDialog
        open={open}
        title={`Use ${words.possessive} ${name} key again?`}
        consequence={`This deletes your ${name} key. Your agents then call ${name} with ${words.possessive} key, which counts toward today’s allowance. You can add your own key again at any time.`}
        confirm={`Use ${words.possessive} key`}
        destructive
        pending={clear.isPending}
        error={clear.error ? writeError(clear.error) : undefined}
        onConfirm={() => clear.mutate()}
        onClose={() => {
          clear.reset()
          setOpen(false)
        }}
      />
    </>
  )
}

/** "Use the model record’s price": drops the row's own entries for one
 * model, so the record it shadows prices it from then on. */
function UseRecordPrice({
  row,
  name,
  offer,
}: {
  row: SubstrateRecord
  name: string
  offer: ModelOffer
}) {
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const drop = useMutation({
    mutationFn: () =>
      patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", row.id, {
        properties: { pricing: pricingWithout(row, offer.model) },
        ifVersion: row.version,
      }),
    onSuccess: async () => {
      setOpen(false)
      await invalidates(client, row.id)
    },
  })
  const price = offer.record?.price
  if (!price) return null
  return (
    <>
      <Button
        variant="outline"
        size="xs"
        className="self-start"
        onClick={() => setOpen(true)}
      >
        Use the model record’s price
      </Button>
      <ConfirmDialog
        open={open}
        title={`Use the model record’s price for ${modelTitle({ label: offer.record?.label, model: offer.model })}?`}
        consequence={`This removes ${offer.model} from ${name}’s own price list. Its runs are then priced by its model record: ${priceWords(price)} per 1M tokens.`}
        confirm="Use the model record’s price"
        pending={drop.isPending}
        error={drop.error ? writeError(drop.error) : undefined}
        onConfirm={() => drop.mutate()}
        onClose={() => {
          drop.reset()
          setOpen(false)
        }}
      />
    </>
  )
}

const OFFER_FACTS =
  "grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 text-[12px]"

/** One model the row offers: its name and id, and, where the console can
 * see it, its price, its window and where the price comes from. */
function Offer({
  row,
  name,
  offer,
  operator,
}: {
  row: SubstrateRecord
  name: string
  offer: ModelOffer
  operator: boolean
}) {
  const label = offer.record?.label
  return (
    <li data-slot="model-offer" className="flex flex-col gap-1 py-2">
      <div className="flex flex-wrap items-baseline gap-x-2">
        <span className="font-medium">{label ?? offer.model}</span>
        {label && (
          <span className="data text-[11.5px] [overflow-wrap:anywhere] text-faint">
            {offer.model}
          </span>
        )}
      </div>
      {!operator && (
        <dl className={OFFER_FACTS}>
          <dt className="text-muted-foreground">Price per 1M tokens</dt>
          <dd className="min-w-0">
            {offer.includedInSubscription
              ? "Included in subscription"
              : offer.price
                ? priceWords(offer.price)
                : "Not priced: a spend cap doesn’t count its runs, and an app’s approval doesn’t offer it"}
          </dd>
          <dt className="text-muted-foreground">Context window</dt>
          <dd className="min-w-0">
            {offer.window ? windowWords(offer.window) : "Not stated"}
          </dd>
          {(offer.source === "row" || offer.source === "record") && (
            <>
              <dt className="text-muted-foreground">Price from</dt>
              <dd className="min-w-0">{PRICE_SOURCE_WORDS[offer.source]}</dd>
            </>
          )}
        </dl>
      )}
      {offer.shadowsRecord && offer.record?.price && (
        <div className="flex flex-col gap-1.5 rounded-md bg-warn-soft px-2 py-1.5 text-[12px]">
          <p>
            Its model record says {priceWords(offer.record.price)}; this row’s
            own price list wins over it.
          </p>
          <UseRecordPrice row={row} name={name} offer={offer} />
        </div>
      )}
    </li>
  )
}

/** The models a row offers, folded under their count. */
function Offers({
  row,
  name,
  offers,
  operator,
  words,
}: {
  row: SubstrateRecord
  name: string
  offers: ModelOffer[]
  operator: boolean
  words: OperatorWords
}) {
  if (offers.length === 0) {
    return (
      <p className="text-[12.5px] text-muted-foreground">
        {operator
          ? `${words.Name} serves no model on it.`
          : "It offers no model yet: no model record names it."}
      </p>
    )
  }
  const count = offers.length === 1 ? "1 model" : `${offers.length} models`
  return (
    <Collapsible className="group/offers flex flex-col">
      <CollapsibleTrigger className="flex w-fit cursor-pointer items-center gap-1 text-[12.5px] font-medium text-muted-foreground hover:text-foreground">
        <ChevronRightIcon className="size-3.5 transition-transform group-data-open/offers:rotate-90" />
        {operator
          ? `${count} on ${words.possessive} key`
          : `${count} it offers`}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul className="divide-y">
          {offers.map((offer) => (
            <Offer
              key={offer.model}
              row={row}
              name={name}
              offer={offer}
              operator={operator}
            />
          ))}
        </ul>
        {operator && (
          <p className="text-[12px] text-faint">
            {words.Name} sets what they cost.
          </p>
        )}
      </CollapsibleContent>
    </Collapsible>
  )
}

/** The key button's words and the form's mode, from where the key comes
 * from now. A source nobody can tell yet adds a key: what that says is true
 * whoever's key the row runs on. */
function keyAction(key: ModelKey): { label: string; mode: KeyFormMode } {
  if (key.source === "operator")
    return { label: "Use your own key", mode: "switch" }
  if (key.source === "own") return { label: "Replace key", mode: "replace" }
  return { label: "Add key", mode: "add" }
}

export function ModelCard({
  row,
  modelKey: key,
  offers,
  offersError,
  words,
  search,
  searchFailed,
  technical,
  focused,
}: {
  row: SubstrateRecord
  modelKey: ModelKey
  /** The models the row offers; undefined until they can be told. */
  offers?: ModelOffer[]
  /** Why the model records did not read. */
  offersError?: string
  words: OperatorWords
  /** "Search by meaning: Crane’s key", on the one card it runs through. */
  search?: string
  /** Why search by meaning through this card fails, in the server's words. */
  searchFailed?: string
  technical: boolean
  /** Addressed by `?model=`: scrolled to, and its key form opened where it
   * has no key. */
  focused?: boolean
}) {
  const client = useQueryClient()
  const name = modelName(row)
  const authType = providerAuthType(row)
  const billingMode = providerBillingMode(row)
  const isOAuth = authType === "oauth2"
  const isPlanCredits = billingMode === "plancredits"
  const isIsolated = billingMode === "subscription" || isPlanCredits
  const session = isOAuth ? providerOAuthSession(row) : undefined
  const accountLabel = providerAccountLabel(row)
  const creditCeilingCents =
    typeof row.properties.creditCeilingCents === "number"
      ? row.properties.creditCeilingCents
      : undefined
  const creditWindowDays =
    typeof row.properties.creditWindowDays === "number"
      ? row.properties.creditWindowDays
      : 30
  const allowExtraUsage = row.properties.allowExtraUsage === true
  const verifiedAt =
    typeof row.properties.verifiedAt === "string"
      ? row.properties.verifiedAt
      : undefined
  const verificationNote =
    typeof row.properties.verificationNote === "string"
      ? row.properties.verificationNote
      : undefined

  const [expanded, setExpanded] = useState(Boolean(focused))
  const [editing, setEditing] = useState(
    Boolean(focused) && key.state === "setup" && !isOAuth
  )
  const [disconnectOpen, setDisconnectOpen] = useState(false)
  const [awaitingOAuth, setAwaitingOAuth] = useState(false)
  const [verifyFeedback, setVerifyFeedback] =
    useState<LLMProviderVerify | null>(null)

  // A card an agent's link names opens its form once it is known to have no
  // key; a card still checking learns that after it mounts.
  const [checked, setChecked] = useState(key.state !== "checking")
  if (!checked && key.state !== "checking") {
    setChecked(true)
    if (focused && key.state === "setup" && !isOAuth) {
      setExpanded(true)
      setEditing(true)
    }
  }

  useEffect(() => {
    if (!awaitingOAuth) return
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return
      const msg = parseSubstrateOAuthMessage(event.data)
      if (!msg?.ok) return
      if (msg.record && msg.record !== `${LLM_PROVIDER_KIND}/${row.id}`) return
      setAwaitingOAuth(false)
      void invalidates(client, row.id)
      void client.invalidateQueries({ queryKey: ["records"] })
      toast.add({
        type: "success",
        title: `${name} connected`,
        description: "Available models are being refreshed.",
      })
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  }, [awaitingOAuth, client, name, row.id])

  const startOAuth = useMutation({
    mutationFn: async (tab: Window | null) => {
      try {
        const { authorizeURL } = await startLLMProviderOAuth(row.id)
        const parsed = new URL(authorizeURL)
        if (parsed.protocol !== "https:") {
          throw new Error(
            "The provider returned an address that is not HTTPS, so the console will not open it."
          )
        }
        if (tab) tab.location.href = authorizeURL
        return Boolean(tab)
      } catch (err) {
        tab?.close()
        throw err
      }
    },
    onSuccess: (opened) => {
      if (opened) {
        setAwaitingOAuth(true)
        toast.add({
          type: "success",
          title: "Finish signing in with ChatGPT",
          description:
            "Approve in the opened tab, then confirm the connection.",
        })
      } else {
        toast.add({
          type: "error",
          title: "Pop-up blocked",
          description: "Allow pop-ups for this site and try signing in again.",
        })
      }
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Couldn’t start ChatGPT sign-in",
        description: writeError(err),
      })
    },
  })

  const refreshModels = useMutation({
    mutationFn: () => discoverLLMProviderModels(row.id),
    onSuccess: async (res) => {
      await invalidates(client, row.id)
      await client.invalidateQueries({ queryKey: ["records"] })
      toast.add({
        type: "success",
        title: "Models refreshed",
        description:
          res.models.length === 1
            ? "1 model available."
            : `${res.models.length} models available.`,
      })
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Couldn’t refresh models",
        description: writeError(err),
      })
    },
  })

  const verify = useMutation({
    mutationFn: () => verifyLLMProvider(row.id, { syncModels: true }),
    onSuccess: async (res) => {
      setVerifyFeedback(res)
      await invalidates(client, row.id)
      await client.invalidateQueries({ queryKey: ["records"] })
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Verification failed",
        description: writeError(err),
      })
    },
  })

  const disconnect = useMutation({
    mutationFn: () => disconnectLLMProvider(row.id),
    onSuccess: async (res) => {
      setDisconnectOpen(false)
      await invalidates(client, row.id)
      toast.add({
        type: "success",
        title: `${name} disconnected`,
        description: res.warning || "Local tokens were cleared.",
      })
    },
  })

  const state = STATE[cardState(key, searchFailed)]
  const whose = modelWhoseKey(key, words, isIsolated ? row : undefined)
  const action = keyAction(key)
  const modelsSummary = offers
    ? offers.length === 1
      ? "1 model"
      : `${offers.length} models`
    : undefined
  const oauthActionLabel =
    session?.status === "connected" ||
    session?.status === "revoked" ||
    session?.status === "error"
      ? "Reconnect"
      : "Sign in with ChatGPT"

  return (
    <CardShell rowId={row.id} focused={focused}>
      <div className="group relative flex cursor-pointer items-start gap-3 px-4 py-3 transition-colors hover:bg-hover">
        <ProviderLogo info={providerInfo(row.id)} />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
            <h3 className="min-w-0 truncate font-semibold">
              <button
                type="button"
                aria-expanded={expanded}
                onClick={() => setExpanded((v) => !v)}
                className="text-left outline-none after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-ring/50 focus-visible:after:ring-inset"
              >
                {name}
              </button>
            </h3>
            {isIsolated && (
              <Pill tone="neutral">{billingModeLabel(billingMode)}</Pill>
            )}
            {modelsSummary && (
              <span className="text-[12px] text-faint">{modelsSummary}</span>
            )}
          </div>
          <p className="text-[13px] text-muted-foreground">
            Chat models for your agents.
          </p>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[12.5px]">
            {whose && <span>{whose}</span>}
            {isIsolated && accountLabel && (
              <span className="text-muted-foreground">{accountLabel}</span>
            )}
            {isOAuth && session?.planType && (
              <span className="text-muted-foreground">{session.planType}</span>
            )}
            {key.status && (
              <span className="text-muted-foreground">{key.status}</span>
            )}
            {key.message && (
              <span
                className={cn(
                  key.state === "attention"
                    ? "text-destructive"
                    : "text-warning"
                )}
              >
                {key.message}
              </span>
            )}
            {search && <span>{search}</span>}
            {searchFailed && searchFailed !== key.message && (
              <span className="text-destructive">{searchFailed}</span>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2 self-center">
          <Pill tone={state.tone}>{state.word}</Pill>
          <ChevronRightIcon
            aria-hidden
            className={cn(
              "size-4 text-faint transition-transform group-hover:text-muted-foreground",
              expanded && "rotate-90"
            )}
          />
        </div>
      </div>

      {expanded && (
        <div className="flex flex-col gap-3 border-t bg-muted/15 px-4 py-3 sm:pl-[3.75rem]">
          {isOAuth ? (
            <div className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <Button
                  variant={
                    session?.status === "connected" ? "outline" : "default"
                  }
                  size="sm"
                  disabled={startOAuth.isPending}
                  onClick={() => {
                    const tab = window.open("about:blank", "_blank")
                    startOAuth.mutate(tab)
                  }}
                >
                  {startOAuth.isPending && <Spinner className="size-3" />}
                  {awaitingOAuth ? "Waiting for sign-in…" : oauthActionLabel}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={
                    refreshModels.isPending || session?.status !== "connected"
                  }
                  onClick={() => refreshModels.mutate()}
                >
                  <RefreshCwIcon className="size-3.5" />
                  Refresh models
                </Button>
                {(session?.status === "connected" ||
                  session?.status === "revoked" ||
                  session?.status === "error") && (
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => setDisconnectOpen(true)}
                  >
                    <UnplugIcon className="size-3.5" />
                    Disconnect
                  </Button>
                )}
              </div>
              {session && (
                <dl className={OFFER_FACTS}>
                  {session.email && (
                    <>
                      <dt className="text-muted-foreground">Account</dt>
                      <dd className="min-w-0">{session.email}</dd>
                    </>
                  )}
                  {session.workspaceName && (
                    <>
                      <dt className="text-muted-foreground">Workspace</dt>
                      <dd className="min-w-0">{session.workspaceName}</dd>
                    </>
                  )}
                  {session.planType && (
                    <>
                      <dt className="text-muted-foreground">Plan</dt>
                      <dd className="min-w-0">{session.planType}</dd>
                    </>
                  )}
                  {session.lastRefreshedAt && (
                    <>
                      <dt className="text-muted-foreground">Last refreshed</dt>
                      <dd className="min-w-0">
                        {new Date(session.lastRefreshedAt).toLocaleString()}
                      </dd>
                    </>
                  )}
                  {session.discoveredModels?.length ? (
                    <>
                      <dt className="text-muted-foreground">
                        Discovered models
                      </dt>
                      <dd className="min-w-0">
                        {session.discoveredModels.length}
                      </dd>
                    </>
                  ) : null}
                </dl>
              )}
              <ConfirmDialog
                open={disconnectOpen}
                title={`Disconnect ${name}?`}
                consequence="This revokes the ChatGPT session (best effort) and removes the stored tokens. Existing threads on this account will stop instead of falling back to a paid API key."
                confirm="Disconnect"
                destructive
                pending={disconnect.isPending}
                error={
                  disconnect.error ? writeError(disconnect.error) : undefined
                }
                onConfirm={() => disconnect.mutate()}
                onClose={() => {
                  disconnect.reset()
                  setDisconnectOpen(false)
                }}
              />
            </div>
          ) : editing ? (
            <ModelKeyForm
              row={row}
              name={name}
              words={words}
              mode={action.mode}
              onDone={() => setEditing(false)}
            />
          ) : (
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant={key.source === "none" ? "default" : "outline"}
                size="sm"
                onClick={() => setEditing(true)}
              >
                <KeyRoundIcon /> {action.label}
              </Button>
              {isPlanCredits && (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={verify.isPending}
                  onClick={() => verify.mutate()}
                >
                  {verify.isPending ? (
                    <Spinner className="size-3" />
                  ) : (
                    <ShieldCheckIcon className="size-3.5" />
                  )}
                  Verify key &amp; credits
                </Button>
              )}
              {isPlanCredits && (
                <Button
                  variant="outline"
                  size="sm"
                  disabled={refreshModels.isPending}
                  onClick={() => refreshModels.mutate()}
                >
                  <RefreshCwIcon className="size-3.5" />
                  Refresh models
                </Button>
              )}
              {key.source === "own" && key.operatorOffers && !isIsolated && (
                <UseOperatorAgain row={row} name={name} words={words} />
              )}
            </div>
          )}
          {isPlanCredits && (
            <div className="flex flex-col gap-1.5 text-[12.5px]">
              <dl className={OFFER_FACTS}>
                {typeof row.properties.organization === "string" &&
                  row.properties.organization && (
                    <>
                      <dt className="text-muted-foreground">Organization</dt>
                      <dd className="min-w-0">{row.properties.organization}</dd>
                    </>
                  )}
                <dt className="text-muted-foreground">Local credit ceiling</dt>
                <dd className="min-w-0">
                  {creditCeilingCents !== undefined
                    ? `${USD}${(creditCeilingCents / 100).toFixed(2)} per ${creditWindowDays} days`
                    : "Not set"}
                </dd>
                {verifiedAt && (
                  <>
                    <dt className="text-muted-foreground">Last verified</dt>
                    <dd className="min-w-0">
                      {new Date(verifiedAt).toLocaleString()}
                      {verificationNote ? ` · ${verificationNote}` : ""}
                    </dd>
                  </>
                )}
              </dl>
              {(creditCeilingCents === undefined || allowExtraUsage) && (
                <p className="rounded-md bg-warn-soft px-2.5 py-1.5 text-[12px]">
                  Purchased balances or auto-reload in the provider console may
                  take over when plan credits run out. Set a local credit
                  ceiling and disable auto-reload for credits-only usage.
                </p>
              )}
              {verifyFeedback && (
                <div
                  className={
                    verifyFeedback.ok
                      ? "rounded-md border bg-background px-2.5 py-1.5 text-[12px]"
                      : "rounded-md border border-destructive/40 bg-destructive/10 px-2.5 py-1.5 text-[12px] text-destructive"
                  }
                >
                  <p className="font-medium">
                    {verifyFeedback.ok
                      ? `Verified${verifyFeedback.models?.length ? ` (${verifyFeedback.models.length} models)` : ""}`
                      : `Verification failed: ${verifyFeedback.error ?? "unknown error"}`}
                    {verifyFeedback.usedCreditCents !== undefined &&
                    verifyFeedback.creditCeilingCents !== undefined
                      ? ` · ${USD}${(verifyFeedback.usedCreditCents / 100).toFixed(2)} / ${USD}${(verifyFeedback.creditCeilingCents / 100).toFixed(2)} used`
                      : ""}
                  </p>
                  {verifyFeedback.warnings?.map((w, i) => (
                    <p key={i} className="mt-0.5 text-muted-foreground">
                      {w}
                    </p>
                  ))}
                </div>
              )}
            </div>
          )}
          {offersError ? (
            <p className="text-[12.5px] text-destructive">
              Couldn’t read the models it offers: {offersError}
            </p>
          ) : (
            offers && (
              <Offers
                row={row}
                name={name}
                offers={offers}
                operator={key.source === "operator"}
                words={words}
              />
            )
          )}
          {technical && (
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <IdText value={`${LLM_PROVIDER_KIND}/${row.id}`} />
              <RecordLink id={row.id} />
            </div>
          )}
        </div>
      )}
    </CardShell>
  )
}

/** A seeded row the person deleted: Add writes it back with the seed's
 * fields and no key. */
export function AddModelCard({
  id,
  words,
  operatorOffers,
  technical,
}: {
  /** The seeded row's id: `openai`, `anthropic`, `gemini`. */
  id: string
  words: OperatorWords
  /** The operator serves this row, so its key covers it once it is back. */
  operatorOffers: boolean
  technical: boolean
}) {
  const client = useQueryClient()
  const seed = LLM_PROVIDER_SEED[id]
  const add = useMutation({
    mutationFn: () =>
      putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", id, {
        properties: { ...seed },
      }),
    onSuccess: () => invalidates(client, id),
  })
  return (
    <CardShell rowId={id}>
      <div className="flex items-start gap-3 px-4 py-3">
        <Title rowId={id} name={modelName({ id, properties: seed ?? {} })} />
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <p className="text-[13px] text-muted-foreground">
            Chat models for your agents. This one was removed.{" "}
            {operatorOffers
              ? `Add it back and ${words.possessive} key covers it again.`
              : "Add it back, then add a key."}
          </p>
          {add.error && (
            <p role="alert" className="text-[12.5px] text-destructive">
              {writeError(add.error)}
            </p>
          )}
          {technical && <IdText value={`${LLM_PROVIDER_KIND}/${id}`} />}
        </div>
        <div className="flex shrink-0 items-center gap-2 self-center">
          <Button
            size="sm"
            variant="outline"
            disabled={add.isPending}
            onClick={() => add.mutate()}
          >
            {add.isPending && <Spinner className="size-3" />}
            Add
          </Button>
        </div>
      </div>
    </CardShell>
  )
}
