/** What a person does to one connected account: connect or reconnect it
 * (the provider's consent, in a new tab), and, behind its menu, change what
 * it brings in, unpair the device it is paired with, or disconnect it. Sync
 * now and Pause are the sync panel's. Every verb that leaves the page or loses
 * something asks first. */

import { useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import {
  EllipsisIcon,
  PencilIcon,
  RefreshCwIcon,
  Trash2Icon,
  UnlinkIcon,
} from "lucide-react"

import { AccountDialog } from "@/components/sync/account-dialog"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useOAuthConnect, type OAuthConnect } from "@/hooks/use-oauth-connect"
import { useUnits } from "@/hooks/use-units"
import { hasSwitches } from "@/lib/account-form"
import { deleteRecord, requestUnpair } from "@/lib/api/sync"
import { recordPath } from "@/lib/record-path"
import {
  canUnpair,
  labelAtStart,
  type AccountView,
  type ProviderView,
} from "@/lib/sync"

/** The confirmation a connect asks: the provider opens in a new tab. The
 * caller owns the connect, so the consent's return is heard after this
 * closes. */
function ConnectConfirm({
  view,
  providerName,
  connect,
  reconnect,
  onClose,
}: {
  view: AccountView
  providerName: string
  connect: OAuthConnect
  reconnect: boolean
  onClose: () => void
}) {
  const switches = hasSwitches(useUnits(), view.kind)
  const verb = reconnect ? "Reconnect" : "Connect"
  return (
    <ConfirmDialog
      title={`${verb} ${view.label}?`}
      consequence={`${providerName} opens in a new tab and asks you to approve access. Once you do, this account starts ${switches ? "bringing in what you turned on" : "syncing"}.${reconnect ? " Reconnecting replaces the current approval." : ""}`}
      confirm={verb}
      pending={connect.isPending}
      onConfirm={() => connect.mutate(undefined, { onSettled: onClose })}
      onClose={onClose}
    />
  )
}

/** Connect or Reconnect, with the confirmation that says a tab opens. */
export function ConnectButton({
  view,
  providerName,
  disabled,
  variant = "outline",
  reconnect = view.tokenStatus === "connected",
}: {
  view: AccountView
  providerName: string
  disabled?: boolean
  variant?: "outline" | "default"
  /** Says Reconnect: the account had an approval, working or not. */
  reconnect?: boolean
}) {
  const [confirming, setConfirming] = useState(false)
  const connect = useOAuthConnect(
    recordPath(view.record.kind, view.record.id),
    view.label,
    view.syncable ? view.sync : undefined
  )
  return (
    <>
      <Button
        variant={variant}
        size="sm"
        disabled={disabled || connect.isPending}
        onClick={() => setConfirming(true)}
      >
        {connect.isPending && <Spinner className="size-3" />}
        {reconnect ? "Reconnect" : "Connect"}
      </Button>
      {confirming && (
        <ConnectConfirm
          view={view}
          providerName={providerName}
          connect={connect}
          reconnect={reconnect}
          onClose={() => setConfirming(false)}
        />
      )}
    </>
  )
}

/** Change what it brings in, Unpair, and Disconnect, behind the account's
 * menu. */
export function AccountMenu({
  view,
  provider,
  providerName,
}: {
  view: AccountView
  provider: ProviderView | undefined
  providerName: string
}) {
  const queryClient = useQueryClient()
  const switches = hasSwitches(useUnits(), view.kind)
  const paired = canUnpair(view.kind)
  const [editing, setEditing] = useState(false)
  const [unpairing, setUnpairing] = useState(false)
  const [removing, setRemoving] = useState(false)
  const [reconnecting, setReconnecting] = useState(false)
  const connect = useOAuthConnect(
    recordPath(view.record.kind, view.record.id),
    view.label,
    view.syncable ? view.sync : undefined
  )
  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ["trait", "records"] })
    void queryClient.invalidateQueries({ queryKey: ["sync"] })
    void queryClient.invalidateQueries({ queryKey: ["bundles", "status"] })
  }
  const unpair = useMutation({
    mutationFn: () => requestUnpair(view.record),
    onSuccess: () => {
      toast.add({
        type: "success",
        title: `Unpairing ${view.label}.`,
        description: "The account says here once it is done.",
      })
      setUnpairing(false)
      refresh()
    },
    onError: (error) =>
      toast.add({
        type: "error",
        title: "Unpairing failed",
        description: error.message,
      }),
  })
  const disconnect = useMutation({
    mutationFn: () => deleteRecord(view.record),
    onSuccess: () => {
      toast.add({
        type: "success",
        title: `${labelAtStart(view.label)} disconnected.`,
      })
      setRemoving(false)
      refresh()
    },
    onError: (error) =>
      toast.add({
        type: "error",
        title: "Disconnecting failed",
        description: error.message,
      }),
  })
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={`More for ${view.label}`}
            />
          }
        >
          <EllipsisIcon className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto min-w-52">
          <DropdownMenuItem
            disabled={!view.kind}
            onClick={() => setEditing(true)}
          >
            <PencilIcon />{" "}
            {!switches
              ? "Change its settings"
              : provider?.status?.features?.some((f) => f.access === "write")
                ? "Change what it brings in and allows"
                : "Change what it brings in"}
          </DropdownMenuItem>
          {provider?.oauth && view.tokenStatus === "connected" && (
            <DropdownMenuItem onClick={() => setReconnecting(true)}>
              <RefreshCwIcon /> Reconnect…
            </DropdownMenuItem>
          )}
          {paired && (
            <DropdownMenuItem onClick={() => setUnpairing(true)}>
              <UnlinkIcon /> Unpair…
            </DropdownMenuItem>
          )}
          <DropdownMenuSeparator />
          <DropdownMenuItem
            variant="destructive"
            onClick={() => setRemoving(true)}
          >
            <Trash2Icon /> Disconnect…
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {view.kind && editing && (
        <AccountDialog
          kind={view.kind}
          providerName={providerName}
          oauth={provider?.oauth ?? false}
          configured={provider?.configured ?? true}
          features={provider?.status?.features}
          record={view.record}
          label={view.label}
          open={editing}
          onOpenChange={setEditing}
        />
      )}
      {reconnecting && (
        <ConnectConfirm
          view={view}
          providerName={providerName}
          connect={connect}
          reconnect={view.tokenStatus === "connected"}
          onClose={() => setReconnecting(false)}
        />
      )}
      {unpairing && (
        <ConfirmDialog
          title={`Unpair ${view.label}?`}
          consequence="The device forgets this account, so another app can have it. Nothing is read from it or set on it here until you pair it again."
          confirm="Unpair"
          destructive
          pending={unpair.isPending}
          onConfirm={() => unpair.mutate()}
          onClose={() => setUnpairing(false)}
        />
      )}
      {removing && (
        <ConfirmDialog
          title={`Disconnect ${view.label}?`}
          consequence={`${providerName} stops bringing anything in from this account. What it brought in is deleted within a few minutes, also where it filled in records of yours.${provider?.oauth ? " Its approval is withdrawn, so connecting it again means approving it again." : ""}`}
          confirm="Disconnect"
          destructive
          pending={disconnect.isPending}
          onConfirm={() => disconnect.mutate()}
          onClose={() => setRemoving(false)}
        >
          {paired && (
            <Callout tone="warn" size="compact" role="note" className="text-xs">
              If the device is still paired, unpair it first. Otherwise it stays
              paired with an account that is gone, and you may have to reset it
              before another app can have it.
            </Callout>
          )}
        </ConfirmDialog>
      )}
    </>
  )
}
