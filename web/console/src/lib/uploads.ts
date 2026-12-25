/** The uploads an open editor is waiting for. A surface that saves when the
 * reader leaves it asks here first: opening the file picker takes the focus
 * away, and a save made while a file is on its way would store the text
 * without it. One list for the page, because one save can cover several
 * editors. */

export interface Upload {
  failed: () => void
  /** Going again after a failure. */
  again: () => void
  /** Stored, or given up. */
  close: () => void
}

const open = new Map<object, "uploading" | "failed">()
const waiting = new Set<() => void>()

function settle() {
  if ([...open.values()].includes("uploading")) return
  for (const done of waiting) done()
  waiting.clear()
}

export function beginUpload(): Upload {
  const key = {}
  open.set(key, "uploading")
  return {
    failed: () => {
      if (open.has(key)) open.set(key, "failed")
      settle()
    },
    again: () => {
      if (open.has(key)) open.set(key, "uploading")
    },
    close: () => {
      open.delete(key)
      settle()
    },
  }
}

/** Why the open editors cannot be saved yet, or undefined when they can. */
export function uploadsUnfinished(): string | undefined {
  const states = [...open.values()]
  if (states.includes("failed"))
    return "A file did not upload. Try it again or remove it, then save."
  if (states.length)
    return "A file is still uploading. Save again once it is done."
  return undefined
}

/** Stop a form's write that would leave a file behind. */
export function refuseUnfinishedUploads() {
  const unfinished = uploadsUnfinished()
  if (unfinished) throw new Error(unfinished)
}

/** Wait for the uploads under way, and answer what still stops a save. */
export async function uploadsSettled(): Promise<string | undefined> {
  if ([...open.values()].includes("uploading"))
    await new Promise<void>((done) => waiting.add(done))
  return uploadsUnfinished()
}

let picking = false

/** Whether the file picker is open, so the focus it took is not a reader
 * leaving the editor. */
export function pickerOpen(): boolean {
  return picking
}

/** Ask the reader for files. Answers none when they close the picker. */
export function pickFiles(accept?: string): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement("input")
    input.type = "file"
    input.multiple = true
    if (accept) input.accept = accept
    input.hidden = true
    const done = () => {
      window.removeEventListener("pointerdown", done, true)
      window.removeEventListener("keydown", done, true)
      picking = false
      resolve([...(input.files ?? [])])
      input.remove()
    }
    input.addEventListener("change", done, { once: true })
    input.addEventListener("cancel", done, { once: true })
    // A browser that says nothing about a closed picker: the next thing the
    // reader does on the page means it is gone.
    window.addEventListener("pointerdown", done, true)
    window.addEventListener("keydown", done, true)
    // In the page, because Safari drops the change event of a detached input.
    document.body.append(input)
    picking = true
    input.click()
  })
}
