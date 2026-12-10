import type { OpenUIError } from "@openuidev/react-lang"

/** One problem the renderer found in a program, as OpenUI reports it:
 * where it came from (`parser`, `runtime`, `query`, `mutation`), a code,
 * the words, and the statement, component and tool it names. A `warning`
 * severity is a program that still draws. */
export type ProgramError = OpenUIError

/** Whether any of the problems stops the program drawing as written:
 * every one but a warning. */
export function hasBlockingErrors(errors: readonly ProgramError[]): boolean {
  return errors.some((e) => e.severity !== "warning")
}

/** The problems as lines a model can act on, one per problem: what a build
 * sends back to the builder. */
export function describeProgramErrors(errors: readonly ProgramError[]): string {
  return errors
    .map((e) => {
      const at = [
        e.statementId && `statement ${e.statementId}`,
        e.component && `component ${e.component}`,
        e.path && `prop ${e.path}`,
        e.toolName && `tool ${e.toolName}`,
      ]
        .filter(Boolean)
        .join(", ")
      const hint = e.hint ? ` (${e.hint})` : ""
      return `- [${e.source}/${e.code}]${at ? ` ${at}:` : ""} ${e.message}${hint}`
    })
    .join("\n")
}

/** Whether the problem leaves nothing drawn: a response the parser could
 * not read, or no root to draw from. */
export function isFatal(error: ProgramError): boolean {
  if (error.code === "parse-failed" || error.code === "parse-exception")
    return true
  return error.code === "no-root" && error.severity !== "warning"
}
