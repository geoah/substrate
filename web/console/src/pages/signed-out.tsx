import { useEffect, useState } from "react"

import { Callout } from "@/components/ui/callout"
import type { Logout } from "@/lib/api/session"

/** This page needs neither the router that held the old view nor a network
 * connection. A fresh document owns the next sign-in. */
export function SignedOut({ revocation, loginHint }: Logout) {
  const [unconfirmed, setUnconfirmed] = useState(false)
  const login = loginHint
    ? `/login?login_hint=${encodeURIComponent(loginHint)}`
    : "/login"
  useEffect(() => {
    // No record path or search terms from the page just left, even offline.
    window.history.replaceState(null, "", login)
    let live = true
    void revocation.then((confirmed) => {
      if (!live) return
      if (confirmed) window.location.replace(login)
      else setUnconfirmed(true)
    })
    return () => {
      live = false
    }
  }, [login, revocation])

  return (
    <main className="mx-auto flex min-h-svh max-w-md flex-col justify-center gap-4 px-4">
      <h1 className="text-2xl font-semibold tracking-tight">
        Signed out of this browser
      </h1>
      {unconfirmed ? (
        <>
          <Callout tone="warn" role="alert">
            The server didn’t confirm sign-out. This token may still work. When
            you’re online, sign in again and use Sign out everywhere in Settings
            to end all sign-ins.
          </Callout>
          <a
            className="font-medium text-primary-text underline-offset-4 hover:underline"
            href={login}
          >
            Sign in again
          </a>
        </>
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          Waiting for the server to confirm sign-out…
        </p>
      )}
    </main>
  )
}
