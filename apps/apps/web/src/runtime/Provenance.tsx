import {
  readSourceTarget,
  useDataSources,
  type DataSourceQuery,
} from "@openuidev/react-lang"
import { useEffect, useState } from "react"

interface SelectedSource {
  id: string
  prop?: string
  fallbackEl?: Element
}

const INTERACTIVE_SELECTOR =
  'button, a, input, select, textarea, label, [role="button"], [role="combobox"], [role="listbox"], [role="option"], [role="tab"], [role="menuitem"], [contenteditable="true"]'

function escapeAttr(value: string): string {
  return typeof CSS !== "undefined" && typeof CSS.escape === "function"
    ? CSS.escape(value)
    : value.replace(/["\\]/g, "\\$&")
}

function findSourceElement(
  surface: HTMLElement | null,
  selection: SelectedSource | null
): Element | null {
  if (!selection) return null
  if (surface) {
    const id = escapeAttr(selection.id)
    const selector = selection.prop
      ? `[data-openui-source="${id}"][data-openui-prop="${escapeAttr(selection.prop)}"]`
      : `[data-openui-source="${id}"]`
    const found = surface.querySelector(selector)
    if (found) return found
  }
  return selection.fallbackEl?.isConnected ? selection.fallbackEl : null
}

function formatArgValue(val: unknown): string | null {
  if (val === null || val === undefined || val === "") return null
  if (typeof val === "string") return val
  if (typeof val === "number" || typeof val === "boolean") return String(val)
  if (Array.isArray(val)) {
    const items = val
      .map((item) => (typeof item === "string" ? item : JSON.stringify(item)))
      .filter(Boolean)
    return items.length > 0 ? items.join(", ") : null
  }
  return null
}

function summarizeArgs(args: unknown): string {
  if (!args || typeof args !== "object" || Array.isArray(args)) return ""
  const obj = args as Record<string, unknown>
  const parts: string[] = []
  for (const key of [
    "kind",
    "id",
    "metric",
    "property",
    "anchor",
    "date",
    "range",
    "period",
    "bucket",
    "groupBy",
    "reducers",
    "search",
    "orderBy",
    "first",
    "unit",
    "fill",
  ] as const) {
    const formatted = formatArgValue(obj[key])
    if (formatted !== null) parts.push(`${key}: ${formatted}`)
  }
  if (obj.where && typeof obj.where === "object" && !Array.isArray(obj.where)) {
    const active = Object.entries(obj.where as Record<string, unknown>).filter(
      ([, v]) => v !== null && v !== undefined && v !== ""
    )
    if (active.length > 0)
      parts.push(
        `where: ${active.map(([k, v]) => `${k}=${JSON.stringify(v)}`).join(", ")}`
      )
  }
  return parts.join(" · ")
}

function summarizeData(q: DataSourceQuery): string {
  if (q.loading) return "Loading…"
  if (q.data === null) return "null"
  if (q.data && typeof q.data === "object" && !Array.isArray(q.data)) {
    const d = q.data as Record<string, unknown>
    const parts: string[] = []
    if (Array.isArray(d.rows))
      parts.push(`${d.rows.length} ${d.rows.length === 1 ? "row" : "rows"}`)
    if (
      typeof d.count === "number" &&
      d.count !== (d.rows as unknown[])?.length
    )
      parts.push(`${d.count} total`)
    if (typeof d.unit === "string" && d.unit) parts.push(d.unit)
    if (typeof d.from === "string" && typeof d.to === "string")
      parts.push(`${d.from}..${d.to}`)
    if (parts.length > 0) return parts.join(" · ")
  }
  return "Loaded"
}

function formatState(value: unknown): string {
  try {
    return JSON.stringify(value)
  } catch {
    return String(value)
  }
}

function QueryEntry(props: { id: string; query?: DataSourceQuery }) {
  const { id, query } = props
  if (!query)
    return (
      <li className="sa-provenance-item">
        <code>{id}</code>
      </li>
    )
  const summary = summarizeArgs(query.args)
  return (
    <li className="sa-provenance-item">
      <div className="sa-provenance-row">
        <code>
          {id} = Query({query.toolName ?? "?"})
        </code>
        <span className="sa-provenance-meta">{summarizeData(query)}</span>
      </div>
      {summary && <div className="sa-provenance-sub">{summary}</div>}
    </li>
  )
}

/** Interactive "where did this come from" inspect panel for a rendered
 * dashboard inside `<Renderer.Root>`. */
export function Provenance(props: {
  surface: HTMLElement | null
  onClose?: () => void
}) {
  const { surface, onClose } = props
  const sources = useDataSources()
  const [selected, setSelected] = useState<SelectedSource | null>(null)

  const currentSelection =
    selected && sources?.components[selected.id] ? selected : null

  useEffect(() => {
    if (!surface) return
    const onClick = (e: MouseEvent) => {
      const target = e.target
      if (
        !(target instanceof Element) ||
        target.closest("[data-app-provenance]") ||
        target.closest(INTERACTIVE_SELECTOR)
      )
        return
      const hit = readSourceTarget(target, surface)
      if (!hit || !sources?.components[hit.id]) return
      e.preventDefault()
      e.stopPropagation()
      setSelected({
        id: hit.id,
        prop: hit.prop,
        fallbackEl: hit.propElement ?? hit.element,
      })
    }
    let hovered: Element | null = null
    const clearHover = () => {
      if (hovered) {
        hovered.removeAttribute("data-sa-source-hover")
        hovered = null
      }
    }
    const onMove = (e: PointerEvent) => {
      const target = e.target
      if (
        !(target instanceof Element) ||
        target.closest("[data-app-provenance]") ||
        target.closest(INTERACTIVE_SELECTOR)
      ) {
        clearHover()
        return
      }
      const hit = readSourceTarget(target, surface)
      const next =
        hit && sources?.components[hit.id]
          ? (hit.propElement ?? hit.element)
          : null
      if (next === hovered) return
      clearHover()
      if (next) {
        next.setAttribute("data-sa-source-hover", "")
        hovered = next
      }
    }
    surface.addEventListener("click", onClick, true)
    surface.addEventListener("pointermove", onMove)
    surface.addEventListener("pointerleave", clearHover)
    return () => {
      surface.removeEventListener("click", onClick, true)
      surface.removeEventListener("pointermove", onMove)
      surface.removeEventListener("pointerleave", clearHover)
      clearHover()
    }
  }, [surface, sources])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return
      if (currentSelection) setSelected(null)
      else onClose?.()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [currentSelection, onClose])

  const highlighted = findSourceElement(surface, currentSelection)
  useEffect(() => {
    if (!highlighted) return
    highlighted.setAttribute("data-sa-source-selected", "")
    return () => highlighted.removeAttribute("data-sa-source-selected")
  }, [highlighted])

  const comp = currentSelection
    ? sources?.components[currentSelection.id]
    : undefined
  const propSources =
    currentSelection?.prop && comp
      ? comp.props[currentSelection.prop]
      : undefined
  const active = currentSelection?.prop ? propSources : comp

  const queryEntries = Object.entries(sources?.queries ?? {})
  const stateEntries = Object.entries(sources?.state ?? {})

  return (
    <aside
      className="sa-provenance"
      role="region"
      aria-label="Data sources"
      data-app-provenance=""
    >
      <div className="sa-provenance-head">
        <div className="sa-provenance-title">
          {currentSelection ? (
            <>
              Source:{" "}
              <code>
                {currentSelection.id}
                {currentSelection.prop ? `.${currentSelection.prop}` : ""}
              </code>
            </>
          ) : (
            "Data sources"
          )}
        </div>
        <div className="sa-provenance-actions">
          {currentSelection && (
            <button
              type="button"
              className="sa-provenance-btn"
              onClick={() => setSelected(null)}
            >
              All queries
            </button>
          )}
          {onClose && (
            <button
              type="button"
              className="sa-provenance-btn"
              onClick={onClose}
            >
              Close
            </button>
          )}
        </div>
      </div>

      {currentSelection && active ? (
        <div className="sa-provenance-body">
          {propSources?.expr && (
            <p className="sa-provenance-expr">
              Expression: <code>{propSources.expr}</code>
            </p>
          )}
          {active.queries.length > 0 && (
            <div className="sa-provenance-group">
              <div className="sa-provenance-label">Queries</div>
              <ul className="sa-provenance-list">
                {active.queries.map((qId) => (
                  <QueryEntry
                    key={qId}
                    id={qId}
                    query={sources?.queries[qId]}
                  />
                ))}
              </ul>
            </div>
          )}
          {active.via.length > 0 && (
            <div className="sa-provenance-group">
              <div className="sa-provenance-label">Formulas</div>
              <ul className="sa-provenance-list">
                {active.via.map((name) => (
                  <li key={name} className="sa-provenance-item">
                    <code>
                      {name} = {sources?.formulas[name] ?? ""}
                    </code>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {active.state.length > 0 && (
            <div className="sa-provenance-group">
              <div className="sa-provenance-label">Filters &amp; state</div>
              <ul className="sa-provenance-list">
                {active.state.map((name) => (
                  <li key={name} className="sa-provenance-item">
                    <code>
                      {name} = {formatState(sources?.state[name])}
                    </code>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {active.queries.length === 0 &&
            active.via.length === 0 &&
            active.state.length === 0 && (
              <p className="sa-provenance-empty">
                Static value written in the program (not read from records).
              </p>
            )}
        </div>
      ) : (
        <div className="sa-provenance-body">
          <p className="sa-provenance-hint">
            Click any metric, chart, or table below to trace where its data
            comes from.
          </p>
          {queryEntries.length > 0 ? (
            <ul className="sa-provenance-list">
              {queryEntries.map(([qId, q]) => (
                <QueryEntry key={qId} id={qId} query={q} />
              ))}
            </ul>
          ) : (
            <p className="sa-provenance-empty">This program runs no queries.</p>
          )}
          {stateEntries.length > 0 && (
            <div className="sa-provenance-group">
              <div className="sa-provenance-label">
                Active filters &amp; state
              </div>
              <ul className="sa-provenance-list">
                {stateEntries.map(([name, val]) => (
                  <li key={name} className="sa-provenance-item">
                    <code>
                      {name} = {formatState(val)}
                    </code>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </aside>
  )
}
