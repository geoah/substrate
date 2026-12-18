import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { AppRenderer, type ProgramError, type ToolProvider } from "../runtime"

/** How long a check waits after the renderer's last report before it
 * takes the problems as settled, and how long it waits at most: a query's
 * problem arrives after its read answers. */
const QUIET_MS = 900
const LONGEST_MS = 6000

/** Where a check draws: in the page, so the renderer runs as it does for
 * the owner, but off screen and out of reach. */
const offscreen =
  "pointer-events-none fixed top-0 -left-[10000px] h-[800px] w-[960px] overflow-hidden opacity-0"

interface Job {
  key: number
  program: string
  resolve: (errors: ProgramError[]) => void
  errors: ProgramError[]
  ready: boolean
  quiet?: ReturnType<typeof setTimeout>
  longest?: ReturnType<typeof setTimeout>
}

/** A check of one program at a time: it is drawn off screen with the same
 * tools as the preview, and its problems answered once the renderer has
 * gone quiet. A later check answers the one before it with what it had. */
export function useProgramCheck(
  toolProvider: ToolProvider,
  library?: string
): {
  check: (program: string) => Promise<ProgramError[]>
  element: ReactNode
} {
  const [job, setJob] = useState<{ key: number; program: string } | null>(null)
  const current = useRef<Job | null>(null)
  const seq = useRef(0)

  const finish = useCallback((j: Job) => {
    if (current.current !== j) return
    clearTimeout(j.quiet)
    clearTimeout(j.longest)
    current.current = null
    setJob(null)
    j.resolve(j.errors)
  }, [])

  const scheduleQuiet = useCallback(
    (j: Job) => {
      clearTimeout(j.quiet)
      j.quiet = setTimeout(() => finish(j), QUIET_MS)
    },
    [finish]
  )

  const check = useCallback(
    (program: string) =>
      new Promise<ProgramError[]>((resolve) => {
        const before = current.current
        if (before) finish(before)
        const j: Job = {
          key: ++seq.current,
          program,
          resolve,
          errors: [],
          ready: false,
        }
        current.current = j
        j.longest = setTimeout(() => finish(j), LONGEST_MS)
        setJob({ key: j.key, program })
      }),
    [finish]
  )

  const onReady = useCallback(() => {
    const j = current.current
    if (!j || j.ready) return
    j.ready = true
    scheduleQuiet(j)
  }, [scheduleQuiet])

  const onErrors = useCallback(
    (errors: ProgramError[]) => {
      const j = current.current
      if (!j) return
      j.errors = errors
      if (j.ready) scheduleQuiet(j)
    },
    [scheduleQuiet]
  )

  useEffect(
    () => () => {
      const j = current.current
      if (j) finish(j)
    },
    [finish]
  )

  const element = job ? (
    <div aria-hidden inert className={offscreen} data-program-check="">
      <AppRenderer
        key={job.key}
        program={job.program}
        library={library}
        toolProvider={toolProvider}
        allowRemoteImages={false}
        onReady={onReady}
        onErrors={onErrors}
      />
    </div>
  ) : null
  return { check, element }
}

const UNSET = Symbol("unset")

/** The problems of a program as the owner types it, drawn off screen: `[]`
 * while none is found. */
export function useLiveProblems(
  program: string,
  toolProvider: ToolProvider,
  library?: string,
  delayMs = 400
): { problems: ProgramError[]; checking: boolean; element: ReactNode } {
  const [settled, setSettled] = useState(program)
  const [readyFor, setReadyFor] = useState<string | undefined | symbol>(UNSET)
  const [found, setFound] = useState<{
    program: string
    problems: ProgramError[]
  }>({ program, problems: [] })
  useEffect(() => {
    const t = setTimeout(() => setSettled(program), delayMs)
    return () => clearTimeout(t)
  }, [program, delayMs])
  const onReady = useCallback(() => setReadyFor(library), [library])
  const onErrors = useCallback(
    (problems: ProgramError[]) => setFound({ program: settled, problems }),
    [settled]
  )
  const ready = readyFor === library
  const problems = found.program === settled ? found.problems : []
  const element = settled.trim() ? (
    <div aria-hidden inert className={offscreen} data-program-check="">
      <AppRenderer
        key={settled}
        program={settled}
        library={library}
        toolProvider={toolProvider}
        allowRemoteImages={false}
        onReady={onReady}
        onErrors={onErrors}
      />
    </div>
  ) : null
  return {
    problems,
    checking: settled !== program || (Boolean(settled.trim()) && !ready),
    element,
  }
}
