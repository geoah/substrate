/** A record link's mark inside the editor: the record's chip, which reads the
 * live title. The stored title is only what other Markdown readers show. A
 * stored file is a record too: its name, and a button that downloads it. */

import { NodeViewWrapper, type ReactNodeViewProps } from "@tiptap/react"

import { RecordRef } from "@/components/identity/record-ref"
import { StoredFile } from "@/components/media/picture"
import { BLOB_KIND } from "@/lib/core-kinds"
import type { RecordLinkAttrs } from "./record-link"

export function RecordLinkView({ node }: ReactNodeViewProps) {
  const { kind, id, title } = node.attrs as RecordLinkAttrs
  if (kind === BLOB_KIND) {
    return (
      <NodeViewWrapper as="span" data-stored-file="">
        <StoredFile digest={id} name={title} />
      </NodeViewWrapper>
    )
  }
  return (
    <NodeViewWrapper as="span" data-record-chip="">
      <RecordRef kind={kind} id={id} variant="chip" />
    </NodeViewWrapper>
  )
}
