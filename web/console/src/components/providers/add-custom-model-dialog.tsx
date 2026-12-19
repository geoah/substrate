/** Add a custom `llm/provider` row from Providers → AI models: validates
 * the slug, wire protocol, and endpoint URL, writes the record with putRecord,
 * and clears any typed API key from memory immediately on submit. */

import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { writeError } from "@/components/property-sheet/use-record-patch"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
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
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { putRecord, recordWriteReaches } from "@/lib/api/records"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { LLM_PROVIDER_KIND } from "@/lib/operator-defaults"

type WireProtocol = "openai" | "openairesponses" | "anthropic" | "azure"
type BillingMode = "apikey" | "plancredits"
type LiveWireProtocol = "" | "geminilive" | "sonioxomnio" | "openairealtime"

const WIRE_OPTIONS: readonly { value: WireProtocol; label: string }[] = [
  { value: "openai", label: "OpenAI" },
  { value: "openairesponses", label: "Responses" },
  { value: "anthropic", label: "Anthropic" },
  { value: "azure", label: "Azure OpenAI" },
]

const BILLING_OPTIONS: readonly { value: BillingMode; label: string }[] = [
  { value: "apikey", label: "API key" },
  { value: "plancredits", label: "Plan credits" },
]

const LIVE_WIRE_OPTIONS: readonly {
  value: LiveWireProtocol
  label: string
}[] = [
  { value: "", label: "None" },
  { value: "sonioxomnio", label: "Soniox Omnio" },
  { value: "geminilive", label: "Gemini Live" },
  { value: "openairealtime", label: "OpenAI Realtime" },
]

const SLUG_RE = /^[a-z0-9][a-z0-9-]*$/

function suggestSlug(label: string): string {
  return label
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
}

function validHttpUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw)
    return parsed.protocol === "http:" || parsed.protocol === "https:"
  } catch {
    return false
  }
}

function validWsUrl(raw: string): boolean {
  try {
    const parsed = new URL(raw)
    return parsed.protocol === "ws:" || parsed.protocol === "wss:"
  } catch {
    return false
  }
}

export function AddCustomModelDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: (id: string) => void
}) {
  const client = useQueryClient()
  const [label, setLabel] = useState("")
  const [id, setId] = useState("")
  const [idEdited, setIdEdited] = useState(false)
  const [wire, setWire] = useState<WireProtocol>("openai")
  const [billingMode, setBillingMode] = useState<BillingMode>("apikey")
  const [organization, setOrganization] = useState("")
  const [creditCeiling, setCreditCeiling] = useState("")
  const [baseURL, setBaseURL] = useState("")
  const [liveWire, setLiveWire] = useState<LiveWireProtocol>("")
  const [liveBaseURL, setLiveBaseURL] = useState("")
  const [apiKey, setApiKey] = useState("")
  const [validationError, setValidationError] = useState<string | null>(null)

  const reset = () => {
    setLabel("")
    setId("")
    setIdEdited(false)
    setWire("openai")
    setBillingMode("apikey")
    setOrganization("")
    setCreditCeiling("")
    setBaseURL("")
    setLiveWire("")
    setLiveBaseURL("")
    setApiKey("")
    setValidationError(null)
  }

  const save = useSecretMutation<
    { id: string; properties: Record<string, unknown> },
    string
  >({
    mutationKey: ["custom-llm-provider"],
    mutationFn: async (input) => {
      await putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", input.id, {
        properties: input.properties,
      })
      return input.id
    },
    onSuccess: (savedId) => {
      void client.invalidateQueries({
        predicate: (q) =>
          recordWriteReaches(q.queryKey, LLM_PROVIDER_KIND, savedId) ||
          q.queryKey[0] === operatorDefaultsQueryOptions.queryKey[0],
      })
      reset()
      onOpenChange(false)
      onCreated(savedId)
    },
  })

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen) {
      reset()
      save.reset()
    }
    onOpenChange(nextOpen)
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    const cleanId = id.trim()
    const cleanLabel = label.trim()
    const cleanURL = baseURL.trim()
    const cleanKey = apiKey.trim()

    if (!cleanId) {
      setValidationError("Provider id is required.")
      return
    }
    if (!SLUG_RE.test(cleanId)) {
      setValidationError(
        "Use lowercase letters, numbers, and hyphens only (for example litellm or reflection)."
      )
      return
    }
    if ((wire === "openai" || wire === "azure") && !cleanURL) {
      setValidationError("Base URL is required for OpenAI and Azure OpenAI.")
      return
    }
    if (cleanURL && !validHttpUrl(cleanURL)) {
      setValidationError("Base URL must start with https:// or http://.")
      return
    }
    const cleanLiveURL = liveBaseURL.trim()
    if (cleanLiveURL && !validWsUrl(cleanLiveURL)) {
      setValidationError("Live WebSocket URL must start with wss:// or ws://.")
      return
    }

    setValidationError(null)
    setApiKey("")

    const properties: Record<string, unknown> = { wire }
    if (billingMode !== "apikey") properties.billingMode = billingMode
    if (organization.trim()) properties.organization = organization.trim()
    if (creditCeiling.trim() !== "") {
      const parsed = Number(creditCeiling.trim())
      if (!Number.isFinite(parsed) || parsed < 0) {
        setValidationError("Credit ceiling must be a non-negative amount.")
        return
      }
      properties.creditCeilingCents = Math.round(parsed * 100)
    }
    if (cleanLabel) properties.label = cleanLabel
    if (cleanURL) properties.baseURL = cleanURL
    if (liveWire) properties.liveWire = liveWire
    if (cleanLiveURL) properties.liveBaseURL = cleanLiveURL
    if (cleanKey) properties.apiKey = cleanKey

    save.mutate({ id: cleanId, properties })
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className="sm:max-w-md">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex flex-col gap-4"
        >
          <DialogHeader>
            <DialogTitle>Add custom provider</DialogTitle>
            <DialogDescription>
              Connect an OpenAI-compatible gateway, self-hosted router, or
              custom model endpoint.
            </DialogDescription>
          </DialogHeader>

          <Field>
            <FieldLabel htmlFor="custom-provider-label">
              Display name
            </FieldLabel>
            <Input
              id="custom-provider-label"
              value={label}
              placeholder="LiteLLM gateway"
              onChange={(e) => {
                const next = e.target.value
                setLabel(next)
                if (!idEdited) setId(suggestSlug(next))
              }}
            />
          </Field>

          <Field>
            <FieldLabel htmlFor="custom-provider-id">Provider id</FieldLabel>
            <Input
              id="custom-provider-id"
              value={id}
              placeholder="litellm"
              spellCheck={false}
              autoCapitalize="none"
              className="font-mono"
              onChange={(e) => {
                setIdEdited(true)
                setId(e.target.value)
              }}
            />
            <FieldDescription>
              Lowercase letters, numbers, and hyphens. Agents reference this id.
            </FieldDescription>
          </Field>

          <Field>
            <FieldLabel>Wire protocol</FieldLabel>
            <Segmented
              label="Wire protocol"
              value={wire}
              options={WIRE_OPTIONS}
              onChange={setWire}
            />
          </Field>

          <Field>
            <FieldLabel>Billing mode</FieldLabel>
            <Segmented
              label="Billing mode"
              value={billingMode}
              options={BILLING_OPTIONS}
              onChange={setBillingMode}
            />
          </Field>

          {billingMode === "plancredits" && (
            <div className="grid grid-cols-2 gap-3">
              <Field>
                <FieldLabel htmlFor="custom-provider-org">
                  Organization{" "}
                  <span className="font-normal text-faint">(optional)</span>
                </FieldLabel>
                <Input
                  id="custom-provider-org"
                  value={organization}
                  placeholder="Acme Team"
                  onChange={(e) => setOrganization(e.target.value)}
                />
              </Field>
              <Field>
                <FieldLabel htmlFor="custom-provider-ceiling">
                  Credit ceiling (USD){" "}
                  <span className="font-normal text-faint">(optional)</span>
                </FieldLabel>
                <Input
                  id="custom-provider-ceiling"
                  type="number"
                  min="0"
                  step="0.01"
                  value={creditCeiling}
                  placeholder="25.00"
                  onChange={(e) => setCreditCeiling(e.target.value)}
                />
              </Field>
            </div>
          )}

          <Field>
            <FieldLabel htmlFor="custom-provider-url">Base URL</FieldLabel>
            <Input
              id="custom-provider-url"
              type="url"
              value={baseURL}
              placeholder={
                wire === "anthropic"
                  ? "Optional for Anthropic’s default endpoint"
                  : wire === "openairesponses"
                    ? "Optional for OpenAI’s Responses endpoint"
                    : "https://litellm.example.com/v1"
              }
              spellCheck={false}
              autoCapitalize="none"
              onChange={(e) => setBaseURL(e.target.value)}
            />
          </Field>

          <Field>
            <FieldLabel>
              Live voice wire{" "}
              <span className="font-normal text-faint">(optional)</span>
            </FieldLabel>
            <Segmented
              label="Live voice wire"
              value={liveWire}
              options={LIVE_WIRE_OPTIONS}
              onChange={(next) => {
                setLiveWire(next)
                if (next === "sonioxomnio" && !liveBaseURL.trim()) {
                  setLiveBaseURL(
                    "wss://interactions-rt.soniox.com/v1/interactions-websocket"
                  )
                }
              }}
            />
          </Field>

          {liveWire !== "" && (
            <Field>
              <FieldLabel htmlFor="custom-provider-live-url">
                Live WebSocket URL{" "}
                <span className="font-normal text-faint">(optional)</span>
              </FieldLabel>
              <Input
                id="custom-provider-live-url"
                type="url"
                value={liveBaseURL}
                placeholder={
                  liveWire === "sonioxomnio"
                    ? "wss://interactions-rt.soniox.com/v1/interactions-websocket"
                    : "wss://..."
                }
                spellCheck={false}
                autoCapitalize="none"
                onChange={(e) => setLiveBaseURL(e.target.value)}
              />
            </Field>
          )}

          <Field>
            <FieldLabel htmlFor="custom-provider-key">
              API key <span className="font-normal text-faint">(optional)</span>
            </FieldLabel>
            <Input
              id="custom-provider-key"
              type="password"
              value={apiKey}
              autoComplete="off"
              spellCheck={false}
              placeholder="Add now or later from the provider card"
              className="font-mono"
              onChange={(e) => setApiKey(e.target.value)}
            />
          </Field>

          {(validationError || save.error) && (
            <p role="alert" className="text-[12.5px] text-destructive">
              {validationError ?? writeError(save.error)}
            </p>
          )}

          <DialogFooter>
            <Button
              type="button"
              variant="ghost"
              disabled={save.isPending}
              onClick={() => handleClose(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending && <Spinner className="size-3" />}
              Add provider
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
