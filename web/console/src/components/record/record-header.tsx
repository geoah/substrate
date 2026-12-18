/** A record page's head: the kind's glyph, the title (edited in place where
 * the kind titles itself from a property the owner writes), one meta line,
 * and the page's actions. Everyday mode says what the record is and who
 * added and last changed it; technical mode says its full reference. A
 * provider's copy says where to change it. */

import { useRef, useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"
import {
  CodeIcon,
  CopyIcon,
  CopyPlusIcon,
  LinkIcon,
  MoreHorizontalIcon,
  Trash2Icon,
  UserRoundIcon,
} from "lucide-react"

import { ago } from "@/components/property-sheet/dates"
import {
  useRecordPatch,
  writeError,
} from "@/components/property-sheet/use-record-patch"
import { useFocusReturn } from "@/components/property-sheet/focus-return"
import { AdapterNotice } from "@/components/record/adapter-notice"
import { ActorMark } from "@/components/identity/actor-ref"
import { ExpandableHeading } from "@/components/identity/expandable-heading"
import {
  IdentityCard,
  IdentityHoverCard,
} from "@/components/identity/identity-hover-card"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { KindRef } from "@/components/identity/kind-ref"
import { PageHeader } from "@/components/identity/page-header"
import { pageTitleClass } from "@/components/identity/page-title"
import { ProviderBadge } from "@/components/identity/provider-badge"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { toast } from "@/components/ui/toast"
import { useActorDirectory } from "@/lib/actor-directory"
import { actorIdentity, providerOfKind } from "@/lib/actor-identity"
import { splitKind } from "@/lib/api/http"
import { createRecord } from "@/lib/api/records"
import { deleteRecord } from "@/lib/api/sync"
import type { ChangeRow, KindInfo, SubstrateRecord } from "@/lib/api/types"
import { recordTitle } from "@/lib/format"
import { displayPlural, untitled } from "@/lib/kind-names"
import { adapterOutput } from "@/lib/provenance"
import { bundleParams } from "@/lib/providers"
import { fieldOf } from "@/lib/record-form"
import { titleEditor } from "@/lib/record-schema"
import { cn } from "@/lib/utils"
import { duplicateProperties, headerFacts, recordLink } from "./record-model"
import { useUnits } from "@/hooks/use-units"

async function copyLink(record: SubstrateRecord) {
  try {
    await navigator.clipboard.writeText(recordLink(record))
    toast.add({ type: "success", title: "Link copied" })
  } catch {
    toast.add({
      type: "error",
      title: "The link couldn’t be copied",
      description: recordLink(record),
    })
  }
}

async function copyReference(path: string) {
  try {
    await navigator.clipboard.writeText(path)
    toast.add({ type: "success", title: "Reference copied" })
  } catch {
    toast.add({
      type: "error",
      title: "The reference couldn’t be copied",
      description: path,
    })
  }
}

function Title({
  record,
  kind,
  readOnly,
}: {
  record: SubstrateRecord
  kind?: KindInfo
  readOnly: boolean
}) {
  const units = useUnits()
  const title = recordTitle(record.properties)
  // A heading the server derives from a template holding no one property is
  // not typed into: a written `title` there is ignored and the edit reverts.
  const spec = titleEditor(kind)
  const name = spec?.name ?? ""
  const editable = !readOnly && spec !== undefined
  // The version the edit began from, held while it is open (useEditBase).
  const [base, setBase] = useState<number>()
  const editing = base !== undefined
  const [text, setText] = useState("")
  const [error, setError] = useState<string>()
  const patch = useRecordPatch(record, base)
  const busy = useRef(false)
  const button = useRef<HTMLButtonElement>(null)
  useFocusReturn(editing, button)

  async function save() {
    if (busy.current || !spec) return
    busy.current = true
    const next = text.trim()
    const stored = record.properties[name]
    try {
      const held = typeof stored === "string" ? stored : ""
      // A title read through a fallback (`{displayName|name}` with no
      // displayName) that was not changed is not a value to write.
      const unchanged = next === held || (!held && next === title)
      if (!unchanged) {
        await patch.mutateAsync({ [name]: next || null })
      }
      setError(undefined)
      setBase(undefined)
    } catch (e) {
      setError(writeError(e))
    } finally {
      busy.current = false
    }
  }

  const heading = pageTitleClass("record", true)
  if (editing && spec) {
    return (
      <>
        <input
          autoFocus
          aria-label={fieldOf(units, spec).label}
          value={text}
          disabled={patch.isPending}
          placeholder={untitled(record.kind)}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => void save()}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault()
              void save()
            } else if (e.key === "Escape") {
              busy.current = true
              setBase(undefined)
              setError(undefined)
              setTimeout(() => (busy.current = false))
            }
          }}
          className={cn(
            heading,
            "-mx-1 w-full rounded-md bg-transparent px-1 ring-1 ring-primary outline-none"
          )}
        />
        {error && (
          <p role="alert" className="mt-1 text-[12.5px] text-destructive">
            {error}
          </p>
        )}
      </>
    )
  }
  const shown = title || untitled(record.kind)
  return (
    <ExpandableHeading
      text={shown}
      size="record"
      muted={!title}
      buttonRef={editable ? button : undefined}
      editSlot={editable ? "record-title" : undefined}
      onEdit={
        editable
          ? () => {
              const stored = record.properties[name]
              setText(typeof stored === "string" ? stored : title)
              setBase(record.version)
            }
          : undefined
      }
    />
  )
}

function HeaderActor({ actor }: { actor: string }) {
  const identity = actorIdentity(actor)
  if (identity.cls === "you") return <>you</>

  const target = identity.record
  let trigger = (
    <Link
      to="/actors/$actorId"
      params={{ actorId: actor }}
      onClick={(e) => e.stopPropagation()}
    />
  )
  if (identity.cls === "function" && target) {
    trigger = (
      <Link
        to="/tools/$authority/$pkg/$name"
        params={splitKind(target.id)}
        onClick={(e) => e.stopPropagation()}
      />
    )
  } else if (identity.cls === "agent" && target) {
    trigger = (
      <Link
        to="/agents/$id"
        params={{ id: target.id }}
        onClick={(e) => e.stopPropagation()}
      />
    )
  } else if (identity.cls === "bundle" && identity.provider && target) {
    trigger = (
      <Link
        to="/providers/$authority/$pkg"
        params={bundleParams(target.id)}
        onClick={(e) => e.stopPropagation()}
      />
    )
  }

  return (
    <IdentityHoverCard
      trigger={trigger}
      className="inline-flex max-w-full min-w-0 items-center gap-1 rounded-full bg-hover py-px pr-2 pl-[3px] align-middle text-[12px] font-medium text-foreground no-underline transition-colors hover:bg-border-strong focus-visible:ring-2 focus-visible:ring-ring/50"
      card={
        <IdentityCard
          mark={<ActorMark identity={identity} />}
          title={identity.name}
          description={identity.description}
          reference={actor}
        />
      }
    >
      <ActorMark identity={identity} size="xs" />
      <span className="truncate">{identity.name}</span>
    </IdentityHoverCard>
  )
}

export function RecordHeader({
  record,
  kind,
  rows,
  source,
  onSource,
  holders,
  onHolders,
}: {
  record: SubstrateRecord
  kind?: KindInfo
  /** The record's change rows, newest first, as far as they are read. */
  rows: ChangeRow[]
  /** Whether the YAML source is showing (technical mode). */
  source: boolean
  onSource: (on: boolean) => void
  /** Whether the sheet names who holds every value. */
  holders: boolean
  onHolders: (on: boolean) => void
}) {
  useActorDirectory()
  const units = useUnits()
  const provider = providerOfKind(record.kind)
  // An adapter's output is read only too: the owner corrects it with a
  // record of their own (`AdapterNotice`).
  const adapter = provider ? undefined : adapterOutput(record, kind)
  const locked = Boolean(provider) || Boolean(adapter)
  const facts = headerFacts(record, rows)
  const path = `${record.kind}/${record.id}`
  const { authority, pkg, name } = splitKind(record.kind)
  const [deleting, setDeleting] = useState(false)
  const navigate = useNavigate()
  const client = useQueryClient()
  const duplicate = useMutation({
    mutationFn: () =>
      createRecord(authority, pkg, name, {
        properties: duplicateProperties(units, record, kind),
      }),
    onSuccess: async (copy) => {
      await client.invalidateQueries({ queryKey: ["records"] })
      toast.add({ type: "success", title: "Duplicated" })
      void navigate({
        to: "/data/$authority/$pkg/$name/$id",
        params: { authority, pkg, name, id: copy.id },
      })
    },
    onError: (e) =>
      toast.add({
        type: "error",
        title: "It couldn’t be duplicated",
        description: writeError(e),
      }),
  })

  return (
    <PageHeader
      size="record"
      glyph={<KindGlyph kind={kind ?? record.kind} size="md" />}
      heading={<Title record={record} kind={kind} readOnly={locked} />}
      actions={
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label="More"
                title="More"
              />
            }
          >
            <MoreHorizontalIcon />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-52">
            <DropdownMenuItem onClick={() => void copyLink(record)}>
              <LinkIcon /> Copy link
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => void copyReference(path)}>
              <CopyIcon /> Copy reference
            </DropdownMenuItem>
            {!locked && (
              <DropdownMenuItem
                disabled={duplicate.isPending}
                onClick={() => duplicate.mutate()}
              >
                <CopyPlusIcon /> Duplicate
              </DropdownMenuItem>
            )}
            <DropdownMenuCheckboxItem
              checked={holders}
              onCheckedChange={(on) => onHolders(on)}
            >
              <UserRoundIcon /> Who holds each value
            </DropdownMenuCheckboxItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => onSource(!source)}>
              <CodeIcon /> {source ? "Back to record" : "View YAML"}
            </DropdownMenuItem>
            {provider ? (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem disabled>
                  Change it in {provider.name}
                </DropdownMenuItem>
              </>
            ) : adapter ? (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem disabled>
                  Written by {adapter.writer}
                </DropdownMenuItem>
              </>
            ) : (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem
                  variant="destructive"
                  onClick={() => setDeleting(true)}
                >
                  <Trash2Icon /> Delete
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      }
      meta={
        <>
          <KindRef kind={kind ?? record.kind} />
          <span
            title={record.createdAt}
            className="inline-flex flex-wrap items-center gap-1"
          >
            <span>{provider ? "Brought in" : "Added"}</span>
            {facts.addedByActor && (
              <>
                <span>by</span>
                <HeaderActor actor={facts.addedByActor} />
              </>
            )}
            <span>{ago(record.createdAt)}</span>
          </span>
          {facts.changed && (
            <span
              title={record.updatedAt}
              className="inline-flex flex-wrap items-center gap-1"
            >
              <span>Changed {ago(record.updatedAt)}</span>
              {facts.changedByActor && (
                <>
                  <span>by</span>
                  <HeaderActor actor={facts.changedByActor} />
                </>
              )}
            </span>
          )}
        </>
      }
    >
      {provider && (
        <Callout tone="neutral" className="mt-4 flex items-center gap-2.5 px-3">
          <ProviderBadge provider={provider} />
          <span>
            A copy of what {provider.name} has. Change it in {provider.name} and
            it updates here.
          </span>
        </Callout>
      )}
      {adapter && (
        <AdapterNotice adapter={adapter} recordKind={record.kind} kind={kind} />
      )}
      {deleting && (
        <DeleteDialog
          record={record}
          kind={kind}
          onClose={() => setDeleting(false)}
        />
      )}
    </PageHeader>
  )
}

function DeleteDialog({
  record,
  kind,
  onClose,
}: {
  record: SubstrateRecord
  kind?: KindInfo
  onClose: () => void
}) {
  const navigate = useNavigate()
  const client = useQueryClient()
  const { authority, pkg, name } = splitKind(record.kind)
  const title = recordTitle(record.properties) || untitled(record.kind)
  const remove = useMutation({
    mutationFn: () => deleteRecord(record),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["records"] })
      void navigate({
        to: "/data/$authority/$pkg/$name",
        params: { authority, pkg, name },
      })
    },
  })
  return (
    <ConfirmDialog
      title={`Delete “${title}”?`}
      consequence={`It’s removed from ${displayPlural(kind ?? record.kind)}, and anything that points to it will point to nothing. Records set to go with it are removed too. You can’t undo this here.`}
      confirm="Delete"
      destructive
      pending={remove.isPending}
      error={remove.isError ? writeError(remove.error) : undefined}
      onConfirm={() => remove.mutate()}
      onClose={onClose}
    />
  )
}
