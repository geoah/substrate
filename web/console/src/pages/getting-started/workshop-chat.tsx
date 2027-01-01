import type { ReactNode, Ref } from "react"
import { ArrowUpIcon, ShieldCheckIcon, SquareIcon } from "lucide-react"
import { StopButton } from "@substrate/chat"

import { AgentMark } from "@/components/agent/agent-mark"
import { ComposerFrame, UserBubble } from "@/components/agent/chat-surface"
import { MessageText } from "@/components/agent/message-text"
import { Button, buttonVariants } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"

export function MossTurn({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-start gap-2.5">
      <AgentMark id={ASSISTANT_AGENT} size="lg" />
      <div className="min-w-0 flex-1 space-y-1.5 pt-1 text-[14.5px] leading-relaxed wrap-anywhere">
        <div className="font-semibold">Moss</div>
        {children}
      </div>
    </div>
  )
}

export type Exchange = { question: string; answer: string }[] | string

export function EarlierMessages({ exchanges }: { exchanges: Exchange[] }) {
  return exchanges.map((turn, i) =>
    typeof turn === "string" ? (
      <UserBubble key={i}>{turn}</UserBubble>
    ) : (
      <div key={i} className="flex flex-col gap-3">
        <MossTurn>
          {turn.map(({ question }) => (
            <MessageText key={question} text={question} />
          ))}
        </MossTurn>
        <UserBubble>
          {turn.map(({ question, answer }) => (
            <p key={question}>{answer}</p>
          ))}
        </UserBubble>
      </div>
    )
  )
}

export function PlanningStatus({
  stopping,
  stop,
}: {
  stopping: boolean
  stop: () => void
}) {
  return (
    <div className="flex items-center gap-3">
      <AgentMark id={ASSISTANT_AGENT} size="lg" />
      <span
        role="status"
        className="flex items-center gap-2 text-sm text-muted-foreground"
      >
        <Spinner />
        {stopping ? "Stopping…" : "Moss is planning…"}
      </span>
      <StopButton
        onStop={stop}
        stopping={stopping}
        className={buttonVariants({
          variant: "outline",
          size: "sm",
          className: "ml-auto",
        })}
      >
        <SquareIcon className="size-3 fill-current" />
        Stop
      </StopButton>
    </div>
  )
}

export function PlanningInput({
  revision,
  value,
  onChange,
  placeholder,
  inputRef,
  canSend,
  canReview,
  review,
  configure,
}: {
  revision: boolean
  value: string
  onChange: (value: string) => void
  placeholder: string
  inputRef: Ref<HTMLTextAreaElement>
  canSend: boolean
  canReview: boolean
  review?: () => void
  configure?: () => void
}) {
  return (
    <ComposerFrame variant="landing">
      <textarea
        ref={inputRef}
        aria-label={
          revision
            ? "What would you like to change?"
            : "What would you like to build?"
        }
        className="field-sizing-content max-h-48 min-h-14 w-full resize-none bg-transparent text-base leading-relaxed outline-none placeholder:text-faint md:text-[14.5px]"
        rows={2}
        maxLength={1600}
        value={value}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing)
            return
          e.preventDefault()
          if (canSend) e.currentTarget.form?.requestSubmit()
        }}
      />
      <div className="flex flex-wrap items-center justify-end gap-2">
        {review ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="mr-auto"
            disabled={!canReview}
            onClick={review}
          >
            Review again
          </Button>
        ) : (
          <span className="mr-auto inline-flex items-center gap-1.5 text-[13px] text-muted-foreground">
            <ShieldCheckIcon aria-hidden className="size-4" />
            Plan only
          </span>
        )}
        {configure ? (
          <Button type="button" onClick={configure}>
            Set up Moss to continue
          </Button>
        ) : (
          <Button type="submit" className="rounded-xl" disabled={!canSend}>
            {revision ? "Revise proposal" : "Plan with Moss"}
            <ArrowUpIcon aria-hidden />
          </Button>
        )}
      </div>
    </ComposerFrame>
  )
}
