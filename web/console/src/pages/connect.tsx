import { useState } from "react"
import { useQuery } from "@tanstack/react-query"

import { Fact, Mono, Problem, Warning } from "@/components/authorize/parts"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { useDocumentTitle } from "@/hooks/use-document-title"
import { SUBSTRATE_OAUTH_SOURCE } from "@/lib/api/bundles"
import { oauthConsent } from "@/lib/api/oauth"
import { connectRoute } from "@/router"

export function ConnectPage() {
  const { id } = connectRoute.useParams()
  return <Consent key={id} id={id} />
}

function Consent({ id }: { id: string }) {
  useDocumentTitle("Review connection")
  const [status, setStatus] = useState<
    "ready" | "sending" | "connected" | "cancelled" | "failed"
  >("ready")
  const { data, isError } = useQuery({
    queryKey: ["oauth-consent", id],
    queryFn: ({ signal }) => oauthConsent(id, "review", signal),
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    enabled: status === "ready",
  })

  async function decide(action: "pair" | "confirm" | "cancel") {
    setStatus("sending")
    try {
      const answer = await oauthConsent(id, action)
      if (action === "pair") {
        const url = new URL(answer.url ?? "")
        if (url.protocol !== "https:")
          throw new Error("Unsafe provider address")
        window.location.replace(url.href)
        return
      }
      if (action === "cancel") {
        setStatus("cancelled")
        return
      }
      setStatus("connected")
      const opener = window.opener as Window | null
      if (!opener) return
      // The opener can disappear during consent. The account is connected
      // even if this window has to show the result itself.
      try {
        opener.postMessage(
          { source: SUBSTRATE_OAUTH_SOURCE, ok: true, record: answer.record },
          window.location.origin
        )
        window.close()
      } catch {
        return
      }
    } catch {
      setStatus("failed")
    }
  }

  return (
    <main className="flex min-h-svh items-center justify-center bg-background p-6">
      <Card className="w-full max-w-xl">
        <CardHeader>
          <CardTitle>
            {data?.pair ? "Pair this browser" : "Review connection"}
          </CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-5 text-sm [overflow-wrap:anywhere]">
          {status === "connected" ? (
            <p>Connected to {data?.repository}. You can close this tab.</p>
          ) : status === "cancelled" ? (
            <p>Connection cancelled. You can close this tab.</p>
          ) : isError || status === "failed" ? (
            <Problem title="Connection unavailable">
              Check that you’re signed in to the same repository as the person
              who started this connection. Start again if it expired or the
              settings changed.
            </Problem>
          ) : !data ? (
            <p role="status">Checking the connection…</p>
          ) : (
            <>
              <Fact label="Destination repository">
                <strong>{data.repository}</strong>
              </Fact>
              <Fact label="Account record">
                <Mono>{data.record}</Mono>
              </Fact>
              <Fact label="Authorization provider">
                <bdi>{data.provider}</bdi>
              </Fact>
              {data.destination && (
                <Fact
                  label={
                    data.record.includes("/llm/provider/")
                      ? "API destination"
                      : "MCP server"
                  }
                >
                  <bdi>{data.destination}</bdi>
                </Fact>
              )}
              {data.workspace && (
                <Fact label="Workspace">
                  <bdi>{data.workspace}</bdi>
                </Fact>
              )}
              {data.planType && (
                <Fact label="Plan">
                  <bdi>{data.planType}</bdi>
                </Fact>
              )}
              {!data.pair && (
                <Fact label="Provider account">
                  <bdi>
                    {data.email ||
                      "The provider did not supply an account address."}
                  </bdi>
                </Fact>
              )}
              <Fact label={data.pair ? "Requested access" : "Granted access"}>
                {data.scopes?.length ? (
                  <ul>
                    {data.scopes.map((s, index) => (
                      <li key={index}>
                        <Mono>
                          <bdi>{s}</bdi>
                        </Mono>
                      </li>
                    ))}
                  </ul>
                ) : (
                  "The provider did not list individual permissions."
                )}
              </Fact>
              <Warning>
                {data.pair
                  ? "Continue only if you started this connection on your device. You’ll review the grant here after signing in with the provider."
                  : "Connecting gives this repository access to your provider account. Sync or tool discovery may start immediately."}
              </Warning>
              <div className="flex flex-wrap justify-end gap-2">
                <Button
                  variant="outline"
                  disabled={status === "sending"}
                  onClick={() => void decide("cancel")}
                >
                  Cancel
                </Button>
                <Button
                  disabled={status === "sending"}
                  onClick={() => void decide(data.pair ? "pair" : "confirm")}
                >
                  {data.pair ? "Pair and continue" : "Confirm connection"}
                </Button>
              </div>
            </>
          )}
        </CardContent>
      </Card>
    </main>
  )
}
