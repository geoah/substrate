import { ProblemBox } from "@substrate/react"
import { BUILDER_ROWS, rowLabel, useProviderKey } from "./providers"

/** The rows the builder runs on, as a sentence: "Anthropic, OpenAI or
 * Gemini". */
function rowList(): string {
  const labels = BUILDER_ROWS.map(rowLabel)
  return labels.length < 2
    ? labels.join("")
    : `${labels.slice(0, -1).join(", ")} or ${labels[labels.length - 1]}`
}

/** The note that the builder cannot run: none of the provider rows it runs
 * on has a key. Nothing while the read is out or when a key is there. */
export function NoProviderKey(props: { className?: string }) {
  const has = useProviderKey()
  if (has !== false) return null
  return (
    <div className={props.className}>
      <div className="overflow-hidden rounded-[10px] bg-card">
        <ProblemBox
          tone="caution"
          title="No AI provider has a key"
          message={`Building an app needs a key for ${rowList()}, whichever you use: add it in your substrate's console, under Providers. Your apps still open without one.`}
        />
      </div>
    </div>
  )
}
