# Reading a large MCP result

An ordinary successful remote read that exceeds its result budget can
return a `head`, an opaque `handle` and the name of a local `reader`.
Use that reader on the next model turn. Usually it is `read_mcp_result`.
The engine chooses a different name if the agent has already taken it.

## Reading the result

- Pass `{"handle":"…"}` to read a page of text. The zero-based `offset`
  counts bytes in the scrubbed result. Pass the returned `nextCursor` as
  `cursor` with the same arguments to read more.
- Add `"find":"timeout"` for case-sensitive literal search. A text page
  starts at the match. The cursor points to the next non-overlapping
  match, which can already be visible in the excerpt.
- For a JSON array of objects, pass `"fields":["id","title"]`. If the
  array is a top-level property, name it with `"array":"items"`. The
  result includes each row's zero-based index in the original array.
  Here `find` filters the original JSON rows before selecting fields.
- To match a second result, supply its handle and a shared key. For
  example, match each issue in an `items` array to its review in a
  `reviews` array.

```json
{
  "handle": "…",
  "array": "items",
  "joinHandle": "…",
  "joinArray": "reviews",
  "key": "id",
  "fields": ["title", "reviewer"]
}
```

The reader matches keys before selecting fields on both sides. The key
must exist and be a string or a number. Matching preserves numeric
spellings and never converts a string to a number. Each left row keeps
its index. Its `match` names the corresponding right row and index or
is `null` if there is none. Duplicate keys on the right are ambiguous
and stop the join. The engine contacts neither remote server for a page.
Both sources remain untrusted.

## Limits and recovery

Each run can retain 4 MiB of scrubbed source text in memory and read
256 KiB of encoded pages. Each page spends one tool call and fits
within 8 KiB and the current result budgets of both sources and the
agent. Each array can have 4,096 rows. A page carries at most 32 rows
and a projection selects up to 16 fields. If a row is too large,
select fewer fields or read text.

Handles and cursors expire when the run ends. A child, a later message
and an automatic resume each start with a fresh store. Every page
checks that the agent still has access to both tools and that their
connections and grants still match. After a change or a restart, ask
the source again. A compacted preview keeps its handle while the run
is active. The conversation keeps only the bounded preview and pages
the agent actually requested.

The [remote server's limits](../agents.md#remote-mcp-tools) still apply.
An HTTP response refused by the MCP client yields no handle. At the
client's 1 MiB text limit, `possiblyIncomplete` warns that a suffix may
be missing and the reader refuses JSON operations. A full store, a tool
error or a call requiring approval uses the ordinary bounded result.
Ask for a narrower remote query when the evidence may be incomplete.
