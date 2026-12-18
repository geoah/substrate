import { queryOptions } from "@tanstack/react-query"

import {
  CORE_AUTHORITY,
  LLM_PACKAGE_NAME,
  collectionPath,
  request,
  rootPath,
  seg,
} from "./http"
import { oauthStart } from "./oauth"
import { recordsQueryOptions } from "./records"
import type {
  MCPOAuthStart,
  MCPPreset,
  MCPServerRefresh,
  OperationalList,
} from "./types"

export function mcpPresetsQueryOptions() {
  return queryOptions({
    queryKey: ["mcp", "presets"],
    staleTime: 5 * 60_000,
    queryFn: async ({ signal }) => {
      const res = await request<OperationalList<MCPPreset>>(
        "GET",
        rootPath("mcp", "presets"),
        undefined,
        { signal }
      )
      return res.items ?? []
    },
  })
}

export function mcpServersQueryOptions() {
  return recordsQueryOptions({
    authority: CORE_AUTHORITY,
    package: LLM_PACKAGE_NAME,
    name: "mcpserver",
    first: 50,
    orderBy: "updatedAt:desc",
  })
}

export function refreshMCPServer(id: string): Promise<MCPServerRefresh> {
  return request<MCPServerRefresh>(
    "POST",
    rootPath("mcp", "servers", id, "refresh")
  )
}

export function startMCPOAuth(id: string): Promise<MCPOAuthStart> {
  return oauthStart<MCPOAuthStart>(
    rootPath("mcp", "servers", id, "oauth", "start"),
    undefined,
    (result) => result.authorizeURL
  )
}

export async function deleteMCPServer(id: string): Promise<void> {
  await request<void>(
    "DELETE",
    `${collectionPath(CORE_AUTHORITY, LLM_PACKAGE_NAME, "mcpserver")}/${seg(id)}`
  )
}
