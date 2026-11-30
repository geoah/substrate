# The Tasks contract

What Substrate Tasks reads from any task-like kind, and what it writes back,
as JSON cases every platform runs ([the plan](../../../docs/plans/tasks-sources.md)).
TasksKit's tests (Swift, which Android draws through the bridge) and the web
app's vitest load every `*.json` file here, build their model from the case's
input, and compare it to the case's `expect` and each command's `writes`. A
case one side fails fails that side's build. Words on screen are not here:
they are the presenters' (`TasksPresenter`, `present.ts`, `PARITY.md`).

## A case

```text
name        one line
now         RFC 3339, the clock
timeZone    IANA, the device's zone
grant       the token's scopes
declarations  {identity, label?: {singular, plural}, definition} for every kind
            the token reads that the case needs: candidates, group kinds,
            the settings kinds
records     envelopes {kind, id, version, createdAt, properties, deletedAt?}:
            tasks, groups and the settings records
expect      collections, items, needsYou, suggestions, groups (below)
commands    [{do, writes}] each against the input, never chained
```

A record path is `<kind>/<id>`. Two kinds may hold the same id, so a path is
the only identity.

## The readings

A **candidate** is a declaration that binds `substrate.reamde.dev/core/lifecycle`
with a status the kits read (`KindStatus`), other than the app's own
`substrate.reamde.dev/tasks/list`, which binds it so a finished list can be
closed and is what the app's own task groups by. A **collection** is a
candidate that is on:

- the app's own `substrate.reamde.dev/tasks/task` unless its collection record
  says `enabled: false`;
- any other only where its collection record says `enabled: true`.

The collection record of a kind is the `substrate.reamde.dev/tasks/collection`
record whose `kind` names it. Its id is the UUIDv8 of the sha256 of
`collection:` + the kind. Where two devices left two records for one kind,
the one under that derived id wins; with none under it, the oldest
`createdAt`, then the smallest id. The same rule picks the preference: the
derived id of `preference` first. Every write goes to the winner.

The **grant** reads a kind when a `read:` or `write:` scope covers it and
writes it when a `write:` scope does. A scope covers a kind by:

- `*`;
- `<authority>/<package>/*` over the kinds of that package;
- the kind exactly;
- `implements(<trait>)` over a kind whose declaration binds the trait and
  whose `purpose` is not `internal`.

Each reading is the collection record's property where it holds one (`-`
means none), else the guess. A property the record names that the
declaration does not hold, or holds with another type or repeated, is
ignored as if the record named none, so a renamed property falls back to the
guess and nothing is written under the old name:

| Reading  | Guess                                                                                                                          |
| -------- | ------------------------------------------------------------------------------------------------------------------------------ |
| title    | shown: `properties.title`, else the id. Editable: the property `displayTemplate` names when it is exactly `{name}` and `name` is a string; else none |
| due      | the property a `temporal(point: <name>)` binding names (the trait admits `at`, `endsAt` and `dueAt`), declared or supplied by the trait; else a declared `datetime` named `dueAt`; else none |
| dueDay   | a `date` named `dueDay`; else none                                                                                              |
| priority | an `enum` named `priority`; else none                                                                                           |
| order    | a `decimal` named `position`; else none                                                                                         |
| group    | the one single (not repeated) `reference` named `list`, `project` or `area` whose `kind` the grant reads; none when there is no such reference or more than one |
| parent   | the one single (not repeated) `reference` whose `kind` is the collection's own kind; none when there is none or more than one. A collection record's `parent` naming a property that is not such a reference is ignored, as for the other readings |

A reference to the collection's own kind is never a group: a kind is not
grouped by its own records, which are its steps' parents.

Each collection also says:

- **`viewOnly`:** the grant does not write the kind.
- **`creatable`:**
  - the grant writes the kind;
  - it is the preference's `newTasks` (absent: the app's own task);
  - every `required` property is the editable title or one of the readings.

## A record

Every record of a collection that is not deleted is an item.

- **`standing`:** `proposed`, `open`, `done` or `dropped`, from its status
  value (`KindStatus.standing`).
- **Moves:** the status value's moves (a machine's declared moves, or an
  enum's every other value), each with its standing.
- **Actions:** each is the moves to one standing, empty unless the
  collection is writable:
  - `accept`: proposed to open;
  - `dismiss`: proposed to dropped;
  - `complete`: open to done;
  - `wontDo`: open to dropped;
  - `reopen`: done or dropped to open.

  `accept` and `reopen` never lead to a proposed value. A move that names an
  undeclared value is not a move.
- **`group`:** the group reference's record path, `none` when the record holds
  none, `missing` when it names a record the token does not hold or holds
  deleted. `null` when the collection has no group reading.
- **Its due:** the due reading's instant, and the due day reading's day, else
  the instant's day in `timeZone`.
- **`band`, for an open item only:**
  - dated: `lateOrUrgent` when past due (the instant before `now`, else the
    day before today), `comingUp` when due within today and the next 7 days,
    `later` beyond;
  - undated: `lateOrUrgent` when its priority is pressing, else `noDate`.
- **Pressing:** a priority's declared values, lowest first, are pressing as
  follows. Of four or more, the top two; of two or three, the top one; of
  one, none.

## Nesting

A task may be a step of another, and a group may sit inside another, to
any depth.

- **A record's parent:** the record its parent reading names, where that
  is a live record of the same kind the app holds (an item of the same
  collection, or a group of the same group kind) other than itself; else
  none, and the record is drawn at the top. A parent that is deleted,
  out of reach or never existed is none.
- **A group kind's parent reading:** the one single reference from the
  group kind to itself (the app's own list's `parent`); none where there is
  none or several. A group kind the token does not read the declaration of
  has none. There is no setting for it.
- **Loops:** where parents lead back to where they started (two devices'
  moves crossing), the record of the lowest id in the loop has no parent,
  compared as strings, so every record is drawn once.
- **A parent that is deleted:** where the parent reference cascades
  (`onDelete: cascade`, as a task's does) and names a record held
  deleted, the record is gone with it, at any depth: it is no item and
  counts nowhere, since the server's cascade deletes it. A platform
  counts as deleted, too, a record whose delete waits on the device. A
  parent that does not cascade (a list's) and is deleted reads as none.
- **What a delete reaches:** a task's delete takes every task whose own
  parent reference names it and cascades, and theirs, followed by what
  each record holds rather than by the tree drawn, so a loop the tree
  breaks is counted too; a parent reference that does not cascade takes
  nothing. A list's takes its own tasks and what their deletes reach.
- **A step's group:** a record with a parent is in its top ancestor's
  group, whatever its own group reference says: `group` in `items` is
  that one, and so is every count by group. A writer keeps a step in its
  parent's group; a reader that finds them apart draws the step under its
  parent.
- **A list's tree:** a list shows its items as a tree, each section its
  own (the open items, the closed ones): an item is drawn under its parent
  where its parent is in the same section, else at the top; siblings in
  the list's order (the order reading, compared as exact decimals, those
  with none after, then the path); depth first. A list by due date sorts
  siblings by due, then the same. Needs you, No date and the suggestions
  are no list: each item is drawn on its own, at the top.
- **Groups as a tree:** a collection's groups are drawn the same way,
  siblings in the group kind's order (below). A top-level group is drawn
  with every group inside it where it or any of them holds open items; a
  group inside another is drawn in its tree whatever it holds.
- **Steps:** a task's steps are its children that are not suggestions;
  closed are those done or dropped.

## Order

- **lateOrUrgent:** dated first, by due ascending (an instant itself; a day
  alone at its start in `timeZone`); then undated by priority: nearest the
  top of its own collection's values first (the top is 0, the one under it
  1), so the highest of a two-value ladder ranks with the highest of a
  five-value one.
- **comingUp, later:** by due ascending.
- **Ties, in any band:** the order reading where both are of one kind and
  hold one, compared as exact decimals, never as floating-point numbers;
  then `createdAt`; then the path.
- **suggestions:** every proposed item, newest `createdAt` first, ties by
  path.

## Expect

```text
collections  [{kind, enabled, viewOnly, creatable, title: name|null, due, dueDay,
              priority, order: name|null, group: {property, kind}|null}],
             every candidate, the app's own first, then by kind
items        {path: {standing, accept, dismiss, complete, wontDo, reopen: [values],
              group, band: band|null}}
needsYou     {lateOrUrgent, comingUp, later: [paths], noDate, suggestions, badge: counts}
             badge is lateOrUrgent's count; suggestions never count as open
suggestions  [paths]
groups       [{collection, kind, rows: [{group: path|none|missing, open}]}]
             one per collection with a group reading, in collections' order;
             rows are groups holding open items, in the group kind's order
             reading (a decimal named position) where it has one, else by
             title; then none, then missing; each only when its count is above 0
pins         [paths], where a case says it: the preference's pins that show, in
             its order: a record held and not deleted, of the group kind of an
             enabled collection's group reading
nesting      where a case says it:
  readings   [{collection, parent: name|null, groups: name|null}]: every
             candidate, in collections' order: its parent reading, and its
             group kind's (null where it has no group reading)
  parents    {path: path}: every item and every group of an enabled
             collection's group kind that has a parent, and that parent; one
             absent is at the top
  lists      [{collection, group: path|none|missing, open: [[path, depth]]}]:
             one per row of `groups`, in its order: that row's open items of
             the collection as its list draws them in the owner's order, depth
             0 at the top
  steps      {path: [closed, of]}: every item with steps
```

Where `groups` says rows are "groups holding open items", a group whose
tree holds some is one: rows are drawn as the tree, and a row's `open`
counts its own items alone.

## Commands

```text
{accept|dismiss|complete|wontDo|reopen: path, to?: value, edits?: {property: value}}
```

- **The value:** the action's one value, or `to` when it names one of them.
- **A choice:**
  - With several values and no `to`, the expected `writes` is empty and the
    case says `choices: [values]`.
  - An action not offered writes nothing.
- **The write:** one patch, `{op: "patch", path, ifVersion: version,
  properties}`. The properties are the status property set to the value,
  then `edits`.
- **Reopening** also sets to `null` each property the move into the current
  state stamps (a machine transition's `stamps`), so a reopened task holds no
  completion time. It reopens no step.
- **Closing a task closes its open steps:** a decision that moves a task to
  done or dropped (complete, won't do, dismiss) also moves each open item
  under it, at any depth, to the same standing, after its own patch and in
  the tree's order (depth first, siblings in the owner's order): the same
  value where the step's own move to that standing offers it, else its one
  value; a step with several and not that one is left, as is a suggestion.
  One patch each, under the same undo.

Commands that move a record in the tree, each its writes in order. A
patch carries only what changed (a position already where it goes is not
written); a create names no state; `id` is the one the device chose:

```text
{addStep: path, name, id}      a new task of the parent's collection under `id`: its
                               name, its parent, the parent's group, and its position
                               after the parent's last step
{move: path, to: group|null}   the app's own task to another list (null: none): on it
                               the list, `parent` null where it had one, its position
                               after the last task at the top of that list; then on
                               each item under it, depth first, the list where its own
                               differs
{setParent: path, to: path|null}  a step of `to`, after its last step and in its group;
                               null: a task of its own after the last at the top of the
                               group it is drawn in. The group is written where the
                               record's own differs, on it and on each item under it.
                               Nothing where `to` is the task or under it, of another
                               kind, or the collection has no parent reading; a parent
                               that was gone is only cleared, its position kept
{createList: name, id, inside: path|null}  a list of the app's own: its name, its
                               position after the last list inside `inside`, its parent
{moveList: path, under: path|null}  its parent, its position after the last list there;
                               nothing where `under` is the list or inside it
{deleteList: path}             each list whose parent is it, in its order, a patch of
                               its parent to the deleted list's own (null at the top);
                               then {op: "delete", path, ifVersion}. Nothing goes with
                               it but its own tasks: a list's parent does not cascade
```

A create is `{op: "create", path, properties}`. A parent picker offers
neither the record nor any record under it. A reference is checked when it
is written: a step's create never reaches the server before its parent's
(the outbox sends in the order written), and no write names a parent that
is gone (a parent deleted while an editor was open is dropped from its
save). A parent that is gone is read as none and left as the record holds
it until the owner moves the record. Indent (a step of the
sibling drawn above it) and outdent (out of its parent, right after it)
are `setParent` with a place, and no case holds them.

## Words

The new screens' words, written once here so every platform says the same
thing. A presenter writes them; a test on each side holds its presenter to
them. `{n}`, `{collection}` and the like are filled in, and a count of one
takes the singular.

| Where                     | Words                                                                                                   |
| ------------------------- | ------------------------------------------------------------------------------------------------------- |
| Needs you, the queue row  | `{n} suggestions` / `1 suggestion`; under it `Tasks waiting for you to accept or dismiss`               |
| Needs you, the undated row| `No date`; under it `Open tasks with no due date`; its count                                            |
| The queue                 | title `Suggestions`; under it `Accept one to put it on your list, or dismiss it.`; `Select`; empty: `No suggestions`, `Suggested tasks show here until you accept or dismiss them.` |
| A suggestion's row        | its title; meta `{collection} · {written}` then its due and its group; `Dismiss`, `Accept`              |
| A suggestion's page       | `Suggestion in {collection} · written {written}`; the description under the property's label; `Details`; `Collection`; docked `Dismiss`, `Accept` |
| Several destinations      | a sheet titled `Accept as`, `Dismiss as`, `Done as`, `Won't do as` or `Reopen as`, each value by its declared label, and `Cancel` |
| Select                    | `Select`; while selecting `{n} selected`, `Accept`, `Dismiss`, `Cancel`                                 |
| Undo                      | `Accepted`, `Dismissed`, `Done`, `Won't do`, each with `Undo`                                           |
| Lists                     | `Search lists and projects` (the group kinds' plural labels, lower case, joined); `Pinned`; a section per group kind headed by its plural label with its full reference under it; `No {reference label}` (`No list`, `No project`) with `Tasks with no {reference label}` under it; `Missing`, with `Tasks whose {reference label} is gone or out of reach`; `{n} more with nothing open` |
| A group                   | `{kind label} · {status}` and `{n} open` under the title, its status only where it does not stand open (no `Active`); the queue row as on Needs you; `To Do`; `Done`; `Pin`, `Unpin` |
| Settings                  | a row `Collections`, `{n} on`                                                                           |
| Collections               | title `Collections`; `Every collection of yours with a done state. Turn one on to see its tasks here; Substrate Tasks then asks to change them.`; section `Show tasks from`; a row's meta `{n} open`, `{n} suggested`, `grouped by {reference label}`, `View only`; footer `Turning a collection off only hides it here. Its tasks stay where they are.`; section `Save new tasks to`, row `New tasks` |
| A collection              | its label as the title and its full reference under it; `Group by`, each single reference by its label with its target kind under it, and `Nothing`, `One list of every task`; `How its states read`: `Suggestion`, `Open`, `Done`, `Dropped`, each with its values; `Fields the app shows`: `Title`, `Due`, `Due day`, `Priority`, `Order`, each with its property or `None` |
| Approval                  | turning a collection on: `Substrate Tasks needs your approval to change your {collection}.` and `Approve`; refused: `Not approved. {collection} stays view only.` Grouping by a kind out of reach: `Substrate Tasks needs your approval to read your {group kind plural}.` and `Approve`; refused: `Not approved. {collection} stays ungrouped.` |
| View only                 | a view-only collection's suggestion row says `View only` in its meta, in place of Dismiss and Accept; its page, a view-only task's page and the collection's page show `Substrate Tasks needs your approval to change your {collection}.` with `Approve`, which asks for `write:<kind>` whether or not the collection is on |
| A grouping out of reach   | the collection's page keeps the chosen reference marked as chosen and shows `Substrate Tasks needs your approval to read your {group kind plural}.` with `Approve`; a task's group value is `Out of reach` until then, never the reference's label |
| Lists, ungrouped          | a section `Collections` holding each on collection that groups by nothing, with its open count          |
| A group kind's label      | its declared label where the token reads its declaration, else its name in words (`area` gives `Area`, `Areas`) |
| A step's row              | in a list, under its task, indented a step per depth up to three; elsewhere at the top with `in {parent}` on a line of its own, as in a list where its task is not drawn above it; a task with steps says `{closed} of {n}`, shown or hidden, beside its disclosure; its disclosure `Hide steps`, `Show steps` |
| A task's steps            | `Add Step` (its menu and its page), `Indent Task`, `Outdent Task` (its menu in a list; Outdent on a step's page); the editor's `Parent`, `None` and the open tasks of the list chosen, each named with the tasks it is a step of (`Plan the launch › Call the caterer`); a step's page shows `Parent` |
| Lists inside lists        | under its list, indented as a step is, whether it holds open tasks or not: a list inside another is drawn in its tree and nowhere else among the rows; only a top-level list with nothing open in it or in any list inside it waits behind `{n} more with nothing open` (counting every list there), drawn as its own tree; its disclosure `Hide lists inside`, `Show lists inside`; `New List Inside…`; a list's page `in {path}` and `Inside`, with `Top Level` and every list but itself and those inside it, each by its record's id; a list named on its own (pinned, search, a choice of list) by its path, `Work › Launch`, and renamed from its own name |
| A disclosure's state      | `Expanded`, `Collapsed`, for a screen reader beside `Hide steps` / `Show steps` and `Hide lists inside` / `Show lists inside` |
| Naming a list             | `New List` or `Rename List`; the field `Name`; `A task list's name, such as Groceries or Home.`, or inside another `It goes inside “{list}”.`; `Add`, `Rename`, `Cancel` |
| Deleting a list           | counts every task the server's cascade reaches: the tasks whose list it is and every step under them, wherever it sits (`Its {n} tasks are deleted with it.`, `Its {n} tasks, {m} steps among them, are deleted with it.`; `Delete List and {n} Tasks`); then, where lists sit inside it, `Its {n} lists move up to “{parent}”.` or `… move to the top level.` |
| Deleting a task with steps| asked first where its parent reference cascades (a task with none, or whose kind's steps do not go with it, is deleted at once): `Delete “{name}” and its {n} steps?` (`… and its step?`), `Its {n} steps are deleted with it, wherever they are.` (`Its 1 step is deleted with it.`), `Delete Task and {n} Steps`, `Cancel`; the app writes the task's delete alone, and the server's cascade takes every step under it |
