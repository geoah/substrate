import { createContext, useContext } from "react"

import { sandboxCall } from "@/lib/sandbox"

/** The connections this server holds as environments. A call names the
 * connection it went to, and only one of these has the sandbox's tools. */
export const SandboxIdsContext = createContext<ReadonlySet<string>>(new Set())

/** What a call did, where it went to an environment (sandboxCall). */
export function useSandboxCall() {
  const ids = useContext(SandboxIdsContext)
  return (callable?: string) => sandboxCall(callable, ids)
}
