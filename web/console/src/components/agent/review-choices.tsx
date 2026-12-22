/** The ways to review an agent's tool calls, as a menu's radio group. The
 * composer sets one chat's, the agent's page the one its new chats start
 * with. */

import {
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
} from "@/components/ui/dropdown-menu"
import { REVIEW, type ReviewValue } from "@/components/agent/review-options"

export function ReviewChoices({
  title,
  note,
  options = REVIEW,
  value,
  onPick,
  closeOnClick = false,
}: {
  title: string
  /** When the choice takes effect. */
  note: string
  options?: readonly (typeof REVIEW)[number][]
  /** Undefined marks none: the choice in force is not known yet. */
  value: ReviewValue | undefined
  onPick: (value: ReviewValue) => void
  /** Close the menu with the pick, where it saves at once. */
  closeOnClick?: boolean
}) {
  return (
    <>
      <DropdownMenuRadioGroup
        value={value ?? ""}
        onValueChange={(next) => {
          const option = options.find((item) => item.value === next)
          if (option) onPick(option.value)
        }}
      >
        <DropdownMenuLabel>{title}</DropdownMenuLabel>
        {options.map(({ value, label, hint }) => (
          <DropdownMenuRadioItem
            key={value}
            value={value}
            closeOnClick={closeOnClick}
            className="py-1.5"
          >
            <span>
              {label}
              <span className="block text-xs text-muted-foreground">
                {hint}
              </span>
            </span>
          </DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
      <DropdownMenuSeparator />
      <p className="px-2 py-1 text-xs text-muted-foreground">{note}</p>
    </>
  )
}
