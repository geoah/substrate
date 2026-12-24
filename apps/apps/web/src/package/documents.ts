import {
  DEFAULT_LIBRARY,
  LIBRARY_IDS,
  LIBRARY_META,
  type LibraryId,
} from "../runtime"
import { CHOOSER_PROMPT, builderPrompt } from "./builder"

/** A vocabulary document as `POST /api/v1/vocabulary/apply` takes it: the
 * envelope's `kind`, `metadata.id` and `data`. */
export interface VocabularyDocument {
  kind: string
  metadata: { id: string }
  data: Record<string, unknown>
}

/** The package Substrate Apps keeps in the repository's local namespace.
 * A request for `full` installs no published package, so the app applies
 * its own under `~`, which a full token may declare. */
export const PACKAGE_ID = "~/apps"

/** The kind of one app the owner built. */
export const APP_KIND = "~/apps/app"

/** The kind of the copy of an app's program its builder changes, kept
 * under the app's id. A builder is granted this kind and not the app's, so
 * what runs is only ever a program the app checked and saved itself. */
export const DRAFT_KIND = "~/apps/draft"

/** The agent that writes a program in each library, which the Build
 * screen chats with: one builder per library, since a builder's prompt is
 * that library's own and the three share component names that mean
 * different things. Their documents join `packageDocuments()`. */
export const BUILDER_AGENTS: Readonly<Record<LibraryId, string>> = {
  "openui-intelligent": "~/apps/builder",
  "openui-dashboard": "~/apps/dashboards",
}

/** The app builder, the one a record that names no library is built by. */
export const BUILDER_AGENT_ID = BUILDER_AGENTS[DEFAULT_LIBRARY]

/** What a builder may spend in a day, in US cents. A continued chat counts
 * its whole thread against the cap once a turn of it finishes in the
 * window, and an app has one chat for as long as it is changed: at 5
 * dollars, the eleventh request of one app's chat was the last the owner
 * could make that day. The owner lowers or raises it with an
 * `llm/agentoverride` record, or in the console. */
export const BUILDER_SPEND_CENTS_PER_DAY = 2000

/** The agent that picks the library a new app is drawn with. */
export const CHOOSER_AGENT_ID = "~/apps/chooser"

export const PACKAGE_KIND = "substrate.reamde.dev/core/package"
export const KIND_KIND = "substrate.reamde.dev/core/kind"
export const AGENT_KIND = "substrate.reamde.dev/core/agent"

/** Light metadata for every document of `~/apps`, so Set up lists what it
 * installs without loading any OpenUI component library first. */
export const PACKAGE_DOCUMENT_SUMMARIES: ReadonlyArray<{
  kind: string
  id: string
}> = [
  { kind: PACKAGE_KIND, id: PACKAGE_ID },
  { kind: KIND_KIND, id: APP_KIND },
  { kind: KIND_KIND, id: DRAFT_KIND },
  { kind: AGENT_KIND, id: CHOOSER_AGENT_ID },
  ...LIBRARY_IDS.map((id) => ({ kind: AGENT_KIND, id: BUILDER_AGENTS[id] })),
]

/** The seeded model records the builders run on, best first: one per
 * seeded provider row, so they run for an owner who keyed any one of them.
 * A thread stays on the model it began on. */
export const BUILDER_MODELS = [
  "anthropic:claude-opus-5-5",
  "openai:gpt-6.2-sol",
  "gemini:gemini-2.5-pro",
]

/** The seeded model records the chooser runs on: each row's small model,
 * which answers one word in about a second for a fraction of a cent. */
export const CHOOSER_MODELS = [
  "anthropic:claude-haiku-5-5",
  "openai:gpt-6.1-terra",
  "gemini:gemini-2.5-flash",
]

// One short sentence each, 200 characters at most: the server holds an
// agent's description to that, since it is the agent's card wherever
// another agent may call it.
const DESCRIPTIONS: Readonly<Record<LibraryId, string>> = {
  "openui-intelligent":
    "Builds and changes the owner's Substrate Apps: declares the collection an app needs, writes its OpenUI Lang program, and changes it by exact edits to its draft.",
  "openui-dashboard":
    "Builds and changes the owner's dashboards in Substrate Apps: reads the collections one is about, writes its OpenUI Lang program, and changes it by exact edits.",
}

/** One builder agent's document. Its prompt is built here, in the browser,
 * from the library this build draws with, so Set up applies a new prompt
 * whenever the library or the rules change. */
export async function builderDocument(
  library: LibraryId = DEFAULT_LIBRARY
): Promise<VocabularyDocument> {
  // A dashboard only reads, so its builder is given no way to declare.
  const declares = library !== "openui-dashboard"
  return {
    kind: AGENT_KIND,
    metadata: { id: BUILDER_AGENTS[library] },
    data: {
      authority: "~",
      package: "apps",
      // Substrate Apps talks to it over the chat route, which refuses an
      // agent hidden from chat; supporting keeps it behind Show more agents
      // in the console.
      purpose: "supporting",
      description: DESCRIPTIONS[library],
      prompt: await builderPrompt(library),
      runsOn: BUILDER_MODELS,
      params: {
        // Every model on runsOn takes medium. An app is read once and
        // drawn often, but the owner watches it stream, so it thinks less
        // than the architect's high.
        reasoningEffort: "medium",
        // A program runs to several thousand tokens, and a reply cut short
        // is a broken app: the anthropic wire's default is 8192, thinking
        // included. Every model on runsOn writes at least this many.
        maxTokens: 32000,
      },
      tools: [
        { function: "substrate.reamde.dev/core/query" },
        ...(declares
          ? [{ function: "substrate.reamde.dev/core/vocabulary" }]
          : []),
        // A change is exact replacements in the draft, not the program
        // written out again: a 30 KiB program costs minutes and most of a
        // dollar to answer whole.
        { function: "substrate.reamde.dev/core/edit" },
      ],
      permissions: {
        // The draft is internal, which no glob reaches, so it is named.
        reads: { kinds: ["*", DRAFT_KIND] },
        // Declarations under ~ and the draft: it has no write tool, so the
        // one record it changes is a draft's text. The app saves a draft
        // that draws, and what it answers whole.
        writes: declares ? [PACKAGE_KIND, KIND_KIND, DRAFT_KIND] : [DRAFT_KIND],
      },
      budgets: {
        maxTurns: 16,
        maxToolCalls: 32,
        maxParallelTools: 6,
        deadlineSeconds: 600,
        spendCentsPerDay: BUILDER_SPEND_CENTS_PER_DAY,
      },
    },
  }
}

/** The chooser's document: one completion with no tool and no grant,
 * called once when a new app is first asked for. */
export function chooserDocument(): VocabularyDocument {
  return {
    kind: AGENT_KIND,
    metadata: { id: CHOOSER_AGENT_ID },
    data: {
      authority: "~",
      package: "apps",
      purpose: "internal",
      // Called through the call route alone, never chatted with.
      hiddenFromChat: true,
      description:
        "Picks which component library Substrate Apps draws a new app with: answers app or dashboard for the owner's request.",
      prompt: CHOOSER_PROMPT,
      runsOn: CHOOSER_MODELS,
      params: { maxTokens: 2000 },
      budgets: {
        maxTurns: 1,
        deadlineSeconds: 60,
        spendCentsPerDay: 50,
      },
    },
  }
}

/** Every document of `~/apps`, in the order they apply: the package header
 * first, then the app and draft kinds, then the chooser and a builder per
 * library.
 * Whatever is here is what Set up compares against the repository and
 * applies. */
export async function packageDocuments(): Promise<VocabularyDocument[]> {
  return [
    {
      kind: PACKAGE_KIND,
      metadata: { id: PACKAGE_ID },
      data: {
        authority: "~",
        package: "apps",
        version: 1,
        description:
          "Substrate Apps: the small apps, dashboards and pages the owner builds over their own records, each one OpenUI Lang program.",
      },
    },
    {
      kind: KIND_KIND,
      metadata: { id: APP_KIND },
      data: {
        authority: "~",
        package: "apps",
        description:
          "One app, dashboard or page the owner built in Substrate Apps: its OpenUI Lang program, the component library it is written in, and the chat that built it.",
        // Internal keeps the apps out of All data and out of every agent's
        // glob, and every runtime tool refuses an internal kind, so a built
        // app never reaches the apps themselves.
        purpose: "internal",
        names: { singular: "app" },
        displayTemplate: "{name}",
        properties: {
          name: {
            type: "string",
            required: true,
            description: "the app's name, and the record's title",
          },
          description: {
            type: "text",
            description: "one sentence on what the app is for",
          },
          icon: { type: "string", description: "a lucide icon name" },
          program: {
            type: "text",
            required: true,
            description: "the OpenUI Lang program",
          },
          library: {
            type: "string",
            required: true,
            description: `the component library the program is written in: ${LIBRARY_IDS.map((id) => `${id} (${LIBRARY_META[id].label.toLowerCase()})`).join(", ")}`,
          },
          libraryVersion: {
            type: "string",
            required: true,
            description:
              "that library's version, as the build that saved it carried; a program's arguments are positional, so another version may read it differently",
          },
          thread: {
            type: "reference",
            kind: "substrate.reamde.dev/llm/thread",
            description:
              "the chat that built the app, which a change continues",
          },
        },
      },
    },
    {
      kind: KIND_KIND,
      metadata: { id: DRAFT_KIND },
      data: {
        authority: "~",
        package: "apps",
        description:
          "The copy of one app's program that its builder changes, kept under the app's id: Substrate Apps draws it and saves it into the app when it has no problems.",
        // Internal for the reason the app kind is; a builder reaches it
        // because its grant names it.
        purpose: "internal",
        names: { singular: "draft" },
        properties: {
          program: {
            type: "text",
            required: true,
            description:
              "the OpenUI Lang program as the builder was last shown it or last left it",
          },
        },
      },
    },
    chooserDocument(),
    ...(await Promise.all(LIBRARY_IDS.map((id) => builderDocument(id)))),
  ]
}
