---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0369. Text names a stored file by its blob address, and that keeps the file

## Context and Problem Statement

A record holds a picture or a file in a `blobref` property. A `markdown` value
could not hold one: the console's editor dropped `![…](…)` when it saved, and
the blob sweep deletes, about a minute after the upload, a blob no `blobref`
names. The address a picture gets in stored text is read by every later
client, so it is chosen once, as the record link's was
([0137](0137-a-record-link-in-markdown-is-a-substrate-url-of-its-record-path.md)).

## Considered Options

- The blob's record address after the `substrate://` scheme, in Markdown's own
  picture and link syntax
- The API's path, `![alt](/api/v1/blobs/<digest>)`
- A `data:` URL holding the bytes in the text
- A new core kind, `file`, that text and records both reference
- The spelling of the first option, with the writer also naming every blob in
  a `blobref` property of the same record

## Decision Outcome

Chosen: the blob's record address. A picture is
`![alt](substrate://substrate.reamde.dev/core/blob/blob-sha256-<hex>)` and any
other file is `[name](<the same address>)`. A blob is already a record whose
id is the digest of its bytes, so this is 0137's spelling with nothing added.
It holds no repository name and no server, so an export, an import, an `apply`
of a document read back and a rename leave it working.

A `blobref` property stays the way a record holds files, one or several. A
`file` kind would give each picture a second record with a life of its own to
keep in step with the text, and the blob's manifest already holds the name,
the media type and the size.

The server counts the address as a use of the blob. Each blob a `markdown`
value names is a row of the derived `refs` index, beside the rows of the
reference properties, so three things follow:

- The sweep keeps a blob that a live record's text names.
- An app's token reads a blob when a record of a kind it reads names it, by
  `blobref` or in text, and may store one when it writes a kind that declares
  either. This widens the rule of
  [0219](0219-an-apps-token-reads-windows-aggregates-semantic-search-blobs-and-the-feeds-history-over-the-kinds-it-reads-and-calls-the-functions-its-call-scope-names.md)
  and [0202](0202-an-apps-approval-sets-up-what-it-needs-and-its-token-delivers-to-its-webhook.md).
- `filter.referencing` on the blob's address lists the records whose text
  shows it. 0137 says a link in prose is not among a record's referrers. That
  still holds for a link to any other record.

The engine looks for the address and does not parse Markdown. A write whose
text names a blob the repository lacks is stored: a `blobref` refuses there,
but refusing here would stop a person saving a paragraph because an old
picture in it is gone.

A client draws the bytes only when they are a PNG, JPEG, GIF, WebP or AVIF by
their first bytes. Everything else, SVG included, is a named download, because
an SVG can carry script and the media type is whatever the uploader said.

### Consequences

- Good, because a plain Markdown reader shows the description or the file's
  name, and needs no change to do it.
- Good, because the same bytes in a property and in text are one blob, held
  until neither names it.
- Bad, because the API path would show in a browser with a session cookie and
  this address shows only in a client that resolves it. Reads need a bearer
  token, so an `<img>` could not load the path either.
- Bad, because an address inside a code block keeps its blob too.
- Bad, because a server from before this record does not count the text: its
  sweep deletes the pictures only text names. Going back to one needs a
  backup.
- Bad, because a picture dropped from the text is swept after the save, so
  putting the old text back does not bring the bytes back.

### Confirmation

`internal/engine/textblobs_db_test.go` holds the sweep, the reverse read and a
rebuild; `TestAnAppReadsABlobTextItReadsNamesAndNoOther` in `internal/api`
holds the token rule; `web/console/src/components/markdown/markdown.test.ts`
holds the spelling's round trip.

## More Information

Built on `blobref`'s `mediaTypes`
([0190](0190-a-blobref-declares-the-media-types-of-its-bytes.md)) staying a
hint for clients. Revisit if reads of a blob ever get an address a browser can
load without a token, or if a file needs properties of its own.
