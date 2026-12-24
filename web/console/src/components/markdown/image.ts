/** A picture inside prose, stored as a Markdown image. Its target decides
 * what is shown (decision record 0369): a stored file's record address,
 * `![alt](substrate://substrate.reamde.dev/core/blob/<digest>)`, is drawn;
 * any other address is kept exactly as written and shown as a link, because
 * loading it would tell that address who is reading. */

import { Node, mergeAttributes, type MarkdownToken } from "@tiptap/core"
import { ReactNodeViewRenderer } from "@tiptap/react"

import { BLOB_ADDRESS, isBlobDigest } from "@/lib/api/blobs"
import { ImageView } from "./image-view"

export interface ImageAttrs {
  /** Where the bytes are: a blob's record address, or any other address. */
  src: string
  alt: string
  title: string
  /** What the picture links to, or empty: `[![alt](src)](href)`. */
  href: string
  /** The Markdown a file already held for a picture this console does not
   * draw, written back unchanged. */
  raw: string
}

/** The digest a stored picture's address names. */
export function blobOf(src: string): string | undefined {
  if (!src.startsWith(BLOB_ADDRESS)) return undefined
  const digest = src.slice(BLOB_ADDRESS.length)
  return isBlobDigest(digest) ? digest : undefined
}

/** The Markdown a picture is stored as. */
export function imageMarkdown(attrs: ImageAttrs): string {
  const { src, alt, title, href, raw } = attrs
  if (href) {
    const picture = imageMarkdown({ ...attrs, href: "" })
    return `[${picture}](${target(href)})`
  }
  if (raw) return raw
  const text = alt
    .replace(/\s*\n\s*/g, " ")
    .replace(/[\\[\]]/g, (c) => `\\${c}`)
  const said = title ? ` "${title.replace(/["\\]/g, (c) => `\\${c}`)}"` : ""
  return `![${text}](${target(src)}${said})`
}

/** An address as a Markdown target. */
function target(address: string): string {
  return /[\s()<>]/.test(address)
    ? `<${address.replace(/[<>\n]/g, encodeURIComponent)}>`
    : address
}

/** One image token's attributes. */
function read(token: MarkdownToken): ImageAttrs {
  const src = (token.href as string | undefined) ?? ""
  const raw = token.raw ?? ""
  return {
    src,
    alt: (token.text ?? "").replace(/\\([\\[\]])/g, "$1"),
    title: (token.title as string | null) ?? "",
    href: "",
    // A reference-style image (`![alt][id]`) has its address elsewhere in
    // the file, where nothing keeps it: written out in full instead.
    raw: !blobOf(src) && /\]\(/.test(raw) ? raw : "",
  }
}

/** Set while the parser reads what this tokenizer stands in for. */
let reading = false

/** The picture `src` opens with, a linked one included, as the parser reads
 * it. It goes by a token of its own: a paragraph lifts an `image` token that
 * stands alone out of itself, for an image that is a block, and a link is a
 * mark on text, which a picture cannot carry. */
function pictureToken(
  src: string,
  lexer: { inlineTokens: (src: string) => MarkdownToken[] }
): MarkdownToken | undefined {
  if (reading || !/^\[?!\[/.test(src)) return undefined
  reading = true
  try {
    const [first] = lexer.inlineTokens(src)
    const linked = first?.type === "link" && first.tokens?.length === 1
    const image = linked ? first.tokens![0] : first
    if (image?.type !== "image") return undefined
    return {
      type: "picture",
      raw: first.raw ?? "",
      attributes: {
        ...read(image),
        href: linked ? String(first.href ?? "") : "",
      },
    }
  } finally {
    reading = false
  }
}

export const MarkdownImage = Node.create({
  name: "image",
  group: "inline",
  inline: true,
  atom: true,
  selectable: true,
  draggable: true,

  addAttributes() {
    const kept = { default: "", rendered: false }
    return { src: kept, alt: kept, title: kept, href: kept, raw: kept }
  },

  // What a paste brings: this editor's own picture by its address, and a
  // web page's by its URL. A `data:` picture is dropped, since a value is no
  // place for its bytes.
  parseHTML() {
    return [
      {
        tag: "img",
        getAttrs: (el) => {
          const src =
            el.getAttribute("data-src") ?? el.getAttribute("src") ?? ""
          if (!blobOf(src) && !/^https?:\/\//i.test(src)) return false
          return {
            src,
            alt: el.getAttribute("alt") ?? "",
            title: el.getAttribute("title") ?? "",
          }
        },
      },
    ]
  },

  renderHTML({ node, HTMLAttributes }) {
    const { src, alt, title } = node.attrs as ImageAttrs
    return [
      "img",
      mergeAttributes(HTMLAttributes, {
        [blobOf(src) ? "data-src" : "src"]: src,
        alt,
        ...(title && { title }),
      }),
    ]
  },

  renderText({ node }) {
    return (node.attrs as ImageAttrs).alt
  },

  markdownTokenName: "picture",

  markdownTokenizer: {
    name: "picture",
    level: "inline",
    start: (src) => src.search(/\[?!\[/),
    tokenize: (src, _tokens, lexer) => pictureToken(src, lexer),
  },

  parseMarkdown: (token) => ({
    type: "image",
    attrs: token.attributes as ImageAttrs,
  }),

  renderMarkdown: (node) =>
    imageMarkdown({
      src: "",
      alt: "",
      title: "",
      href: "",
      raw: "",
      ...(node.attrs as Partial<ImageAttrs>),
    }),

  addNodeView() {
    return ReactNodeViewRenderer(ImageView, { as: "span" })
  },
})
