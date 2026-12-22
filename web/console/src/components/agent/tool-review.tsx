/** How new chats with one agent review its tool calls, on its page. The
 * choice is `autonomy` on the agent's `llm/agentoverride`; without one each
 * tool keeps its own rules. A chat keeps the review it started with, and its
 * composer changes it there. */

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ChevronDownIcon } from "lucide-react"

import { ReviewChoices } from "@/components/agent/review-choices"
import {
  reviewOption,
  STARTING_REVIEW,
  type ReviewValue,
} from "@/components/agent/review-options"
import { EmptyValue } from "@/components/identity/empty-value"
import { Facts } from "@/components/identity/facts"
import { SectionHead } from "@/components/identity/section-head"
import { buttonVariants } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { toast } from "@/components/ui/toast"
import {
  AGENT_SANDBOX_REVISION,
  agentOverrideQueryOptions,
  heldAgentOverride,
  saveAgentOverride,
} from "@/lib/api/agents"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"

export function AgentToolReview({
  agentId,
  name,
}: {
  agentId: string
  /** The agent's name, as the page titles it. */
  name: string
}) {
  const queryClient = useQueryClient()
  const discovery = useQuery(discoveryQueryOptions)
  const offered = hasFeature(discovery.data, "agents", AGENT_SANDBOX_REVISION)
  const override = useQuery({
    ...agentOverrideQueryOptions(agentId),
    enabled: offered,
  })
  const records = override.data ?? []
  const held = heldAgentOverride(records, agentId)
  const review = reviewOption(held?.properties.autonomy)

  const save = useMutation({
    mutationFn: (value: ReviewValue) =>
      saveAgentOverride(agentId, held, {
        autonomy: value === "default" ? null : value,
      }),
    onSuccess: (_, value) => {
      toast.add({
        type: "success",
        title: `New chats with ${name} start with this review: ${reviewOption(value).label}.`,
      })
    },
    onError: (err) => {
      toast.add({
        type: "error",
        title: "Saving the tool review failed",
        description: err.message,
      })
    },
    // A write that failed may have landed all the same.
    onSettled: () =>
      queryClient.invalidateQueries({
        queryKey: agentOverrideQueryOptions(agentId).queryKey,
      }),
  })

  if (!offered) return null
  return (
    <>
      <SectionHead
        title="Tool review"
        hint="what a new chat asks you before it runs"
        actions={
          <DropdownMenu>
            <DropdownMenuTrigger
              className={buttonVariants({ variant: "outline", size: "sm" })}
              disabled={
                !override.isSuccess || records.length > 1 || save.isPending
              }
            >
              Change <ChevronDownIcon />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="w-64">
              <ReviewChoices
                title="Tool review for new chats"
                note="Chats you already started keep theirs."
                options={STARTING_REVIEW}
                value={review.value}
                closeOnClick
                onPick={(value) => {
                  if (value !== review.value) save.mutate(value)
                }}
              />
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />
      <Facts
        rows={[
          [
            "New chats",
            override.isPending ? (
              <span className="text-faint">Reading…</span>
            ) : override.isError ? (
              <EmptyValue>
                The tool review didn’t load: {override.error.message}
              </EmptyValue>
            ) : (
              review.label
            ),
          ],
        ]}
      />
      {override.isSuccess && (
        <div className="mt-2 flex flex-col gap-0.5 text-[12.5px] text-faint">
          <p>{review.hint}</p>
          <p>You can change it in each chat, under Advanced.</p>
          {records.length > 1 && (
            <p>
              {records.length} overrides name this agent. Resolve duplicate
              records before editing.
            </p>
          )}
        </div>
      )}
    </>
  )
}
