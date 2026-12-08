import { useEffect, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  ChevronDownIcon,
  ChevronRightIcon,
  PlusIcon,
  RefreshCwIcon,
  Trash2Icon,
} from "lucide-react"

import { Pill, type PillTone } from "@/components/identity/pill"
import { SectionHead } from "@/components/identity/section-head"
import { Button } from "@/components/ui/button"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { toast } from "@/components/ui/toast"
import { parseSubstrateOAuthMessage } from "@/lib/api/bundles"
import {
  deleteMCPServer,
  mcpPresetsQueryOptions,
  mcpServersQueryOptions,
  refreshMCPServer,
  startMCPOAuth,
} from "@/lib/api/mcp"
import { createRecord, recordPath } from "@/lib/api/records"
import type {
  MCPDiscoveredTool,
  MCPPreset,
  SubstrateRecord,
} from "@/lib/api/types"
import {
  CORE_AUTHORITY,
  LLM_PACKAGE_NAME,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"

interface ParsedMCPTool {
  name: string
  description?: string
  readOnlyHint?: boolean
  destructiveHint?: boolean
}

function statusMeta(status: string): { label: string; tone: PillTone } {
  switch (status) {
    case "connected":
      return { label: "Connected", tone: "ok" }
    case "authorizing":
      return { label: "Sign-in needed", tone: "warn" }
    case "error":
      return { label: "Needs attention", tone: "bad" }
    case "disabled":
      return { label: "Disabled", tone: "neutral" }
    default:
      return { label: "Pending", tone: "neutral" }
  }
}

function discoveredToolsOf(row: SubstrateRecord): ParsedMCPTool[] {
  const raw = row.properties.discoveredTools
  if (!Array.isArray(raw)) return []
  const out: ParsedMCPTool[] = []
  for (const item of raw) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const obj = item as Record<string, unknown>
    if (typeof obj.name !== "string" || !obj.name) continue
    out.push({
      name: obj.name,
      description:
        typeof obj.description === "string" ? obj.description : undefined,
      readOnlyHint: obj.readOnlyHint === true,
      destructiveHint: obj.destructiveHint === true,
    })
  }
  return out
}

function authTypeOf(row: SubstrateRecord): string {
  const auth = row.properties.auth
  if (!auth || typeof auth !== "object" || Array.isArray(auth)) return "none"
  const t = (auth as Record<string, unknown>).type
  return typeof t === "string" && t ? t : "none"
}

function policyModeOf(row: SubstrateRecord): string {
  const pol = row.properties.policy
  if (!pol || typeof pol !== "object" || Array.isArray(pol)) return "readonly"
  const m = (pol as Record<string, unknown>).mode
  return typeof m === "string" && m ? m : "readonly"
}

export function MCPServersSection() {
  const queryClient = useQueryClient()
  const presets = useQuery(mcpPresetsQueryOptions())
  const servers = useQuery(mcpServersQueryOptions())
  const [adding, setAdding] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState<SubstrateRecord | null>(
    null
  )
  const [expandedTools, setExpandedTools] = useState<Record<string, boolean>>(
    {}
  )
  const [awaitingOAuth, setAwaitingOAuth] = useState<{
    id: string
    record: string
    label: string
  } | null>(null)

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["records"] })
  }

  useEffect(() => {
    if (!awaitingOAuth) return
    const current = awaitingOAuth
    const onMessage = (event: MessageEvent) => {
      if (event.origin !== window.location.origin) return
      const msg = parseSubstrateOAuthMessage(event.data)
      if (!msg) return
      if (msg.ok) {
        if (msg.record !== current.record) return
        setAwaitingOAuth(null)
        toast.add({
          type: "success",
          title: "MCP server connected",
          description: `${current.label} authorized and ready.`,
        })
        invalidate()
      } else {
        setAwaitingOAuth(null)
        toast.add({
          type: "error",
          title: "MCP OAuth failed",
          description: msg.correlation
            ? `Authorization failed (ref ${msg.correlation}).`
            : "Authorization failed.",
        })
      }
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  }, [awaitingOAuth])

  const refreshMutation = useMutation({
    mutationFn: (id: string) => refreshMCPServer(id),
    onSuccess: (res) => {
      invalidate()
      if (res.status === "connected") {
        toast.add({
          type: "success",
          title: "MCP tools refreshed",
          description: `Discovered ${res.toolCount} tool${res.toolCount === 1 ? "" : "s"}.`,
        })
      } else {
        toast.add({
          type: "error",
          title: `Refresh status: ${res.status}`,
          description: res.lastError || "Check server URL and credentials.",
        })
      }
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Refresh failed",
        description: err.message,
      })
    },
  })

  const oauthMutation = useMutation({
    mutationFn: async (row: SubstrateRecord) => {
      const label =
        (typeof row.properties.label === "string" && row.properties.label) ||
        row.id
      const tab = window.open("about:blank", "_blank")
      try {
        const { authorizeURL } = await startMCPOAuth(row.id)
        const target = new URL(authorizeURL)
        if (target.protocol !== "https:" && target.protocol !== "http:") {
          throw new Error("Invalid OAuth authorization URL returned.")
        }
        if (tab) tab.location.href = authorizeURL
        return {
          opened: Boolean(tab),
          id: row.id,
          record: recordPath(MCP_SERVER_KIND, row.id),
          label,
        }
      } catch (err) {
        tab?.close()
        throw err
      }
    },
    onSuccess: ({ opened, id, record, label }) => {
      if (opened) {
        setAwaitingOAuth({ id, record, label })
        toast.add({
          type: "success",
          title: "Authorization opened",
          description: "Approve in the new tab; this list updates on return.",
        })
      } else {
        toast.add({
          type: "error",
          title: "Pop-up blocked",
          description: "Allow pop-ups for this site and try again.",
        })
      }
      invalidate()
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "OAuth start failed",
        description: err.message,
      })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => deleteMCPServer(id),
    onSuccess: () => {
      setConfirmDelete(null)
      invalidate()
      toast.add({
        type: "success",
        title: "MCP server removed",
      })
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Delete failed",
        description: err.message,
      })
    },
  })

  const rows = servers.data?.records ?? []

  return (
    <section aria-labelledby="mcp-servers" className="space-y-3">
      <SectionHead
        id="mcp-servers"
        title="Remote MCP servers"
        hint="external tool endpoints your agents can read and invoke"
        actions={
          <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
            <PlusIcon className="mr-1.5 size-3.5" />
            Add MCP server
          </Button>
        }
      />

      {servers.isPending ? (
        <div className="space-y-2">
          <Skeleton className="h-16 w-full rounded-[10px]" />
        </div>
      ) : servers.error ? (
        <p role="alert" className="text-sm text-destructive">
          Remote MCP servers failed to load: {servers.error.message}
        </p>
      ) : rows.length === 0 ? (
        <div className="rounded-[10px] border bg-background px-4 py-5 text-sm text-muted-foreground">
          No remote MCP servers configured yet. Add one from a curated preset or
          enter a custom endpoint.
        </div>
      ) : (
        <ul className="divide-y overflow-hidden rounded-[10px] border bg-background">
          {rows.map((row) => {
            const label =
              (typeof row.properties.label === "string" &&
                row.properties.label) ||
              row.id
            const url =
              typeof row.properties.url === "string" ? row.properties.url : ""
            const preset =
              typeof row.properties.preset === "string"
                ? row.properties.preset
                : ""
            const status =
              typeof row.properties.status === "string"
                ? row.properties.status
                : "pending"
            const lastError =
              typeof row.properties.lastError === "string"
                ? row.properties.lastError
                : ""
            const authType = authTypeOf(row)
            const mode = policyModeOf(row)
            const tools = discoveredToolsOf(row)
            const isExpanded = Boolean(expandedTools[row.id])
            const pill = statusMeta(status)

            return (
              <li key={row.id} className="px-4 py-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{label}</span>
                      <Pill tone={pill.tone}>{pill.label}</Pill>
                      {preset && (
                        <Pill tone="neutral" dot={false}>
                          {preset}
                        </Pill>
                      )}
                      <Pill tone="neutral" dot={false}>
                        {mode}
                      </Pill>
                    </div>
                    {url && (
                      <div className="truncate font-mono text-xs text-muted-foreground">
                        {url}
                      </div>
                    )}
                    {lastError && (
                      <div className="text-xs text-destructive">
                        {lastError}
                      </div>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-1.5">
                    {authType === "oauth2" && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={oauthMutation.isPending}
                        onClick={() => oauthMutation.mutate(row)}
                      >
                        {status === "connected" ? "Reconnect" : "Sign in"}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={refreshMutation.isPending}
                      onClick={() => refreshMutation.mutate(row.id)}
                    >
                      <RefreshCwIcon className="mr-1.5 size-3.5" />
                      Refresh
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() =>
                        setExpandedTools((prev) => ({
                          ...prev,
                          [row.id]: !prev[row.id],
                        }))
                      }
                    >
                      {isExpanded ? (
                        <ChevronDownIcon className="mr-1 size-3.5" />
                      ) : (
                        <ChevronRightIcon className="mr-1 size-3.5" />
                      )}
                      Tools ({tools.length})
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={`Remove ${label}`}
                      onClick={() => setConfirmDelete(row)}
                    >
                      <Trash2Icon className="size-3.5 text-muted-foreground" />
                    </Button>
                  </div>
                </div>

                {isExpanded && (
                  <div className="mt-3 rounded-md border bg-muted/30 p-3">
                    {tools.length === 0 ? (
                      <p className="text-xs text-muted-foreground">
                        No discovered tools cached yet. Run Refresh after
                        connecting.
                      </p>
                    ) : (
                      <ul className="space-y-1.5">
                        {tools.map((t: MCPDiscoveredTool) => (
                          <li
                            key={t.name}
                            className="flex flex-wrap items-baseline justify-between gap-2 text-xs"
                          >
                            <div className="min-w-0">
                              <span className="font-mono font-medium">
                                {t.name}
                              </span>
                              {t.description && (
                                <span className="ml-2 text-muted-foreground">
                                  {t.description}
                                </span>
                              )}
                            </div>
                            <div className="flex shrink-0 items-center gap-1">
                              {t.readOnlyHint && (
                                <Pill tone="ok" dot={false}>
                                  readOnly
                                </Pill>
                              )}
                              {t.destructiveHint && (
                                <Pill tone="bad" dot={false}>
                                  destructive
                                </Pill>
                              )}
                            </div>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </li>
            )
          })}
        </ul>
      )}

      {adding && (
        <AddMCPServerDialog
          presets={presets.data ?? []}
          onClose={() => setAdding(false)}
          onCreated={() => {
            setAdding(false)
            invalidate()
          }}
        />
      )}

      {confirmDelete && (
        <ConfirmDialog
          title={`Remove "${
            (typeof confirmDelete.properties.label === "string" &&
              confirmDelete.properties.label) ||
            confirmDelete.id
          }"?`}
          consequence="Agents will lose access to tools from this MCP server."
          confirm="Remove"
          destructive
          pending={deleteMutation.isPending}
          onConfirm={() => deleteMutation.mutate(confirmDelete.id)}
          onClose={() => setConfirmDelete(null)}
        />
      )}
    </section>
  )
}

function AddMCPServerDialog({
  presets,
  onClose,
  onCreated,
}: {
  presets: MCPPreset[]
  onClose: () => void
  onCreated: () => void
}) {
  const initial = presets[0]
  const [selectedPresetId, setSelectedPresetId] = useState(
    initial?.id ?? "custom"
  )
  const [label, setLabel] = useState(initial?.label ?? "")
  const [url, setUrl] = useState(initial?.defaultURL ?? "")
  const [toolPrefix, setToolPrefix] = useState(initial?.toolPrefix ?? "")
  const [transport, setTransport] = useState(
    initial?.transport ?? "streamablehttp"
  )
  const [authType, setAuthType] = useState(initial?.authType ?? "oauth2")
  const [bearerToken, setBearerToken] = useState("")
  const [secretHeaderValues, setSecretHeaderValues] = useState<
    Record<string, string>
  >({})
  const [customHeadersText, setCustomHeadersText] = useState("")
  const [error, setError] = useState("")

  const selectedPreset = presets.find((p) => p.id === selectedPresetId)

  const pickPreset = (p: MCPPreset) => {
    setSelectedPresetId(p.id)
    setLabel(p.label === "Custom MCP Server" ? "" : p.label)
    setUrl(p.defaultURL ?? "")
    setToolPrefix(p.toolPrefix ?? "")
    setTransport(p.transport || "streamablehttp")
    setAuthType(p.authType || "none")
    setBearerToken("")
    setSecretHeaderValues({})
    setCustomHeadersText("")
    setError("")
  }

  const createMutation = useMutation({
    mutationFn: async () => {
      if (!url.trim()) {
        throw new Error("Server URL is required.")
      }
      const policy = selectedPreset
        ? {
            mode: selectedPreset.defaultPolicy.mode,
            trustReadOnlyHint: selectedPreset.defaultPolicy.trustReadOnlyHint,
            allowedTools: selectedPreset.defaultPolicy.allowedTools,
            deniedTools: selectedPreset.defaultPolicy.deniedTools,
            timeoutSeconds: selectedPreset.defaultPolicy.timeoutSeconds,
          }
        : {
            mode: "readonly",
            trustReadOnlyHint: false,
            timeoutSeconds: 20,
          }

      const auth: Record<string, unknown> = { type: authType }
      const props: Record<string, unknown> = {
        label: label.trim() || selectedPreset?.label || "MCP Server",
        preset: selectedPresetId,
        enabled: true,
        transport,
        url: url.trim(),
        policy,
        auth,
      }
      if (toolPrefix.trim()) {
        props.toolPrefix = toolPrefix.trim()
      }
      if (authType === "bearer" && bearerToken.trim()) {
        props.authToken = bearerToken.trim()
      }
      if (authType === "headers") {
        const merged: Record<string, string> = {}
        for (const h of selectedPreset?.secretHeaders ?? []) {
          const v = secretHeaderValues[h.name]?.trim()
          if (v) merged[h.name] = v
        }
        if (customHeadersText.trim()) {
          for (const line of customHeadersText.split("\n")) {
            const idx = line.indexOf(":")
            if (idx > 0) {
              const k = line.slice(0, idx).trim()
              const v = line.slice(idx + 1).trim()
              if (k && v) merged[k] = v
            }
          }
        }
        const names = Object.keys(merged)
        if (names.length > 0) {
          auth.secretHeaderNames = names
          props.authSecretHeaders = JSON.stringify(merged)
        }
      }
      if (authType === "oauth2" && selectedPreset?.authScopes?.length) {
        auth.oauth = { scopes: selectedPreset.authScopes }
      }

      const created = await createRecord(
        CORE_AUTHORITY,
        LLM_PACKAGE_NAME,
        "mcpserver",
        { properties: props }
      )
      if (authType !== "oauth2") {
        try {
          await refreshMCPServer(created.id)
        } catch {
          // Record is saved; server status/lastError reflects connection issues.
        }
      }
      return created
    },
    onSuccess: () => {
      toast.add({
        type: "success",
        title: "MCP server added",
        description:
          authType === "oauth2"
            ? "Click Sign in next to authorize access."
            : "Saved and refreshed.",
      })
      onCreated()
    },
    onError: (err) => setError(err.message),
  })

  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Add remote MCP server</DialogTitle>
          <DialogDescription>
            Choose a curated preset or enter a custom HTTPS MCP server URL. New
            servers default to read-only policy.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-3">
          {presets.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {presets.map((p) => (
                <Button
                  key={p.id}
                  type="button"
                  size="sm"
                  variant={selectedPresetId === p.id ? "default" : "outline"}
                  onClick={() => pickPreset(p)}
                >
                  {p.label}
                </Button>
              ))}
            </div>
          )}

          {selectedPreset?.description && (
            <p className="text-xs text-muted-foreground">
              {selectedPreset.description}
            </p>
          )}

          <div className="grid gap-2 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="mcp-label">Label</Label>
              <Input
                id="mcp-label"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
                placeholder="My MCP Server"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor="mcp-prefix">Tool prefix</Label>
              <Input
                id="mcp-prefix"
                value={toolPrefix}
                onChange={(e) => setToolPrefix(e.target.value)}
                placeholder="srv"
              />
            </div>
          </div>

          <div className="space-y-1">
            <Label htmlFor="mcp-url">Server URL</Label>
            <Input
              id="mcp-url"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://mcp.example.com/mcp"
            />
          </div>

          <div className="grid gap-2 sm:grid-cols-2">
            <div className="space-y-1">
              <Label htmlFor="mcp-transport">Transport</Label>
              <select
                id="mcp-transport"
                className="h-9 w-full rounded-md border bg-background px-2.5 text-sm"
                value={transport}
                onChange={(e) => setTransport(e.target.value)}
              >
                <option value="streamablehttp">Streamable HTTP</option>
                <option value="sse">Legacy SSE</option>
              </select>
            </div>
            <div className="space-y-1">
              <Label htmlFor="mcp-auth">Authentication</Label>
              <select
                id="mcp-auth"
                className="h-9 w-full rounded-md border bg-background px-2.5 text-sm"
                value={authType}
                onChange={(e) => setAuthType(e.target.value)}
              >
                <option value="oauth2">OAuth 2.1</option>
                <option value="headers">Custom headers</option>
                <option value="bearer">Bearer token</option>
                <option value="none">None</option>
              </select>
            </div>
          </div>

          {authType === "bearer" && (
            <div className="space-y-1">
              <Label htmlFor="mcp-bearer">Bearer token</Label>
              <Input
                id="mcp-bearer"
                type="password"
                value={bearerToken}
                onChange={(e) => setBearerToken(e.target.value)}
                placeholder="Paste bearer token"
              />
            </div>
          )}

          {authType === "headers" && (
            <div className="space-y-2">
              {(selectedPreset?.secretHeaders ?? []).map((sh) => (
                <div key={sh.name} className="space-y-1">
                  <Label htmlFor={`mcp-hdr-${sh.name}`}>{sh.label}</Label>
                  <Input
                    id={`mcp-hdr-${sh.name}`}
                    type="password"
                    value={secretHeaderValues[sh.name] ?? ""}
                    onChange={(e) =>
                      setSecretHeaderValues((prev) => ({
                        ...prev,
                        [sh.name]: e.target.value,
                      }))
                    }
                    placeholder={sh.name}
                  />
                </div>
              ))}
              {(!selectedPreset?.secretHeaders ||
                selectedPreset.secretHeaders.length === 0) && (
                <div className="space-y-1">
                  <Label htmlFor="mcp-custom-hdrs">
                    Secret headers (Name: Value per line)
                  </Label>
                  <textarea
                    id="mcp-custom-hdrs"
                    rows={3}
                    className="w-full rounded-md border bg-background p-2 font-mono text-xs"
                    value={customHeadersText}
                    onChange={(e) => setCustomHeadersText(e.target.value)}
                    placeholder="Authorization: Bearer ..."
                  />
                </div>
              )}
            </div>
          )}

          {error && (
            <p role="alert" className="text-xs text-destructive">
              {error}
            </p>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button
            disabled={createMutation.isPending}
            onClick={() => createMutation.mutate()}
          >
            Save server
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
