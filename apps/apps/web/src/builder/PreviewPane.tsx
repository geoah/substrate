import { Spinner } from "@substrate/react"
import { useEffect, useState } from "react"
import { hasProgram } from "../package"
import { AppRenderer, type ToolProvider } from "../runtime"

/** The program drawn as the owner will see it. While it streams, the
 * renderer draws nothing until the statements the root names have
 * arrived, so the pane says it is waiting rather than stand blank. */
export function PreviewPane(props: {
  program: string
  streaming: boolean
  /** The builder is at work, though no program has arrived yet. */
  building: boolean
  toolProvider: ToolProvider
  /** The library the program is written in, as the app's record names
   * it. */
  library?: string
  /** Words for a pane with nothing to draw. */
  empty: { title: string; words?: string }
}) {
  const [box, setBox] = useState<HTMLDivElement | null>(null)
  const drawable = props.program.trim() !== "" && hasProgram(props.program)
  const drawn = useDrawn(drawable ? box : null)

  return (
    <div className="relative min-h-0 flex-1 overflow-auto rounded-[10px]">
      {drawable && (
        <div ref={setBox}>
          <AppRenderer
            program={props.program}
            library={props.library}
            isStreaming={props.streaming}
            toolProvider={props.toolProvider}
          />
        </div>
      )}
      {(!drawable || !drawn) &&
        (props.streaming || props.building ? (
          <Empty
            busy
            title={drawable ? "Drawing the app" : "Waiting for the program"}
            words={
              drawable
                ? "The first screen appears once the builder has written what it shows."
                : "The preview draws as soon as the builder starts writing the app."
            }
          />
        ) : (
          !drawable && <Empty {...props.empty} />
        ))}
    </div>
  )
}

/** Whether the element holds anything drawn: words, a control or a
 * chart. */
function useDrawn(el: HTMLDivElement | null): boolean {
  const [drawn, setDrawn] = useState<{
    el: HTMLDivElement
    drawn: boolean
  } | null>(null)
  useEffect(() => {
    if (!el) return
    const look = () => {
      const now =
        (el.textContent ?? "").trim() !== "" ||
        !!el.querySelector("input, button, select, textarea, svg, img")
      setDrawn((was) =>
        was?.el === el && was.drawn === now ? was : { el, drawn: now }
      )
    }
    const first = requestAnimationFrame(look)
    const watch = new MutationObserver(look)
    watch.observe(el, { childList: true, subtree: true, characterData: true })
    return () => {
      cancelAnimationFrame(first)
      watch.disconnect()
    }
  }, [el])
  return !!el && drawn?.el === el && drawn.drawn
}

function Empty(props: { title: string; words?: string; busy?: boolean }) {
  return (
    <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 px-6 text-center">
      {props.busy && <Spinner className="text-secondary" />}
      <p className="text-[17px] font-semibold">{props.title}</p>
      {props.words && (
        <p className="max-w-sm text-[15px] text-secondary">{props.words}</p>
      )}
    </div>
  )
}
