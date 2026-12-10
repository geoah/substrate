import { cx } from "@substrate/react"
import { Check, CircleAlert, TriangleAlert } from "lucide-react"
import { hasBlockingErrors, type ToolProvider } from "../runtime"
import { useLiveProblems } from "./ProgramCheck"
import { sameProgram } from "./program"

/** The program as text the owner may change: its problems as they type,
 * Save and Revert. While the builder writes, it shows what has arrived
 * and cannot be edited. */
export function CodePane(props: {
  /** What the box holds. */
  draft: string
  onDraft: (text: string) => void
  /** The working program, which Revert goes back to. */
  working: string
  /** The builder is writing: the box shows its program, read only. */
  streaming: boolean
  readOnly: boolean
  toolProvider: ToolProvider
  /** The library the program is written in, as the app's record names
   * it. */
  library?: string
  onSave: (program: string) => void
}) {
  const live = useLiveProblems(
    props.readOnly ? "" : props.draft,
    props.toolProvider,
    props.library
  )
  const changed = !sameProgram(props.draft, props.working)
  const blocking = hasBlockingErrors(live.problems)
  const lines = props.draft.split("\n").length

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3">
      <div className="relative flex min-h-0 flex-1 overflow-hidden rounded-[10px] bg-fill">
        <div
          aria-hidden
          className="pointer-events-none overflow-hidden py-3 pr-2 pl-3 text-right font-mono text-[13px] leading-[1.55] text-tertiary select-none"
        >
          {Array.from({ length: lines }, (_, i) => (
            <div key={i}>{i + 1}</div>
          ))}
        </div>
        <label htmlFor="program-text" className="sr-only">
          Program
        </label>
        <textarea
          id="program-text"
          value={props.draft}
          onChange={(e) => props.onDraft(e.target.value)}
          readOnly={props.readOnly}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          wrap="off"
          onScroll={(e) => {
            const gutter = e.currentTarget.previousElementSibling
              ?.previousElementSibling as HTMLElement | null
            if (gutter) gutter.scrollTop = e.currentTarget.scrollTop
          }}
          placeholder="The program appears here once the builder writes it."
          className="min-h-0 flex-1 resize-none bg-transparent py-3 pr-3 font-mono text-[13px] leading-[1.55] outline-none placeholder:font-sans placeholder:text-tertiary"
        />
      </div>

      {props.readOnly ? (
        <p className="text-[13px] text-secondary">
          {props.streaming
            ? "The builder is writing. You can edit once it is done."
            : "The builder is working. You can edit once it is done."}
        </p>
      ) : (
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div className="min-w-0 flex-1" aria-live="polite">
            {!props.draft.trim() ? null : live.checking ? (
              <p className="text-[13px] text-secondary">Checking…</p>
            ) : live.problems.length === 0 ? (
              <p className="flex items-center gap-1.5 text-[13px] text-secondary">
                <Check className="size-3.5 text-ok" aria-hidden />
                No problems
              </p>
            ) : (
              <div>
                <p className="text-[13px] font-semibold">
                  {live.problems.length === 1
                    ? "1 problem"
                    : `${live.problems.length} problems`}
                </p>
                <ul className="mt-1 max-h-32 space-y-1 overflow-y-auto">
                  {live.problems.map((p, i) => (
                    <li
                      key={i}
                      className="flex gap-1.5 text-[13px] break-words"
                    >
                      {p.severity === "warning" ? (
                        <TriangleAlert
                          className="mt-0.5 size-3.5 shrink-0 text-warn"
                          aria-label="Warning"
                        />
                      ) : (
                        <CircleAlert
                          className="mt-0.5 size-3.5 shrink-0 text-danger"
                          aria-label="Problem"
                        />
                      )}
                      <span>
                        {p.statementId && (
                          <span className="font-mono text-secondary">
                            {p.statementId}:{" "}
                          </span>
                        )}
                        {p.message}
                        {p.hint && (
                          <span className="text-secondary"> {p.hint}</span>
                        )}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {changed && blocking && !live.checking && (
              <p className="mt-1 text-[13px] text-secondary">
                Save waits until the program draws without problems, so the
                working app is never replaced by a broken one.
              </p>
            )}
          </div>
          <div className="flex shrink-0 gap-2">
            <button
              type="button"
              disabled={!changed}
              onClick={() => props.onDraft(props.working)}
              className="h-9 rounded-full px-4 text-[15px] text-accent-text hover:bg-fill disabled:opacity-40"
            >
              Revert
            </button>
            <button
              type="button"
              disabled={
                !changed || blocking || live.checking || !props.draft.trim()
              }
              onClick={() => props.onSave(props.draft)}
              className={cx(
                "h-9 rounded-full bg-accent px-4 text-[15px] font-semibold text-white disabled:opacity-40"
              )}
            >
              Save
            </button>
          </div>
        </div>
      )}
      {live.element}
    </div>
  )
}
