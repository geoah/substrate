/** Add a custom `llm/provider` row from Providers → AI models: validates
 * the slug, wire protocol, and endpoint URL, writes the record with putRecord,
 * and clears any typed API key from memory immediately on submit. */

import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { writeError } from "@/components/property-sheet/use-record-patch"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { secretProperties, useSavedSecrets } from "@/hooks/use-saved-secrets"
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
import { NOTHING_TYPED, type SecretChoice } from "@/lib/secret-choice"

type WireProtocol = "openai" | "anthropic" | "azure"
type LiveWireProtocol =
  "" | "geminilive" | "sonioxomnio" | "openailive" | "openairealtime"

const WIRE_OPTIONS: readonly { value: WireProtocol; label: string }[] = [
  { value: "openai", label: "OpenAI" },
  { value: "anthropic", label: "Anthropic" },
  { value: "azure", label: "Azure OpenAI" },
]

const LIVE_WIRE_OPTIONS: readonly {
  value: LiveWireProtocol
  label: string
}[] = [
  { value: "", label: "None" },
  { value: "sonioxomnio", label: "Soniox Omnio" },
  { value: "geminilive", label: "Gemini Live" },
  { value: "openailive", label: "OpenAI Live" },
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
  const [baseURL, setBaseURL] = useState("")
  const [liveWire, setLiveWire] = useState<LiveWireProtocol>("")
  const [liveBaseURL, setLiveBaseURL] = useState("")
  const [apiKey, setApiKey] = useState<SecretChoice>(NOTHING_TYPED)
  const saved = useSavedSecrets()
  const [validationError, setValidationError] = useState<string | null>(null)

  const reset = () => {
    setLabel("")
    setId("")
    setIdEdited(false)
    setWire("openai")
    setBaseURL("")
    setLiveWire("")
    setLiveBaseURL("")
    setApiKey(NOTHING_TYPED)
    setValidationError(null)
  }

  const keyName = `${label.trim() || id.trim() || "Provider"} API key`

  const save = useSecretMutation<
    { id: string; properties: Record<string, unknown>; key: SecretChoice },
    string
  >({
    mutationKey: ["custom-llm-provider"],
    mutationFn: async (input) => {
      const key = await saved.settle(input.key, keyName, setApiKey)
      await putRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "provider", input.id, {
        properties: { ...input.properties, ...secretProperties("apiKey", key) },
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

    const properties: Record<string, unknown> = { wire }
    if (cleanLabel) properties.label = cleanLabel
    if (cleanURL) properties.baseURL = cleanURL
    if (liveWire) properties.liveWire = liveWire
    if (cleanLiveURL) properties.liveBaseURL = cleanLiveURL

    save.mutate({ id: cleanId, properties, key: apiKey })
  }

  return (
    <Dialog open={open} onOpenChange={handleClose}>
      <DialogContent className="sm:max-w-md">
        <form
          onSubmit={handleSubmit}
          noValidate
          className="flex min-w-0 flex-col gap-4"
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
            <FieldLabel htmlFor="custom-provider-url">Base URL</FieldLabel>
            <Input
              id="custom-provider-url"
              type="url"
              value={baseURL}
              placeholder={
                wire === "anthropic"
                  ? "Optional for Anthropic’s default endpoint"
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

          <SecretPicker
            id="custom-provider-key"
            label="API key (optional)"
            saved={saved}
            choice={apiKey}
            onChange={setApiKey}
            proposed={keyName}
            placeholder="Add now or later from the provider card"
          />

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
