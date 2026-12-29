import type { ProviderInfo } from "@/lib/actor-identity"
import type {
  MCPDiscoveredTool,
  MCPPreset,
  SubstrateRecord,
} from "@/lib/api/types"
import type { ProviderStanding } from "@/lib/providers"

interface BrandStyle {
  name?: string
  letter?: string
  color: string
}

const MCP_BRANDS: Record<string, BrandStyle> = {
  ashby: { name: "Ashby", color: "var(--brand-ashby)" },
  granola: { name: "Granola", color: "var(--brand-granola)" },
  wiz: { name: "Wiz", color: "var(--brand-wiz)" },
  datadog: { name: "Datadog", color: "var(--brand-datadog)" },
  notion: { name: "Notion", color: "var(--foreground)" },
  linear: { name: "Linear", color: "var(--brand-linear)" },
  github: { name: "GitHub", color: "var(--foreground)" },
  sandbox: { name: "Substrate sandbox", color: "var(--muted-foreground)" },
  custom: { name: "Custom MCP", letter: "M", color: "var(--muted-foreground)" },
}

export function mcpBrandInfo(
  presetId: string | undefined,
  label?: string
): ProviderInfo {
  const key = (presetId || "custom").toLowerCase()
  const brand = MCP_BRANDS[key]
  const displayName = (label && label.trim()) || brand?.name || "MCP server"
  const letter = (brand?.letter ?? (displayName[0] || "M")).toUpperCase()
  return {
    key,
    name: displayName,
    letter,
    color: brand?.color ?? "var(--muted-foreground)",
  }
}

export interface MCPPolicyDetails {
  mode: "readonly" | "readwrite"
  trustReadOnlyHint: boolean
  allowedTools: string[]
  deniedTools: string[]
  toolOverrides: { tool: string; effect: string; approval: string }[]
  timeoutSeconds: number
}

export interface MCPHeaderItem {
  name: string
  value: string
}

export interface MCPServerDetails {
  grantBinding: string
  id: string
  label: string
  preset: string
  url: string
  transport: string
  toolPrefix: string
  enabled: boolean
  status: string
  lastError: string
  authType: string
  oauthAuthorizeURL: string
  oauthTokenURL: string
  oauthClientId: string
  oauthScopes: string[]
  oauthHasSession: boolean
  oauthTokenURLToConfirm: string
  oauthExpiresAt: string
  secretHeaderNames: string[]
  headers: MCPHeaderItem[]
  policy: MCPPolicyDetails
  discoveredTools: MCPDiscoveredTool[]
  discoveredAt: string
  serverInfoName: string
  serverInfoVersion: string
}

function asString(v: unknown, fallback = ""): string {
  return typeof v === "string" ? v : fallback
}

function asStringList(v: unknown): string[] {
  if (!Array.isArray(v)) return []
  return v.filter((x): x is string => typeof x === "string")
}

export function mcpServerDetails(record: SubstrateRecord): MCPServerDetails {
  const p = record.properties
  const auth = (
    p.auth && typeof p.auth === "object" && !Array.isArray(p.auth) ? p.auth : {}
  ) as Record<string, unknown>
  const oauth = (
    auth.oauth && typeof auth.oauth === "object" && !Array.isArray(auth.oauth)
      ? auth.oauth
      : {}
  ) as Record<string, unknown>
  const session = (
    p.oauthSession &&
    typeof p.oauthSession === "object" &&
    !Array.isArray(p.oauthSession)
      ? p.oauthSession
      : {}
  ) as Record<string, unknown>
  const pol = (
    p.policy && typeof p.policy === "object" && !Array.isArray(p.policy)
      ? p.policy
      : {}
  ) as Record<string, unknown>
  const info = (
    p.serverInfo &&
    typeof p.serverInfo === "object" &&
    !Array.isArray(p.serverInfo)
      ? p.serverInfo
      : {}
  ) as Record<string, unknown>
  const rawTools = Array.isArray(p.discoveredTools) ? p.discoveredTools : []
  const discoveredTools: MCPDiscoveredTool[] = []
  for (const item of rawTools) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const obj = item as Record<string, unknown>
    const name = asString(obj.name)
    if (!name) continue
    discoveredTools.push({
      name,
      title: asString(obj.title) || undefined,
      description: asString(obj.description) || undefined,
      readOnlyHint: obj.readOnlyHint === true,
      destructiveHint: obj.destructiveHint === true,
      idempotentHint: obj.idempotentHint === true,
      openWorldHint: obj.openWorldHint === true,
    })
  }
  const rawHeaders = Array.isArray(auth.headers) ? auth.headers : []
  const headers: MCPHeaderItem[] = []
  for (const item of rawHeaders) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue
    const obj = item as Record<string, unknown>
    const name = asString(obj.name)
    if (!name) continue
    headers.push({ name, value: asString(obj.value) })
  }
  const mode = asString(pol.mode) === "readwrite" ? "readwrite" : "readonly"
  return {
    id: record.id,
    grantBinding: asString(p.grantBinding),
    label: asString(p.label, record.id),
    preset: asString(p.preset, "custom"),
    url: asString(p.url),
    transport: asString(p.transport, "streamablehttp"),
    toolPrefix: asString(p.toolPrefix),
    enabled: p.enabled !== false,
    status: asString(p.status, "pending"),
    lastError: asString(p.lastError),
    authType: asString(auth.type, "none"),
    oauthAuthorizeURL: asString(oauth.authorizeURL),
    oauthTokenURL: asString(oauth.tokenURL),
    oauthClientId: asString(oauth.clientId),
    oauthScopes: asStringList(oauth.scopes),
    oauthHasSession: Object.keys(session).length > 0,
    // Never prefill the endpoint from a discovery response. The owner
    // supplies the value independently before the console can save it.
    oauthTokenURLToConfirm:
      auth.type === "oauth2" &&
      oauth.clientId &&
      !oauth.tokenURL &&
      (p.oauthClientSecret || p.oauthClientSecretFrom) &&
      !session.registeredClientId &&
      session.authorizeURL &&
      (p.oauthAccessToken || p.oauthRefreshToken)
        ? asString(session.tokenURL)
        : "",
    oauthExpiresAt: asString(session.expiresAt),
    secretHeaderNames: asStringList(auth.secretHeaderNames),
    headers,
    policy: {
      mode,
      trustReadOnlyHint: pol.trustReadOnlyHint === true,
      allowedTools: asStringList(pol.allowedTools),
      deniedTools: asStringList(pol.deniedTools),
      toolOverrides: Array.isArray(pol.toolOverrides)
        ? pol.toolOverrides.flatMap((item: unknown) => {
            if (!item || typeof item !== "object") return []
            const rule = item as Record<string, unknown>
            return [
              {
                tool: asString(rule.tool),
                effect: asString(rule.effect),
                approval: asString(rule.approval),
              },
            ]
          })
        : [],
      timeoutSeconds:
        typeof pol.timeoutSeconds === "number" && pol.timeoutSeconds > 0
          ? pol.timeoutSeconds
          : 20,
    },
    discoveredTools,
    discoveredAt: asString(p.discoveredAt),
    serverInfoName: asString(info.name),
    serverInfoVersion: asString(info.version),
  }
}

export function mcpServerStanding(
  record: SubstrateRecord | undefined,
  preset?: MCPPreset
): ProviderStanding {
  if (!record) {
    const authHint =
      preset?.authType === "oauth2"
        ? "Not configured · OAuth 2.1"
        : preset?.authType === "headers"
          ? "Not configured · API credentials"
          : "Not configured"
    return {
      tone: "add",
      pill: "Set up",
      line: authHint,
      problems: [],
    }
  }
  const d = mcpServerDetails(record)
  const toolWords =
    d.discoveredTools.length === 1
      ? "1 tool"
      : `${d.discoveredTools.length} tools`
  const modeWords = d.policy.mode === "readwrite" ? "Read & write" : "Read-only"

  if (!d.enabled || d.status === "disabled") {
    return {
      tone: "paused",
      pill: "Paused",
      line: d.discoveredTools.length
        ? `${toolWords} cached · Paused`
        : "Paused · tools hidden from agents",
      problems: [],
    }
  }
  if (d.status === "error") {
    const message = d.lastError || "Connection error — check credentials or URL"
    return {
      tone: "attention",
      pill: "Needs attention",
      line: message,
      problems: [],
    }
  }
  if (d.status === "connected") {
    return {
      tone: "on",
      pill: "On",
      line:
        d.discoveredTools.length > 0
          ? `${toolWords} · ${modeWords}`
          : `Connected · 0 tools · ${modeWords}`,
      problems: [],
    }
  }
  if (d.status === "authorizing") {
    return {
      tone: "setup",
      pill: "Set up",
      line: d.lastError || "Waiting for OAuth sign-in",
      problems: [],
    }
  }
  return {
    tone: "setup",
    pill: "Set up",
    line:
      d.lastError ||
      (d.authType === "oauth2"
        ? "Needs OAuth sign-in to connect"
        : "Needs connection check to discover tools"),
    problems: [],
  }
}

// The engine uses Go path.Match on MCP names (ASCII without slashes).
// Track matching prefixes instead of expanding stars into a backtracking
// expression. A bracket class matches exactly one character.
function globMatch(pattern: string, value: string): boolean {
  if (pattern === value || pattern === "*") return true
  const matched = new Uint8Array(value.length + 1)
  matched[0] = 1
  for (let i = 0; i < pattern.length; i++) {
    let token = pattern[i]
    if (token === "*") {
      for (let j = 1; j <= value.length; j++) matched[j] ||= matched[j - 1]
      continue
    }
    const any = token === "?"
    let range: RegExp | undefined
    if (token === "[") {
      const group = /^\[\^?(?:\\.|[^\]\\])+\]/u.exec(pattern.slice(i))?.[0]
      if (!group) return false
      try {
        range = new RegExp(group, "u")
      } catch {
        return false
      }
      i += group.length - 1
    } else if (token === "\\") {
      token = pattern[++i]
    }
    for (let j = value.length; j > 0; j--) {
      const ch = value[j - 1]
      matched[j] =
        any || (range ? range.test(ch) : token === ch) ? matched[j - 1] : 0
    }
    matched[0] = 0
  }
  return !!matched[value.length]
}

export function evaluateMCPToolAllowed(
  policy: MCPPolicyDetails,
  tool: MCPDiscoveredTool,
  preset: string
): { allowed: boolean; effect: string } {
  for (const pat of policy.deniedTools) {
    if (globMatch(pat, tool.name)) {
      return { allowed: false, effect: "denied by pattern" }
    }
  }
  // The sandbox preset reserves script execution for an explicit approval
  // even if the server advertises it as a read or a pattern matches it.
  const rule = policy.toolOverrides.find((r) => r.tool === tool.name)
  if (preset === "sandbox" && tool.name !== "sandbox_info") {
    const blocked = { allowed: false, effect: "blocked by sandbox policy" }
    if (policy.mode !== "readwrite") return blocked
    const suffix = policy.toolOverrides.some(
      (r) => r.tool === tool.name && r.approval === "required"
    )
      ? " (approval)"
      : ""
    switch (tool.name) {
      case "desktop_observe":
      case "workspace_source":
      case "workspace_preflight":
      case "workspace_status":
      case "workspace_read":
      case "workspace_search":
      case "workspace_ci":
      case "workspace_diff":
        return { allowed: true, effect: "read" + suffix }
      case "desktop_stop":
      case "workspace_edit":
      case "workspace_take":
      case "workspace_checkpoint":
      case "workspace_cancel":
        return { allowed: true, effect: "write" + suffix }
      case "desktop_start":
      case "desktop_action":
      case "run_script":
      case "workspace_run":
      case "workspace_cloud":
      case "workspace_open":
      case "workspace_check":
      case "workspace_exec":
      case "workspace_publish":
      case "workspace_close":
        return { allowed: true, effect: "external (approval)" }
      default:
        return blocked
    }
  }
  // In read-write mode allowedTools identifies reads. An unlisted tool
  // can still be called with approval (engine.evaluateMCPToolPolicy).
  const read =
    !tool.destructiveHint &&
    (policy.allowedTools.some((pat) => globMatch(pat, tool.name)) ||
      (policy.trustReadOnlyHint && tool.readOnlyHint))
  const effect =
    rule?.effect ||
    (read ? "read" : tool.destructiveHint ? "irreversible" : "external")
  if (policy.mode === "readonly" && (!read || effect !== "read")) {
    return { allowed: false, effect: "blocked in read-only mode" }
  }
  const approval = rule?.approval
    ? rule.approval === "required"
    : effect !== "read"
  return { allowed: true, effect: approval ? `${effect} (approval)` : effect }
}

export function matchesSectionFilter(
  query: string,
  fields: Array<string | undefined>
): boolean {
  const q = query.trim().toLowerCase()
  if (!q) return true
  return fields.some((f) => (f ? f.toLowerCase().includes(q) : false))
}
