import { createContext, useContext } from "react"

import { isSandboxCall, sandboxCall } from "@/lib/sandbox"

/** The connections this server holds as environments. A call names the
 * connection it went to, and only one of these has the sandbox's tools. */
export const SandboxIdsContext = createContext<ReadonlySet<string>>(new Set())

/** Whether a call went to an environment, and the console's words for one that
 * carries no line. */
export function useSandboxCall() {
  const ids = useContext(SandboxIdsContext)
  return (callable?: string) => ({
    sandboxed: isSandboxCall(callable, ids),
    sandbox: sandboxCall(callable, ids),
  })
}
