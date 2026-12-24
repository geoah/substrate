/* eslint-disable react-refresh/only-export-components -- a columns module is
 * a factory of cell renderers, not a page module; nothing here hot-reloads on
 * its own. */

/** The per-kind column factory. ONE grid covers every kind, so the columns
 * come from the declaration: the title first (glyph, title, the Open button),
 * then the states, the stamps the kind's temporal trait binds, its references,
 * its enums, its files (small pictures, a name for any other) and the rest of
 * its short values; paragraphs never earn a column. The last change closes the row. Headers speak everyday labels
 * (the property key in technical mode) with the declared description one
 * hover away. */

import { Link } from "@tanstack/react-router"
import { CalendarIcon, ClockIcon, HashIcon, TypeIcon } from "lucide-react"

import type { DataTableColumn } from "@/components/data-table/data-table"
import { GridColumnHeader } from "@/components/data-table/data-grid-header"
import { EmptyValue } from "@/components/identity/empty-value"
import { EnumTag } from "@/components/identity/enum-tag"
import { BlobCell } from "@/components/media/blob-list"
import { readBlobInfo } from "@/lib/api/blobs"
import { propertyIcon } from "@/components/data-table/property-icon"
import {
  INDENT_PX,
  TreeToggle,
  useRowTreeNode,
} from "@/components/data-table/data-table-tree"
import { KindGlyph } from "@/components/identity/kind-glyph"
import { MoneyValue } from "@/components/identity/money-value"
import { QuantityValue } from "@/components/identity/quantity-value"
import { RecordRef } from "@/components/identity/record-ref"
import { StateBadge } from "@/components/identity/state-badge"
import { PROVIDERS_AUTHORITY } from "@/lib/actor-identity"
import { readReference } from "@/lib/api/types"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { FUNCTION_KIND } from "@/lib/core-kinds"
import {
  columnProperties,
  kindByIdentity,
  temporalProperties,
  type DeclaredProperty,
} from "@/lib/definition"
import { cellValue, recordTitle } from "@/lib/format"
import {
  doneStateProperty,
  dueTone,
  friendlyDate,
  friendlyDay,
  isDoneState,
  isDueColumn,
  isEmptyValue,
  propertyLabel,
  subtaskCounts,
  titleBacking,
  titleProperties,
} from "@/lib/grid-values"
import { untitled } from "@/lib/kind-names"
import { coverageWords } from "@/lib/observations-time"
import { splitRecordPath } from "@/lib/record-path"
import type { ReferenceTitles } from "@/lib/reference-titles"
import { cn } from "@/lib/utils"
import type { UnitReader } from "@/lib/unit-reader"
import { writersOf } from "@/lib/record-schema"

/** Wire names the engine reserves as hot/system columns (recordColumns in
 * engine/query.go). A DECLARED property sharing one of these names cannot be
 * wire-sorted independently — orderBy would hit the system column — so such
 * columns render unsorted and their ids are namespaced apart. */
const RESERVED_SORT_NAMES = new Set([
  "title",
  "body",
  "at",
  "endsAt",
  "dueAt",
  "createdAt",
  "updatedAt",
  "deletedAt",
  "id",
  "kind",
  "version",
])

/** Declared property column id (`prop:name`), kept distinct from the system
 * columns so a provider property named `updatedAt` cannot collide. */
export function propertyColumnId(name: string): string {
  return `prop:${name}`
}

/** Column id → the wire property `orderBy` speaks. */
export function sortPropertyOf(columnId: string): string {
  return columnId.startsWith("prop:") ? columnId.slice(5) : columnId
}

/** Wire property (from the URL) → the column id carrying its indicator. The
 * system columns own the reserved names; everything else is a declared
 * property column. */
export function columnIdOf(property: string): string {
  return RESERVED_SORT_NAMES.has(property)
    ? property
    : propertyColumnId(property)
}

/** The columns a kind opens WITHOUT, by kind reference: the few core kinds
 * whose declaration is mostly machinery. A kind is listed only where the
 * SHIPPED declaration is known here, because hiding a property of a kind this
 * console did not ship would be guessing at somebody else's vocabulary. */
const DEFAULT_HIDDEN: Record<string, string[]> = {
  [FUNCTION_KIND]: [
    "authority",
    "package",
    "version",
    "source",
    "arguments",
    "returns",
    "permissions",
    "effect",
    "confirmation",
    "stream",
  ],
}

/** The properties a kind declares that are not a reader's values: anything
 * marked `deprecated`, and on a provider's collection every property a person
 * may not write (a sync cursor, a status, a token). A `writer:` on the
 * repository's own kind stays shown: there it is somebody the person asked to
 * keep the value. */
function bookkeeping(kind: KindInfo): string[] {
  const provider =
    kind.authority === PROVIDERS_AUTHORITY || kind.source === "published"
  const props = (kind.definition?.properties ?? {}) as Record<
    string,
    Record<string, unknown> | undefined
  >
  return Object.entries(props).flatMap(([name, def]) => {
    if (def?.deprecated === true) return [name]
    const writers = writersOf(def?.writer)
    if (provider && writers && !writers.includes("person")) return [name]
    return []
  })
}

/** The column ids a kind's grid hides until the reader asks for them: the
 * machinery above, a provider's bookkeeping and anything deprecated, and the
 * properties the title is made of, which the title column already shows. The
 * one the title IS has no column to hide. Every one stays in Columns, and a
 * saved preference wins over this entirely. */
export function defaultHiddenColumns(kind: KindInfo): string[] {
  const backing = titleBacking(kind)
  return [
    ...new Set([
      ...(DEFAULT_HIDDEN[kind.identity] ?? []),
      ...bookkeeping(kind),
      ...titleProperties(kind).filter((name) => name !== backing),
    ]),
  ].map(propertyColumnId)
}

// ── widths and icons ────────────────────────────────────────────────────────

const WIDTHS: Record<string, number> = {
  state: 130,
  enum: 140,
  bool: 90,
  datetime: 120,
  date: 120,
  int: 100,
  float: 100,
  decimal: 100,
  money: 120,
  quantity: 130,
  email: 240,
  url: 220,
  phone: 170,
  timezone: 160,
  recurrence: 160,
}

function widthOf(prop: DeclaredProperty): number {
  if (prop.kind === "reference") return prop.repeated ? 220 : 190
  return WIDTHS[prop.kind] ?? 180
}

const NUMERIC = new Set(["int", "float", "decimal"])

/** The order columns open in: what a record is (its state), when it is, what
 * it points at, how it is sorted, then everything else. */
function rank(prop: DeclaredProperty): number {
  if (prop.kind === "state") return 0
  if (prop.kind === "reference") return 2
  if (prop.kind === "enum") return 3
  return 4
}

// ── cells ───────────────────────────────────────────────────────────────────

/** The first of several values, and how many more there are. */
function FirstOf({
  count,
  children,
  title,
}: {
  count: number
  children: React.ReactNode
  title?: string
}) {
  return (
    <span className="flex min-w-0 items-center" title={title}>
      <span className="min-w-0 truncate">{children}</span>
      {count > 1 && (
        <span className="ml-1 shrink-0 text-xs text-faint">+{count - 1}</span>
      )}
    </span>
  )
}

function listOf(value: unknown): unknown[] {
  return (Array.isArray(value) ? value : [value]).filter(
    (v) => !isEmptyValue(v)
  )
}

function ReferenceCell({
  value,
  kinds,
  titles,
}: {
  value: unknown
  kinds: KindInfo[]
  titles?: ReferenceTitles
}) {
  const held = listOf(value)
  const first = readReference(held[0])
  if (!first) return <EmptyValue />
  const target = splitRecordPath(first.path)
  if (!target) {
    return <span className="truncate text-muted-foreground">{first.path}</span>
  }
  return (
    <FirstOf count={held.length}>
      <RecordRef
        kind={target.kind}
        id={target.id}
        title={titles?.get(first.path)}
        // A kind nobody here declares has no page to open.
        link={Boolean(kindByIdentity(kinds, target.kind))}
      />
    </FirstOf>
  )
}

const DUE_CLASSES = {
  done: "text-faint",
  overdue: "text-destructive",
  soon: "text-warning",
}

function DateCell({
  value,
  day,
  time,
  due,
  done,
}: {
  value: string
  /** A bare calendar day (`date`), not an instant. */
  day?: boolean
  time?: boolean
  /** Colour it as a deadline. */
  due?: boolean
  done?: boolean
}) {
  const tone = due ? dueTone(value, undefined, done) : undefined
  return (
    <span
      className={cn("truncate", tone ? DUE_CLASSES[tone] : undefined)}
      title={value}
    >
      {day ? friendlyDay(value) : friendlyDate(value, undefined, { time })}
    </span>
  )
}

function propertyCell(
  prop: DeclaredProperty,
  value: unknown,
  record: SubstrateRecord | undefined,
  ctx: CellContext
): React.ReactNode {
  if (isEmptyValue(value)) return <EmptyValue />
  if (prop.kind === "reference") {
    return <ReferenceCell value={value} kinds={ctx.kinds} titles={ctx.titles} />
  }
  const values = listOf(value)
  const first = values[0]
  if (prop.kind === "state") {
    return <StateBadge value={String(first)} initial={prop.initial} />
  }
  if (prop.kind === "enum") {
    return (
      <FirstOf count={values.length}>
        <EnumTag prop={prop} value={String(first)} />
      </FirstOf>
    )
  }
  if (prop.kind === "bool") {
    return <span className="text-muted-foreground">{first ? "Yes" : "No"}</span>
  }
  if (
    (prop.kind === "datetime" || prop.kind === "date") &&
    typeof first === "string"
  ) {
    const done =
      ctx.doneState && record
        ? isDoneState(
            record.properties[ctx.doneState.name],
            ctx.doneState.initial
          )
        : false
    return (
      <FirstOf count={values.length}>
        <DateCell
          value={first}
          day={prop.kind === "date"}
          due={isDueColumn(prop.name)}
          done={done}
        />
      </FirstOf>
    )
  }
  if (NUMERIC.has(prop.kind)) {
    return <span className="tabular-nums">{cellValue(ctx.units, value)}</span>
  }
  // As the record page reads it (`property-value.tsx`), never the ISO text.
  if (prop.kind === "duration" && typeof first === "string") {
    return (
      <FirstOf count={values.length}>
        <span className="truncate tabular-nums" title={first}>
          {coverageWords(first)}
        </span>
      </FirstOf>
    )
  }
  if (prop.kind === "money" && !prop.keyed) {
    return (
      <FirstOf count={values.length}>
        <MoneyValue value={first} className="truncate" />
      </FirstOf>
    )
  }
  if (prop.kind === "quantity" && !prop.keyed) {
    return (
      <FirstOf count={values.length}>
        <QuantityValue value={first} className="truncate" />
      </FirstOf>
    )
  }
  if (prop.kind === "blobref" && !prop.keyed) {
    const blobs = values.map(readBlobInfo).filter((b) => b !== undefined)
    if (blobs.length === values.length) return <BlobCell blobs={blobs} />
  }
  if (prop.keyed) {
    const text = cellValue(ctx.units, value)
    return (
      <span className="block truncate" title={text}>
        {text}
      </span>
    )
  }
  const text = cellValue(ctx.units, first)
  return (
    <FirstOf
      count={values.length}
      title={values.map((v) => cellValue(ctx.units, v)).join(", ")}
    >
      {text}
    </FirstOf>
  )
}

interface CellContext {
  kinds: KindInfo[]
  units: UnitReader
  titles?: ReferenceTitles
  doneState?: DeclaredProperty
}

/** The title cell: the tree's indent and chevron where the grid nests, the
 * kind's glyph, the title (the one link to the record, and the row's keyboard
 * target), the children's chip and the parent a filtered match belongs to. */
function TitleCell({
  kind,
  record,
  doneState,
  noun,
  titles,
}: {
  kind: KindInfo
  record: SubstrateRecord
  doneState?: DeclaredProperty
  noun: string
  titles?: ReferenceTitles
}) {
  const tree = useRowTreeNode(record.id)
  const title = recordTitle(record.properties)
  const params = {
    authority: kind.authority,
    pkg: kind.package,
    name: kind.name,
    id: record.id,
  }
  const children = tree?.node.childRecords
  const counts = children?.length
    ? subtaskCounts(children, doneState)
    : undefined
  const context = tree?.context ? splitRecordPath(tree.context) : undefined
  return (
    <span
      className="flex min-w-0 items-center gap-1.5"
      style={tree ? { paddingLeft: tree.node.depth * INDENT_PX } : undefined}
    >
      {tree && (
        <TreeToggle
          node={tree.node}
          onToggle={tree.toggle}
          gutter={tree.gutter}
          noun={noun}
        />
      )}
      <KindGlyph kind={kind} size="xs" />
      <Link
        to="/data/$authority/$pkg/$name/$id"
        params={params}
        title={title || undefined}
        className={cn(
          "min-w-0 truncate underline-offset-[3px] outline-none hover:underline hover:decoration-border-strong focus-visible:underline",
          !title && "text-muted-foreground"
        )}
      >
        {title || untitled(kind)}
      </Link>
      {counts && <SubtaskCount counts={counts} noun={noun} />}
      {context && tree?.context && (
        <span
          data-slot="tree-context"
          className="flex max-w-[40%] min-w-0 shrink-0 items-center gap-1 text-[12px] font-normal whitespace-nowrap text-faint"
        >
          in
          <RecordRef
            kind={context.kind}
            id={context.id}
            title={titles?.get(tree.context)}
            className="min-w-0 text-muted-foreground [&_[data-slot=kind-glyph]]:hidden"
          />
        </span>
      )}
    </span>
  )
}

/** A parent row's chip: "1 / 3" with a ring filling as its children finish,
 * and the words "1 of 3 subtasks done" for a screen reader and the pointer.
 * Without a done state it counts ("3 subtasks"). */
function SubtaskCount({
  counts,
  noun,
}: {
  counts: { total: number; done?: number }
  noun: string
}) {
  const { total, done } = counts
  const words =
    done !== undefined ? `${done} of ${total} ${noun} done` : `${total} ${noun}`
  return (
    <span
      data-slot="subtask-count"
      title={words}
      className="inline-flex shrink-0 items-center gap-1 rounded-full border border-border-strong px-1.5 text-[11.5px] leading-[18px] font-normal whitespace-nowrap text-faint tabular-nums"
    >
      {done !== undefined && <ProgressRing part={done / total} />}
      <span aria-hidden>
        {done !== undefined ? `${done} / ${total}` : total}
      </span>
      <span className="sr-only">{words}</span>
    </span>
  )
}

/** A 10px ring, filled clockwise to `part` of the way round. */
function ProgressRing({ part }: { part: number }) {
  const r = 4
  const round = 2 * Math.PI * r
  return (
    <svg aria-hidden viewBox="0 0 10 10" className="size-2.5 -rotate-90">
      <circle
        cx="5"
        cy="5"
        r={r}
        fill="none"
        strokeWidth="1.6"
        className="stroke-border-strong"
      />
      <circle
        cx="5"
        cy="5"
        r={r}
        fill="none"
        strokeWidth="1.6"
        strokeDasharray={round}
        strokeDashoffset={round * (1 - Math.min(1, Math.max(0, part)))}
        className="stroke-ok"
      />
    </svg>
  )
}

export interface BuildColumnsOptions {
  /** Headers show property keys and the reference mode shows everything. */
  technical?: boolean
  /** What a nested row's children are called ("subtasks"). */
  childNoun?: string
}

export function buildColumns(
  units: UnitReader,
  kind: KindInfo,
  /** The registry, so a reference cell can tell a kind it can route to from
   * one nobody installed. */
  kinds: KindInfo[],
  /** Record path → the referent's title, off the page's `included` sidecar
   * (`expand=`). Absent, each reference reads its own title (batched). */
  titles?: ReferenceTitles,
  opts: BuildColumnsOptions = {}
): DataTableColumn<SubstrateRecord>[] {
  const technical = opts.technical ?? false
  // The property the title IS is folded into the title column, which reads
  // under its label, so Sort and Columns never list it twice.
  const backing = titleBacking(kind)
  const titleLabel = technical
    ? "title"
    : backing
      ? propertyLabel(backing)
      : "Name"
  const declared = columnProperties(kind).filter((p) => p.name !== backing)
  const doneState = doneStateProperty(declared)
  const ctx: CellContext = { kinds, titles, doneState, units }
  const labelOf = (name: string) => (technical ? name : propertyLabel(name))
  const columns: DataTableColumn<SubstrateRecord>[] = []

  columns.push({
    id: "title",
    accessorFn: (e) => recordTitle(e.properties),
    enableHiding: false,
    header: ({ column }) => (
      <GridColumnHeader
        column={column}
        label={titleLabel}
        icon={TypeIcon}
        mono={technical}
      />
    ),
    cell: ({ row }) => (
      <TitleCell
        kind={kind}
        record={row.original}
        doneState={doneState}
        noun={opts.childNoun ?? "rows"}
        titles={titles}
      />
    ),
    meta: { label: titleLabel, width: 300 },
  })

  if (technical) {
    columns.push({
      id: "id",
      accessorFn: (e) => e.id,
      enableSorting: false,
      header: ({ column }) => (
        <GridColumnHeader column={column} label="id" icon={HashIcon} mono />
      ),
      cell: ({ row }) => (
        <span
          className="block truncate font-mono text-[12px] text-muted-foreground"
          title={row.original.id}
        >
          {row.original.id}
        </span>
      ),
      meta: { label: "id", width: 150 },
    })
  }

  const ordered = [...declared].sort((a, b) => rank(a) - rank(b))
  const states = ordered.filter((p) => rank(p) === 0)
  const rest = ordered.filter((p) => rank(p) > 0)

  const propertyColumn = (
    prop: DeclaredProperty
  ): DataTableColumn<SubstrateRecord> => {
    const numeric =
      NUMERIC.has(prop.kind) ||
      ((prop.kind === "money" || prop.kind === "quantity") && !prop.keyed)
    return {
      id: propertyColumnId(prop.name),
      accessorFn: (e) => e.properties[prop.name],
      enableSorting: !prop.repeated && !RESERVED_SORT_NAMES.has(prop.name),
      header: ({ column }) => (
        <GridColumnHeader
          column={column}
          label={labelOf(prop.name)}
          icon={propertyIcon(prop)}
          description={prop.description}
          mono={technical}
          align={numeric ? "right" : "left"}
        />
      ),
      cell: ({ getValue, row }) =>
        propertyCell(prop, getValue(), row?.original, ctx),
      meta: {
        label: labelOf(prop.name),
        width: widthOf(prop),
        ...(numeric ? { cellClassName: "text-right" } : {}),
      },
    }
  }

  columns.push(...states.map(propertyColumn))

  // The stamps the kind's temporal trait binds are system columns: sortable
  // by their own name, described by the declaration when it declares them.
  const all = new Map(
    // columnProperties drops the temporal names; the declaration still
    // describes them.
    Object.entries(
      (kind.definition?.properties ?? {}) as Record<
        string,
        { description?: unknown }
      >
    )
  )
  for (const name of temporalProperties(kind)) {
    const description = all.get(name)?.description
    const withTime = !isDueColumn(name)
    columns.push({
      id: name,
      accessorFn: (e) => e.properties[name],
      header: ({ column }) => (
        <GridColumnHeader
          column={column}
          label={labelOf(name)}
          icon={CalendarIcon}
          description={
            typeof description === "string" ? description : undefined
          }
          mono={technical}
        />
      ),
      cell: ({ getValue, row }) => {
        const value = getValue()
        if (typeof value !== "string" || !value) return <EmptyValue />
        const record = row?.original
        const done =
          doneState && record
            ? isDoneState(record.properties[doneState.name], doneState.initial)
            : false
        return (
          <DateCell
            value={value}
            time={withTime}
            due={isDueColumn(name)}
            done={done}
          />
        )
      },
      meta: { label: labelOf(name), width: withTime ? 150 : 120 },
    })
  }

  columns.push(...rest.map(propertyColumn))

  columns.push({
    id: "updatedAt",
    accessorFn: (e) => e.updatedAt,
    header: ({ column }) => (
      <GridColumnHeader
        column={column}
        label={technical ? "updatedAt" : "Updated"}
        icon={ClockIcon}
        mono={technical}
      />
    ),
    cell: ({ row }) => (
      <span
        className="truncate text-muted-foreground"
        title={row.original.updatedAt}
      >
        {friendlyDate(row.original.updatedAt)}
      </span>
    ),
    meta: { label: technical ? "updatedAt" : "Updated", width: 120 },
  })

  return columns
}

/** How a column's value reads for the empty-column test: a declared
 * property's value, or a system column's. */
export function columnValue(
  record: SubstrateRecord,
  columnId: string
): unknown {
  if (columnId === "title") return recordTitle(record.properties)
  if (columnId === "updatedAt") return record.updatedAt
  if (columnId === "id") return record.id
  return record.properties[sortPropertyOf(columnId)]
}
