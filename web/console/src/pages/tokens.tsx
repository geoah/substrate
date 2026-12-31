/** Tokens, which are also the sessions: Settings' "Signed in" rows, the apps
 * the owner approved and, for developers, the full-access token table with
 * the mint form.
 *
 * A session IS a token record: signing in mints one, and there is no session
 * table beside it. So this one list is every way into the repository (this
 * browser, a script, a phone, an app), and signing one out deletes the record,
 * the same write `substratectl` performs. The token whose id matches
 * getTokenId() is THIS browser; signing it out signs this browser out.
 *
 * A token with `scopes` or a client id is an app's (decisions 0194, 0204):
 * it reaches only what the owner approved, or everything where the owner
 * approved full access, and it is listed under Apps, never beside the
 * owner's own full-access tokens. An AI assistant's token (scopes exactly
 * `["mcp"]`, decision 0230) is listed on the AI assistants page alone.
 *
 * A minted secret is shown ONCE. Nothing can show it again, which is why the
 * panel that carries it stays until it is dismissed. */

import { Fragment, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ChevronDownIcon, CopyIcon, XIcon } from "lucide-react"

import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { AppMintedNote } from "@/components/settings-page/app-minted-note"
import {
  SettingRow,
  SettingsSection,
} from "@/components/settings-page/setting-row"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog, SignOutDialog } from "@/components/ui/confirm-dialog"
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { localScriptLabel } from "@/lib/app-publisher"
import { bundleParams } from "@/lib/providers"
import {
  Table,
  TableBody,
  TableCell,
  TableFrame,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { toast } from "@/components/ui/toast"
import {
  logout,
  mintToken,
  revokeToken,
  tokensQueryOptions,
} from "@/lib/api/auth"
import { activeScheduledQueryOptions } from "@/lib/api/scheduled"
import { getTokenId } from "@/lib/api/session"
import { ApiError, type MintedToken, type TokenInfo } from "@/lib/api/types"
import { appHolding, endingWith } from "@/lib/app-minted"
import { FULL_ACCESS_SENTENCE, scopeWords } from "@/lib/app-scopes"
import { isAssistantToken } from "@/lib/assistants"
import { relativeTime, shortDateTime } from "@/lib/format"
import { heldToTokens } from "@/lib/scheduled"
import { lastUsedWords } from "@/lib/token-use"

const TOKENS_KEY = tokensQueryOptions.queryKey

function useTokens() {
  return useQuery(tokensQueryOptions)
}

/** An app's token: it carries the scopes the owner approved, or names the
 * app it was approved for where the owner approved full access. An AI
 * assistant's token is one too, so neither Signed in nor the developer
 * table lists it. */
function isAppToken(t: TokenInfo): boolean {
  return t.scopes !== undefined || t.clientId !== undefined
}

/** The host of an app's client id URL, the one fact about the app its URL
 * proves; the label where the token names no client id. */
function appHost(t: TokenInfo): string {
  if (!t.clientId) return t.label
  try {
    return new URL(t.clientId).host || t.clientId
  } catch {
    return t.clientId
  }
}

/** The name an Apps row is headed by: the app's own name (the one its
 * verified publisher gives it, else the one it claimed), so four apps one
 * publisher ships do not all read as its host; the host where it gave none.
 * The host and the client id stay on the row as labelled facts. */
// eslint-disable-next-line react-refresh/only-export-components -- pure words, exported for their test
export function appName(t: TokenInfo): string {
  const label = t.appLocal && localScriptLabel(t.clientId)
  if (label) return `Local script “${label}”`
  return t.clientName || appHost(t)
}

/** Who publishes an app, as its approval proved it (decision 0209): an
 * authority whose DNS record and document list the app, the same vouched
 * for by a file this server reads (`SUBSTRATE_INSECURE_AUTHORITY_DOCS`,
 * which the decision leaves to whoever runs the server), a program on the
 * owner's own device, or nobody, when the client id is all the approval
 * knew. */
// eslint-disable-next-line react-refresh/only-export-components -- pure words, exported for their test
export function appPublisher(t: TokenInfo): { who: string; how: string } {
  if (t.appAuthority && t.appAuthorityFromFile) {
    return {
      who: t.appAuthority,
      how: "Vouched for by a file this server reads in place of its DNS record, so whoever set up the server stands behind it.",
    }
  }
  if (t.appAuthority) {
    return {
      who: t.appAuthority,
      how: "Verified: its DNS record and authority document list this app.",
    }
  }
  if (t.appLocal) {
    return {
      who: "A program on your own device",
      how: "Its access went to a loopback address, so no publisher could be checked.",
    }
  }
  return {
    who: "Not verified",
    how: "Nothing proved who publishes it: its client id is all it gave.",
  }
}

/** The actor an app's writes carry, derived from what its approval proved
 * (decision 0209): `app:<authority>`, `app:local`, else `app:<host>` of its
 * client id. */
// eslint-disable-next-line react-refresh/only-export-components -- pure words, exported for their test
export function appActor(t: TokenInfo): string {
  if (t.appAuthority) return `app:${t.appAuthority}`
  if (t.appLocal) return "app:local"
  return `app:${appHost(t)}`
}

/** A token as a person knows it: this browser, the command line, a browser,
 * or the label it was minted with. */
// eslint-disable-next-line react-refresh/only-export-components -- pure words, exported for their test
export function tokenWords(
  t: TokenInfo,
  current: boolean,
  now = Date.now()
): { title: string; description: string } {
  const since = `Signed in ${relativeTime(t.createdAt, now)}`
  const expires = t.expiresAt
    ? ` · stops working ${relativeTime(t.expiresAt, now)}`
    : ""
  if (current) {
    return { title: "This browser", description: `${since}${expires}` }
  }
  if (t.label.startsWith("substratectl")) {
    const host = t.label.split("@")[1]
    return {
      title: "Command line",
      description: `substratectl${host ? ` on ${host}` : ""} · ${since.toLowerCase()}${expires}`,
    }
  }
  if (t.label === "console") {
    return { title: "Another browser", description: `${since}${expires}` }
  }
  return { title: t.label, description: `${since}${expires}` }
}

/** A token as a sentence names it: "command line", "another browser", or
 * the label it was minted with, as written. */
function signedInAs(t: TokenInfo): string {
  const title = tokenWords(t, false).title
  return title === t.label ? title : title.toLowerCase()
}

/** What ends beside a token, for the question that ends it: the tokens made
 * with it, where an app made it (decision 0344). */
function alsoEnds(count: number): string {
  if (count === 0) return ""
  return count === 1
    ? " A token made with it stops working too."
    : ` The ${count} tokens made with it stop working too.`
}

/** What was scheduled through an app and fails once its access ends. The
 * question does not wait for the count: until it is read whole, or where it
 * cannot be, the sentence says what happens without one. */
function alsoFails(scheduled: number | undefined): string {
  if (scheduled === undefined) return " Anything scheduled through it fails."
  if (scheduled === 0) return ""
  return scheduled === 1
    ? " One thing scheduled through it fails."
    : ` ${scheduled} things scheduled through it fail.`
}

/** The app a token ends with, for its row: the name of the one that made it,
 * nothing for the app's own token or a sign-in. */
function endsWithApp(tokens: TokenInfo[], t: TokenInfo): string | undefined {
  if (!t.mintedUnder) return undefined
  const app = appHolding(tokens, t.mintedUnder)
  return app ? `Ends with ${appName(app)}` : "Ends with the app that made it"
}

/** Signing a token out, confirmed first: it cannot be undone, and signing
 * out THIS browser ends the session the console is running on. */
function useSignOut() {
  const queryClient = useQueryClient()
  const tokens = useTokens()
  const currentId = getTokenId()
  const [pending, setPending] = useState<TokenInfo | null>(null)
  const revoke = useMutation({
    mutationFn: (t: TokenInfo) => revokeToken(t.id),
    onSuccess: (_res, t) => {
      setPending(null)
      toast.add({
        type: "success",
        title: isAppToken(t)
          ? `Revoked ${appName(t)}’s access.`
          : `Signed out ${signedInAs(t)}.`,
      })
      void queryClient.invalidateQueries({ queryKey: TOKENS_KEY })
    },
    onError: (error, t) => {
      toast.add({
        type: "error",
        title: isAppToken(t)
          ? "Revoking didn’t work"
          : "Signing out didn’t work",
        description: error.message,
      })
    },
  })
  const ending = endingWith(tokens.data ?? [], pending?.id ?? "")
  const holds = pending !== null && isAppToken(pending)
  const scheduled = useQuery({
    ...activeScheduledQueryOptions(),
    enabled: holds,
  })
  const also = pending
    ? alsoEnds(ending.size - 1) +
      (holds
        ? alsoFails(
            scheduled.data && !scheduled.data.cursor
              ? heldToTokens(scheduled.data.records, ending)
              : undefined
          )
        : "")
    : ""
  const dialog =
    pending &&
    (pending.id === currentId ? (
      <SignOutDialog
        also={also}
        onConfirm={() => void logout()}
        onClose={() => setPending(null)}
      />
    ) : isAppToken(pending) ? (
      <ConfirmDialog
        title={`Revoke ${appName(pending)}’s access?`}
        consequence={`${pending.appLocal ? `You are revoking token ${pending.id}. ` : ""}The app stops reaching your repository straight away. To use it again, approve it again.${also}`}
        confirm="Revoke"
        destructive
        pending={revoke.isPending}
        onConfirm={() => revoke.mutate(pending)}
        onClose={() => setPending(null)}
      />
    ) : (
      <ConfirmDialog
        title={`Sign out ${signedInAs(pending)}?`}
        consequence={`It stops working straight away and has to sign in again.${also}`}
        confirm="Sign out"
        destructive
        pending={revoke.isPending}
        onConfirm={() => revoke.mutate(pending)}
        onClose={() => setPending(null)}
      />
    ))
  return { ask: setPending, busy: revoke.isPending, dialog, currentId }
}

function TokensError({
  error,
  retry,
  title = "Your sign-ins didn’t load",
}: {
  error: Error
  retry: () => void
  title?: string
}) {
  return (
    <SettingRow
      title={title}
      description={
        error instanceof ApiError ? error.message : "Something went wrong."
      }
      control={
        <Button variant="outline" size="sm" onClick={retry}>
          Try again
        </Button>
      }
    />
  )
}

const DEFAULT_VISIBLE_SESSIONS = 5

function sessionSubtitle(t: TokenInfo): string | undefined {
  if (!t.label.startsWith("substratectl")) return undefined
  const host = t.label.split("@")[1]
  return host ? `substratectl on ${host}` : "substratectl"
}

/** Settings' "Signed in" view: current session on top, followed by a compact
 * table of every other browser and command-line session (folded past 5 rows). */
export function SignedInRows() {
  const tokens = useTokens()
  const { ask, busy, dialog, currentId } = useSignOut()
  const [showAll, setShowAll] = useState(false)
  if (tokens.isPending) {
    return (
      <div className="mt-6 flex flex-col gap-3">
        <Skeleton className="h-14 w-full rounded-surface" />
        <Skeleton className="h-32 w-full rounded-surface" />
      </div>
    )
  }
  if (tokens.isError) {
    return (
      <SettingsSection title="Sessions">
        <TokensError error={tokens.error} retry={() => void tokens.refetch()} />
      </SettingsSection>
    )
  }
  const rows = tokens.data
    .filter((t) => !isAppToken(t))
    .sort(
      (a, b) =>
        Number(b.id === currentId) - Number(a.id === currentId) ||
        b.createdAt.localeCompare(a.createdAt)
    )
  const currentToken = rows.find((t) => t.id === currentId)
  const otherRows = rows.filter((t) => t.id !== currentId)
  const visibleOther = showAll
    ? otherRows
    : otherRows.slice(0, DEFAULT_VISIBLE_SESSIONS)
  const currentWords = currentToken ? tokenWords(currentToken, true) : undefined

  return (
    <>
      {currentToken && currentWords && (
        <SettingsSection title="Current session">
          <SettingRow
            title={currentWords.title}
            description={
              <span title={currentToken.createdAt}>
                {currentWords.description}
              </span>
            }
            control={
              <>
                <Pill tone="ok" dot={false}>
                  You are here
                </Pill>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={busy}
                  aria-label="Sign out this browser"
                  onClick={() => ask(currentToken)}
                >
                  Sign out…
                </Button>
              </>
            }
          />
        </SettingsSection>
      )}
      {otherRows.length > 0 && (
        <section aria-labelledby="other-sign-ins" className="mt-8 first:mt-6">
          <SectionHead
            id="other-sign-ins"
            title="Other sign-ins"
            hint={String(otherRows.length)}
            className="mt-0"
          />
          <TableFrame>
            <Table aria-label="Other sign-ins">
              <TableHeader>
                <TableRow>
                  <TableHead>Session</TableHead>
                  <TableHead>Last used</TableHead>
                  <TableHead className="hidden sm:table-cell">
                    Signed in
                  </TableHead>
                  <TableHead className="hidden md:table-cell">
                    Expires
                  </TableHead>
                  <TableHead className="text-right">
                    <span className="sr-only">Actions</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {visibleOther.map((t) => {
                  const words = tokenWords(t, false)
                  const detail =
                    sessionSubtitle(t) ?? endsWithApp(tokens.data, t)
                  const used = lastUsedWords(t)
                  return (
                    <TableRow key={t.id}>
                      <TableCell>
                        <div className="font-medium">{words.title}</div>
                        {detail && (
                          <div className="text-[12px] text-faint">{detail}</div>
                        )}
                      </TableCell>
                      <TableCell
                        className="whitespace-normal text-muted-foreground tabular-nums sm:whitespace-nowrap"
                        title={used.title}
                      >
                        {used.text}
                      </TableCell>
                      <TableCell
                        className="hidden text-muted-foreground tabular-nums sm:table-cell"
                        title={t.createdAt}
                      >
                        {relativeTime(t.createdAt)}
                      </TableCell>
                      <TableCell
                        className="hidden text-muted-foreground tabular-nums md:table-cell"
                        title={
                          t.expiresAt ? shortDateTime(t.expiresAt) : undefined
                        }
                      >
                        {t.expiresAt ? relativeTime(t.expiresAt) : "Never"}
                      </TableCell>
                      <TableCell className="text-right">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy}
                          aria-label={`Sign out ${t.label}`}
                          onClick={() => ask(t)}
                        >
                          Sign out…
                        </Button>
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </TableFrame>
          {otherRows.length > DEFAULT_VISIBLE_SESSIONS && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="mt-2 -ml-2 text-muted-foreground hover:text-foreground"
              onClick={() => setShowAll((v) => !v)}
            >
              {showAll ? "Show fewer" : `Show all ${otherRows.length} sessions`}
            </Button>
          )}
        </section>
      )}
      {dialog}
    </>
  )
}

/** A calendar day the browser can turn into an instant. The wire wants RFC
 * 3339; a person writing an expiry means a day, so the console takes the day
 * and ends it at the last second, UTC: the reading that never expires a token
 * early. */
function isCalendarDay(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const parsed = new Date(`${value}T00:00:00Z`)
  return (
    !Number.isNaN(parsed.getTime()) &&
    parsed.toISOString().slice(0, 10) === value
  )
}

async function copy(secret: string) {
  try {
    await navigator.clipboard?.writeText(secret)
    toast.add({ type: "success", title: "Secret copied." })
  } catch {
    toast.add({
      type: "error",
      title: "Copying failed. Select the secret and copy it.",
    })
  }
}

function MintedPanel({
  minted,
  onDismiss,
}: {
  minted: MintedToken
  onDismiss: () => void
}) {
  return (
    <Callout tone="accent" className="flex flex-col gap-2 p-3 text-sm">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className="font-medium">
            “{minted.token.label}” is live. Copy the secret now.
          </p>
          <p className="text-[12.5px] text-muted-foreground">
            This is the only time the secret is shown. If you lose it, mint
            another token.
          </p>
        </div>
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label="Dismiss"
          onClick={onDismiss}
        >
          <XIcon />
        </Button>
      </div>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 truncate rounded-md bg-background px-2.5 py-1.5 font-mono text-xs">
          {minted.secret}
        </code>
        <Button
          variant="outline"
          size="sm"
          onClick={() => void copy(minted.secret)}
        >
          <CopyIcon />
          Copy
        </Button>
      </div>
    </Callout>
  )
}

function MintForm({ onMinted }: { onMinted: (m: MintedToken) => void }) {
  const queryClient = useQueryClient()
  const [label, setLabel] = useState("")
  const [expiresAt, setExpiresAt] = useState("")

  const expiryInvalid = expiresAt !== "" && !isCalendarDay(expiresAt)
  const canMint = label.trim().length > 0 && !expiryInvalid

  const mint = useMutation({
    mutationFn: () => {
      const expiry = expiresAt
        ? new Date(`${expiresAt}T23:59:59Z`).toISOString()
        : undefined
      return mintToken(label.trim(), expiry)
    },
    onSuccess: (result) => {
      onMinted(result)
      setLabel("")
      setExpiresAt("")
      void queryClient.invalidateQueries({ queryKey: TOKENS_KEY })
    },
    onError: (error) => {
      toast.add({
        type: "error",
        title: "Minting didn’t work",
        description: error.message,
      })
    },
  })

  return (
    <form
      aria-label="Mint a token"
      className="flex flex-wrap items-start gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (canMint) mint.mutate()
      }}
    >
      <Field className="flex-1 basis-48">
        <FieldLabel htmlFor="label">Label</FieldLabel>
        <Input
          id="label"
          placeholder="laptop cli"
          value={label}
          onChange={(e) => setLabel(e.target.value)}
        />
      </Field>
      <Field
        className="flex-1 basis-44"
        data-invalid={expiryInvalid || undefined}
      >
        <FieldLabel htmlFor="expires">Expires</FieldLabel>
        <Input
          id="expires"
          placeholder="2027-01-31"
          aria-invalid={expiryInvalid}
          value={expiresAt}
          onChange={(e) => setExpiresAt(e.target.value)}
        />
        {expiryInvalid ? (
          <FieldError errors={[{ message: "Write the day as YYYY-MM-DD." }]} />
        ) : (
          <FieldDescription>
            Optional. Without one it lasts until revoked.
          </FieldDescription>
        )}
      </Field>
      <Button
        type="submit"
        className="mt-6"
        disabled={!canMint || mint.isPending}
      >
        {mint.isPending && <Spinner />}
        Mint
      </Button>
    </form>
  )
}

/** Settings' Apps table: every app token but an AI assistant's, newest
 * first, showing concise columns with expandable row details for publisher,
 * client id, writes-as actor, packages, and permissions. */
export function AppTokenRows() {
  const tokens = useTokens()
  const { ask, busy, dialog } = useSignOut()
  const [expandedIds, setExpandedIds] = useState<ReadonlySet<string>>(
    () => new Set()
  )
  const toggleExpanded = (id: string) =>
    setExpandedIds((prev) => {
      const next = new Set(prev)
      if (!next.delete(id)) next.add(id)
      return next
    })
  if (tokens.isPending) {
    return <Skeleton className="mt-6 h-32 w-full rounded-surface" />
  }
  if (tokens.isError) {
    return (
      <SettingsSection title="Approved apps">
        <TokensError
          error={tokens.error}
          retry={() => void tokens.refetch()}
          title="Your apps didn’t load"
        />
      </SettingsSection>
    )
  }
  const apps = tokens.data
    .filter((t) => isAppToken(t) && !isAssistantToken(t))
    .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
  if (apps.length === 0) {
    return (
      <div className="mt-6 overflow-hidden rounded-surface border border-border">
        <SettingRow
          title="No apps"
          description="An app you approve is listed here, with what it can reach and until when."
        />
      </div>
    )
  }
  return (
    <div className="mt-6">
      <TableFrame>
        <Table aria-label="Approved apps">
          <TableHeader>
            <TableRow>
              <TableHead>App</TableHead>
              <TableHead className="hidden lg:table-cell">Publisher</TableHead>
              <TableHead className="hidden sm:table-cell">Access</TableHead>
              <TableHead className="hidden sm:table-cell">Last used</TableHead>
              <TableHead className="hidden lg:table-cell">Expires</TableHead>
              <TableHead className="text-right">
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {apps.map((t) => {
              const name = appName(t)
              const host = appHost(t)
              const publisher = appPublisher(t)
              const isExpanded = expandedIds.has(t.id)
              const used = lastUsedWords(t)
              const accessSummary =
                t.scopes === undefined
                  ? "Full access"
                  : `${t.scopes.length} ${t.scopes.length === 1 ? "permission" : "permissions"}`
              return (
                <Fragment key={t.id}>
                  <TableRow>
                    <TableCell>
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{name}</span>
                        {t.retired && (
                          <Pill tone="bad" dot={false}>
                            Stopped working
                          </Pill>
                        )}
                      </div>
                      {t.appLocal && (
                        <div className="font-mono text-[12px] [overflow-wrap:anywhere] whitespace-normal text-muted-foreground">
                          Token {t.id}
                        </div>
                      )}
                      {t.clientId && host !== name && (
                        <div className="text-[12px] text-faint">{host}</div>
                      )}
                    </TableCell>
                    <TableCell
                      className="hidden text-muted-foreground lg:table-cell"
                      title={publisher.how}
                    >
                      {publisher.who}
                    </TableCell>
                    <TableCell className="hidden text-muted-foreground sm:table-cell">
                      {accessSummary}
                    </TableCell>
                    <TableCell
                      className="hidden text-muted-foreground tabular-nums sm:table-cell"
                      title={used.title}
                    >
                      {used.text}
                    </TableCell>
                    <TableCell
                      className="hidden text-muted-foreground tabular-nums lg:table-cell"
                      title={
                        t.expiresAt ? shortDateTime(t.expiresAt) : undefined
                      }
                    >
                      {t.expiresAt ? relativeTime(t.expiresAt) : "Never"}
                    </TableCell>
                    <TableCell className="text-right">
                      <div className="inline-flex items-center justify-end gap-1.5">
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          aria-expanded={isExpanded}
                          aria-label={`Details for ${name}`}
                          onClick={() => toggleExpanded(t.id)}
                          className="gap-1 text-muted-foreground hover:text-foreground"
                        >
                          <span>Details</span>
                          <ChevronDownIcon
                            aria-hidden
                            className={`size-3.5 transition-transform ${isExpanded ? "rotate-180" : ""}`}
                          />
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={busy}
                          aria-label={
                            t.appLocal
                              ? `Revoke ${name}, token ${t.id}`
                              : `Revoke ${name}`
                          }
                          onClick={() => ask(t)}
                        >
                          Revoke…
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                  {isExpanded && (
                    <TableRow className="bg-panel/40 hover:bg-panel/40">
                      <TableCell
                        colSpan={6}
                        className="px-4 py-3.5 whitespace-normal"
                      >
                        <div className="flex flex-col gap-3">
                          {t.retired && (
                            <p
                              role="status"
                              className="text-[12.5px] text-destructive"
                            >
                              Stopped working: its access was approved under a
                              rule this server no longer honours. Revoke it, and
                              approve the app again if you still use it.
                            </p>
                          )}
                          <dl
                            aria-label={`What ${name} can do`}
                            className="grid grid-cols-[7rem_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-[12.5px]"
                          >
                            {t.clientName && (
                              <>
                                <dt className="text-faint">Name</dt>
                                <dd className="flex flex-col">
                                  <span className="[overflow-wrap:anywhere]">
                                    {t.clientName}
                                  </span>
                                  <span className="text-muted-foreground">
                                    {t.appAuthority
                                      ? "The name its verified publisher gives it."
                                      : "The name the app gave itself when you approved it."}
                                  </span>
                                </dd>
                              </>
                            )}
                            {t.clientId && (
                              <>
                                <dt className="text-faint">Runs at</dt>
                                <dd className="[overflow-wrap:anywhere]">
                                  {host}
                                </dd>
                                <dt className="text-faint">Client id</dt>
                                <dd className="font-mono [overflow-wrap:anywhere]">
                                  {t.clientId}
                                </dd>
                              </>
                            )}
                            <dt className="text-faint">Publisher</dt>
                            <dd className="flex flex-col">
                              <span className="[overflow-wrap:anywhere]">
                                {publisher.who}
                              </span>
                              <span className="text-muted-foreground">
                                {publisher.how}
                              </span>
                            </dd>
                            <dt className="text-faint">Writes as</dt>
                            <dd className="flex flex-col">
                              <span className="font-mono [overflow-wrap:anywhere]">
                                {appActor(t)}
                              </span>
                              <Link
                                to="/actors/$actorId"
                                params={{ actorId: appActor(t) }}
                                className="text-muted-foreground underline underline-offset-2"
                              >
                                See what it changed
                              </Link>
                            </dd>
                            {(t.appSoftwareVersion || t.appCheckedAt) && (
                              <>
                                <dt className="text-faint">Build</dt>
                                <dd className="flex flex-col">
                                  <span className="font-mono [overflow-wrap:anywhere]">
                                    {t.appSoftwareVersion ?? "not reported"}
                                  </span>
                                  {t.appCheckedAt && (
                                    <span
                                      className="text-muted-foreground"
                                      title={shortDateTime(t.appCheckedAt)}
                                    >
                                      last checked in{" "}
                                      {relativeTime(t.appCheckedAt)}
                                    </span>
                                  )}
                                </dd>
                              </>
                            )}
                            {t.appPackages &&
                              Object.keys(t.appPackages).length > 0 && (
                                <>
                                  <dt className="text-faint">Packages</dt>
                                  <dd>
                                    <ul
                                      aria-label={`Packages ${name} needs`}
                                      className="flex flex-col gap-0.5"
                                    >
                                      {Object.entries(t.appPackages)
                                        .sort(([a], [b]) => a.localeCompare(b))
                                        .map(([pkg, floor]) => (
                                          <li
                                            key={pkg}
                                            className="flex flex-col"
                                          >
                                            <Link
                                              to="/data/$authority/$pkg"
                                              params={bundleParams(pkg)}
                                              className="font-mono [overflow-wrap:anywhere] underline-offset-2 hover:underline"
                                            >
                                              {pkg}
                                            </Link>
                                            <span className="text-muted-foreground">
                                              version {floor} or later
                                            </span>
                                          </li>
                                        ))}
                                    </ul>
                                  </dd>
                                </>
                              )}
                            {t.appAddons && t.appAddons.length > 0 && (
                              <>
                                <dt className="text-faint">Waiting add-ons</dt>
                                <dd>
                                  <ul className="flex flex-col gap-0.5">
                                    {t.appAddons.map((a) => (
                                      <li
                                        key={a.package}
                                        className="flex flex-col"
                                      >
                                        <span className="font-mono [overflow-wrap:anywhere]">
                                          {a.package}
                                        </span>
                                        <span className="text-muted-foreground">
                                          version {a.version} or later; waits
                                          for{" "}
                                          <span className="font-mono">
                                            {a.addonFor}
                                          </span>{" "}
                                          to be installed
                                        </span>
                                      </li>
                                    ))}
                                  </ul>
                                </dd>
                              </>
                            )}
                            <dt className="text-faint">
                              {t.retired ? "Was approved for" : "Access"}
                            </dt>
                            <dd>
                              {t.scopes === undefined && (
                                <p>{FULL_ACCESS_SENTENCE}.</p>
                              )}
                              <ul className="flex flex-col gap-0.5">
                                {(t.scopes ?? []).map((scope) => {
                                  const words = scopeWords(scope)
                                  return (
                                    <li key={scope} className="flex flex-col">
                                      {words.action && (
                                        <span>{words.action}</span>
                                      )}
                                      <span className="font-mono [overflow-wrap:anywhere] text-muted-foreground">
                                        {words.pattern}
                                      </span>
                                    </li>
                                  )
                                })}
                              </ul>
                            </dd>
                            <dt className="text-faint">Last used</dt>
                            <dd title={used.title}>{used.text}</dd>
                            <dt className="text-faint">Approved</dt>
                            <dd title={shortDateTime(t.createdAt)}>
                              {relativeTime(t.createdAt)}
                            </dd>
                            <dt className="text-faint">Expires</dt>
                            <dd
                              title={
                                t.expiresAt
                                  ? shortDateTime(t.expiresAt)
                                  : undefined
                              }
                            >
                              {t.expiresAt
                                ? relativeTime(t.expiresAt)
                                : "never"}
                            </dd>
                          </dl>
                        </div>
                      </TableCell>
                    </TableRow>
                  )}
                </Fragment>
              )
            })}
          </TableBody>
        </Table>
      </TableFrame>
      {dialog}
    </div>
  )
}

/** Developer: every full-access token record, raw, and the form that mints
 * one for a script or a device. App tokens are listed under Apps. */
export function ApiTokens() {
  const [minted, setMinted] = useState<MintedToken | null>(null)
  const tokens = useTokens()
  const { ask, busy, dialog, currentId } = useSignOut()
  const rows = (tokens.data ?? []).filter((t) => !isAppToken(t))
  return (
    <div className="flex flex-col gap-4">
      {minted && (
        <MintedPanel minted={minted} onDismiss={() => setMinted(null)} />
      )}
      <AppMintedNote />
      <MintForm onMinted={setMinted} />
      {tokens.isPending ? (
        <Skeleton className="h-20 w-full" />
      ) : tokens.isError ? (
        <p className="text-muted-foreground">
          The tokens didn’t load: {tokens.error.message}
        </p>
      ) : (
        <TableFrame>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Label</TableHead>
                <TableHead>Id</TableHead>
                <TableHead>Created</TableHead>
                <TableHead>Last used</TableHead>
                <TableHead>Expires</TableHead>
                <TableHead className="text-right">Revoke</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((t) => (
                <TableRow key={t.id}>
                  <TableCell>
                    <span className="font-medium">{t.label}</span>
                    {t.id === currentId && (
                      <span className="ml-2 rounded-full bg-hover px-1.5 py-px text-xs text-muted-foreground">
                        this session
                      </span>
                    )}
                    {t.mintedUnder && (
                      <div className="text-xs text-muted-foreground">
                        {endsWithApp(tokens.data, t)}
                      </div>
                    )}
                  </TableCell>
                  <TableCell className="min-w-24 font-mono text-xs [overflow-wrap:anywhere] whitespace-normal text-muted-foreground">
                    {t.id}
                  </TableCell>
                  <TableCell
                    className="text-muted-foreground"
                    title={t.createdAt}
                  >
                    {relativeTime(t.createdAt)}
                  </TableCell>
                  <TableCell
                    className="text-muted-foreground"
                    title={lastUsedWords(t).title}
                  >
                    {lastUsedWords(t).text}
                  </TableCell>
                  <TableCell
                    className="text-muted-foreground"
                    title={t.expiresAt ? shortDateTime(t.expiresAt) : undefined}
                  >
                    {t.expiresAt ? relativeTime(t.expiresAt) : "never"}
                  </TableCell>
                  <TableCell className="text-right">
                    <Button
                      variant="destructive"
                      size="sm"
                      disabled={busy}
                      onClick={() => ask(t)}
                    >
                      {t.id === currentId ? "Revoke (signs out)" : "Revoke"}
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableFrame>
      )}
      {dialog}
    </div>
  )
}
