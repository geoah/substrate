/** The secret fields of an MCP connection's form, shared by the page that
 * sets one up and the page that edits one. */

import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  NEW_HEADER,
  type ConnectionSecrets,
  type HeaderDraft,
} from "@/hooks/use-connection-secrets"
import { connectionSecretNames, heldValue } from "@/lib/secrets"

const KEPT = "The one saved with this connection"

export function BearerField({
  form,
  label,
}: {
  form: ConnectionSecrets
  /** The connection's name now, for the name a new secret gets. */
  label: string
}) {
  return (
    <SecretPicker
      id="mcp-bearer"
      label="Bearer token"
      saved={form.saved}
      choice={form.bearer}
      onChange={form.setBearer}
      proposed={connectionSecretNames(label).bearer}
      kept={form.record?.properties.authToken ? KEPT : undefined}
      held={heldValue(form.record, "authToken")}
      placeholder={form.record ? "Paste a new token" : "Paste API token"}
      required={!form.record}
    />
  )
}

export function ClientSecretField({
  form,
  label,
}: {
  form: ConnectionSecrets
  label: string
}) {
  return (
    <SecretPicker
      id="mcp-client-secret"
      label="Client secret"
      saved={form.saved}
      choice={form.clientSecret}
      onChange={form.setClientSecret}
      proposed={connectionSecretNames(label).clientSecret}
      kept={form.record?.properties.oauthClientSecret ? KEPT : undefined}
      held={heldValue(form.record, "oauthClientSecret")}
      placeholder={form.record ? "Paste a new secret" : "Optional"}
    />
  )
}

export function HeaderFields({
  form,
  label,
  headers,
}: {
  form: ConnectionSecrets
  label: string
  /** The secret headers the template or the connection names. */
  headers: { name: string; label: string; description?: string }[]
}) {
  const change = (index: number, part: Partial<HeaderDraft>) =>
    form.setCustom((held) =>
      held.map((header, i) => (i === index ? { ...header, ...part } : header))
    )
  return (
    <div className="space-y-4">
      {headers.map((header) => {
        // Only a header that is no saved secret can have one here.
        const held = heldValue(form.record, "authSecretHeaders", header.name)
        return (
          <SecretPicker
            key={header.name}
            id={`mcp-header-${header.name}`}
            label={header.label}
            saved={form.saved}
            choice={form.header(header.name)}
            onChange={(choice) => form.setHeader(header.name, choice)}
            proposed={connectionSecretNames(label).header(header.name)}
            kept={held && KEPT}
            held={held}
            placeholder={
              form.record
                ? "Paste a new value"
                : header.description || header.name
            }
          />
        )
      })}
      {form.custom.map((header, index) => (
        <div key={index} className="flex flex-wrap items-start gap-2">
          <div className="min-w-0 flex-1 basis-40">
            <Input
              aria-label={`Header name ${index + 1}`}
              value={header.name}
              onChange={(e) => change(index, { name: e.target.value })}
              placeholder="Header name"
            />
          </div>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="sm:order-last"
            onClick={() =>
              form.setCustom((held) => held.filter((_, i) => i !== index))
            }
          >
            Remove
          </Button>
          <div className="min-w-0 flex-1 basis-full sm:basis-60">
            {header.secret ? (
              <SecretPicker
                id={`mcp-header-new-${index}`}
                label={`Header value ${index + 1}`}
                hideLabel
                saved={form.saved}
                choice={header.secret}
                onChange={(secret) => change(index, { secret })}
                proposed={connectionSecretNames(label).header(header.name)}
                placeholder="Value"
              />
            ) : (
              <Input
                aria-label={`Header value ${index + 1}`}
                value={header.text}
                onChange={(e) => change(index, { text: e.target.value })}
                placeholder="Value"
              />
            )}
          </div>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => form.setCustom((held) => [...held, NEW_HEADER])}
      >
        Add secret header
      </Button>
    </div>
  )
}
