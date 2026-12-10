import {
  defineComponent,
  reactive,
  useIsStreaming,
  useStateField,
} from "@openuidev/react-lang"
import { X } from "lucide-react"
import { useId, useRef, useState, type KeyboardEvent } from "react"
import { z } from "zod/v4"
import { textOf } from "./shared"

const TagsSchema = z.object({
  value: reactive(z.array(z.string())),
  label: z.string().optional(),
  // What to offer: other records' values, as a program plucks them, which
  // is a list of each record's own list.
  options: z.array(z.union([z.string(), z.array(z.string())])).optional(),
  placeholder: z.string().optional(),
})

/** How many offers stand under the field at once: a line or two. */
const OFFERS = 8

/** One value as it is kept: its spaces tidied. */
function tidy(value: unknown): string {
  return textOf(value).replace(/\s+/g, " ").trim()
}

/** Values in the order given, each once whatever its capitals: a list
 * however it arrives (a list, lists in a list, or text with commas, which
 * is how a kind without a repeated property keeps several). */
function listOf(value: unknown): string[] {
  const all = Array.isArray(value)
    ? value.flat(2)
    : typeof value === "string"
      ? value.split(",")
      : []
  const seen = new Set<string>()
  const out: string[] = []
  for (const one of all) {
    const text = tidy(one)
    const key = text.toLowerCase()
    if (text === "" || seen.has(key)) continue
    seen.add(key)
    out.push(text)
  }
  return out
}

export const Tags = defineComponent({
  name: "Tags",
  props: TagsSchema,
  description:
    'A field for several values, for a property declared repeated: Tags($tags, "Tags", allBooks.rows.tags). value is a $variable holding a list, [] to start. Enter or a comma adds what was typed, and options (other records\' values) are offered to tap.',
  component: function TagsView({ props, statementId }) {
    const id = useId()
    const field = useStateField(statementId || id, props.value)
    const streaming = useIsStreaming()
    const [typed, setTyped] = useState("")
    const input = useRef<HTMLInputElement>(null)
    const values = listOf(field.value)
    const has = (text: string) =>
      values.some((v) => v.toLowerCase() === text.toLowerCase())
    const add = (text: string) => {
      const one = tidy(text)
      setTyped("")
      if (one !== "" && !has(one)) field.setValue([...values, one])
    }
    const remove = (n: number) => {
      field.setValue(values.filter((_, at) => at !== n))
      input.current?.focus()
    }
    const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
      if (e.key === "Enter" || e.key === ",") {
        // Enter in a field of a form would send the form.
        e.preventDefault()
        add(typed)
      } else if (e.key === "Backspace" && typed === "" && values.length > 0) {
        e.preventDefault()
        remove(values.length - 1)
      }
    }
    const looked = tidy(typed).toLowerCase()
    const offers = listOf(props.options)
      .filter((o) => !has(o) && o.toLowerCase().includes(looked))
      .slice(0, OFFERS)
    const label = textOf(props.label)
    return (
      <div className="sa-tags">
        {label !== "" && (
          <label className="sa-tags-label" htmlFor={`${id}-input`}>
            {label}
          </label>
        )}
        <div
          className="sa-tags-box"
          // A tap anywhere in the box is a tap on the field.
          onClick={(e) => {
            if (e.target === e.currentTarget) input.current?.focus()
          }}
        >
          {values.map((value, n) => (
            <span key={value} className="sa-tag">
              <span className="sa-tag-text">{value}</span>
              <button
                type="button"
                className="sa-tag-remove"
                aria-label={`Remove ${value}`}
                disabled={streaming}
                onClick={() => remove(n)}
              >
                <X size={12} aria-hidden />
              </button>
            </span>
          ))}
          <input
            ref={input}
            id={`${id}-input`}
            className="sa-tags-input"
            value={typed}
            placeholder={values.length === 0 ? textOf(props.placeholder) : ""}
            aria-label={label === "" ? "Add a value" : undefined}
            autoCapitalize="none"
            autoComplete="off"
            enterKeyHint="done"
            disabled={streaming}
            onChange={(e) => {
              const text = e.target.value
              // A comma pasted or typed on a phone, where no key says so.
              if (text.includes(",")) {
                const parts = text.split(",")
                const last = parts.pop() ?? ""
                const more = listOf(parts).filter((p) => !has(p))
                if (more.length) field.setValue([...values, ...more])
                setTyped(last)
              } else setTyped(text)
            }}
            onKeyDown={onKeyDown}
            // What was typed and not entered still counts: a person types
            // a tag and presses Save.
            onBlur={() => {
              if (tidy(typed) !== "") add(typed)
            }}
          />
        </div>
        {offers.length > 0 && (
          <div className="sa-tags-offers" role="group" aria-label="Suggestions">
            {offers.map((offer) => (
              <button
                key={offer}
                type="button"
                className="sa-tag-offer"
                disabled={streaming}
                // The field keeps its focus, so a tap here is not also
                // the end of typing.
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => add(offer)}
              >
                {offer}
              </button>
            ))}
          </div>
        )}
      </div>
    )
  },
})
