/** Guided dialog to connect a personal or work ChatGPT subscription (Sign in
 * with ChatGPT OAuth 2.0 + PKCE) or a Claude plan-credit Console organization
 * API key with a local rolling credit ceiling. */

import { useEffect, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { writeError } from "@/components/property-sheet/use-record-patch"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Segmented } from "@/components/ui/segmented"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { parseSubstrateOAuthMessage } from "@/lib/api/bundles"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import {
  startLLMProviderOAuth,
  verifyLLMProvider,
} from "@/lib/api/llm-providers"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { putRecord, recordWriteReaches } from "@/lib/api/records"
import type { LLMProviderVerify } from "@/lib/api/types"
import { LLM_PROVIDER_KIND } from "@/lib/operator-defaults"

type SubscriptionPath = "chatgpt" | "claude-credits"

const PATH_OPTIONS: readonly { value: SubscriptionPath; label: string }[] = [
  { value: "chatgpt", label: "ChatGPT subscription" },
  { value: "claude-credits", label: "Claude plan credits" },
]

const SLUG_RE = /^[a-z0-9][a-z0-9-]*$/

function suggestSlug(label: string): string {
  return label
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
}

function invalidateProvider(
  client: ReturnType<typeof useQueryClient>,
  id: string
) {
  return client.invalidateQueries({
    predicate: (q) =>
      recordWriteReaches(q.queryKey, LLM_PROVIDER_KIND, id) ||
      q.queryKey[0] === operatorDefaultsQueryOptions.queryKey[0] ||
      q.queryKey[0] === "records",
  })
}

export function ConnectSubscriptionDialog({
  open,
  onOpenChange,
  onConnected,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConnected: (id: string) => void
}) {
  const client = useQueryClient()
  const [path, setPath] = useState<SubscriptionPath>("chatgpt")
  const [label, setLabel] = useState("ChatGPT Personal")
  const [id, setId] = useState("chatgpt-personal")
  const [idEdited, setIdEdited] = useState(false)
  const [organization, setOrganization] = useState("")
  const [apiKey, setApiKey] = useState("")
  const [ceilingDollars, setCeilingDollars] = useState("")
  const [windowDays, setWindowDays] = useState("30")
  const [ackAutoReload, setAckAutoReload] = useState(false)
  const [validationError, setValidationError] = useState<string | null>(null)
  const [awaitingOAuthId, setAwaitingOAuthId] = useState<string | null>(null)
  const [verifyResult, setVerifyResult] = useState<LLMProviderVerify | null>(
    null
  )

  const resetForPath = (next: SubscriptionPath) => {
    setPath(next)
    setIdEdited(false)
    setOrganization("")
    setApiKey("")
    setCeilingDollars("")
    setWindowDays("30")
    setAckAutoReload(false)
    setValidationError(null)
    setVerifyResult(null)
    if (next === "chatgpt") {
      setLabel("ChatGPT Personal")
      setId("chatgpt-personal")
    } else {
      setLabel("Claude Personal")
      setId("claude-personal")
    }
  }

  useEffect(() => {
    if (!awaitingOAuthId) return
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return
      const msg = parseSubstrateOAuthMessage(event.data)
      if (!msg?.ok) return
      const expected = `${LLM_PROVIDER_KIND}/${awaitingOAuthId}`
      if (msg.record && msg.record !== expected) return
      const doneId = awaitingOAuthId
      setAwaitingOAuthId(null)
      void invalidateProvider(client, doneId)
      toast.add({
        type: "success",
        title: "ChatGPT subscription connected",
        description: "Available models are being discovered.",
      })
      onOpenChange(false)
      onConnected(doneId)
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  }, [awaitingOAuthId, client, onConnected, onOpenChange])

  const connectChatGPT = useSecretMutation<
    { id: string; label: string; tab: Window | null },
    { id: string; opened: boolean }
  >({
    mutationKey: ["connect-chatgpt-subscription"],
    mutationFn: async ({ id: rowId, label: rowLabel, tab }) => {
      try {
        await putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", rowId, {
          properties: {
            label: rowLabel,
            wire: "openairesponses",
            authType: "oauth2",
            billingMode: "subscription",
          },
        })
        const { authorizeURL } = await startLLMProviderOAuth(rowId)
        const parsed = new URL(authorizeURL)
        if (parsed.protocol !== "https:") {
          throw new Error(
            "The provider returned an address that is not HTTPS, so the console will not open it."
          )
        }
        if (tab) tab.location.href = authorizeURL
        return { id: rowId, opened: Boolean(tab) }
      } catch (err) {
        tab?.close()
        throw err
      }
    },
    onSuccess: ({ id: rowId, opened }) => {
      void invalidateProvider(client, rowId)
      if (opened) {
        setAwaitingOAuthId(rowId)
        toast.add({
          type: "success",
          title: "Finish signing in with ChatGPT",
          description:
            "Approve in the opened tab, then confirm the connection to finish.",
        })
      } else {
        setValidationError(
          "Your browser blocked the sign-in tab. Allow pop-ups and click Sign in with ChatGPT on the provider card."
        )
      }
    },
  })

  const connectClaudeCredits = useSecretMutation<
    {
      id: string
      properties: Record<string, unknown>
    },
    { id: string; verified: LLMProviderVerify }
  >({
    mutationKey: ["connect-claude-plancredits"],
    mutationFn: async ({ id: rowId, properties }) => {
      await putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", rowId, {
        properties,
      })
      const verified = await verifyLLMProvider(rowId, { syncModels: true })
      return { id: rowId, verified }
    },
    onSuccess: ({ id: rowId, verified }) => {
      void invalidateProvider(client, rowId)
      setVerifyResult(verified)
      if (verified.ok) {
        toast.add({
          type: "success",
          title: "Claude plan credits connected",
          description: verified.models?.length
            ? `Verified and discovered ${verified.models.length} models.`
            : "Verified organization API key.",
        })
      }
    },
  })

  const pending = connectChatGPT.isPending || connectClaudeCredits.isPending
  const error =
    validationError ??
    (connectChatGPT.error ? writeError(connectChatGPT.error) : null) ??
    (connectClaudeCredits.error ? writeError(connectClaudeCredits.error) : null)

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen) {
      connectChatGPT.reset()
      connectClaudeCredits.reset()
      setValidationError(null)
      setVerifyResult(null)
      setApiKey("")
    }
    onOpenChange(nextOpen)
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const cleanId = id.trim()
    const cleanLabel = label.trim()
    if (!cleanId || !SLUG_RE.test(cleanId)) {
      setValidationError(
        "Use lowercase letters, numbers, and hyphens only for the provider id."
      )
      return
    }
    if (!cleanLabel) {
      setValidationError("Display name is required.")
      return
    }
    if (path === "chatgpt") {
      setValidationError(null)
      // Open synchronously from the click so popup blockers allow the flow.
      const tab = window.open("about:blank", "_blank")
      connectChatGPT.mutate({ id: cleanId, label: cleanLabel, tab })
      return
    }
    const cleanKey = apiKey.trim()
    if (!cleanKey) {
      setValidationError("Anthropic Console organization API key is required.")
      return
    }
    if (!ackAutoReload) {
      setValidationError(
        "Confirm that you reviewed auto-reload and purchased balances in Anthropic Console."
      )
      return
    }
    let ceilingCents: number | undefined
    if (ceilingDollars.trim() !== "") {
      const parsed = Number(ceilingDollars.trim())
      if (!Number.isFinite(parsed) || parsed < 0) {
        setValidationError(
          "Credit ceiling must be a non-negative dollar amount."
        )
        return
      }
      ceilingCents = Math.round(parsed * 100)
    }
    const days = Number(windowDays.trim() || "30")
    if (!Number.isInteger(days) || days < 1 || days > 365) {
      setValidationError("Window days must be a whole number from 1 to 365.")
      return
    }

    setValidationError(null)
    setApiKey("")
    const properties: Record<string, unknown> = {
      label: cleanLabel,
      wire: "anthropic",
      authType: "apikey",
      billingMode: "plancredits",
      apiKey: cleanKey,
      creditWindowDays: days,
      allowExtraUsage: false,
    }
    if (organization.trim()) properties.organization = organization.trim()
    if (ceilingCents !== undefined) properties.creditCeilingCents = ceilingCents
    connectClaudeCredits.mutate({ id: cleanId, properties })
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className="sm:max-w-lg">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>Connect subscription</DialogTitle>
            <DialogDescription>
              Connect a personal or work ChatGPT plan directly, or attach a
              separate Claude Console organization key for plan credits. Plan
              rows never fall back to pay-as-you-go API keys.
            </DialogDescription>
          </DialogHeader>

          <Field>
            <FieldLabel>Provider</FieldLabel>
            <Segmented
              label="Subscription provider"
              value={path}
              options={PATH_OPTIONS}
              onChange={resetForPath}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="sub-provider-label">Display name</FieldLabel>
            <Input
              id="sub-provider-label"
              value={label}
              placeholder={
                path === "chatgpt" ? "ChatGPT Work" : "Claude Team Credits"
              }
              onChange={(e) => {
                const next = e.target.value
                setLabel(next)
                if (!idEdited) setId(suggestSlug(next))
              }}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="sub-provider-id">Provider id</FieldLabel>
            <Input
              id="sub-provider-id"
              value={id}
              spellCheck={false}
              autoCapitalize="none"
              className="font-mono"
              onChange={(e) => {
                setIdEdited(true)
                setId(e.target.value)
              }}
            />
            <FieldDescription>
              Create separate rows for personal and work accounts (for example{" "}
              <span className="font-mono">chatgpt-personal</span> and{" "}
              <span className="font-mono">chatgpt-work</span>).
            </FieldDescription>
          </Field>

          {path === "chatgpt" ? (
            <div className="rounded-md border bg-muted/30 px-3 py-2.5 text-[12.5px] text-muted-foreground">
              Uses official Sign in with ChatGPT (OAuth 2.0 + PKCE) with{" "}
              <span className="font-mono">chatgpt.tokens.use.direct</span>.
              Requests stream directly to{" "}
              <span className="font-mono">api.openai.com/v1/responses</span>{" "}
              with <span className="font-mono">store: false</span>.
            </div>
          ) : (
            <>
              <div className="border-warn/40 rounded-md border bg-warn-soft px-3 py-2.5 text-[12.5px]">
                Anthropic restricts third-party use of Claude subscription OAuth
                tokens. Use a dedicated Console organization API key funded by
                your plan credits instead.
              </div>

              <Field>
                <FieldLabel htmlFor="sub-provider-org">
                  Organization{" "}
                  <span className="font-normal text-faint">(optional)</span>
                </FieldLabel>
                <Input
                  id="sub-provider-org"
                  value={organization}
                  placeholder="Acme Team"
                  onChange={(e) => setOrganization(e.target.value)}
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="sub-provider-key">
                  Console organization API key
                </FieldLabel>
                <Input
                  id="sub-provider-key"
                  type="password"
                  value={apiKey}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="sk-ant-..."
                  className="font-mono"
                  onChange={(e) => setApiKey(e.target.value)}
                />
              </Field>

              <div className="grid grid-cols-2 gap-3">
                <Field>
                  <FieldLabel htmlFor="sub-credit-ceiling">
                    Credit ceiling (USD){" "}
                    <span className="font-normal text-faint">(optional)</span>
                  </FieldLabel>
                  <Input
                    id="sub-credit-ceiling"
                    type="number"
                    min="0"
                    step="0.01"
                    value={ceilingDollars}
                    placeholder="25.00"
                    onChange={(e) => setCeilingDollars(e.target.value)}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="sub-credit-window">
                    Rolling window (days)
                  </FieldLabel>
                  <Input
                    id="sub-credit-window"
                    type="number"
                    min="1"
                    max="365"
                    step="1"
                    value={windowDays}
                    onChange={(e) => setWindowDays(e.target.value)}
                  />
                </Field>
              </div>

              <label className="flex items-start gap-2 text-[12.5px] text-muted-foreground">
                <input
                  type="checkbox"
                  checked={ackAutoReload}
                  onChange={(e) => setAckAutoReload(e.target.checked)}
                  className="mt-0.5"
                />
                <span>
                  I understand that purchased balances or auto-reload in
                  Anthropic Console can take over when plan credits run out.
                  Disable auto-reload there for credits-only usage.
                </span>
              </label>
            </>
          )}

          {verifyResult && (
            <div
              className={
                verifyResult.ok
                  ? "rounded-md border bg-muted/30 px-3 py-2 text-[12.5px]"
                  : "rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-[12.5px] text-destructive"
              }
            >
              <p className="font-medium">
                {verifyResult.ok
                  ? `Verified${verifyResult.models?.length ? ` (${verifyResult.models.length} models synced)` : ""}`
                  : `Verification failed: ${verifyResult.error ?? "unknown error"}`}
              </p>
              {verifyResult.warnings?.map((w, i) => (
                <p key={i} className="mt-1 text-muted-foreground">
                  {w}
                </p>
              ))}
            </div>
          )}

          {error && (
            <p role="alert" className="text-[12.5px] text-destructive">
              {error}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="ghost"
              disabled={pending}
              onClick={() => handleClose(false)}
            >
              {verifyResult ? "Close" : "Cancel"}
            </Button>
            {verifyResult ? (
              <Button
                type="button"
                onClick={() => {
                  const doneId = verifyResult.id
                  handleClose(false)
                  onConnected(doneId)
                }}
              >
                Open provider
              </Button>
            ) : (
              <Button type="submit" disabled={pending}>
                {pending && <Spinner className="size-3" />}
                {path === "chatgpt"
                  ? awaitingOAuthId
                    ? "Waiting for sign-in…"
                    : "Sign in with ChatGPT"
                  : "Save and verify credits"}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
