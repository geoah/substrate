/** What a change of an environment ends, said before it is made. */

import { Callout } from "@/components/ui/callout"

export function Interrupts({
  machine,
  act = "save",
  className,
}: {
  /** The machine that the environment leaves, and its drafts with it. */
  machine?: string
  /** What the button does: "before you save". */
  act?: string
  className?: string
}) {
  return (
    <Callout tone="warn" className={className}>
      {machine
        ? `Open drafts here are deleted from ${machine}. Publish what you want to keep before you ${act}. `
        : `Publish or close the open drafts here before you ${act}. `}
      Chats that work here can’t go on after this change. New chats can.
    </Callout>
  )
}
