/** The tinting engine, isolated so the shiki bundle loads lazily: callers
 * import this module with `import()` and nothing else pulls it into the main
 * chunk. The theme is shiki's css-variables theme, so every color rides
 * `--shiki-*` variables defined next to the app tokens in `index.css` — the
 * tint follows light/dark for free (rule 10). */

// The fine-grained core: only the grammars below and the lightweight JS regex
// engine ship — the full `shiki` entry would bundle every language.
import {
  createCssVariablesTheme,
  createHighlighterCore,
  type HighlighterCore,
  type LanguageRegistration,
  type ThemedToken,
} from "shiki/core"
import { createJavaScriptRegexEngine } from "shiki/engine/javascript"
import json from "shiki/langs/json.mjs"
import yaml from "shiki/langs/yaml.mjs"

/** The grammars the console ships: YAML for a manifest, JSON for a tool call's
 * request and response. A language outside this set is a build-time error, not
 * a runtime one. */
export type CodeLang = "yaml" | "json"

let highlighterPromise: Promise<HighlighterCore> | null = null

function highlighter(): Promise<HighlighterCore> {
  return (highlighterPromise ??= createHighlighterCore({
    themes: [
      createCssVariablesTheme({
        name: "css-variables",
        variablePrefix: "--shiki-",
        fontStyle: true,
      }),
    ],
    langs: [yaml, json],
    engine: createJavaScriptRegexEngine(),
  }))
}

export interface CodeToken {
  content: string
  color?: string
  italic: boolean
}

function mapTokens(tokens: ThemedToken[][]): CodeToken[][] {
  return tokens.map((line) =>
    line.map((token) => ({
      content: token.content,
      color: token.color,
      // The css-variables theme carries no comment italics; rule 10 wants
      // them, so the variable name doubles as the signal.
      italic:
        Boolean((token.fontStyle ?? 0) & 1) ||
        (token.color?.includes("token-comment") ?? false),
    }))
  )
}

export async function tokenize(
  source: string,
  lang: CodeLang
): Promise<CodeToken[][]> {
  const hl = await highlighter()
  const { tokens } = hl.codeToTokens(source, { lang, theme: "css-variables" })
  return mapTokens(tokens)
}

type LangLoader = () => Promise<{ default: LanguageRegistration[] }>

const EXTENSION_LOADERS: ReadonlyArray<{
  test: (base: string, ext: string) => boolean
  lang: string
  load: LangLoader
}> = [
  {
    test: (_b, ext) => ext === ".go",
    lang: "go",
    load: () => import("shiki/langs/go.mjs"),
  },
  {
    test: (_b, ext) => ext === ".ts" || ext === ".mts" || ext === ".cts",
    lang: "typescript",
    load: () => import("shiki/langs/typescript.mjs"),
  },
  {
    test: (_b, ext) => ext === ".tsx",
    lang: "tsx",
    load: () => import("shiki/langs/tsx.mjs"),
  },
  {
    test: (_b, ext) => ext === ".js" || ext === ".mjs" || ext === ".cjs",
    lang: "javascript",
    load: () => import("shiki/langs/javascript.mjs"),
  },
  {
    test: (_b, ext) => ext === ".jsx",
    lang: "jsx",
    load: () => import("shiki/langs/jsx.mjs"),
  },
  {
    test: (base, ext) =>
      ext === ".py" ||
      ext === ".bzl" ||
      base === "BUILD" ||
      base === "BUILD.bazel" ||
      base === "WORKSPACE" ||
      base === "MODULE.bazel",
    lang: "python",
    load: () => import("shiki/langs/python.mjs"),
  },
  {
    test: (_b, ext) => ext === ".yaml" || ext === ".yml",
    lang: "yaml",
    load: () => import("shiki/langs/yaml.mjs"),
  },
  {
    test: (_b, ext) => ext === ".json" || ext === ".jsonc",
    lang: "json",
    load: () => import("shiki/langs/json.mjs"),
  },
  {
    test: (_b, ext) => ext === ".sh" || ext === ".bash" || ext === ".zsh",
    lang: "bash",
    load: () => import("shiki/langs/bash.mjs"),
  },
  {
    test: (_b, ext) => ext === ".md" || ext === ".mdx",
    lang: "markdown",
    load: () => import("shiki/langs/markdown.mjs"),
  },
  {
    test: (_b, ext) => ext === ".sql",
    lang: "sql",
    load: () => import("shiki/langs/sql.mjs"),
  },
  {
    test: (_b, ext) => ext === ".css",
    lang: "css",
    load: () => import("shiki/langs/css.mjs"),
  },
  {
    test: (_b, ext) => ext === ".html" || ext === ".htm",
    lang: "html",
    load: () => import("shiki/langs/html.mjs"),
  },
  {
    test: (_b, ext) => ext === ".toml",
    lang: "toml",
    load: () => import("shiki/langs/toml.mjs"),
  },
  {
    test: (_b, ext) => ext === ".rs",
    lang: "rust",
    load: () => import("shiki/langs/rust.mjs"),
  },
  {
    test: (_b, ext) => ext === ".swift",
    lang: "swift",
    load: () => import("shiki/langs/swift.mjs"),
  },
  {
    test: (_b, ext) => ext === ".kt" || ext === ".kts",
    lang: "kotlin",
    load: () => import("shiki/langs/kotlin.mjs"),
  },
  {
    test: (base) => base === "Dockerfile" || base.startsWith("Dockerfile."),
    lang: "dockerfile",
    load: () => import("shiki/langs/dockerfile.mjs"),
  },
]

const loadedLangs = new Map<string, Promise<boolean>>()

function languageForPath(filePath: string) {
  const slash = filePath.lastIndexOf("/")
  const base = slash >= 0 ? filePath.slice(slash + 1) : filePath
  const dot = base.lastIndexOf(".")
  const ext = dot > 0 ? base.slice(dot).toLowerCase() : ""
  return EXTENSION_LOADERS.find((entry) => entry.test(base, ext))
}

async function ensureLanguage(
  hl: HighlighterCore,
  lang: string,
  load: LangLoader
): Promise<boolean> {
  if (hl.getLoadedLanguages().includes(lang)) return true
  let pending = loadedLangs.get(lang)
  if (!pending) {
    pending = load()
      .then((mod) => hl.loadLanguage(mod.default))
      .then(() => true)
      .catch(() => {
        loadedLangs.delete(lang)
        return false
      })
    loadedLangs.set(lang, pending)
  }
  return pending
}

/** Lazy syntax highlighting for arbitrary source lines keyed by file path.
 * Returns null for unrecognized extensions or when the grammar cannot load,
 * so callers keep plain text cleanly with zero layout shift. */
export async function highlightLines(
  lines: string[],
  filePath: string
): Promise<CodeToken[][] | null> {
  if (!lines.length) return []
  const match = languageForPath(filePath)
  if (!match) return null
  try {
    const hl = await highlighter()
    const ready = await ensureLanguage(hl, match.lang, match.load)
    if (!ready) return null
    const { tokens } = hl.codeToTokens(lines.join("\n"), {
      lang: match.lang,
      theme: "css-variables",
    })
    return mapTokens(tokens)
  } catch {
    return null
  }
}
