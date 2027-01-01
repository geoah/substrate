import { Link } from "@tanstack/react-router"

import { Button, buttonVariants } from "@/components/ui/button"
import { splitKind } from "@/lib/api/http"
import type { SubstrateRecord } from "@/lib/api/types"
import { AGENT_KIND, FUNCTION_KIND, TRIGGER_KIND } from "@/lib/core-kinds"

export function ExistingResource({
  record,
  customize,
}: {
  record: SubstrateRecord
  customize: () => void
}) {
  const linkClass = buttonVariants()
  const { id, kind } = record
  return (
    <div className="space-y-3">
      <p>
        <code className="wrap-anywhere">{id}</code> already exists.{" "}
        {kind === TRIGGER_KIND &&
          (record.properties.enabled
            ? "The trigger is enabled."
            : "The trigger is paused.")}
      </p>
      <div className="flex flex-wrap gap-2">
        {kind === AGENT_KIND ? (
          <Link className={linkClass} to="/agents" search={{ agent: id }}>
            Start a chat
          </Link>
        ) : kind === FUNCTION_KIND ? (
          <Link
            className={linkClass}
            to="/tools/$authority/$pkg/$name"
            params={splitKind(id)}
          >
            Open the tool
          </Link>
        ) : (
          <Link
            className={linkClass}
            to="/data/$authority/$pkg/$name/$id"
            params={{ ...splitKind(TRIGGER_KIND), id }}
          >
            Open the trigger
          </Link>
        )}
        <Button variant="link" onClick={customize}>
          Use a different package
        </Button>
      </div>
    </div>
  )
}
