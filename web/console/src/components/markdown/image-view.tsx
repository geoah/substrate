/** A picture inside the editor. Read, it opens full size on a click. Edited,
 * selecting it opens the line under it that says what it shows, the text a
 * screen reader reads and any other Markdown reader sees. */

import { ImageIcon } from "lucide-react"
import { NodeViewWrapper, type ReactNodeViewProps } from "@tiptap/react"

import { ExternalLink } from "@/components/external-link"
import { StoredPicture } from "@/components/media/picture"
import { Input } from "@/components/ui/input"
import { safeExternalHref } from "@/lib/safe-url"
import { cn } from "@/lib/utils"
import { blobOf, type ImageAttrs } from "./image"

export function ImageView({
  node,
  editor,
  selected,
  getPos,
}: ReactNodeViewProps) {
  const { src, alt, href } = node.attrs as ImageAttrs
  const digest = blobOf(src)
  const editing = editor.isEditable
  if (!digest) return <LinkedPicture src={href || src} alt={alt} />
  // One attribute, set in place: replacing the node, as `updateAttributes`
  // does, would end the selection this line shows for.
  const describe = (text: string) => {
    const at = getPos()
    if (at === undefined) return
    editor.view.dispatch(editor.state.tr.setNodeAttribute(at, "alt", text))
  }
  const leave = () => {
    const at = getPos()
    // At once, not on the next frame as the `focus` command does: moving the
    // selection takes this input away, and keys typed until then are lost.
    editor.view.focus()
    if (at !== undefined) editor.commands.setTextSelection(at + node.nodeSize)
  }
  return (
    <NodeViewWrapper
      as="span"
      data-picture=""
      className={cn(
        "inline-flex max-w-full flex-col items-start gap-1.5 align-bottom",
        editing && selected && "rounded-md ring-2 ring-ring ring-offset-2"
      )}
    >
      <StoredPicture digest={digest} alt={alt} opens={!editing} />
      {editing && selected && (
        <span
          contentEditable={false}
          className="flex w-full items-center gap-2 px-1.5 pb-1.5 text-xs text-muted-foreground"
        >
          <label className="flex min-w-0 flex-1 items-center gap-2">
            <span className="shrink-0">Description</span>
            <Input
              value={alt}
              placeholder="What the picture shows"
              className="h-7 min-w-40 flex-1 text-sm text-foreground"
              onChange={(e) => describe(e.target.value)}
              onKeyDown={(e) => {
                if (
                  (e.key === "Enter" && !e.metaKey && !e.ctrlKey) ||
                  e.key === "Escape"
                ) {
                  e.preventDefault()
                  e.stopPropagation()
                  leave()
                }
              }}
            />
          </label>
        </span>
      )}
    </NodeViewWrapper>
  )
}

/** A picture kept at another address: named and linked, never loaded. */
function LinkedPicture({ src, alt }: { src: string; alt: string }) {
  const href = safeExternalHref(src)
  const label = alt || "Picture"
  return (
    <NodeViewWrapper
      as="span"
      data-linked-picture=""
      title={src}
      className="inline-flex max-w-full items-center gap-1 rounded-[5px] bg-hover px-1.5 align-bottom"
    >
      <ImageIcon aria-hidden className="size-3.5 shrink-0 text-faint" />
      {href ? (
        <ExternalLink href={href} nofollow>
          {label}
        </ExternalLink>
      ) : (
        <span>{label}</span>
      )}
    </NodeViewWrapper>
  )
}
