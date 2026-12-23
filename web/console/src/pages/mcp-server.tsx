import { useEffect, useMemo, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import {
  ChevronRightIcon,
  ExternalLinkIcon,
  PauseIcon,
  PlayIcon,
  RefreshCwIcon,
  SearchXIcon,
  ShieldAlertIcon,
  Trash2Icon,
} from "lucide-react"

import { AlertsPanel } from "@/components/alerts/alerts-panel"
import { IdText } from "@/components/identity/id-text"
import { PageHeader } from "@/components/identity/page-header"
import { DocPage } from "@/components/identity/page-layout"
import { Pill } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { ConnectionAccess } from "@/components/providers/connection-access"
import { OAuthReturnNote } from "@/components/providers/oauth-return-note"
import {
  ProviderLogo,
  RowList,
  StandingPill,
} from "@/components/providers/provider-marks"
import { SectionFilter } from "@/components/providers/section-filter"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@/components/ui/empty"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Segmented } from "@/components/ui/segmented"
import { Skeleton } from "@/components/ui/skeleton"
import { Textarea } from "@/components/ui/textarea"
import { toast } from "@/components/ui/toast"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import { parseSubstrateOAuthMessage } from "@/lib/api/bundles"
import {
  deleteMCPServer,
  mcpPresetsQueryOptions,
  refreshMCPServer,
  startMCPOAuth,
} from "@/lib/api/mcp"
import {
  createRecord,
  patchRecord,
  recordPath,
  recordQueryOptions,
} from "@/lib/api/records"
import type { MCPPreset, SubstrateRecord } from "@/lib/api/types"
import {
  CORE_AUTHORITY,
  LLM_PACKAGE_NAME,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import {
  evaluateMCPToolAllowed,
  matchesSectionFilter,
  mcpBrandInfo,
  mcpServerDetails,
  mcpServerStanding,
} from "@/lib/mcp-providers"
import { mcpServerNewRoute, mcpServerRoute } from "@/router"

function splitPatterns(raw: string): string[] {
  return raw
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean)
}

function joinPatterns(items: readonly string[] | undefined): string {
  return items && items.length > 0 ? items.join(", ") : ""
}

const TRANSPORT_OPTIONS = [
  { value: "streamablehttp", label: "Streamable HTTP" },
  { value: "sse", label: "SSE" },
] as const

const AUTH_OPTIONS = [
  { value: "oauth2", label: "OAuth 2.1" },
  { value: "bearer", label: "Bearer token" },
  { value: "headers", label: "Headers" },
  { value: "none", label: "None" },
] as const

const POLICY_MODE_OPTIONS = [
  { value: "readonly", label: "Read-only" },
  { value: "readwrite", label: "Read & write" },
] as const

function SandboxPolicyNote() {
  return (
    <p className="max-w-prose text-[13px] text-muted-foreground">
      Read-only lets agents inspect the sandbox. Choose{" "}
      <strong>Read &amp; write</strong> to run code. Each script requires your
      approval unless you allow it in Auto. Publishing or discarding changes
      always requires approval.
    </p>
  )
}

function DeveloperToggle({
  open,
  toggle,
}: {
  open: boolean
  toggle: () => void
}) {
  return (
    <button
      type="button"
      aria-expanded={open}
      onClick={toggle}
      className="inline-flex min-h-8 cursor-pointer items-center gap-1 text-[13px] font-medium text-muted-foreground hover:text-foreground"
    >
      <ChevronRightIcon className={open ? "size-4 rotate-90" : "size-4"} />
      Developer details
    </button>
  )
}

function buildMCPPayload({
  label,
  preset,
  url,
  transport,
  toolPrefix,
  authType,
  oauthScopesRaw,
  oauthClientId,
  oauthClientSecret,
  oauthAuthorizeURL,
  oauthTokenURL,
  bearerToken,
  secretHeaderNames,
  secretHeaderValues,
  customHeaders,
  mode,
  trustReadOnlyHint,
  allowedRaw,
  deniedRaw,
  timeoutSeconds,
  isCreate,
}: {
  label: string
  preset: string
  url: string
  transport: string
  toolPrefix: string
  authType: string
  oauthScopesRaw: string
  oauthClientId: string
  oauthClientSecret: string
  oauthAuthorizeURL: string
  oauthTokenURL: string
  bearerToken: string
  secretHeaderNames: string[]
  secretHeaderValues: Record<string, string>
  customHeaders: Array<{ name: string; value: string; secret: boolean }>
  mode: "readonly" | "readwrite"
  trustReadOnlyHint: boolean
  allowedRaw: string
  deniedRaw: string
  timeoutSeconds: number
  isCreate: boolean
}): Record<string, unknown> {
  const auth: Record<string, unknown> = { type: authType }
  const properties: Record<string, unknown> = {
    label: label.trim(),
    preset: preset || "custom",
    url: url.trim(),
    transport,
  }
  // Saving connection details must never apply unsaved policy changes.
  if (isCreate) {
    properties.enabled = true
    properties.policy = {
      mode,
      trustReadOnlyHint,
      allowedTools: splitPatterns(allowedRaw),
      deniedTools: splitPatterns(deniedRaw),
      timeoutSeconds: timeoutSeconds > 0 ? timeoutSeconds : 20,
    }
  }
  if (toolPrefix.trim()) {
    properties.toolPrefix = toolPrefix.trim()
  }

  if (authType === "oauth2") {
    const oauth: Record<string, unknown> = {}
    const scopes = splitPatterns(oauthScopesRaw)
    if (scopes.length > 0) oauth.scopes = scopes
    if (oauthClientId.trim()) oauth.clientId = oauthClientId.trim()
    if (oauthAuthorizeURL.trim()) oauth.authorizeURL = oauthAuthorizeURL.trim()
    if (oauthTokenURL.trim()) oauth.tokenURL = oauthTokenURL.trim()
    if (Object.keys(oauth).length > 0) {
      auth.oauth = oauth
    }
    if (oauthClientSecret.trim()) {
      if (!oauthClientId.trim() || !oauthTokenURL.trim()) {
        throw new Error(
          "Enter a client ID and token URL with the client secret."
        )
      }
      properties.oauthClientSecret = oauthClientSecret.trim()
    }
  } else if (authType === "bearer") {
    if (bearerToken.trim()) {
      properties.authToken = bearerToken.trim()
    }
  } else if (authType === "headers") {
    const secretMap: Record<string, string> = {}
    const declaredSecretNames: string[] = []
    for (const name of secretHeaderNames) {
      if (!name.trim()) continue
      if (!declaredSecretNames.includes(name)) {
        declaredSecretNames.push(name)
      }
      const val = secretHeaderValues[name]?.trim()
      if (val) {
        secretMap[name] = val
      }
    }
    const plainHeaders: Array<{ name: string; value: string }> = []
    for (const row of customHeaders) {
      const name = row.name.trim()
      const val = row.value.trim()
      if (!name) continue
      if (row.secret) {
        if (!declaredSecretNames.includes(name)) {
          declaredSecretNames.push(name)
        }
        if (val) {
          secretMap[name] = val
        }
      } else if (val) {
        plainHeaders.push({ name, value: val })
      }
    }
    if (declaredSecretNames.length > 0) {
      auth.secretHeaderNames = declaredSecretNames
    }
    if (plainHeaders.length > 0) {
      auth.headers = plainHeaders
    }
    if (Object.keys(secretMap).length > 0) {
      properties.authSecretHeaders = JSON.stringify(secretMap)
    }
  }

  properties.auth = auth
  return properties
}

function MCPSetupForm({
  presets,
  initialPreset,
  initialPresetId,
}: {
  presets: readonly MCPPreset[]
  initialPreset?: MCPPreset
  initialPresetId: string
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()

  const [presetId, setPresetId] = useState(initialPreset?.id ?? initialPresetId)
  const activePreset = useMemo(
    () =>
      presets.find((p) => p.id === presetId) ??
      presets.find((p) => p.id === "custom") ??
      initialPreset,
    [presets, presetId, initialPreset]
  )

  const sandbox = activePreset?.id === "sandbox"
  const [advanced, setAdvanced] = useState(false)
  const simple = sandbox && !advanced
  const [label, setLabel] = useState(() =>
    initialPreset && initialPreset.id !== "custom" ? initialPreset.label : ""
  )
  const [url, setUrl] = useState(() => initialPreset?.defaultURL ?? "")
  const [transport, setTransport] = useState<"streamablehttp" | "sse">(() =>
    initialPreset?.transport === "sse" ? "sse" : "streamablehttp"
  )
  const [toolPrefix, setToolPrefix] = useState(
    () => initialPreset?.toolPrefix ?? ""
  )
  const [authType, setAuthType] = useState<
    "oauth2" | "bearer" | "headers" | "none"
  >(() =>
    initialPreset &&
    (initialPreset.authType === "oauth2" ||
      initialPreset.authType === "bearer" ||
      initialPreset.authType === "headers" ||
      initialPreset.authType === "none")
      ? initialPreset.authType
      : "oauth2"
  )
  const [oauthScopesRaw, setOauthScopesRaw] = useState(() =>
    joinPatterns(initialPreset?.authScopes)
  )
  const [oauthClientId, setOauthClientId] = useState("")
  const [oauthClientSecret, setOauthClientSecret] = useState("")
  const [oauthAuthorizeURL, setOauthAuthorizeURL] = useState("")
  const [oauthTokenURL, setOauthTokenURL] = useState("")
  const [bearerToken, setBearerToken] = useState("")
  const [secretHeaderValues, setSecretHeaderValues] = useState<
    Record<string, string>
  >({})
  const [customHeaders, setCustomHeaders] = useState<
    Array<{ name: string; value: string; secret: boolean }>
  >(() =>
    initialPreset?.authType === "headers" &&
    (!initialPreset.secretHeaders || !initialPreset.secretHeaders.length)
      ? [{ name: "", value: "", secret: true }]
      : []
  )
  const [mode, setMode] = useState<"readonly" | "readwrite">(() =>
    initialPreset?.defaultPolicy.mode === "readwrite" ? "readwrite" : "readonly"
  )
  const [trustReadOnlyHint, setTrustReadOnlyHint] = useState(() =>
    Boolean(initialPreset?.defaultPolicy.trustReadOnlyHint)
  )
  const [allowedRaw, setAllowedRaw] = useState(() =>
    joinPatterns(initialPreset?.defaultPolicy.allowedTools)
  )
  const [deniedRaw, setDeniedRaw] = useState(() =>
    joinPatterns(initialPreset?.defaultPolicy.deniedTools)
  )
  const [timeoutSeconds, setTimeoutSeconds] = useState(
    () => initialPreset?.defaultPolicy.timeoutSeconds || 20
  )
  const [errorText, setErrorText] = useState<string | null>(null)

  const applyPresetDefaults = (p: MCPPreset) => {
    setLabel(p.id === "custom" ? "" : p.label)
    setUrl(p.defaultURL ?? "")
    setTransport(p.transport === "sse" ? "sse" : "streamablehttp")
    setToolPrefix(p.toolPrefix ?? "")
    setAuthType(
      p.authType === "oauth2" ||
        p.authType === "bearer" ||
        p.authType === "headers" ||
        p.authType === "none"
        ? p.authType
        : "none"
    )
    setOauthScopesRaw(joinPatterns(p.authScopes))
    setOauthClientId("")
    setOauthClientSecret("")
    setOauthAuthorizeURL("")
    setOauthTokenURL("")
    setBearerToken("")
    setSecretHeaderValues({})
    setCustomHeaders(
      p.authType === "headers" && (!p.secretHeaders || !p.secretHeaders.length)
        ? [{ name: "", value: "", secret: true }]
        : []
    )
    setMode(p.defaultPolicy.mode === "readwrite" ? "readwrite" : "readonly")
    setTrustReadOnlyHint(Boolean(p.defaultPolicy.trustReadOnlyHint))
    setAllowedRaw(joinPatterns(p.defaultPolicy.allowedTools))
    setDeniedRaw(joinPatterns(p.defaultPolicy.deniedTools))
    setTimeoutSeconds(p.defaultPolicy.timeoutSeconds || 20)
  }

  const info = mcpBrandInfo(
    activePreset?.id ?? presetId,
    label.trim() || activePreset?.label || "Custom MCP server"
  )

  const saveMutation = useMutation({
    mutationFn: async () => {
      if (!label.trim()) throw new Error("Server name is required.")
      if (!url.trim()) throw new Error("Endpoint URL is required.")
      const secretHeaderNames = (activePreset?.secretHeaders ?? []).map(
        (h) => h.name
      )
      const properties = buildMCPPayload({
        label,
        preset: activePreset?.id ?? presetId,
        url,
        transport,
        toolPrefix,
        authType,
        oauthScopesRaw,
        oauthClientId,
        oauthClientSecret,
        oauthAuthorizeURL,
        oauthTokenURL,
        bearerToken,
        secretHeaderNames,
        secretHeaderValues,
        customHeaders,
        mode,
        trustReadOnlyHint,
        allowedRaw,
        deniedRaw,
        timeoutSeconds,
        isCreate: true,
      })
      const created = await createRecord(
        CORE_AUTHORITY,
        LLM_PACKAGE_NAME,
        "mcpserver",
        { properties }
      )
      if (authType === "oauth2") {
        const start = await startMCPOAuth(created.id)
        if (typeof window !== "undefined") {
          window.open(
            start.authorizeURL,
            "substrate-mcp-oauth",
            "popup,width=640,height=740"
          )
        }
        return { created, authorizeURL: start.authorizeURL }
      }
      try {
        await refreshMCPServer(created.id)
      } catch {
        // The server detail page surfaces any lastError from the row.
      }
      return { created, authorizeURL: undefined }
    },
    onSuccess: async ({ created }) => {
      setErrorText(null)
      await queryClient.invalidateQueries({ queryKey: ["records"] })
      toast.add({
        type: "success",
        title: "MCP server added",
        description:
          authType === "oauth2"
            ? "Finish sign-in in the popup window to connect tools."
            : `${label.trim()} saved.`,
      })
      void navigate({
        to: "/providers/mcp/$id",
        params: { id: created.id },
        search: {},
        replace: true,
      })
    },
    onError: (err) => {
      setErrorText(
        err instanceof Error ? err.message : "Could not save server."
      )
    },
  })

  return (
    <DocPage>
      <PageHeader
        glyph={<ProviderLogo info={info} size="lg" />}
        stage={sandbox ? "alpha" : undefined}
        title={
          activePreset && activePreset.id !== "custom"
            ? `Set up ${activePreset.label}`
            : "Add custom MCP server"
        }
        description={
          sandbox
            ? "Connect a separate machine where agents can run code. You’ll choose which agents can use it."
            : activePreset?.description ||
              "Connect a remote MCP server over Streamable HTTP or SSE and choose which tools agents can see."
        }
        meta={
          activePreset?.docsURL ? (
            <a
              href={activePreset.docsURL}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-primary-text hover:underline"
            >
              Documentation
              <ExternalLinkIcon className="size-3" />
            </a>
          ) : undefined
        }
        actions={
          <Link
            to="/providers"
            className={buttonVariants({ variant: "outline", size: "sm" })}
          >
            Cancel
          </Link>
        }
      />

      {presets.length > 0 && (
        <section aria-labelledby="mcp-preset-pick">
          <SectionHead
            id="mcp-preset-pick"
            title="Template"
            hint="prefills endpoint, authentication and default safety policy"
          />
          <div className="flex flex-wrap gap-1.5">
            {presets.map((p) => {
              const selected = (activePreset?.id ?? presetId) === p.id
              return (
                <Button
                  key={p.id}
                  type="button"
                  size="sm"
                  variant={selected ? "default" : "outline"}
                  onClick={() => {
                    setPresetId(p.id)
                    applyPresetDefaults(p)
                  }}
                >
                  {p.label}
                </Button>
              )
            })}
          </div>
        </section>
      )}

      <form
        onSubmit={(e) => {
          e.preventDefault()
          saveMutation.mutate()
        }}
        className="space-y-6"
      >
        <section aria-labelledby="mcp-connection">
          <SectionHead
            id="mcp-connection"
            actions={
              sandbox && (
                <DeveloperToggle
                  open={advanced}
                  toggle={() => setAdvanced(!advanced)}
                />
              )
            }
            title="Connection & authentication"
          />
          <div className="space-y-4 rounded-surface border bg-background p-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="mcp-new-label">Name</Label>
                <Input
                  id="mcp-new-label"
                  value={label}
                  onChange={(e) => setLabel(e.target.value)}
                  placeholder="Ashby, Linear, Internal Docs..."
                  required
                />
              </div>
              <div hidden={simple} className="space-y-1.5">
                <Label htmlFor="mcp-new-prefix">Tool prefix</Label>
                <Input
                  id="mcp-new-prefix"
                  value={toolPrefix}
                  onChange={(e) => setToolPrefix(e.target.value)}
                  placeholder="Optional (e.g. ashby)"
                />
              </div>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor="mcp-new-url">Endpoint URL</Label>
              <Input
                id="mcp-new-url"
                type="url"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://mcp.example.com/mcp"
                required
              />
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div hidden={simple} className="space-y-1.5">
                <Label>Transport</Label>
                <div>
                  <Segmented
                    label="Transport"
                    value={transport}
                    options={TRANSPORT_OPTIONS}
                    onChange={(v) => setTransport(v)}
                  />
                </div>
              </div>
              <div className="space-y-1.5">
                <Label>Authentication</Label>
                <div>
                  <Segmented
                    label="Authentication"
                    value={authType}
                    options={AUTH_OPTIONS}
                    onChange={(v) => setAuthType(v)}
                  />
                </div>
              </div>
            </div>

            {authType === "oauth2" && (
              <div className="space-y-3 rounded-lg border bg-muted/20 p-3">
                <p className="text-[12.5px] text-muted-foreground">
                  Substrate discovers RFC 9728 / 8414 OAuth endpoints and
                  registers dynamically when supported. Fill Client ID only if
                  your server requires pre-registered credentials.
                </p>
                <div className="grid gap-3 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor="mcp-new-scopes">Scopes</Label>
                    <Input
                      id="mcp-new-scopes"
                      value={oauthScopesRaw}
                      onChange={(e) => setOauthScopesRaw(e.target.value)}
                      placeholder="Optional comma-separated scopes"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="mcp-new-client-id">Client ID</Label>
                    <Input
                      id="mcp-new-client-id"
                      value={oauthClientId}
                      onChange={(e) => setOauthClientId(e.target.value)}
                      placeholder="Optional"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="mcp-new-client-secret">Client secret</Label>
                    <Input
                      id="mcp-new-client-secret"
                      type="password"
                      autoComplete="new-password"
                      value={oauthClientSecret}
                      onChange={(e) => setOauthClientSecret(e.target.value)}
                      placeholder="Optional"
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="mcp-new-auth-url">Authorization URL</Label>
                    <Input
                      id="mcp-new-auth-url"
                      value={oauthAuthorizeURL}
                      onChange={(e) => setOauthAuthorizeURL(e.target.value)}
                      placeholder="Optional override"
                    />
                  </div>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="mcp-new-token-url">Token URL</Label>
                  <Input
                    id="mcp-new-token-url"
                    value={oauthTokenURL}
                    onChange={(e) => setOauthTokenURL(e.target.value)}
                    placeholder="Optional override"
                  />
                </div>
              </div>
            )}

            {authType === "bearer" && (
              <div className="space-y-1.5">
                <Label htmlFor="mcp-new-bearer">Bearer token</Label>
                <Input
                  id="mcp-new-bearer"
                  type="password"
                  autoComplete="new-password"
                  value={bearerToken}
                  onChange={(e) => setBearerToken(e.target.value)}
                  placeholder="Paste API token"
                  required
                />
              </div>
            )}

            {authType === "headers" && (
              <div className="space-y-3">
                {(activePreset?.secretHeaders ?? []).map((sh) => (
                  <div key={sh.name} className="space-y-1.5">
                    <Label htmlFor={`mcp-hdr-${sh.name}`}>{sh.label}</Label>
                    <Input
                      id={`mcp-hdr-${sh.name}`}
                      type="password"
                      autoComplete="new-password"
                      value={secretHeaderValues[sh.name] ?? ""}
                      onChange={(e) =>
                        setSecretHeaderValues((prev) => ({
                          ...prev,
                          [sh.name]: e.target.value,
                        }))
                      }
                      placeholder={sh.description || sh.name}
                    />
                  </div>
                ))}
                {customHeaders.map((hdr, idx) => (
                  <div
                    key={idx}
                    className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]"
                  >
                    <Input
                      aria-label={`Header name ${idx + 1}`}
                      value={hdr.name}
                      onChange={(e) =>
                        setCustomHeaders((prev) =>
                          prev.map((item, i) =>
                            i === idx ? { ...item, name: e.target.value } : item
                          )
                        )
                      }
                      placeholder="Header name (e.g. X-API-Key)"
                    />
                    <Input
                      aria-label={`Header value ${idx + 1}`}
                      type={hdr.secret ? "password" : "text"}
                      autoComplete="new-password"
                      value={hdr.value}
                      onChange={(e) =>
                        setCustomHeaders((prev) =>
                          prev.map((item, i) =>
                            i === idx
                              ? { ...item, value: e.target.value }
                              : item
                          )
                        )
                      }
                      placeholder="Value"
                    />
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() =>
                        setCustomHeaders((prev) =>
                          prev.filter((_, i) => i !== idx)
                        )
                      }
                    >
                      Remove
                    </Button>
                  </div>
                ))}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    setCustomHeaders((prev) => [
                      ...prev,
                      { name: "", value: "", secret: true },
                    ])
                  }
                >
                  Add header
                </Button>
              </div>
            )}
          </div>
        </section>

        <section aria-labelledby="mcp-policy-new">
          <SectionHead
            id="mcp-policy-new"
            title="Tool policy"
            hint="controls which discovered tools agents may invoke"
          />
          <div className="space-y-4 rounded-surface border bg-background p-4">
            {activePreset?.id === "sandbox" && <SandboxPolicyNote />}
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="space-y-1.5">
                <Label>Mode</Label>
                <div>
                  <Segmented
                    label="Tool policy mode"
                    value={mode}
                    options={POLICY_MODE_OPTIONS}
                    onChange={(v) => setMode(v)}
                  />
                </div>
              </div>
              <label
                hidden={simple}
                className="flex items-center gap-2 text-[13px]"
              >
                <input
                  type="checkbox"
                  checked={trustReadOnlyHint}
                  onChange={(e) => setTrustReadOnlyHint(e.target.checked)}
                  className="size-4 rounded border-border"
                />
                Trust server readOnlyHint annotations
              </label>
            </div>

            <div hidden={simple} className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="mcp-new-allowed">Read-only tool patterns</Label>
                <Textarea
                  id="mcp-new-allowed"
                  rows={2}
                  value={allowedRaw}
                  onChange={(e) => setAllowedRaw(e.target.value)}
                  placeholder="search_*, list_*, get_*"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="mcp-new-denied">Denied tool patterns</Label>
                <Textarea
                  id="mcp-new-denied"
                  rows={2}
                  value={deniedRaw}
                  onChange={(e) => setDeniedRaw(e.target.value)}
                  placeholder="delete_*, create_*"
                />
              </div>
            </div>

            <div hidden={simple} className="max-w-[160px] space-y-1.5">
              <Label htmlFor="mcp-new-timeout">Timeout (seconds)</Label>
              <Input
                id="mcp-new-timeout"
                type="number"
                min={1}
                max={300}
                value={timeoutSeconds}
                onChange={(e) =>
                  setTimeoutSeconds(Number.parseInt(e.target.value, 10) || 20)
                }
              />
            </div>
          </div>
        </section>

        {errorText && <Callout tone="bad">{errorText}</Callout>}

        <div className="flex items-center gap-2">
          <Button type="submit" disabled={saveMutation.isPending}>
            {saveMutation.isPending
              ? "Saving..."
              : authType === "oauth2"
                ? "Save and sign in"
                : "Save and connect"}
          </Button>
          <Link
            to="/providers"
            className={buttonVariants({ variant: "outline" })}
          >
            Cancel
          </Link>
        </div>
      </form>
    </DocPage>
  )
}

export function MCPServerNewPage() {
  const { preset } = mcpServerNewRoute.useSearch()
  const presetsQuery = useQuery(mcpPresetsQueryOptions())

  const initialPreset = useMemo(() => {
    const list = presetsQuery.data ?? []
    return (
      list.find((p) => p.id === (preset || "custom")) ??
      list.find((p) => p.id === "custom")
    )
  }, [presetsQuery.data, preset])

  const presets = presetsQuery.data ?? []

  if (presetsQuery.isPending && presets.length === 0) {
    return (
      <DocPage>
        <div className="flex items-center gap-4">
          <Skeleton className="size-11 rounded-[10px]" />
          <div className="space-y-2">
            <Skeleton className="h-7 w-48" />
            <Skeleton className="h-4 w-72" />
          </div>
        </div>
        <Skeleton className="mt-8 h-64 rounded-surface" />
      </DocPage>
    )
  }

  return (
    <MCPSetupForm
      key={initialPreset?.id ?? preset ?? "custom"}
      presets={presets}
      initialPreset={initialPreset}
      initialPresetId={preset || "custom"}
    />
  )
}

function ConfiguredMCPServerView({
  record,
  presets,
}: {
  record: SubstrateRecord
  presets: readonly MCPPreset[]
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [technical] = useTechnicalDetails()
  const { connected, error: oauthError } = mcpServerRoute.useSearch()

  const details = useMemo(() => mcpServerDetails(record), [record])
  const sandbox = details.preset === "sandbox"
  const [advanced, setAdvanced] = useState(false)
  const simple = sandbox && !advanced
  const matchedPreset = useMemo(
    () => presets.find((p) => p.id === details.preset),
    [presets, details.preset]
  )
  const info = mcpBrandInfo(details.preset, details.label)
  const standing = mcpServerStanding(record, matchedPreset)

  const [toolFilter, setToolFilter] = useState("")
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [oauthFallbackURL, setOauthFallbackURL] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)

  const [label, setLabel] = useState(details.label)
  const [url, setUrl] = useState(details.url)
  const [transport, setTransport] = useState<"streamablehttp" | "sse">(
    details.transport === "sse" ? "sse" : "streamablehttp"
  )
  const [toolPrefix, setToolPrefix] = useState(details.toolPrefix)
  const [authType, setAuthType] = useState<
    "oauth2" | "bearer" | "headers" | "none"
  >(
    details.authType === "oauth2" ||
      details.authType === "bearer" ||
      details.authType === "headers" ||
      details.authType === "none"
      ? details.authType
      : "none"
  )
  const [oauthScopesRaw, setOauthScopesRaw] = useState(
    joinPatterns(details.oauthScopes)
  )
  const [oauthClientId, setOauthClientId] = useState(details.oauthClientId)
  const [oauthClientSecret, setOauthClientSecret] = useState("")
  const [oauthAuthorizeURL, setOauthAuthorizeURL] = useState(
    details.oauthAuthorizeURL
  )
  const [oauthTokenURL, setOauthTokenURL] = useState(details.oauthTokenURL)
  const [bearerToken, setBearerToken] = useState("")
  const [secretHeaderValues, setSecretHeaderValues] = useState<
    Record<string, string>
  >({})
  const [customHeaders, setCustomHeaders] = useState<
    Array<{ name: string; value: string; secret: boolean }>
  >(() =>
    details.headers.map((h) => ({
      name: h.name,
      value: h.value,
      secret: false,
    }))
  )

  const [mode, setMode] = useState<"readonly" | "readwrite">(
    details.policy.mode
  )
  const [trustReadOnlyHint, setTrustReadOnlyHint] = useState(
    details.policy.trustReadOnlyHint
  )
  const [allowedRaw, setAllowedRaw] = useState(
    joinPatterns(details.policy.allowedTools)
  )
  const [deniedRaw, setDeniedRaw] = useState(
    joinPatterns(details.policy.deniedTools)
  )
  const [timeoutSeconds, setTimeoutSeconds] = useState(
    details.policy.timeoutSeconds
  )

  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ["records"] })
    await queryClient.invalidateQueries({
      queryKey: [
        "record",
        CORE_AUTHORITY,
        LLM_PACKAGE_NAME,
        "mcpserver",
        record.id,
      ],
    })
  }

  useEffect(() => {
    const expectedRecord = recordPath(MCP_SERVER_KIND, record.id)
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return
      const msg = parseSubstrateOAuthMessage(event.data)
      if (!msg) return
      if (msg.ok && msg.record === expectedRecord) {
        setOauthFallbackURL(null)
        toast.add({
          type: "success",
          title: "MCP server connected",
          description: `${details.label} authorized and ready.`,
        })
        void invalidate()
      } else if (!msg.ok) {
        toast.add({
          type: "error",
          title: "MCP sign-in failed",
          description: "The authorization flow did not complete.",
        })
        void invalidate()
      }
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  })

  const oauthMutation = useMutation({
    mutationFn: () => startMCPOAuth(record.id),
    onSuccess: (res) => {
      setActionError(null)
      const popup =
        typeof window !== "undefined"
          ? window.open(
              res.authorizeURL,
              "substrate-mcp-oauth",
              "popup,width=640,height=740"
            )
          : null
      if (!popup) {
        setOauthFallbackURL(res.authorizeURL)
      }
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not start OAuth sign-in."
      )
    },
  })

  const refreshMutation = useMutation({
    mutationFn: () => refreshMCPServer(record.id),
    onSuccess: async (res) => {
      setActionError(null)
      await invalidate()
      if (res.lastError) {
        toast.add({
          type: "error",
          title: "Refresh failed",
          description: res.lastError,
        })
      } else {
        toast.add({
          type: "success",
          title: "Tools refreshed",
          description: `Discovered ${res.toolCount} tools from ${details.label}.`,
        })
      }
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not refresh tools."
      )
    },
  })

  const toggleMutation = useMutation({
    mutationFn: () =>
      patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "mcpserver", record.id, {
        properties: { enabled: !details.enabled },
        ifVersion: record.version,
      }),
    onSuccess: async () => {
      setActionError(null)
      await invalidate()
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not update server state."
      )
    },
  })

  const saveConnectionMutation = useMutation({
    mutationFn: () => {
      const secretHeaderNames = Array.from(
        new Set([
          ...details.secretHeaderNames,
          ...(matchedPreset?.secretHeaders ?? []).map((h) => h.name),
        ])
      )
      const properties = buildMCPPayload({
        label,
        preset: details.preset,
        url,
        transport,
        toolPrefix,
        authType,
        oauthScopesRaw,
        oauthClientId,
        oauthClientSecret,
        oauthAuthorizeURL,
        oauthTokenURL,
        bearerToken,
        secretHeaderNames,
        secretHeaderValues,
        customHeaders,
        mode,
        trustReadOnlyHint,
        allowedRaw,
        deniedRaw,
        timeoutSeconds,
        isCreate: false,
      })
      if (
        details.oauthTokenURLToConfirm &&
        authType === "oauth2" &&
        oauthTokenURL.trim() &&
        !oauthClientSecret.trim()
      ) {
        if (
          oauthTokenURL.trim() !== details.oauthTokenURLToConfirm ||
          url.trim() !== details.url ||
          transport !== details.transport ||
          oauthClientId.trim() !== details.oauthClientId ||
          oauthAuthorizeURL.trim() !== details.oauthAuthorizeURL ||
          oauthScopesRaw !== joinPatterns(details.oauthScopes)
        ) {
          throw new Error(
            "The settings differ from the saved grant. Check the token URL with your provider or enter a replacement client secret to reconnect."
          )
        }
        // Preserve optional authentication fields and implicit defaults
        // exactly, including fields the console doesn't edit.
        const auth = record.properties.auth as Record<string, unknown>
        properties.auth = {
          ...auth,
          oauth: {
            ...(auth.oauth as Record<string, unknown>),
            tokenURL: oauthTokenURL.trim(),
          },
        }
        delete properties.preset
        delete properties.transport
      }
      return patchRecord(
        CORE_AUTHORITY,
        LLM_PACKAGE_NAME,
        "mcpserver",
        record.id,
        {
          properties,
          ifVersion: record.version,
        }
      )
    },
    onSuccess: async () => {
      setActionError(null)
      setBearerToken("")
      setOauthClientSecret("")
      setSecretHeaderValues({})
      await invalidate()
      toast.add({
        type: "success",
        title: "Connection saved",
        description: `${label.trim()} updated.`,
      })
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not save connection."
      )
    },
  })

  const savePolicyMutation = useMutation({
    mutationFn: () =>
      patchRecord(CORE_AUTHORITY, LLM_PACKAGE_NAME, "mcpserver", record.id, {
        properties: {
          policy: {
            // Preserve toolOverrides and maxResultBytes set through the API.
            ...(typeof record.properties.policy === "object" &&
              record.properties.policy),
            mode,
            trustReadOnlyHint,
            allowedTools: splitPatterns(allowedRaw),
            deniedTools: splitPatterns(deniedRaw),
            timeoutSeconds: timeoutSeconds > 0 ? timeoutSeconds : 20,
          },
        },
        ifVersion: record.version,
      }),
    onSuccess: async () => {
      setActionError(null)
      await invalidate()
      toast.add({
        type: "success",
        title: "Policy saved",
        description: "Tool allowlist and safety mode updated.",
      })
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not save policy."
      )
    },
  })

  const deleteMutation = useMutation({
    mutationFn: () => deleteMCPServer(record.id),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["records"] })
      toast.add({
        type: "success",
        title: "MCP server removed",
        description: `${details.label} was deleted.`,
      })
      void navigate({ to: "/providers", search: {}, replace: true })
    },
    onError: (err) => {
      setActionError(
        err instanceof Error ? err.message : "Could not remove MCP server."
      )
      setConfirmRemove(false)
    },
  })

  const headerFields = useMemo(() => {
    const byName = new Map<
      string,
      { name: string; label: string; description?: string }
    >()
    for (const h of matchedPreset?.secretHeaders ?? []) {
      byName.set(h.name, h)
    }
    for (const name of details.secretHeaderNames) {
      if (!byName.has(name)) {
        byName.set(name, { name, label: name })
      }
    }
    return [...byName.values()]
  }, [matchedPreset, details.secretHeaderNames])

  const visibleTools = useMemo(
    () =>
      details.discoveredTools.filter((t) =>
        matchesSectionFilter(toolFilter, [t.name, t.description])
      ),
    [details.discoveredTools, toolFilter]
  )

  return (
    <DocPage>
      <PageHeader
        glyph={<ProviderLogo info={info} size="lg" />}
        title={details.label}
        stage={sandbox ? "alpha" : undefined}
        description={
          sandbox
            ? "Manage which agents can run code here and when they need your approval."
            : matchedPreset?.description ||
              `Remote MCP endpoint at ${details.url}`
        }
        meta={
          <>
            <StandingPill standing={standing} />
            {!simple && (
              <span>
                {details.transport === "sse" ? "SSE" : "Streamable HTTP"}
              </span>
            )}
            <span>
              {details.policy.mode === "readwrite"
                ? "Read & write"
                : "Read-only"}
            </span>
            <span>
              {details.discoveredTools.length === 1
                ? "1 tool"
                : `${details.discoveredTools.length} tools`}
            </span>
            {!simple && matchedPreset?.docsURL && (
              <a
                href={matchedPreset.docsURL}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-primary-text hover:underline"
              >
                Docs
                <ExternalLinkIcon className="size-3" />
              </a>
            )}
            {technical && (
              <IdText value={recordPath(MCP_SERVER_KIND, record.id)} />
            )}
          </>
        }
        actions={
          <>
            {details.authType === "oauth2" && (
              <Button
                size="sm"
                disabled={!details.enabled || oauthMutation.isPending}
                onClick={() => oauthMutation.mutate()}
              >
                {oauthMutation.isPending
                  ? "Starting sign-in..."
                  : details.status === "connected"
                    ? "Reconnect"
                    : `Sign in with ${details.label}`}
              </Button>
            )}
            <Button
              variant="outline"
              size="sm"
              disabled={!details.enabled || refreshMutation.isPending}
              onClick={() => refreshMutation.mutate()}
            >
              <RefreshCwIcon className="size-3.5" />
              {refreshMutation.isPending ? "Refreshing..." : "Refresh tools"}
            </Button>
            <Button
              variant="outline"
              size="sm"
              disabled={toggleMutation.isPending}
              onClick={() => toggleMutation.mutate()}
            >
              {details.enabled ? (
                <>
                  <PauseIcon className="size-3.5" />
                  {sandbox ? "Pause connection" : "Pause"}
                </>
              ) : (
                <>
                  <PlayIcon className="size-3.5" />
                  {sandbox ? "Resume connection" : "Resume"}
                </>
              )}
            </Button>
            {!simple && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => setConfirmRemove(true)}
              >
                <Trash2Icon className="size-3.5" />
                Remove
              </Button>
            )}
          </>
        }
      />

      <OAuthReturnNote
        connected={connected}
        error={oauthError}
        className="mt-6"
        onDismiss={() =>
          void navigate({
            to: "/providers/mcp/$id",
            params: { id: record.id },
            search: {},
            replace: true,
          })
        }
      />

      {oauthFallbackURL && (
        <div
          role="status"
          className="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-surface border bg-muted/30 px-3.5 py-2.5 text-[13px]"
        >
          <span>Your browser blocked the sign-in popup window.</span>
          <a
            href={oauthFallbackURL}
            target="_blank"
            rel="noreferrer"
            className="font-medium text-primary-text hover:underline"
          >
            Open sign-in page
          </a>
        </div>
      )}

      {(actionError || standing.tone === "attention") && (
        <Callout tone="bad" className="mt-4 flex items-start gap-2.5">
          <ShieldAlertIcon className="mt-0.5 size-4 shrink-0" />
          <p className="min-w-0 flex-1 [overflow-wrap:anywhere]">
            {actionError ||
              (simple
                ? "Check the connection under Developer details and refresh the tools."
                : details.lastError)}
          </p>
        </Callout>
      )}
      <AlertsPanel
        refs={[recordPath(MCP_SERVER_KIND, record.id)]}
        error={simple || standing.tone !== "attention"}
      />

      {sandbox && (
        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <Link
            to="/sandboxes"
            className="text-[13px] font-medium text-primary-text hover:underline"
          >
            Sandbox activity
          </Link>
          <DeveloperToggle
            open={advanced}
            toggle={() => setAdvanced(!advanced)}
          />
        </div>
      )}
      <ConnectionAccess server={details} record={record} />
      <section hidden={simple} aria-labelledby="mcp-discovered-tools">
        <SectionHead
          id="mcp-discovered-tools"
          title="Discovered tools"
          hint={
            details.serverInfoName
              ? `${details.serverInfoName}${details.serverInfoVersion ? ` v${details.serverInfoVersion}` : ""}`
              : "tools offered to authorized agents under this server policy"
          }
        />
        {details.discoveredTools.length > 0 && (
          <SectionFilter
            value={toolFilter}
            onChange={setToolFilter}
            placeholder="Filter tools by name or description"
            label="Filter discovered tools"
          />
        )}
        {details.discoveredTools.length === 0 ? (
          <div className="rounded-surface border bg-background px-4 py-6 text-[13px] text-muted-foreground">
            No tools discovered yet.{" "}
            {details.authType === "oauth2" && details.status !== "connected"
              ? "Sign in with OAuth to discover and enable tools."
              : 'Click "Refresh tools" to inspect tools from this server.'}
          </div>
        ) : visibleTools.length === 0 ? (
          <div className="rounded-surface border bg-background px-4 py-5 text-[13px] text-muted-foreground">
            No tools match "{toolFilter}".
          </div>
        ) : (
          <RowList className="bg-background">
            <ul className="divide-y divide-border">
              {visibleTools.map((tool) => {
                const verdict = evaluateMCPToolAllowed(
                  details.policy,
                  tool,
                  details.preset
                )
                return (
                  <li
                    key={tool.name}
                    className="flex flex-wrap items-start justify-between gap-3 px-4 py-2.5"
                  >
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-mono text-[13px] font-medium">
                          {tool.name}
                        </span>
                        {tool.readOnlyHint &&
                          (details.preset !== "sandbox" ||
                            tool.name === "sandbox_info") && (
                            <Pill tone="neutral">read-only</Pill>
                          )}
                        {tool.destructiveHint && (
                          <Pill tone="bad">destructive</Pill>
                        )}
                      </div>
                      {tool.description && (
                        <p className="text-[12.5px] text-muted-foreground">
                          {tool.description}
                        </p>
                      )}
                    </div>
                    <Pill tone={verdict.allowed ? "ok" : "neutral"}>
                      {verdict.allowed ? verdict.effect : "blocked"}
                    </Pill>
                  </li>
                )
              })}
            </ul>
          </RowList>
        )}
      </section>

      <section hidden={simple} aria-labelledby="mcp-connection-edit">
        <SectionHead
          id="mcp-connection-edit"
          title="Connection & authentication"
          hint="Moving to another host or kind of authentication clears saved credentials. Enter replacement secrets here and reconnect OAuth if needed. A new path keeps them."
        />
        <form
          onSubmit={(e) => {
            e.preventDefault()
            saveConnectionMutation.mutate()
          }}
          className="space-y-4 rounded-surface border bg-background p-4"
        >
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="mcp-edit-label">Name</Label>
              <Input
                id="mcp-edit-label"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                required
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="mcp-edit-prefix">Tool prefix</Label>
              <Input
                id="mcp-edit-prefix"
                value={toolPrefix}
                onChange={(e) => setToolPrefix(e.target.value)}
                placeholder="Optional"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="mcp-edit-url">Endpoint URL</Label>
            <Input
              id="mcp-edit-url"
              type="url"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              required
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>Transport</Label>
              <div>
                <Segmented
                  label="Transport"
                  value={transport}
                  options={TRANSPORT_OPTIONS}
                  onChange={(v) => setTransport(v)}
                />
              </div>
            </div>
            <div className="space-y-1.5">
              <Label>Authentication</Label>
              <div>
                <Segmented
                  label="Authentication"
                  value={authType}
                  options={AUTH_OPTIONS}
                  onChange={(v) => setAuthType(v)}
                />
              </div>
            </div>
          </div>

          {authType === "oauth2" && (
            <div className="grid gap-3 rounded-lg border bg-muted/20 p-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="mcp-edit-scopes">Scopes</Label>
                <Input
                  id="mcp-edit-scopes"
                  value={oauthScopesRaw}
                  onChange={(e) => setOauthScopesRaw(e.target.value)}
                  placeholder="Optional"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="mcp-edit-client-id">Client ID</Label>
                <Input
                  id="mcp-edit-client-id"
                  value={oauthClientId}
                  onChange={(e) => setOauthClientId(e.target.value)}
                  placeholder="Optional"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="mcp-edit-client-secret">
                  Replace client secret
                </Label>
                <Input
                  id="mcp-edit-client-secret"
                  type="password"
                  autoComplete="new-password"
                  value={oauthClientSecret}
                  onChange={(e) => setOauthClientSecret(e.target.value)}
                  placeholder="Enter a replacement secret"
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="mcp-edit-auth-url">Authorization URL</Label>
                <Input
                  id="mcp-edit-auth-url"
                  value={oauthAuthorizeURL}
                  onChange={(e) => setOauthAuthorizeURL(e.target.value)}
                  placeholder="Auto-discovered"
                />
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor="mcp-edit-token-url">Token URL</Label>
                {details.oauthTokenURLToConfirm && (
                  <p className="text-[12.5px] text-muted-foreground">
                    To keep this connection, enter the token URL from your
                    provider’s documentation and save without changing any other
                    authentication settings. Leave the replacement secret blank.
                  </p>
                )}
                <Input
                  id="mcp-edit-token-url"
                  value={oauthTokenURL}
                  onChange={(e) => setOauthTokenURL(e.target.value)}
                  placeholder="Auto-discovered"
                />
              </div>
            </div>
          )}

          {authType === "bearer" && (
            <div className="space-y-1.5">
              <Label htmlFor="mcp-edit-bearer">Replace bearer token</Label>
              <Input
                id="mcp-edit-bearer"
                type="password"
                autoComplete="new-password"
                value={bearerToken}
                onChange={(e) => setBearerToken(e.target.value)}
                placeholder="Enter a replacement token"
              />
            </div>
          )}

          {authType === "headers" && (
            <div className="space-y-3">
              {headerFields.map((sh) => (
                <div key={sh.name} className="space-y-1.5">
                  <Label htmlFor={`mcp-edit-hdr-${sh.name}`}>{sh.label}</Label>
                  <Input
                    id={`mcp-edit-hdr-${sh.name}`}
                    type="password"
                    autoComplete="new-password"
                    value={secretHeaderValues[sh.name] ?? ""}
                    onChange={(e) =>
                      setSecretHeaderValues((prev) => ({
                        ...prev,
                        [sh.name]: e.target.value,
                      }))
                    }
                    placeholder="Enter a replacement value"
                  />
                </div>
              ))}
              {customHeaders.map((hdr, idx) => (
                <div
                  key={idx}
                  className="grid gap-2 sm:grid-cols-[1fr_1fr_auto]"
                >
                  <Input
                    aria-label={`Header name ${idx + 1}`}
                    value={hdr.name}
                    onChange={(e) =>
                      setCustomHeaders((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, name: e.target.value } : item
                        )
                      )
                    }
                    placeholder="Header name"
                  />
                  <Input
                    aria-label={`Header value ${idx + 1}`}
                    type={hdr.secret ? "password" : "text"}
                    autoComplete="new-password"
                    value={hdr.value}
                    onChange={(e) =>
                      setCustomHeaders((prev) =>
                        prev.map((item, i) =>
                          i === idx ? { ...item, value: e.target.value } : item
                        )
                      )
                    }
                    placeholder="Value"
                  />
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      setCustomHeaders((prev) =>
                        prev.filter((_, i) => i !== idx)
                      )
                    }
                  >
                    Remove
                  </Button>
                </div>
              ))}
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() =>
                  setCustomHeaders((prev) => [
                    ...prev,
                    { name: "", value: "", secret: true },
                  ])
                }
              >
                Add secret header
              </Button>
            </div>
          )}

          <Button type="submit" disabled={saveConnectionMutation.isPending}>
            {saveConnectionMutation.isPending ? "Saving..." : "Save connection"}
          </Button>
        </form>
      </section>

      <section aria-labelledby="mcp-policy-edit">
        <SectionHead
          id="mcp-policy-edit"
          title="Tool policy"
          hint={
            sandbox
              ? undefined
              : "defaults to read-only unless read & write is selected"
          }
        />
        <form
          onSubmit={(e) => {
            e.preventDefault()
            savePolicyMutation.mutate()
          }}
          className="space-y-4 rounded-surface border bg-background p-4"
        >
          {details.preset === "sandbox" && <SandboxPolicyNote />}
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="space-y-1.5">
              <Label>Mode</Label>
              <div>
                <Segmented
                  label="Tool policy mode"
                  value={mode}
                  options={POLICY_MODE_OPTIONS}
                  onChange={(v) => setMode(v)}
                />
              </div>
            </div>
            <label
              hidden={simple}
              className="flex items-center gap-2 text-[13px]"
            >
              <input
                type="checkbox"
                checked={trustReadOnlyHint}
                onChange={(e) => setTrustReadOnlyHint(e.target.checked)}
                className="size-4 rounded border-border"
              />
              Trust server readOnlyHint annotations
            </label>
          </div>

          <div hidden={simple} className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="mcp-edit-allowed">Read-only tool patterns</Label>
              <Textarea
                id="mcp-edit-allowed"
                rows={2}
                value={allowedRaw}
                onChange={(e) => setAllowedRaw(e.target.value)}
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="mcp-edit-denied">Denied tool patterns</Label>
              <Textarea
                id="mcp-edit-denied"
                rows={2}
                value={deniedRaw}
                onChange={(e) => setDeniedRaw(e.target.value)}
              />
            </div>
          </div>

          <div hidden={simple} className="max-w-[160px] space-y-1.5">
            <Label htmlFor="mcp-edit-timeout">Timeout (seconds)</Label>
            <Input
              id="mcp-edit-timeout"
              type="number"
              min={1}
              max={300}
              value={timeoutSeconds}
              onChange={(e) =>
                setTimeoutSeconds(Number.parseInt(e.target.value, 10) || 20)
              }
            />
          </div>

          <Button type="submit" disabled={savePolicyMutation.isPending}>
            {savePolicyMutation.isPending ? "Saving..." : "Save policy"}
          </Button>
        </form>
      </section>

      <ConfirmDialog
        open={confirmRemove}
        title={`Remove ${details.label}?`}
        consequence="Agents granted access to this MCP server will stop seeing its tools, and stored credentials for this connection will be deleted."
        confirm="Remove server"
        destructive
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
        onClose={() => setConfirmRemove(false)}
      />
    </DocPage>
  )
}

export function MCPServerDetailPage() {
  const { id } = mcpServerRoute.useParams()
  const presetsQuery = useQuery(mcpPresetsQueryOptions())
  const recordQuery = useQuery({
    ...recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, "mcpserver", id),
    retry: false,
  })
  const presets = presetsQuery.data ?? []

  if (recordQuery.isPending) {
    return (
      <DocPage>
        <div className="flex items-center gap-4">
          <Skeleton className="size-11 rounded-[10px]" />
          <div className="space-y-2">
            <Skeleton className="h-7 w-48" />
            <Skeleton className="h-4 w-72" />
          </div>
        </div>
        <Skeleton className="mt-8 h-64 rounded-surface" />
      </DocPage>
    )
  }

  if (recordQuery.data) {
    return (
      <ConfiguredMCPServerView
        key={`${recordQuery.data.id}:${recordQuery.data.version}`}
        record={recordQuery.data}
        presets={presets}
      />
    )
  }

  const presetMatch = presets.find((p) => p.id === id)
  if (presetMatch) {
    return (
      <MCPSetupForm
        key={presetMatch.id}
        presets={presets}
        initialPreset={presetMatch}
        initialPresetId={presetMatch.id}
      />
    )
  }

  return (
    <DocPage>
      <Empty className="rounded-surface border py-12">
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <SearchXIcon />
          </EmptyMedia>
          <EmptyTitle>MCP server not found</EmptyTitle>
          <EmptyDescription>
            {recordQuery.error?.message ||
              "This MCP server may have been removed."}
          </EmptyDescription>
        </EmptyHeader>
        <EmptyContent>
          <Link
            to="/providers"
            className={buttonVariants({ variant: "outline", size: "sm" })}
          >
            Back to Providers
          </Link>
        </EmptyContent>
      </Empty>
    </DocPage>
  )
}
