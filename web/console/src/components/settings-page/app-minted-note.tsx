/** Said beside a form that makes a token, when this console is running in an
 * app: the token it makes ends with the app's sign-in (decision 0344), which
 * a person pasting it into a script has to know before they do. In a browser
 * it says nothing. */

import { useQuery } from "@tanstack/react-query"

import { Callout } from "@/components/ui/callout"
import { tokensQueryOptions } from "@/lib/api/auth"
import { getTokenId } from "@/lib/api/session"
import { appHolding } from "@/lib/app-minted"
import { shortDate } from "@/lib/format"

export function AppMintedNote() {
  const tokens = useQuery(tokensQueryOptions)
  const app = appHolding(tokens.data ?? [], getTokenId())
  if (!app) return null
  const name = app.clientName ? `the ${app.clientName} app` : "an app"
  return (
    <Callout tone="warn" className="p-3 text-sm">
      You’re signed in through {name}. A token you make here stops working when
      you sign out of the app or sign in to it again
      {app.expiresAt && <>, and on {shortDate(app.expiresAt)} at the latest</>}.
      For a token that lasts, open this server in a browser.
    </Callout>
  )
}
