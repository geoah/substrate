import { defineComponent, reactive, useStateField } from "@openuidev/react-lang"
import {
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
} from "react"
import { createPortal } from "react-dom"
import { z } from "zod/v4"
import {
  AppRuntimeContext,
  children,
  elementsOf,
  Glyph,
  keyStep,
  reveal,
  textOf,
  useAppRuntime,
  useMore,
} from "./shared"

const TabSchema = z.object({
  label: z.string(),
  children,
  icon: z.string().optional(),
  badge: z.union([z.string(), z.number()]).optional(),
})

export const Tab = defineComponent({
  name: "Tab",
  props: TabSchema,
  description:
    "One tab: its label, what it shows, a lucide icon name (a bar draws it), and a small count beside the label.",
  // Drawn by Tabs, which shows one tab at a time.
  component: () => null,
})

const TabsSchema = z.object({
  tabs: z.array(Tab.ref),
  // Marked on the optional itself: a marker under it is lost, and the
  // prompt would print a plain string where a $variable goes.
  value: reactive(z.string().optional()),
  variant: z.enum(["line", "bar", "pill"]).optional(),
})

/** What Tab stops on. */
const STOPS =
  'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'

export const Tabs = defineComponent({
  name: "Tabs",
  props: TabsSchema,
  description:
    'Views a person switches between, one shown at a time. "bar" is an app\'s main screens, two to five with icons and short labels: a bar of glass floating at the bottom of a phone, at the top of a wide screen, used once, at the root. Inside a screen, "pill" is two to four views as one segmented control, and "line" (default) is for more. value is a $variable holding the open tab\'s label.',
  component: function TabsView({ props, renderNode, statementId }) {
    const id = useId()
    const field = useStateField(statementId || id, props.value)
    const [local, setLocal] = useState<string>()
    const tabs = elementsOf(props.tabs, "Tab")
    const labels = tabs.map((t) => textOf(t.props.label))
    const badges = tabs.map((t) => textOf(t.props.badge))
    const wanted = field.isReactive ? textOf(field.value) : local
    const at = Math.max(0, labels.indexOf(wanted ?? ""))
    const open = (n: number) => {
      const label = labels[n]
      if (label === undefined) return
      if (field.isReactive) field.setValue(label)
      else setLocal(label)
    }
    const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
      const next = keyStep(e, at, tabs.length)
      if (next < 0) return
      e.preventDefault()
      open(next)
      e.currentTarget
        .querySelectorAll<HTMLButtonElement>('[role="tab"]')
        [next]?.focus()
    }
    const runtime = useAppRuntime()
    const { dock, wide, barred } = runtime
    const look =
      props.variant === "bar" || props.variant === "pill"
        ? props.variant
        : "line"
    const bar = look === "bar"
    // A phone's bar floats in the renderer's dock, with whatever else
    // floats there; a wide screen's stays above its screens.
    // One bar is an app's: a second, written inside a screen of the first,
    // stays where it is written.
    const docked = bar && !wide && !!dock && !barred
    const inside = useMemo(
      () => (bar ? { ...runtime, barred: true } : runtime),
      [bar, runtime]
    )

    // The marker under the open tab is placed where that tab was laid
    // out, so a segment may be as wide as its own label and the marker
    // still lands on it, whichever way the text runs. Until it is
    // measured the stylesheet places it for segments of one width.
    const row = useRef<HTMLDivElement>(null)
    const widths = labels.map((l, n) => `${l}\n${badges[n]}`).join("\n\n")
    useLayoutEffect(() => {
      const el = row.current
      if (!el) return
      const all = el.querySelectorAll<HTMLElement>('[role="tab"]')
      const place = () => {
        const tab = all[at]
        if (!tab) return
        el.style.setProperty("--sa-x", `${tab.offsetLeft}px`)
        el.style.setProperty("--sa-w", `${tab.offsetWidth}px`)
        reveal(el, tab)
      }
      place()
      // The marker slides from then on, and not into its first place.
      const settled = requestAnimationFrame(() => {
        el.dataset.placed = ""
      })
      if (typeof ResizeObserver === "undefined")
        return () => cancelAnimationFrame(settled)
      const watch = new ResizeObserver(place)
      watch.observe(el)
      for (const tab of all) watch.observe(tab)
      return () => {
        cancelAnimationFrame(settled)
        watch.disconnect()
      }
    }, [at, widths, look, docked])

    // More tabs than a line holds scroll sideways, and say so at the edge.
    useMore(row, `${look}\n${widths}`)

    const list = tabs.length > 0 && (
      <div
        ref={row}
        role="tablist"
        className={
          bar
            ? docked
              ? "sa-tabbar sa-tabbar-docked sa-glass"
              : "sa-tabbar"
            : look === "pill"
              ? "sa-tabpills"
              : "sa-tablist"
        }
        style={{ "--sa-count": tabs.length, "--sa-at": at } as CSSProperties}
        onKeyDown={onKeyDown}
      >
        {tabs.map((t, n) => (
          <button
            key={n}
            type="button"
            role="tab"
            id={`${id}-tab-${n}`}
            aria-selected={n === at}
            aria-controls={`${id}-panel`}
            tabIndex={n === at ? 0 : -1}
            className="sa-tab"
            // How many letters a crowded track leaves it at least: a
            // short label is never the one cut short.
            style={
              {
                "--sa-len": Math.min(5, labels[n]?.length ?? 0),
              } as CSSProperties
            }
            onClick={() => open(n)}
          >
            {bar && <Glyph name={textOf(t.props.icon)} size={20} />}
            <span className="sa-tab-label">{labels[n]}</span>
            {badges[n] !== "" && (
              <span className="sa-tab-badge">{badges[n]}</span>
            )}
          </button>
        ))}
      </div>
    )
    // A panel of words alone has nothing for Tab to stop on, so a
    // keyboard would pass it by: such a panel is a stop itself. Set on the
    // element and not through state, since it is read off what was drawn.
    const shown = useRef<HTMLDivElement>(null)
    useLayoutEffect(() => {
      const el = shown.current
      if (!el) return
      if (el.querySelector(STOPS)) el.removeAttribute("tabindex")
      else el.tabIndex = 0
    })

    const current = tabs[at]
    const panel = (
      <div
        ref={shown}
        role="tabpanel"
        id={`${id}-panel`}
        aria-labelledby={`${id}-tab-${at}`}
        className="sa-tabpanel"
      >
        <AppRuntimeContext.Provider value={inside}>
          {current ? renderNode(current.props.children) : null}
        </AppRuntimeContext.Provider>
      </div>
    )
    return (
      <div className={`sa-tabs sa-tabs-${look}`}>
        {list && docked ? createPortal(list, dock) : list}
        {panel}
      </div>
    )
  },
})
