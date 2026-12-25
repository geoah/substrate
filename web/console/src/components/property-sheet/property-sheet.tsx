/** A record's properties as a sheet: the label (an icon for its datatype and
 * its display label; the key too in technical mode) on the left, the value on
 * the right, 36px rows, and read and edit the same row. A click on a value
 * edits it in place; a reference's value is a link to its referent, so its
 * row carries a Change button that edits instead. A chip at the row's end says who holds the value only
 * where that departs from the page's default (the owner's own hand), or on
 * every row when the reader asks who holds each value; it opens where the
 * value came from, as does the label's hover card. Empty properties fold
 * into one line that expands. */

import { useEffect, useId, useMemo, useRef, useState } from "react"
import {
  ChevronDownIcon,
  ChevronRightIcon,
  LockIcon,
  PencilIcon,
} from "lucide-react"

import { useSheetDraft } from "./draft"
import { InlineEditor } from "./inline-editor"
import { OwnershipChip, OwnershipDetail, type Through } from "./ownership"
import { DeclaredValue, LooseValue } from "./property-value"
import { editStyle, isBlockValue, propertyIcon } from "./sheet-model"
import { ago } from "./dates"
import { focusLost } from "./focus-return"
import { sheetRows, type RowLock, type SheetRow } from "./sheet-rows"
import { StructuredValue } from "./structured-value"
import { useRecordPatch, writeError } from "./use-record-patch"
import {
  IdentityCard,
  IdentityHoverCard,
} from "@/components/identity/identity-hover-card"
import { LazyMarkdownEditor } from "@/components/markdown/lazy-markdown-editor"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import {
  departsFromDefault,
  holderOf,
  marked,
  mappingLabel,
  mappingOfSource,
} from "@/lib/provenance"
import { splitRecordPath } from "@/lib/record-path"
import { typeLabel } from "@/lib/record-schema"
import { isStructured } from "@/lib/structured-layout"
import { cn } from "@/lib/utils"
import { useUnits } from "@/hooks/use-units"

const NO_MAPPINGS: SubstrateRecord[] = []
const NONE_MOVED: ReadonlySet<string> = new Set()
const NONE_COLLAPSED: readonly string[] = []

const LOCK_WORDS: Record<RowLock, string> = {
  managed: "Set automatically",
  host: "Kept up to date for you; not edited here",
  provider: "Change it in the provider",
  undeclared: "Not part of this collection’s shape, so it isn’t edited here",
  id: "Taken from the record id, which never changes",
}

function Label({
  row,
  id,
  onDetails,
}: {
  row: SheetRow
  /** The label text's id, which names the row's value cell. */
  id: string
  /** Opens where the value came from, when the row has a holder. */
  onDetails?: () => void
}) {
  const [technical] = useTechnicalDetails()
  const { icon: Icon } = propertyIcon(row.spec)
  const holder = row.filled && row.meta ? holderOf(row.meta) : undefined
  return (
    <IdentityHoverCard
      trigger={<button type="button" />}
      className="flex min-h-9 min-w-0 cursor-pointer items-center gap-[7px] self-start rounded-sm pr-1.5 pl-0.5 text-left text-[13.5px] text-muted-foreground outline-none focus-visible:ring-2 focus-visible:ring-ring/50"
      card={
        <IdentityCard
          title={row.spec.label}
          description={row.spec.description}
          facts={[
            { label: "Holds", value: typeLabel(row.spec) },
            ...(row.lock
              ? [{ label: "Editing", value: LOCK_WORDS[row.lock] }]
              : []),
            ...(holder
              ? [
                  {
                    label: "Held by",
                    value: (
                      <span className="inline-flex flex-wrap items-center gap-x-1.5">
                        {holder.label}
                        {row.meta?.setAt ? ` · ${ago(row.meta.setAt)}` : ""}
                        {onDetails && (
                          <button
                            type="button"
                            onClick={onDetails}
                            className="text-primary-text underline-offset-2 hover:underline"
                          >
                            Details
                          </button>
                        )}
                      </span>
                    ),
                  },
                ]
              : []),
          ]}
          reference={row.name}
        />
      }
    >
      <Icon aria-hidden className="size-3.5 shrink-0 text-faint" />
      <span className="flex min-w-0 flex-col leading-tight">
        <span id={id} className="wrap-break-word">
          {row.spec.label}
        </span>
        {technical && row.spec.label !== row.name && (
          <span className="truncate font-mono text-[11.5px] text-faint">
            {row.name}
          </span>
        )}
      </span>
    </IdentityHoverCard>
  )
}

/** Whether the row's value is drawn as links to other records. */
function pointsAtRecords(row: SheetRow): boolean {
  const control = row.field?.control
  return control === "reference" || control === "referenceList"
}

function Value({ row }: { row: SheetRow }) {
  if (row.lock === "undeclared") return <LooseValue value={row.value} />
  const { spec, value } = row
  // Markdown reads rendered on the sheet; history and review show the
  // stored text, because that is what changed.
  if (
    spec.kind === "markdown" &&
    !spec.repeated &&
    !spec.keyed &&
    typeof value === "string" &&
    value
  ) {
    return (
      <div className="line-clamp-4 min-w-0">
        <LazyMarkdownEditor value={value} label={spec.label} editable={false} />
      </div>
    )
  }
  return <DeclaredValue spec={spec} value={value} />
}

/** A property that holds a structure (a declared object, or a list of them)
 * as a section of the sheet: its label heads the full width, and the value
 * under it is read and edited in place, value by value, with no editor of
 * its own beside or under it. */
function StructuredRow({
  row,
  record,
  kinds,
  labelId,
  holders,
  moved,
  detailOpen,
  onDetails,
  through,
  readOnly,
  error,
}: {
  row: SheetRow
  record: SubstrateRecord
  kinds: KindInfo[]
  labelId: string
  holders: boolean
  moved: boolean
  detailOpen: boolean
  onDetails: () => void
  through?: Through
  readOnly: boolean
  error?: string
}) {
  const locked = Boolean(row.lock && row.lock !== "provider" && row.filled)
  const chip = Boolean(
    row.filled && marked(row.meta) && (holders || departsFromDefault(row.meta))
  )
  return (
    <div
      className="contents"
      data-property={row.name}
      data-filled={row.filled}
      data-moved={moved || undefined}
      data-structured=""
    >
      <div
        role="group"
        aria-labelledby={labelId}
        className={cn(
          "col-span-full mt-2 mb-1 min-w-0 rounded-md px-0.5 transition-colors duration-700",
          moved && "bg-primary-soft"
        )}
      >
        <StructuredValue
          spec={row.spec}
          value={row.value}
          edit={row.field ? { record, kinds, property: row.name } : undefined}
          heading={
            <Label
              row={row}
              id={labelId}
              onDetails={marked(row.meta) ? onDetails : undefined}
            />
          }
          aside={
            (locked || chip) && (
              <span
                data-slot="provenance"
                className="flex items-center gap-1.5"
              >
                {locked && (
                  <span
                    title={LOCK_WORDS[row.lock!]}
                    aria-label={LOCK_WORDS[row.lock!]}
                    className="text-faint"
                  >
                    <LockIcon aria-hidden className="size-3" />
                  </span>
                )}
                {chip && (
                  <OwnershipChip
                    row={row}
                    open={detailOpen}
                    onToggle={onDetails}
                    through={through}
                  />
                )}
              </span>
            )
          }
        />
      </div>
      {error && (
        <Callout
          tone="bad"
          size="compact"
          className="col-span-full -mt-0.5 mb-1.5"
        >
          {error}
        </Callout>
      )}
      {detailOpen && marked(row.meta) && (
        <OwnershipDetail
          row={row}
          record={record}
          readOnly={readOnly}
          through={through}
        />
      )}
    </div>
  )
}

export interface PropertySheetProps {
  record: SubstrateRecord
  kind?: KindInfo
  kinds: KindInfo[]
  /** A provider's own copy: nothing is edited here. */
  readOnly?: boolean
  /** Show who holds every value, not only the values that depart from the
   * owner's own hand. */
  holders?: boolean
  /** The recordmapping declarations the record's links name, so a synced
   * value says which mapping brought it. */
  mappings?: SubstrateRecord[]
  /** Properties another section of the page already shows (an observed
   * kind's measurement), folded under one line naming it, and opened on
   * asking so they stay editable here. */
  elsewhere?: { names: readonly string[]; where: string }
  /** Properties a record view keeps closed under one line, because they are
   * rarely read (an upstream's raw payload), opened on asking. */
  collapsed?: readonly string[]
  /** Properties that just changed under the reader: marked briefly. */
  moved?: ReadonlySet<string>
  className?: string
}

export function PropertySheet({
  record,
  kind,
  kinds,
  readOnly = false,
  holders = false,
  mappings = NO_MAPPINGS,
  elsewhere,
  collapsed = NONE_COLLAPSED,
  moved = NONE_MOVED,
  className,
}: PropertySheetProps) {
  const units = useUnits()
  const draft = useSheetDraft()
  // A draft shows what it may write, arranged as a new record asks for it;
  // its fold holds what is left rather than what is empty.
  const { all, filled, empty } = useMemo(() => {
    const rows = sheetRows(units, record, kind, readOnly)
    if (!draft) return rows
    const { shown, folded } = draft.arrange(rows.all)
    return { all: [...shown, ...folded], filled: shown, empty: folded }
  }, [units, record, kind, readOnly, draft])
  const [showEmpty, setShowEmpty] = useState(false)
  const [showElsewhere, setShowElsewhere] = useState(false)
  const [showCollapsed, setShowCollapsed] = useState(false)
  const away = useMemo(
    () => filled.filter((r) => elsewhere?.names.includes(r.name)).map((r) => r),
    [filled, elsewhere]
  )
  // What another section shows is folded under its name, not here.
  const closed = useMemo(
    () => filled.filter((r) => collapsed.includes(r.name) && !away.includes(r)),
    [filled, collapsed, away]
  )
  const [editing, setEditing] = useState<string | null>(null)
  const [open, setOpen] = useState<string[]>([])
  const [errors, setErrors] = useState<Record<string, string>>({})
  const toggle = useRecordPatch(record)
  const uid = useId()
  const cells = useRef(new Map<string, HTMLElement>())
  // An editor unmounts on save or cancel and takes focus with it; the cell
  // that opened it takes it back, so Tab carries on from the row.
  const last = useRef(editing)
  useEffect(() => {
    const prev = last.current
    last.current = editing
    if (prev && prev !== editing && focusLost()) {
      cells.current.get(prev)?.focus({ preventScroll: true })
    }
  }, [editing])
  const toggleDetail = (name: string) =>
    setOpen((prev) =>
      prev.includes(name) ? prev.filter((n) => n !== name) : [...prev, name]
    )

  const rows = (showEmpty ? all : filled).filter(
    (r) =>
      (showElsewhere || !away.includes(r)) &&
      (showCollapsed || !closed.includes(r))
  )
  const rowErrors = draft ? { ...draft.errors, ...errors } : errors

  function setError(name: string, message: string | undefined) {
    setErrors((prev) => {
      const next = { ...prev }
      if (message) next[name] = message
      else delete next[name]
      return next
    })
  }

  function startEdit(row: SheetRow) {
    if (!row.field || editing === row.name) return
    if (row.field.control === "bool") {
      toggle.mutate(
        { [row.name]: row.value !== true },
        {
          onSuccess: () => setError(row.name, undefined),
          onError: (e) => setError(row.name, writeError(e)),
        }
      )
      return
    }
    setEditing(row.name)
  }

  const emptyNames = empty.map((r) => r.spec.label)

  /** The mapping behind a row's synced value, off the record's own links. */
  function throughOf(row: SheetRow): Through | undefined {
    const source = row.meta?.derivedFrom?.[0]?.ref
    const id = source && mappingOfSource(record.linkedFrom ?? [], source)
    if (!source || !id) return undefined
    const from = splitRecordPath(source)?.kind ?? source
    return { id, label: mappingLabel(id, mappings, from, record.kind) }
  }

  return (
    <div
      data-slot="property-sheet"
      className={cn(
        "my-[18px] grid grid-cols-[minmax(96px,120px)_minmax(0,1fr)] gap-y-0.5 sm:grid-cols-[minmax(120px,170px)_minmax(0,1fr)_auto]",
        className
      )}
    >
      {rows.map((row) => {
        if (isStructured(row.spec) && row.lock !== "undeclared") {
          return (
            <StructuredRow
              key={row.name}
              row={row}
              record={record}
              kinds={kinds}
              labelId={`${uid}-${row.name}-label`}
              holders={holders}
              moved={moved.has(row.name)}
              detailOpen={open.includes(row.name)}
              onDetails={() => toggleDetail(row.name)}
              through={throughOf(row)}
              readOnly={readOnly}
              error={rowErrors[row.name]}
            />
          )
        }
        const isEditing = editing === row.name && Boolean(row.field)
        const style = row.field ? editStyle(row.field) : "line"
        const panel = isEditing && style === "panel"
        const block = !isEditing && isBlockValue(row.spec, row.value)
        const detailOpen = open.includes(row.name)
        // Where the value comes from sits in its own column, so a long value
        // wraps inside its own and never runs under the chip.
        const locked = Boolean(
          row.lock && row.lock !== "provider" && row.filled
        )
        const chip = Boolean(
          row.filled &&
          !isEditing &&
          marked(row.meta) &&
          (holders || departsFromDefault(row.meta))
        )
        const provenance = !isEditing && (locked || chip)
        const editable = Boolean(row.field && !isEditing)
        return (
          <div
            key={row.name}
            className="contents"
            data-property={row.name}
            data-filled={row.filled}
            data-moved={moved.has(row.name) || undefined}
          >
            <Label
              row={row}
              id={`${uid}-${row.name}-label`}
              onDetails={
                marked(row.meta) ? () => toggleDetail(row.name) : undefined
              }
            />
            <div
              ref={(el) => {
                if (el) cells.current.set(row.name, el)
                else cells.current.delete(row.name)
              }}
              role={editable ? "button" : undefined}
              tabIndex={editable ? 0 : undefined}
              aria-labelledby={
                editable
                  ? `${uid}-${row.name}-label ${uid}-${row.name}-value ${uid}-${row.name}-edit`
                  : undefined
              }
              data-editing={isEditing || undefined}
              onClick={() => startEdit(row)}
              onKeyDown={(e) => {
                if (
                  !isEditing &&
                  (e.key === "Enter" || e.key === " ") &&
                  e.target === e.currentTarget
                ) {
                  e.preventDefault()
                  startEdit(row)
                }
              }}
              className={cn(
                "relative flex min-h-9 min-w-0 flex-wrap items-center gap-1.5 rounded-md px-2 py-[3px] text-sm transition-colors duration-700 outline-none",
                moved.has(row.name) && "bg-primary-soft",
                !provenance && "sm:col-span-2",
                row.field &&
                  !isEditing &&
                  "cursor-text hover:bg-hover focus-visible:bg-hover focus-visible:ring-2 focus-visible:ring-ring",
                !row.field && "cursor-default",
                block && "flex-nowrap items-start py-1.5",
                isEditing &&
                  style === "pop" &&
                  "bg-background ring-1 ring-primary"
              )}
            >
              {isEditing && !panel ? (
                <InlineEditor
                  row={
                    row as SheetRow & { field: NonNullable<SheetRow["field"]> }
                  }
                  record={record}
                  kinds={kinds}
                  onDone={() => setEditing(null)}
                  onError={(m) => setError(row.name, m)}
                />
              ) : (
                <>
                  <span
                    id={`${uid}-${row.name}-value`}
                    className={cn(
                      "inline-flex min-w-0 flex-wrap items-center gap-1.5",
                      block && "flex-1"
                    )}
                  >
                    <Value row={row} />
                    {row.hint && (
                      <span className="text-xs text-faint">{row.hint}</span>
                    )}
                  </span>
                  {editable && (
                    <span id={`${uid}-${row.name}-edit`} className="sr-only">
                      , edit
                    </span>
                  )}
                  {editable && row.filled && pointsAtRecords(row) && (
                    // A reference's value is a link to its referent, so a
                    // click on it navigates; this is the click that edits.
                    <Button
                      type="button"
                      size="xs"
                      variant="ghost"
                      aria-label={`Change ${row.spec.label}`}
                      className="text-muted-foreground"
                      onClick={(e) => {
                        e.stopPropagation()
                        startEdit(row)
                      }}
                    >
                      <PencilIcon aria-hidden />
                      Change
                    </Button>
                  )}
                </>
              )}
            </div>
            {provenance && (
              <div
                data-slot="provenance"
                className="col-start-2 -mt-1 mb-1 flex min-w-0 items-center gap-1.5 self-start px-1 sm:col-start-3 sm:mt-0 sm:mb-0 sm:min-h-9 sm:justify-end sm:pl-3"
              >
                {locked && (
                  <span
                    title={LOCK_WORDS[row.lock!]}
                    aria-label={LOCK_WORDS[row.lock!]}
                    className="text-faint"
                  >
                    <LockIcon aria-hidden className="size-3" />
                  </span>
                )}
                {chip && (
                  <OwnershipChip
                    row={row}
                    open={detailOpen}
                    onToggle={() => toggleDetail(row.name)}
                    through={throughOf(row)}
                  />
                )}
              </div>
            )}
            {panel && (
              <div className="col-span-full mb-2">
                <InlineEditor
                  row={
                    row as SheetRow & { field: NonNullable<SheetRow["field"]> }
                  }
                  record={record}
                  kinds={kinds}
                  onDone={() => setEditing(null)}
                  onError={(m) => setError(row.name, m)}
                />
              </div>
            )}
            {rowErrors[row.name] && (
              <Callout
                tone="bad"
                size="compact"
                className="col-span-full -mt-0.5 mb-1.5 sm:col-start-2 sm:col-end-4"
              >
                {rowErrors[row.name]}
              </Callout>
            )}
            {detailOpen && marked(row.meta) && (
              <OwnershipDetail
                row={row}
                record={record}
                readOnly={readOnly}
                onEdit={row.field ? () => setEditing(row.name) : undefined}
                through={throughOf(row)}
              />
            )}
          </div>
        )
      })}
      {away.length > 0 && elsewhere && (
        <button
          type="button"
          onClick={() => setShowElsewhere((v) => !v)}
          aria-expanded={showElsewhere}
          className="col-span-full flex items-center gap-1.5 px-0.5 py-1.5 text-left text-[13px] text-faint hover:text-muted-foreground"
        >
          {showElsewhere ? (
            <ChevronRightIcon aria-hidden className="size-3.5" />
          ) : (
            <ChevronDownIcon aria-hidden className="size-3.5" />
          )}
          <span className="truncate">
            {away.length} shown under {elsewhere.where}
            <span className="hidden min-[480px]:inline">
              : {away.map((r) => r.spec.label).join(", ")}
            </span>
          </span>
        </button>
      )}
      {closed.length > 0 && (
        <button
          type="button"
          onClick={() => setShowCollapsed((v) => !v)}
          aria-expanded={showCollapsed}
          className="col-span-full flex items-center gap-1.5 px-0.5 py-1.5 text-left text-[13px] text-faint hover:text-muted-foreground"
        >
          {showCollapsed ? (
            <ChevronRightIcon aria-hidden className="size-3.5" />
          ) : (
            <ChevronDownIcon aria-hidden className="size-3.5" />
          )}
          <span className="truncate">
            {closed.length} more
            <span className="hidden min-[480px]:inline">
              : {closed.map((r) => r.spec.label).join(", ")}
            </span>
          </span>
        </button>
      )}
      {empty.length > 0 && (
        <button
          type="button"
          onClick={() => setShowEmpty((v) => !v)}
          aria-expanded={showEmpty}
          className="col-span-full flex items-center gap-1.5 px-0.5 py-1.5 text-left text-[13px] text-faint hover:text-muted-foreground"
        >
          {showEmpty ? (
            <>
              <ChevronRightIcon aria-hidden className="size-3.5" />
              {draft ? "Show fewer" : "Hide empty"}
            </>
          ) : (
            <>
              <ChevronDownIcon aria-hidden className="size-3.5" />
              <span className="truncate">
                {empty.length} {draft ? "more" : "empty"}
                {/* A phone has no room for the names; the count is the
                    line. */}
                <span className="hidden min-[480px]:inline">
                  : {emptyNames.join(", ")}
                </span>
              </span>
            </>
          )}
        </button>
      )}
      {!filled.length && !empty.length && (
        <p className="col-span-full py-2 text-[13px] text-faint">
          This collection has no properties beyond the title.
        </p>
      )}
    </div>
  )
}
