/** Adds an `llm/provider` row that runs on a person's ChatGPT subscription and
 * starts its sign-in. */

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
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { parseSubstrateOAuthMessage } from "@/lib/api/bundles"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { startLLMProviderOAuth } from "@/lib/api/llm-providers"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import { putRecord, recordWriteReaches } from "@/lib/api/records"
import {
  CHATGPT_SIGN_IN_NEEDS,
  LLM_PROVIDER_KIND,
  chatGPTSignInWorksHere,
} from "@/lib/operator-defaults"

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

export function ConnectChatGPTDialog({
  open,
  takenIds,
  onOpenChange,
  onConnected,
}: {
  open: boolean
  /** The rows there are: saving over one would replace what pays for it. */
  takenIds: readonly string[]
  onOpenChange: (open: boolean) => void
  onConnected: (id: string) => void
}) {
  const client = useQueryClient()
  const canSignIn = chatGPTSignInWorksHere()
  const [label, setLabel] = useState("ChatGPT Personal")
  const [id, setId] = useState("chatgpt-personal")
  const [idEdited, setIdEdited] = useState(false)
  const [validationError, setValidationError] = useState<string | null>(null)
  const [awaitingOAuthId, setAwaitingOAuthId] = useState<string | null>(null)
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

  const pending = connectChatGPT.isPending
  const error =
    validationError ??
    (connectChatGPT.error ? writeError(connectChatGPT.error) : null)

  const handleClose = (nextOpen: boolean) => {
    if (!nextOpen) {
      connectChatGPT.reset()
      setLabel("ChatGPT Personal")
      setId("chatgpt-personal")
      setIdEdited(false)
      setValidationError(null)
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
    // The row this dialog wrote itself may be signed in to again.
    if (takenIds.includes(cleanId) && cleanId !== awaitingOAuthId) {
      setValidationError(
        `You already have a provider with the id ${cleanId}. Choose another id, or sign in on that provider's card.`
      )
      return
    }
    if (!cleanLabel) {
      setValidationError("Display name is required.")
      return
    }
    setValidationError(null)
    // Open synchronously from the click so popup blockers allow the flow.
    const tab = window.open("about:blank", "_blank")
    connectChatGPT.mutate({ id: cleanId, label: cleanLabel, tab })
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
            <DialogTitle>Connect ChatGPT</DialogTitle>
            <DialogDescription>
              Run agents on your ChatGPT plan. When the plan runs out, the work
              stops: no API key is charged in its place.
            </DialogDescription>
          </DialogHeader>

          <Field>
            <FieldLabel htmlFor="sub-provider-label">Display name</FieldLabel>
            <Input
              id="sub-provider-label"
              value={label}
              placeholder="ChatGPT Work"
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

          <div className="rounded-md border bg-muted/30 px-3 py-2.5 text-[12.5px] text-muted-foreground">
            {canSignIn
              ? "The subscription serves only you. Work other people start or join in this repository is refused on it."
              : CHATGPT_SIGN_IN_NEEDS}
          </div>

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
              Cancel
            </Button>
            <Button type="submit" disabled={pending || !canSignIn}>
              {pending && <Spinner className="size-3" />}
              {awaitingOAuthId
                ? "Waiting for sign-in…"
                : "Sign in with ChatGPT"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
