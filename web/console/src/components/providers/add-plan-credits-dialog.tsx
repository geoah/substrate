/** Adds an `llm/provider` row that runs on the monthly API credits a Claude
 * plan includes: the key of the Console organization they go to, and the
 * ceiling that stops the row. */

import { useState } from "react"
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
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { verifyLLMProvider } from "@/lib/api/llm-providers"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { putRecord, recordWriteReaches } from "@/lib/api/records"
import type { LLMProviderVerify } from "@/lib/api/types"
import { LLM_PROVIDER_KIND } from "@/lib/operator-defaults"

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

export function AddPlanCreditsDialog({
  open,
  takenIds,
  onOpenChange,
  onAdded,
}: {
  open: boolean
  /** The rows there are: saving over one would replace its key. */
  takenIds: readonly string[]
  onOpenChange: (open: boolean) => void
  onAdded: (id: string) => void
}) {
  const client = useQueryClient()
  const [label, setLabel] = useState("Claude Personal")
  const [id, setId] = useState("claude-personal")
  const [idEdited, setIdEdited] = useState(false)
  const [organization, setOrganization] = useState("")
  const [apiKey, setApiKey] = useState("")
  const [ceilingDollars, setCeilingDollars] = useState("")
  const [windowDays, setWindowDays] = useState("30")
  const [allowPurchased, setAllowPurchased] = useState(false)
  const [validationError, setValidationError] = useState<string | null>(null)
  const [verifyResult, setVerifyResult] = useState<LLMProviderVerify | null>(
    null
  )

  const add = useSecretMutation<
    {
      id: string
      properties: Record<string, unknown>
    },
    { verified: LLMProviderVerify }
  >({
    mutationKey: ["add-plan-credits"],
    mutationFn: async ({ id: rowId, properties }) => {
      await putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", rowId, {
        properties,
      })
      try {
        return {
          verified: await verifyLLMProvider(rowId, { syncModels: true }),
        }
      } finally {
        // The row is saved whatever the check answers.
        void invalidateProvider(client, rowId)
      }
    },
    onSuccess: ({ verified }) => {
      setVerifyResult(verified)
      if (verified.ok) {
        toast.add({
          type: "success",
          title: "Claude credits added",
          description: verified.models?.length
            ? `Verified and discovered ${verified.models.length} models.`
            : "Verified organization API key.",
        })
      }
    },
  })

  const pending = add.isPending
  const error = validationError ?? (add.error ? writeError(add.error) : null)

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen) {
      add.reset()
      setLabel("Claude Personal")
      setId("claude-personal")
      setIdEdited(false)
      setOrganization("")
      setApiKey("")
      setCeilingDollars("")
      setWindowDays("30")
      setAllowPurchased(false)
      setValidationError(null)
      setVerifyResult(null)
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
    if (takenIds.includes(cleanId)) {
      setValidationError(
        `You already have a provider with the id ${cleanId}. Choose another id, or change that provider on its card.`
      )
      return
    }
    if (!cleanLabel) {
      setValidationError("Display name is required.")
      return
    }
    const cleanKey = apiKey.trim()
    if (!cleanKey) {
      setValidationError("Anthropic Console organization API key is required.")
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
    if (ceilingCents === undefined && !allowPurchased) {
      setValidationError(
        "Set a credit ceiling, or accept that purchased credit may be charged."
      )
      return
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
      billingMode: "plancredits",
      apiKey: cleanKey,
      creditWindowDays: days,
    }
    if (organization.trim()) properties.organization = organization.trim()
    if (ceilingCents !== undefined) properties.creditCeilingCents = ceilingCents
    else properties.allowExtraUsage = true
    add.mutate({ id: cleanId, properties })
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
            <DialogTitle>Add Claude credits</DialogTitle>
            <DialogDescription>
              Run agents on the monthly API credits a Claude plan includes. At
              the ceiling the work stops: no other key is charged in its place.
            </DialogDescription>
          </DialogHeader>

          {/* The row is saved once there is an answer, so the fields would
              edit nothing. */}
          {!verifyResult && (
            <>
              <Field>
                <FieldLabel htmlFor="plan-credits-label">
                  Display name
                </FieldLabel>
                <Input
                  id="plan-credits-label"
                  value={label}
                  placeholder="Claude Team Credits"
                  onChange={(e) => {
                    const next = e.target.value
                    setLabel(next)
                    if (!idEdited) setId(suggestSlug(next))
                  }}
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="plan-credits-id">Provider id</FieldLabel>
                <Input
                  id="plan-credits-id"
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
                  Create separate rows for personal and work accounts (for
                  example <span className="font-mono">claude-personal</span> and{" "}
                  <span className="font-mono">claude-work</span>).
                </FieldDescription>
              </Field>

              <div className="border-warn/40 rounded-md border bg-warn-soft px-3 py-2.5 text-[12.5px]">
                Anthropic does not let other products sign in with a Claude
                subscription. Use an API key of the Console organization your
                plan&rsquo;s credits go to.
              </div>

              <Field>
                <FieldLabel htmlFor="plan-credits-org">
                  Organization{" "}
                  <span className="font-normal text-faint">(optional)</span>
                </FieldLabel>
                <Input
                  id="plan-credits-org"
                  value={organization}
                  placeholder="Acme Team"
                  onChange={(e) => setOrganization(e.target.value)}
                />
              </Field>

              <Field>
                <FieldLabel htmlFor="plan-credits-key">
                  Console organization API key
                </FieldLabel>
                <Input
                  id="plan-credits-key"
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
                  <FieldLabel htmlFor="plan-credits-ceiling">
                    Credit ceiling (USD)
                  </FieldLabel>
                  <Input
                    id="plan-credits-ceiling"
                    type="number"
                    min="0"
                    step="0.01"
                    value={ceilingDollars}
                    placeholder="25.00"
                    onChange={(e) => setCeilingDollars(e.target.value)}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="plan-credits-window">
                    Rolling window (days)
                  </FieldLabel>
                  <Input
                    id="plan-credits-window"
                    type="number"
                    min="1"
                    max="365"
                    step="1"
                    value={windowDays}
                    onChange={(e) => setWindowDays(e.target.value)}
                  />
                </Field>
              </div>

              <FieldDescription>
                Set it to the credits your plan includes. Anthropic publishes no
                balance, so Substrate counts what calls cost at the
                model&rsquo;s prices and stops at the ceiling.
              </FieldDescription>

              <label className="flex items-start gap-2 text-[12.5px] text-muted-foreground">
                <input
                  type="checkbox"
                  checked={allowPurchased}
                  onChange={(e) => setAllowPurchased(e.target.checked)}
                  className="mt-0.5"
                />
                <span>
                  Run without a ceiling. Once the plan&rsquo;s credits are
                  spent, Anthropic charges credit the organization bought.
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
              {!verifyResult.ok && (
                <p className="mt-1 text-foreground">
                  The provider is saved. Change its key on its card, then verify
                  it again.
                </p>
              )}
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
                  onAdded(doneId)
                }}
              >
                Open provider
              </Button>
            ) : (
              <Button type="submit" disabled={pending}>
                {pending && <Spinner className="size-3" />}
                Save and verify
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
