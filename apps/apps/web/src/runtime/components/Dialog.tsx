import { useTheme } from "@openuidev/react-components"
import { defineComponent, reactive, useStateField } from "@openuidev/react-lang"
import { CircleAlert, X } from "lucide-react"
import { useEffect, useId, useLayoutEffect, useMemo, useRef } from "react"
import { createPortal } from "react-dom"
import { z } from "zod/v4"
import { AppRuntimeContext, children, useAppRuntime } from "./shared"

const DialogSchema = z.object({
  title: z.string(),
  open: reactive(z.boolean()),
  children,
  size: z.enum(["sm", "md", "lg"]).optional(),
})

// A sheet is not the browser's modal dialog. That one makes everything
// outside itself inert, and OpenUI's kits draw a Select's menu, a
// DatePicker's calendar and a Popover's panel in the page's body: in a
// modal sheet each was drawn behind the sheet and could not be pressed. A
// sheet is drawn in the body too, and is modal by hand: what was in the
// body when it opened is inert while it is open, and what a control in it
// opens there afterwards is not.

/** How many open sheets hold each of the body's elements inert. */
const held = new Map<Element, number>()

/** Makes all the body holds but `layer` inert, and returns the undoing. An
 * element something else made inert is left as it is. */
function holdOthers(layer: Element): () => void {
  const others = [...document.body.children].filter(
    (el) => el !== layer && (held.has(el) || !el.hasAttribute("inert"))
  )
  for (const el of others) {
    held.set(el, (held.get(el) ?? 0) + 1)
    el.setAttribute("inert", "")
  }
  return () => {
    for (const el of others) {
      const count = held.get(el) ?? 0
      if (count > 1) {
        held.set(el, count - 1)
        continue
      }
      held.delete(el)
      el.removeAttribute("inert")
    }
  }
}

/** Whether something a control in the sheet opened is drawn over it: a
 * menu, a calendar, a popover's panel, or a sheet opened from this one.
 * Each is put in the body after the sheet, and Escape is its own first. */
function coveredBy(layer: Element): boolean {
  for (let el = layer.nextElementSibling; el; el = el.nextElementSibling)
    if (
      !el.hasAttribute("inert") &&
      !el.matches("script, style, link, template") &&
      el.getClientRects().length > 0
    )
      return true
  return false
}

export const Dialog = defineComponent({
  name: "Dialog",
  props: DialogSchema,
  description:
    "A sheet over the screen for one record's details or a form: it rises from the bottom of a phone and sits in the middle of a wide screen. open is a $variable: true shows it, and its close button, Escape and a tap outside set it false.",
  component: function DialogView({ props, renderNode, statementId }) {
    const id = useId()
    const field = useStateField(statementId || id, props.open)
    const anchor = useRef<HTMLSpanElement>(null)
    const layer = useRef<HTMLDialogElement>(null)
    const sheet = useRef<HTMLDivElement>(null)
    const open = field.value === true
    const close = () => field.setValue(false)
    const closing = useRef(close)
    useEffect(() => {
      closing.current = close
    })
    // The kits' variables are written on a class of the theme, for what
    // is drawn outside the renderer, as this is.
    const { portalThemeClassName } = useTheme()
    useLayoutEffect(() => {
      const el = layer.current
      if (!open || !el) return
      // The theme's light or dark, read where the program placed the
      // sheet: the kits' own panels in the body carry it the same way.
      const mode = anchor.current
        ?.closest("[data-theme]")
        ?.getAttribute("data-theme")
      if (mode) el.dataset.theme = mode
      const before = document.activeElement
      const release = holdOthers(el)
      // The sheet itself takes the focus, not its first control, the
      // close button, which a browser may ring: it is read out by its
      // title and Tab goes on to the close button.
      sheet.current?.focus({ preventScroll: true })
      const onKey = (e: KeyboardEvent) => {
        if (e.key !== "Escape" || e.defaultPrevented) return
        if (!coveredBy(el)) {
          e.preventDefault()
          closing.current()
          return
        }
        // Escape is first for what is drawn over the sheet. OpenUI's
        // calendar does not listen for it, only for a press outside
        // itself, and would hold the sheet open against the keyboard: a
        // sheet still covered once the key has been handled gives it one.
        setTimeout(() => {
          if (!el.isConnected || !coveredBy(el)) return
          for (const type of ["pointerdown", "mousedown"])
            sheet.current?.dispatchEvent(
              new MouseEvent(type, { bubbles: true })
            )
        }, 0)
      }
      document.addEventListener("keydown", onKey)
      return () => {
        document.removeEventListener("keydown", onKey)
        release()
        // Back to what opened it, as a modal dialog of the browser's goes.
        if (before instanceof HTMLElement && before.isConnected)
          before.focus({ preventScroll: true })
      }
    }, [open])
    // A sheet is drawn over everything, the renderer's dock included, so
    // what floats in a sheet floats in the sheet.
    const runtime = useAppRuntime()
    const inside = useMemo(() => ({ ...runtime, dock: null }), [runtime])
    // A program written before the renderer said refusals itself draws a
    // notice of its own with the server's words. Where it has, this
    // sheet's is left out: one refusal is said once. Read off what was
    // drawn, so it is set on the element and not through state.
    const own = useRef<HTMLDivElement>(null)
    const said = useRef<HTMLDivElement>(null)
    useLayoutEffect(() => {
      const notice = said.current
      if (!notice) return
      const drawn = own.current?.textContent ?? ""
      const reasons = runtime.refusals?.reasons ?? []
      notice.hidden =
        reasons.length > 0 && reasons.every((why) => drawn.includes(why))
    })
    return (
      <>
        {/* Where the program placed the sheet: it takes no room. */}
        <span ref={anchor} hidden data-app-sheet-anchor />
        {open &&
          createPortal(
            <dialog
              ref={layer}
              open
              aria-modal="true"
              className={`sa-dialog sa-dialog-${props.size ?? "md"} ${portalThemeClassName}`}
              aria-labelledby={`${id}-title`}
              // A tap on the backdrop lands on the element, not on its sheet.
              onClick={(e) => {
                if (e.target === e.currentTarget) close()
              }}
            >
              <div ref={sheet} className="sa-dialog-sheet" tabIndex={-1}>
                <header className="sa-dialog-head">
                  <h2 id={`${id}-title`} className="sa-dialog-title">
                    {props.title}
                  </h2>
                  <button
                    type="button"
                    className="sa-dialog-close"
                    aria-label="Close"
                    onClick={close}
                  >
                    <X size={18} aria-hidden />
                  </button>
                </header>
                <div className="sa-dialog-body">
                  {runtime.refusals && (
                    // The renderer says a refused write in its dock, which
                    // this sheet covers: the write was most likely made
                    // here.
                    <div
                      ref={said}
                      className="sa-notice sa-notice-danger sa-dialog-refusal"
                      role="alert"
                      data-app-notice="mutation"
                    >
                      <CircleAlert
                        className="sa-notice-icon"
                        size={18}
                        aria-hidden
                      />
                      <div className="sa-notice-text">
                        <strong>That change wasn&apos;t saved</strong>
                        {runtime.refusals.words.map((words, n) => (
                          <span key={n}>{words}</span>
                        ))}
                        <div className="sa-notice-actions">
                          <button
                            type="button"
                            className="sa-notice-dismiss"
                            onClick={runtime.refusals.dismiss}
                          >
                            Dismiss
                          </button>
                        </div>
                      </div>
                    </div>
                  )}
                  <div ref={own} className="sa-dialog-own">
                    <AppRuntimeContext.Provider value={inside}>
                      {renderNode(props.children)}
                    </AppRuntimeContext.Provider>
                  </div>
                </div>
              </div>
            </dialog>,
            document.body
          )}
      </>
    )
  },
})
