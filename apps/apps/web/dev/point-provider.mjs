#!/usr/bin/env node
// Points one repository's `anthropic` provider row at the scripted model in
// dev/fake-provider.mjs, or puts it back as the substrate seeds it.
//
//   SUBSTRATE_TOKEN=… node dev/point-provider.mjs fake   # wire openai, :8132
//   SUBSTRATE_TOKEN=… node dev/point-provider.mjs back   # wire anthropic, no key
//
// The token is a full one of the repository whose row moves (the one
// `substratectl login` writes, or a registration's). SUBSTRATE_URL is the
// substrate (http://localhost:8131), PROVIDER_ROW another row's id, and
// FAKE_PROVIDER_URL the fake's base (http://127.0.0.1:8132/v1). The
// substrate reaches the fake only where its egress allows loopback
// (SUBSTRATE_EGRESS_ALLOW=127.0.0.0/8 on the dev server).
//
// `back` writes the seeded row's transport and clears the key, so a key the
// owner had written before `fake` is gone: write it again in the console.

const SERVER_URL = process.env.SUBSTRATE_URL || "http://localhost:8131"
const TOKEN = process.env.SUBSTRATE_TOKEN
const ROW = process.env.PROVIDER_ROW || "anthropic"
const FAKE_URL = process.env.FAKE_PROVIDER_URL || "http://127.0.0.1:8132/v1"

const WHERE = {
  fake: { wire: "openai", baseURL: FAKE_URL, apiKey: "fake-provider" },
  // The seeded anthropic row: the SDK resolves "v1/messages" against the
  // base, so its trailing slash is load-bearing.
  back: {
    wire: "anthropic",
    baseURL: "https://api.anthropic.com/",
    apiKey: null,
  },
}

const to = process.argv[2]
if (!(to in WHERE) || !TOKEN) {
  console.error(
    "usage: SUBSTRATE_TOKEN=<a full token> node dev/point-provider.mjs fake|back"
  )
  process.exit(2)
}

const res = await fetch(
  new URL(
    `/api/v1/substrate.reamde.dev/llm/provider/${encodeURIComponent(ROW)}`,
    SERVER_URL
  ),
  {
    method: "PATCH",
    headers: {
      authorization: `Bearer ${TOKEN}`,
      "content-type": "application/json",
    },
    body: JSON.stringify({ properties: WHERE[to] }),
  }
)
const body = await res.text()
if (!res.ok) {
  console.error(`the substrate answered ${res.status}: ${body}`)
  process.exit(1)
}
const props = JSON.parse(body).properties ?? {}
console.log(
  `${ROW}: wire ${props.wire}, ${props.baseURL}, key ${props.apiKey ? "set" : "none"}`
)
