import { expect, it } from "vitest"

import type { SubstrateRecord } from "@/lib/api/types"
import { AGENT_KIND, LLM_PACKAGE } from "@/lib/core-kinds"
import { githubCloneUrl, githubSlug, sandboxChoice } from "./sandbox-catalog"

it("reads GitHub web, HTTPS clone and SSH addresses without changing case", () => {
  for (const input of [
    " https://github.com/Geoah/RxTx.dev/ ",
    "https://GitHub.com/Geoah/RxTx.dev.git",
    "https://github.com/Geoah/RxTx.dev.git/",
    "git@github.com:Geoah/RxTx.dev.git",
  ])
    expect(githubSlug(input)).toBe("Geoah/RxTx.dev")
})

it("round-trips stored repository names through their HTTPS clone URL", () => {
  for (const slug of [
    "Geo-ah/Repo_name",
    "org/.github",
    "owner/project.git",
    "a".repeat(39) + "/" + "b".repeat(100),
  ]) {
    const url = githubCloneUrl(slug)
    expect(url).toBe("https://github.com/" + slug + ".git")
    expect(githubSlug(url)).toBe(slug)
    expect(githubSlug(slug)).toBe(slug)
  }
})

it("rejects invalid GitHub identities instead of constructing a clone URL", () => {
  for (const slug of [
    "",
    "owner/",
    "-owner/repo",
    "bad_owner/repo",
    "owner/.",
    "owner/..",
    "owner/repo/path",
    "a".repeat(40) + "/repo",
    "owner/" + "a".repeat(101),
  ]) {
    expect(githubCloneUrl(slug)).toBe("")
    expect(githubSlug(slug)).toBe("")
    expect(githubSlug("https://github.com/" + slug + ".git")).toBe("")
  }
})

it("rejects other origins, credentials, ambiguous paths and extra URL parts", () => {
  for (const input of [
    "http://github.com/org/app",
    "https://gitlab.com/org/app.git",
    "https://github.com.example/org/app",
    "https://github.com:443/org/app",
    "https://user:secret@github.com/org/app.git",
    "git@example.com:org/app.git",
    "https://github.com/org/app?ref=main",
    "https://github.com/org/app#readme",
    "https://github.com/org/app/tree/main",
    "https://github.com/discard/../org/app",
    "https://github.com/org%2fapp",
    "https://github.com/org\\app",
    "https://github.com/org//app",
  ])
    expect(githubSlug(input), input).toBe("")
})

function row(
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    kind: LLM_PACKAGE + "/" + kind,
    id,
    properties,
    version: 1,
    labels: {},
    createdAt: "",
    updatedAt: "",
  }
}

const workerRef = { ref: `${LLM_PACKAGE}/mcpserver/a` }
const poolRef = { ref: `${LLM_PACKAGE}/environmentprovider/pool` }
const repoRef = { ref: `${LLM_PACKAGE}/coderepository/repo` }
const checkout = { repository: "org/app", base: "trunk", directory: "src" }
const env = row("environment", "a", {
  enabled: true,
  label: "Library",
  lifecycle: "ondemand",
  provider: workerRef,
  runtime: "docker",
  environmentProvider: poolRef,
  codeRepository: repoRef,
  githubAccount: "publisher",
  ...checkout,
})
const included = {
  [poolRef.ref]: row("environmentprovider", "pool", {
    label: "Build host",
    runtime: "docker",
    enabled: true,
    connections: [workerRef],
  }),
  [repoRef.ref]: row("coderepository", "repo", checkout),
}
const tools = [
  "workspace_open",
  "workspace_read",
  "workspace_edit",
  "workspace_check",
  "workspace_publish",
  "workspace_diff",
  "run_script",
]
const grant = row("grant", "g", {
  agent: { ref: AGENT_KIND + "/helper" },
  provider: workerRef,
  binding: "current",
  tools,
})
function worker(changes: Record<string, unknown> = {}) {
  return row("mcpserver", "a", {
    preset: "sandbox",
    status: "connected",
    grantBinding: "current",
    enabled: true,
    policy: { mode: "readwrite" },
    discoveredTools: tools.map((name) => ({ name })),
    ...changes,
  })
}

it("requires a single grant for this agent and worker with the current binding", () => {
  const choose = (...grants: SubstrateRecord[]) =>
    sandboxChoice(env, included, worker(), grants, "helper")
  expect(choose(grant)).toEqual({
    id: "a",
    label: "Library",
    detail:
      "Build host · https://github.com/org/app.git · Branch trunk · src · Edit · Test · PR by approval",
  })
  expect(choose()).toBeUndefined()
  expect(choose(grant, grant)).toBeUndefined()
  for (const change of [
    { binding: "expired" },
    { agent: { ref: AGENT_KIND + "/other" } },
    { provider: { ref: LLM_PACKAGE + "/mcpserver/b" } },
    { tools: ["workspace_read"] },
  ]) {
    expect(
      choose({ ...grant, properties: { ...grant.properties, ...change } })
    ).toBeUndefined()
  }
})

it("shows only capabilities still advertised, granted and permitted", () => {
  const detail = (changes: Record<string, unknown>) =>
    sandboxChoice(env, included, worker(changes), [grant], "helper")?.detail
  expect(
    detail({
      discoveredTools: [{ name: "workspace_open" }, { name: "workspace_read" }],
    })
  ).toBe(
    "Build host · https://github.com/org/app.git · Branch trunk · src · Read · No pull requests"
  )
  expect(
    detail({
      policy: {
        mode: "readwrite",
        deniedTools: ["workspace_e*", "workspace_check", "workspace_publish"],
      },
    })
  ).toBe(
    "Build host · https://github.com/org/app.git · Branch trunk · src · Read · No pull requests"
  )
  expect(
    detail({
      policy: {
        mode: "readwrite",
        toolOverrides: [{ tool: "workspace_diff", approval: "required" }],
      },
    })
  ).toContain("No pull requests")
  expect(
    detail({ policy: { mode: "readwrite", deniedTools: ["workspace_open"] } })
  ).toBeUndefined()
  expect(detail({ policy: { mode: "readonly" } })).toBeUndefined()
  expect(detail({ discoveredTools: [] })).toBeUndefined()
  expect(detail({ preset: "custom" })).toBeUndefined()
})

it("uses the selected provider and model together when the environment has restrictions", () => {
  const restricted = {
    ...env,
    properties: { ...env.properties, allowedModels: ["local:coder"] },
  }
  const choose = (row: string, model: string) =>
    sandboxChoice(restricted, included, worker(), [grant], "helper", {
      row,
      model,
    })
  expect(choose("remote", "coder")).toBeUndefined()
  expect(choose("local", "other")).toBeUndefined()
  expect(choose("local", "coder")?.id).toBe("a")
})

it("requires script access for a worker with no checkout", () => {
  const script = row("environment", "a", {
    enabled: true,
    lifecycle: "ondemand",
    provider: workerRef,
    runtime: "docker",
    environmentProvider: poolRef,
  })
  const scriptOnly = {
    ...grant,
    properties: { ...grant.properties, tools: ["run_script"] },
  }
  const choose = (changes: Record<string, unknown>) =>
    sandboxChoice(script, included, worker(changes), [scriptOnly], "helper")
  expect(choose({})?.detail).toBe("Build host · Run scripts")
  expect(
    choose({ discoveredTools: [{ name: "workspace_open" }] })
  ).toBeUndefined()
  expect(
    choose({ policy: { mode: "readwrite", deniedTools: ["run_*"] } })
  ).toBeUndefined()
})

it("keeps a script-only grant usable without revealing a repository checkout", () => {
  const scriptOnly = {
    ...grant,
    properties: { ...grant.properties, tools: ["run_script"] },
  }
  const choice = sandboxChoice(env, included, worker(), [scriptOnly], "helper")
  expect(choice?.detail).toBe("Build host · Run scripts")
  expect(choice?.detail).not.toContain("github.com")
  expect(choice?.detail).not.toContain("trunk")
})

it("shows Agent Substrate prepared checkouts through source and run grants", () => {
  const prepared = {
    ...env,
    properties: { ...env.properties, runtime: "agentsubstrate" },
  }
  const preparedIncluded = {
    ...included,
    [poolRef.ref]: row("environmentprovider", "pool", {
      label: "Build host",
      runtime: "agentsubstrate",
      enabled: true,
      connections: [workerRef],
    }),
  }
  const server = worker({
    discoveredTools: ["workspace_source", "workspace_run"].map((name) => ({
      name,
    })),
  })
  const access = {
    ...grant,
    properties: {
      ...grant.properties,
      tools: ["workspace_source", "workspace_run"],
    },
  }
  expect(
    sandboxChoice(prepared, preparedIncluded, server, [access], "helper")
  ).toEqual({
    id: "a",
    label: "Library",
    detail:
      "Build host · https://github.com/org/app.git · Run on repository image",
  })
})

it("matches the worker deny list with single characters, classes and escaped literals", () => {
  for (const pattern of [
    "workspace_?pen",
    "workspace_[a-z]pen",
    "workspace_[^x]pen",
    "work*\\_open",
  ]) {
    const denied = worker({
      policy: { mode: "readwrite", deniedTools: [pattern] },
    })
    expect(
      sandboxChoice(env, included, denied, [grant], "helper"),
      pattern
    ).toBeUndefined()
  }
})

it("keeps seed and cloud-only grants available without pretending they open drafts", () => {
  const noRepo = row("environment", "a", {
    enabled: true,
    lifecycle: "ondemand",
    provider: workerRef,
    runtime: "docker",
    environmentProvider: poolRef,
  })
  const choose = (e: SubstrateRecord, tool: string) => {
    const server = worker({ discoveredTools: [{ name: tool }] })
    const access = {
      ...grant,
      properties: { ...grant.properties, tools: [tool] },
    }
    return sandboxChoice(e, included, server, [access], "helper")
  }
  expect(choose(env, "workspace_source")?.detail).toBe(
    "Build host · https://github.com/org/app.git · Read repository image"
  )
  expect(choose(env, "workspace_run")?.detail).toBe(
    "Build host · https://github.com/org/app.git · Run on repository image"
  )
  expect(choose(noRepo, "workspace_source")).toBeUndefined()
  expect(choose(noRepo, "workspace_cloud")?.detail).toBe(
    "Build host · Cloud status"
  )
  const legacy = row("environment", "a", {
    enabled: true,
    lifecycle: "ondemand",
    provider: workerRef,
  })
  expect(choose(legacy, "workspace_open")?.detail).toBe("Open workspace")
})

it("does not mistake duplicate or malformed preflight metadata for a legacy worker", () => {
  const preflight = {
    name: "workspace_preflight",
    inputSchema: { "x-substrate-checkout": checkout },
  }
  for (const extra of [
    [preflight, preflight],
    [{ ...preflight, inputSchema: { "x-substrate-checkout": false } }],
  ]) {
    const server = worker({
      discoveredTools: [...tools.map((name) => ({ name })), ...extra],
    })
    expect(
      sandboxChoice(env, included, server, [grant], "helper")
    ).toBeUndefined()
  }
})

it("says where commands run on a machine", () => {
  const pool = included[poolRef.ref]
  expect(
    sandboxChoice(
      { ...env, properties: { ...env.properties, runtime: "host" } },
      {
        ...included,
        [poolRef.ref]: {
          ...pool,
          properties: { ...pool.properties, connect: "agent" },
        },
      },
      worker(),
      [grant],
      "helper"
    )?.detail
  ).toMatch(/^Build host, directly on the machine · /)
})

it("offers a fresh worktree only for a matching runtime and checkout", () => {
  const choose = (runtime: string, advertised?: unknown) => {
    const server = worker({
      discoveredTools: [
        ...tools.map((name) => ({ name })),
        {
          name: "workspace_preflight",
          inputSchema: {
            "x-substrate-checkout": { ...checkout, runtime: advertised },
          },
        },
      ],
    })
    const pool = included[poolRef.ref]
    return sandboxChoice(
      { ...env, properties: { ...env.properties, runtime } },
      {
        ...included,
        [poolRef.ref]: { ...pool, properties: { ...pool.properties, runtime } },
      },
      server,
      [grant],
      "helper"
    )
  }
  for (const runtime of ["docker", "agentsubstrate"]) {
    expect(choose(runtime, runtime)?.detail).toContain(
      "https://github.com/org/app.git · New worktree from origin/trunk · src"
    )
    expect(choose(runtime, null)).toBeUndefined()
    expect(choose(runtime, "other")).toBeUndefined()
  }
  expect(choose("docker")?.detail).toContain("New worktree")
  expect(choose("agentsubstrate")).toBeUndefined()
  expect(choose("docker", "agentsubstrate")).toBeUndefined()
})
