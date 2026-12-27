import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { RouterProvider, type HistoryState } from "@tanstack/react-router"

import "./index.css"
import { ThemeProvider } from "@/components/theme-provider"
import { Toaster } from "@/components/ui/toast"
import {
  appHoldsSession,
  getRepository,
  getTokenId,
  restoreSession,
  retireStoredSession,
  setSessionChangedHandler,
  setUnauthorizedHandler,
} from "@/lib/api/session"
import { setActorDirectory } from "@/lib/actor-directory"
import { forgetHeldBlobs } from "@/lib/api/blobs"
import { forgetUnitGraphs } from "@/lib/api/units"
import { rememberKindLabels } from "@/lib/kind-names"
import { resetUnsent } from "@/lib/unsent-messages"
import { forgetRecoveries, restartRefusedWalks } from "@/lib/api/compacted"
import { resumeReads, retryDelay, retryRead } from "@/lib/api/retry"
import { returnAfterExpiry } from "@/lib/return-path"
import { applySiteBranding, loadSite } from "@/lib/site"
import { preventPinchZoom } from "@/lib/no-zoom"
import { reloadOnStaleChunk } from "@/lib/stale-chunks"
import { bootstrapNativeShell } from "@/lib/shell"
import { SignedOut } from "@/pages/signed-out"
import { router } from "@/router"

// Fetch native shell info and any native-held session from the origin-gated
// bridge before any session check or app mount runs.
await bootstrapNativeShell()

// A tab left open across a deploy asks for chunks the server no longer has;
// one reload picks up the new build.
reloadOnStaleChunk(window)

preventPinchZoom(window)

// The Apple app holds the sign-in; a token this page kept before it did is
// revoked, not left live.
await restoreSession()
void retireStoredSession()

// A deployment that sets a site names the tab after it and puts its logo in
// the tab; one without keeps the substrate's.
void loadSite().then((site) => applySiteBranding(site))

// An app's approval request is the only path resumed after expiry.
setUnauthorizedHandler(() => {
  void router.navigate({
    to: "/login",
    search: { redirect: returnAfterExpiry(window.location.pathname) },
    replace: true,
    reloadDocument: !appHoldsSession(),
    ignoreBlocker: true,
  })
})

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      // Definitive answers (auth, not found, validation) don't improve on
      // retry; a network interruption can outlast a brief server refusal.
      retry: retryRead,
      retryDelay,
    },
  },
})

// A later page the server can no longer resume (`410 compacted`) starts its
// list over from the first page, once a minute per query, instead of
// failing it.
restartRefusedWalks(queryClient)
resumeReads(queryClient)

const root = createRoot(document.getElementById("root")!)

// One signed-in document owns the router, query client and editors. Never
// mount another sign-in over them: even a paused mutation or an editor's
// cleanup could otherwise run later with the next sign-in's bearer.
setSessionChangedHandler((change) => {
  queryClient.clear()
  forgetRecoveries()
  if (change === "renamed") return renderConsole()
  forgetHeldBlobs()
  forgetUnitGraphs()
  resetUnsent()
  rememberKindLabels([])
  setActorDirectory([])
  if (change === "local") return
  if (appHoldsSession()) {
    if (typeof change === "object")
      void router.navigate({ to: "/login", replace: true })
    return
  }
  document.title = "Substrate"
  if (typeof change === "object") {
    root.render(<SignedOut {...change} />)
    return
  }
  if (change === "external") {
    // A synchronous storage check can run during a React render.
    document.documentElement.hidden = true
    queueMicrotask(() => {
      root.unmount()
      window.location.replace("/login")
    })
  } else root.unmount()
})

// A history entry can carry a record id, search terms or a filter. Keep
// Back/Forward usable within a sign-in without replaying an old entry into
// another. The router checks the stamp before opening any route.
router.subscribe("onRendered", () => {
  const id = getTokenId()
  const state = window.history.state as HistoryState | null
  if (id && state?.consoleToken !== id) {
    window.history.replaceState({ ...state, consoleToken: id }, "")
  }
})

function renderConsole() {
  root.render(
    <StrictMode key={getRepository()}>
      <ThemeProvider>
        <QueryClientProvider client={queryClient}>
          {/* first-party Toast, mounted once — the MR verdicts are the only
            writers today. The nuqs adapter is the router's InnerWrap
            (router.tsx): it needs the router's context. */}
          <Toaster>
            <RouterProvider router={router} />
          </Toaster>
        </QueryClientProvider>
      </ThemeProvider>
    </StrictMode>
  )
}

renderConsole()
