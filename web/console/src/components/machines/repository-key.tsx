/** What reads a private repository: an SSH key, whose public half the owner
 * adds to the repository's deploy keys on GitHub, or a GitHub token. */

import { useState } from "react"
import { KeyRoundIcon } from "lucide-react"

import { ExternalLink } from "@/components/external-link"
import { CopyBox } from "@/components/machines/parts"
import { SecretDialog } from "@/components/secrets/secret-dialogs"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import type { SavedSecrets } from "@/hooks/use-saved-secrets"
import { chosenKey } from "@/lib/repository-key"
import { githubDeployKeyUrl } from "@/lib/sandbox-catalog"
import type { SecretChoice } from "@/lib/secret-choice"
import type { HeldValue } from "@/lib/secrets"

/** The public half of a deploy key, and where on GitHub it goes. */
export function DeployKey({
  publicKey,
  repository,
}: {
  publicKey: string
  /** As `owner/name`. */
  repository: string
}) {
  const url = githubDeployKeyUrl(repository)
  return (
    <div className="min-w-0 space-y-2">
      <CopyBox value={publicKey} what="public key" />
      <p className="text-sm">
        Paste this key into{" "}
        {url ? (
          <ExternalLink
            href={url}
            className="font-medium text-primary-text hover:underline"
          >
            the deploy keys of {repository}
          </ExternalLink>
        ) : (
          "the repository’s Settings, Deploy keys, on GitHub"
        )}{" "}
        and leave “Allow write access” off.
      </p>
    </div>
  )
}

export function RepositoryCredential({
  id,
  keys,
  repository,
  help,
  saved,
  choice,
  onChange,
  proposed,
  kept,
  held,
  disabled,
}: {
  id: string
  /** An SSH key can be chosen, and not only a token. */
  keys: boolean
  repository: string
  help?: string
  saved: SavedSecrets
  choice: SecretChoice
  onChange: (choice: SecretChoice) => void
  proposed: string
  kept?: string
  held?: HeldValue
  disabled?: boolean
}) {
  const [making, setMaking] = useState(false)
  const offersKeys = keys && saved.supported
  const publicKey = offersKeys ? chosenKey(choice, saved.secrets) : ""
  return (
    <div className="min-w-0 space-y-3">
      <SecretPicker
        id={id}
        label={offersKeys ? "SSH key or token" : "Read-only GitHub token"}
        accepts={offersKeys ? "any" : "token"}
        help={
          offersKeys
            ? `An SSH key made for this repository is best, because it opens nothing else. A GitHub token that can read the repository works too. ${help ?? ""}`.trim()
            : help
        }
        saved={saved}
        choice={choice}
        onChange={onChange}
        proposed={proposed}
        kept={kept}
        held={held}
        disabled={disabled}
      />
      {offersKeys && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={disabled}
          onClick={() => setMaking(true)}
        >
          <KeyRoundIcon /> New SSH key
        </Button>
      )}
      {publicKey && <DeployKey publicKey={publicKey} repository={repository} />}
      {making && (
        <SecretDialog
          state={{ what: "ssh" }}
          secrets={saved.secrets}
          onClose={() => setMaking(false)}
          onMade={(made) => onChange({ from: "saved", id: made })}
        />
      )}
    </div>
  )
}
