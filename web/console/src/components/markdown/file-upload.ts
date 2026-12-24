/** Pictures and files brought into the editor: picked from the `/` menu,
 * pasted or dropped. Each one is stored first and named in the text once it
 * is, a picture drawn and any other file as a link (decision record 0369).
 * Until then it is a mark beside the text, not a part of it: the document
 * never holds an upload that is still under way or that failed. */

import { Extension, type Editor } from "@tiptap/core"
import { Fragment } from "@tiptap/pm/model"
import { Plugin, PluginKey, type EditorState } from "@tiptap/pm/state"
import { Decoration, DecorationSet, type EditorView } from "@tiptap/pm/view"

import { BLOB_ADDRESS, holdBlob, putBlob } from "@/lib/api/blobs"
import { BLOB_KIND } from "@/lib/core-kinds"
import { byteSize } from "@/lib/ink-record"
import { PICTURE_TYPES, pictureType } from "@/lib/pictures"
import { beginUpload, pickFiles, type Upload } from "@/lib/uploads"

interface Pending {
  id: number
  /** The files of one paste, drop or pick, which land in their order. */
  batch: number
  file: File
  pos: number
  error?: string
  upload: Upload
}

type Step =
  | { add: Pending[] }
  | { fail: number; error: string }
  | { again: number }
  | { drop: number }
  /** Stored: its mark goes, and the rest of its batch follows `end`. */
  | { land: number; end: number }

const key = new PluginKey<Pending[]>("fileUpload")
let ids = 0

function find(state: EditorState, id: number): Pending | undefined {
  return key.getState(state)?.find((p) => p.id === id)
}

function reduce(pending: Pending[], step: Step): Pending[] {
  if ("add" in step) return [...pending, ...step.add]
  if ("fail" in step)
    return pending.map((p) =>
      p.id === step.fail ? { ...p, error: step.error } : p
    )
  if ("again" in step)
    return pending.map((p) =>
      p.id === step.again ? { ...p, error: undefined } : p
    )
  if ("drop" in step) return pending.filter((p) => p.id !== step.drop)
  const landed = pending.find((p) => p.id === step.land)
  return pending
    .filter((p) => p !== landed)
    .map((p) =>
      p.batch === landed?.batch && p.id > landed.id
        ? { ...p, pos: step.end }
        : p
    )
}

/** The mark a pending file shows at its place: under way, or what went wrong
 * and the two things to do about it. */
function mark(view: EditorView, { id, file, error }: Pending): HTMLElement {
  const el = document.createElement("span")
  el.contentEditable = "false"
  el.dataset.upload = error ? "failed" : "uploading"
  el.setAttribute("role", error ? "alert" : "status")
  const text = document.createElement("span")
  text.textContent = error
    ? `${file.name} did not upload. ${error}`
    : `Uploading ${file.name} (${byteSize(file.size)})…`
  el.append(text)
  const button = (label: string, run: () => void) => {
    const b = document.createElement("button")
    b.type = "button"
    b.textContent = label
    b.setAttribute("aria-label", `${label}: ${file.name}`)
    b.addEventListener("click", (e) => {
      e.stopPropagation()
      run()
    })
    el.append(b)
  }
  if (error) {
    button("Try again", () => {
      find(view.state, id)?.upload.again()
      dispatch(view, { again: id })
      void send(view, id)
    })
    button("Remove", () => drop(view, id))
  }
  return el
}

function dispatch(view: EditorView, step: Step) {
  view.dispatch(view.state.tr.setMeta(key, step).setMeta("addToHistory", false))
}

function drop(view: EditorView, id: number) {
  dispatch(view, { drop: id })
  view.focus()
}

/** Store one file and write it into the text where its mark stands. */
async function send(view: EditorView, id: number) {
  const pending = find(view.state, id)
  if (!pending) return
  const { file } = pending
  const meta = { name: file.name, mediaType: file.type || undefined }
  let digest: string
  let picture: boolean
  try {
    digest = (await putBlob(file, meta)).digest
    holdBlob(digest, file, meta)
    picture = Boolean(pictureType(await file.slice(0, 64).arrayBuffer()))
  } catch (e) {
    if (view.isDestroyed || !find(view.state, id)) return
    dispatch(view, {
      fail: id,
      error: e instanceof Error ? e.message : String(e),
    })
    pending.upload.failed()
    return
  }
  // Closed, or its place deleted, while it was on its way.
  if (view.isDestroyed || !find(view.state, id)) return
  land(view, id, digest, picture)
  pending.upload.close()
}

/** A picture's first description: its file name without the ending. A
 * browser calls every pasted picture `image.png`, which describes nothing. */
function describe(name: string): string {
  const said = name.replace(/\.[a-z0-9]{1,5}$/i, "")
  return said === "image" ? "" : said
}

function land(view: EditorView, id: number, digest: string, picture: boolean) {
  const { state } = view
  const { schema } = state
  const { file, pos } = find(state, id)!
  const node = picture
    ? schema.nodes.image.create({
        src: `${BLOB_ADDRESS}${digest}`,
        alt: describe(file.name),
      })
    : schema.nodes.recordLink.create({
        kind: BLOB_KIND,
        id: digest,
        title: file.name,
      })
  const { tr } = state
  const $pos = state.doc.resolve(pos)
  const parent = $pos.parent
  const alone = schema.nodes.paragraph.create(null, node)
  let end: number
  if (
    parent.isTextblock &&
    parent.type.validContent(Fragment.from(node)) &&
    // In running text a picture takes a line of its own; a list item, a
    // table cell and an empty line keep it in place.
    (!picture || $pos.depth > 1 || parent.content.size === 0)
  ) {
    tr.insert(pos, node)
    end = pos + node.nodeSize
  } else if (parent.isTextblock) {
    let at: number
    if ($pos.parentOffset === parent.content.size || parent.type.spec.code)
      at = $pos.after()
    else if ($pos.parentOffset === 0) at = $pos.before()
    else {
      // The space between the two halves goes with the split.
      const spaced = parent.textBetween(
        $pos.parentOffset - 1,
        $pos.parentOffset,
        "",
        "\ufffc"
      )
      const cut = spaced === " " ? pos - 1 : pos
      if (cut < pos) tr.delete(cut, pos)
      tr.split(cut)
      at = cut + 1
    }
    tr.insert(at, alone)
    end = at + alone.nodeSize - 1
  } else {
    tr.insert(pos, alone)
    end = pos + alone.nodeSize - 1
  }
  view.dispatch(tr.setMeta(key, { land: id, end } satisfies Step))
}

/** Store files and write them into the text at `pos`, or at the cursor. */
export function insertFiles(view: EditorView, files: File[], pos?: number) {
  if (!files.length) return
  const batch = ++ids
  const add = files.map((file) => ({
    id: ++ids,
    batch,
    file,
    pos: pos ?? view.state.selection.to,
    upload: beginUpload(),
  }))
  dispatch(view, { add })
  void (async () => {
    // One after another, so they land in the order they came.
    for (const { id } of add) {
      if (view.isDestroyed) return
      await send(view, id)
    }
  })()
}

/** Ask for pictures, or for any files, and insert what is chosen. */
export async function chooseFiles(editor: Editor, what: "picture" | "file") {
  const files = await pickFiles(
    what === "picture" ? PICTURE_TYPES.join(",") : undefined
  )
  if (editor.isDestroyed) return
  editor.commands.focus()
  insertFiles(editor.view, files)
}

export const FileUpload = Extension.create({
  name: "fileUpload",
  addProseMirrorPlugins() {
    return [
      new Plugin<Pending[]>({
        key,
        state: {
          init: () => [],
          apply(tr, pending) {
            const moved = tr.docChanged
              ? pending.flatMap((p) => {
                  const at = tr.mapping.mapResult(p.pos)
                  return at.deletedAcross ? [] : [{ ...p, pos: at.pos }]
                })
              : pending
            const step = tr.getMeta(key) as Step | undefined
            return step ? reduce(moved, step) : moved
          },
        },
        view: () => ({
          update(view, before) {
            // A save waits for no upload whose place in the text is gone.
            const now = key.getState(view.state)!
            for (const p of key.getState(before) ?? [])
              if (!now.some((n) => n.id === p.id)) p.upload.close()
          },
        }),
        props: {
          decorations(state) {
            return DecorationSet.create(
              state.doc,
              key.getState(state)!.map((p) =>
                Decoration.widget(p.pos, (view) => mark(view, p), {
                  key: `${p.id}:${p.error ?? ""}`,
                  side: 1,
                  ignoreSelection: true,
                  stopEvent: () => true,
                })
              )
            )
          },
          handlePaste(view, event) {
            const data = event.clipboardData
            // A copied table or text brings a picture of itself along: the
            // text is what was copied.
            if (!data?.files.length || data.getData("text/plain")) return false
            insertFiles(view, [...data.files])
            return true
          },
          handleDrop(view, event, _slice, moved) {
            if (moved || !event.dataTransfer?.files.length) return false
            event.preventDefault()
            const at = view.posAtCoords({
              left: event.clientX,
              top: event.clientY,
            })
            insertFiles(view, [...event.dataTransfer.files], at?.pos)
            return true
          },
        },
      }),
    ]
  },
  onDestroy() {
    for (const p of key.getState(this.editor.state) ?? []) p.upload.close()
  },
})
