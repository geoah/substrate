# Adding a lesson

Start in [recipes.yaml](recipes.yaml). The guide reads entries in order.
Each has a stable URL id, title, short description, level and action. Name
the outcome in the title. Use `shortTitle` for the link on Home. Without
one the link uses the full title.

For **Learn by doing**, add a `lesson` explaining one idea, a `practice`
exercise with an observable result and the `topics` the lesson teaches.
Pick the main concepts from [the guide primitives](primitives.ts). For
example, `topics: [kind, reference]` shows **Kinds** and **References**
beside the Visits lesson and in its heading. The order is yours.
Every `collection` also appears in the first-run examples. For a starter
only, omit all three fields.

For example, a new collection needs only a YAML entry.

```yaml
- id: cookbook
  title: Keep a cookbook
  level: Beginner
  action: collection
  description: Save dishes and how long they take.
  package: cookbook
  name: dish
  fields:
    - name: name
      type: string
      example: Lemon potatoes
    - name: minutes
      type: int
      example: 45
```

## Reuse an action

- `collection` and `link` share a field table, a package name and the
  option to add a record after Apply. A link also names the target kind.
- `provider` names a catalog package and the collection it brings. The
  provider page handles account consent and secrets. Keep credentials out
  of recipes, examples and chat. Model setup reuses the console's secret
  picker, provider records and Moss override.
- `view` lets the owner select a collection, columns, filter and order.
  Moss can suggest columns, a sort order and one filter from the same
  choices as the form. Review shows up to three matching records.
  Applying saves a view record.
- `agent` uses the configured chat model with an editable instruction and
  its own budget. Set `agentLabel` for the preview. The writing coach has
  no tools.
- `function` uses [the list cleaner](text-function.ts) with a package and
  a name. The owner chooses whether to remove duplicates, sort lines or
  keep lines matching a phrase. This lesson needs no provider key.
- `watch` uses a text field the owner chooses or a specific source kind
  and property. The console supplies the function and trigger. The mail
  shortlist uses the Gmail message fields and a dedicated function.
  Mail subjects match whole words or phrases. Local fields match literal
  substrings. A history lesson watches a local field and saves snapshots
  of delivered values instead of looking for a keyword.

## Extend the builder

Use [the guide icons](primitive-icon.tsx) for concepts and the console’s
`KindGlyph` for a specific collection. A kind preview pairs its fields
with an example record. A function shows input and output. Reuse
[the automation sequence](automation-flow.tsx) to show the trigger,
function and resulting record. Keep the practice exercise short.

The guided conversation shares the agent chat’s message renderer,
composer frame and stop control. Render only the owner’s input and
validated replies in the guide. Keep the final write behind Apply.

[recipes.ts](recipes.ts) validates the catalog and defines the plan shared
by [build.tsx](build.tsx) and [workshop-plan.ts](workshop-plan.ts). Add a
new action there when the existing forms cannot express the operation.
Keep declarations and scripts in typed builders. Moss supplies validated
parameters through a plan-only conversation. The console constructs each
write, including any permissions, and shows it before Apply.

Cover new actions with a test under this directory. Check that the YAML
matches the request, that prerequisites work on a fresh repository, and
that retrying a partial change preserves the owner's edits.

[The fixture test](recipe-plans.test.ts) compares the generated YAML to
the plans used by the engine test. When changing a plan, run
`pnpm exec vitest run recipe-plans.test.ts -u` in `web/console`, review
the fixture diff, then run `go test -count=1 -run '^TestGettingStartedPlans$' ./internal/engine`
from the repository root.
