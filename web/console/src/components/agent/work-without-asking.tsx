/** The one switch that lets an agent open drafts and run commands in an
 * environment without a card for each. */

import { useMutation, useQueryClient } from "@tanstack/react-query"

import { CheckRow } from "@/components/machines/parts"
import { Callout } from "@/components/ui/callout"
import { useAgentReview } from "@/hooks/use-agent-review"
import { agentName } from "@/lib/agent-chat"
import type { SubstrateRecord } from "@/lib/api/types"
import { allowWithoutAsking, worksWithoutAsking } from "@/lib/machine-writes"

export function WorkWithoutAsking({
  agent,
  grant,
}: {
  agent: string
  grant: SubstrateRecord
}) {
  const client = useQueryClient()
  const review = useAgentReview(agent)
  const name = agentName(agent)
  const on = review.auto && worksWithoutAsking(grant)
  const save = useMutation({
    mutationFn: async (next: boolean) => {
      if (worksWithoutAsking(grant) !== next)
        await allowWithoutAsking(grant, next)
      if (next && !review.auto) await review.startOnAuto()
    },
    onSettled: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  if (!review.loaded) return null
  return (
    <div className="mt-4">
      <CheckRow
        checked={save.isPending ? !!save.variables : on}
        disabled={save.isPending}
        onChange={(next) => save.mutate(next)}
        label={`${name} opens drafts and runs commands here without asking`}
        help={
          on
            ? "Chats that you started before this keep their own tool review. You change it in the chat, under Advanced."
            : `Now ${name} asks you before each of them. If you turn this on, new chats with ${name} start with the tool review Auto.`
        }
      />
      {save.error && (
        <Callout tone="bad" className="mt-3">
          {save.error.message}
        </Callout>
      )}
    </div>
  )
}
