/** The OAuth callback URL, read-only with a copy button: the redirect
 * address a person registers on the app they create with a provider. It is
 * the one the server says it sends (discovery's `oauth.callbackUrl`), never
 * one made from this page's address, because the provider matches the
 * redirect exactly. Where the server names none, the note says so. Shown
 * where a person is about to paste a client ID: the provider page's
 * sign-in step and the sign-in details dialog. */

import { useQuery } from "@tanstack/react-query"

import { CopyButton } from "@/components/identity/copy-button"
import { Callout } from "@/components/ui/callout"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { cn } from "@/lib/utils"
import { ExternalLink } from "@/components/external-link"

/** Where a provider documents creating an OAuth app, keyed by the bundle
 * id's package word. A provider not listed gets the address and no link. */
const PROVIDER_OAUTH_DOCS: Record<string, { href: string; label: string }> = {
  google: {
    href: "https://support.google.com/cloud/answer/6158849",
    label: "Google’s guide",
  },
  github: {
    href: "https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/creating-an-oauth-app",
    label: "GitHub’s guide",
  },
}

export function OAuthCallbackNote({
  providerId,
  className,
}: {
  providerId?: string
  className?: string
}) {
  const discovery = useQuery(discoveryQueryOptions)
  const url = discovery.data?.oauth?.callbackUrl
  const docs = providerId
    ? PROVIDER_OAUTH_DOCS[providerId.slice(providerId.lastIndexOf("/") + 1)]
    : undefined
  return (
    <Callout
      tone="neutral"
      size="compact"
      data-slot="oauth-callback"
      className={cn("rounded-lg px-3 py-2.5", className)}
    >
      <div className="font-medium text-foreground">
        Redirect address to register
      </div>
      {url ? (
        <>
          <div className="mt-1 flex items-center gap-1">
            <span className="min-w-0 font-mono text-xs [overflow-wrap:anywhere]">
              {url}
            </span>
            <CopyButton value={url} label="Copy the redirect address" />
          </div>
          <p className="mt-1 text-muted-foreground">
            Paste it as the redirect URI of the app you create with the
            provider.
            {docs && (
              <>
                {" "}
                <ExternalLink
                  href={docs.href}
                  className="text-primary-text underline-offset-2 hover:underline"
                >
                  {docs.label}
                </ExternalLink>
              </>
            )}
          </p>
        </>
      ) : (
        <p className="mt-1 text-muted-foreground">
          {discovery.isPending
            ? "Asking the server…"
            : url === ""
              ? "This server has provider sign-in turned off. Its operator turns it on by setting SUBSTRATE_OAUTH_CALLBACK_URL."
              : "This server didn’t say which address to register. Ask its operator for the value of SUBSTRATE_OAUTH_CALLBACK_URL."}
        </p>
      )}
    </Callout>
  )
}
