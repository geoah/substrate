import { Fragment, type ReactNode } from "react"
import { chatBlocks, type Block, type Inline } from "./chat-text"

export type PictureRun = Extract<Inline, { type: "picture" | "webPicture" }>

export interface ChatMessageProps {
  text: string
  streaming?: boolean
  styles?: Partial<
    Record<
      | "strong"
      | "inlineCode"
      | "heading"
      | "codeBlock"
      | "language"
      | "quote"
      | "rule"
      | "itemLine"
      | "checkbox"
      | "itemBody"
      | "scroll"
      | "table"
      | "head"
      | "th"
      | "row"
      | "td"
      | "pre"
      | "preWithLanguage"
      | "ordered"
      | "unordered"
      | "checkItem"
      | "paragraph",
      string
    >
  >
  record: (run: Extract<Inline, { type: "record" }>) => ReactNode
  picture?: (run: Extract<Inline, { type: "picture" }>) => ReactNode
  /** Render inline pictures and consecutive picture-only lines. Takes precedence over picture. */
  gallery?: (pictures: PictureRun[]) => ReactNode
  link: (run: Extract<Inline, { type: "link" }>) => ReactNode
  copyCode?: (text: string) => ReactNode
}

export function ChatMessage(host: ChatMessageProps) {
  return <Blocks blocks={chatBlocks(host.text, host.streaming)} host={host} />
}

function Runs({ runs, host }: { runs: Inline[]; host: ChatMessageProps }) {
  return (
    <>
      {runs.map((run, i) => {
        switch (run.type) {
          case "strong":
            return (
              <strong key={i} className={host.styles?.strong}>
                <Runs runs={run.runs} host={host} />
              </strong>
            )
          case "emphasis":
            return (
              <em key={i}>
                <Runs runs={run.runs} host={host} />
              </em>
            )
          case "strike":
            return (
              <del key={i}>
                <Runs runs={run.runs} host={host} />
              </del>
            )
          case "code":
            return (
              <code key={i} className={host.styles?.inlineCode}>
                {run.text}
              </code>
            )
          case "record":
            return <Fragment key={i}>{host.record(run)}</Fragment>
          case "picture":
          case "webPicture":
            if (host.gallery) {
              return <Fragment key={i}>{host.gallery([run])}</Fragment>
            }
            return (
              <Fragment key={i}>
                {run.type === "picture"
                  ? (host.picture?.(run) ?? run.alt)
                  : host.link({
                      type: "link",
                      href: run.href,
                      text: run.alt || run.href,
                    })}
              </Fragment>
            )
          case "link":
            return <Fragment key={i}>{host.link(run)}</Fragment>
          default:
            return <Fragment key={i}>{run.text}</Fragment>
        }
      })}
    </>
  )
}

// A run of image-only lines is one gallery, including when a model
// separates pictures with blank lines or spaces.
function groupPictures(blocks: Block[]) {
  const out: (
    | Block
    | {
        type: "gallery"
        pictures: PictureRun[]
      }
  )[] = []
  let gallery: PictureRun[] = []
  function flush() {
    if (gallery.length) {
      out.push({ type: "gallery", pictures: gallery })
      gallery = []
    }
  }
  for (const block of blocks) {
    if (block.type !== "paragraph") {
      flush()
      out.push(block)
      continue
    }
    let prose: Inline[][] = []
    for (const line of block.lines) {
      const runs = line.filter((r) => r.type !== "text" || r.text.trim())
      if (
        runs.length &&
        runs.every((r) => r.type === "picture" || r.type === "webPicture")
      ) {
        if (prose.length) out.push({ type: "paragraph", lines: prose })
        prose = []
        gallery.push(...runs)
      } else {
        flush()
        prose.push(line)
      }
    }
    if (prose.length) out.push({ type: "paragraph", lines: prose })
  }
  flush()
  return out
}

const HEADINGS = ["h1", "h2", "h3", "h4", "h5", "h6"] as const

function Blocks({ blocks, host }: { blocks: Block[]; host: ChatMessageProps }) {
  const items = host.gallery ? groupPictures(blocks) : blocks
  return items.map((block, i) => {
    switch (block.type) {
      case "gallery":
        return <Fragment key={i}>{host.gallery?.(block.pictures)}</Fragment>
      case "heading": {
        const Heading = HEADINGS[block.level - 1]
        return (
          <Heading key={i} className={host.styles?.heading}>
            <Runs runs={block.runs} host={host} />
          </Heading>
        )
      }
      case "code":
        return (
          <div key={i} className={host.styles?.codeBlock}>
            {block.language && (
              <div className={host.styles?.language}>{block.language}</div>
            )}
            <pre
              className={
                block.language ? host.styles?.preWithLanguage : host.styles?.pre
              }
            >
              <code>{block.text}</code>
            </pre>
            {host.copyCode?.(block.text)}
          </div>
        )
      case "quote":
        return (
          <blockquote key={i} className={host.styles?.quote}>
            <Blocks blocks={block.blocks} host={host} />
          </blockquote>
        )
      case "thematicBreak":
        return <hr key={i} className={host.styles?.rule} />
      case "list": {
        const List = block.ordered ? "ol" : "ul"
        return (
          <List
            key={i}
            start={block.ordered && block.start !== 1 ? block.start : undefined}
            className={
              block.ordered ? host.styles?.ordered : host.styles?.unordered
            }
          >
            {block.items.map((item, j) => (
              <li
                key={j}
                className={
                  item.checked === undefined
                    ? undefined
                    : host.styles?.checkItem
                }
              >
                <div className={host.styles?.itemLine}>
                  {item.checked !== undefined && (
                    <input
                      className={host.styles?.checkbox}
                      type="checkbox"
                      checked={item.checked}
                      disabled
                      aria-label={
                        item.checked ? "Completed task" : "Incomplete task"
                      }
                    />
                  )}
                  <div className={host.styles?.itemBody}>
                    <Blocks blocks={item.blocks} host={host} />
                  </div>
                </div>
              </li>
            ))}
          </List>
        )
      }
      case "table":
        return (
          <div
            key={i}
            role="region"
            aria-label="Markdown table"
            tabIndex={0}
            className={host.styles?.scroll}
          >
            <table className={host.styles?.table}>
              <thead className={host.styles?.head}>
                <tr>
                  {block.header.map((cell, column) => (
                    <th
                      key={column}
                      scope="col"
                      style={{ textAlign: block.align[column] }}
                      className={host.styles?.th}
                    >
                      <Runs runs={cell} host={host} />
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {block.rows.map((row, rowIndex) => (
                  <tr key={rowIndex} className={host.styles?.row}>
                    {row.map((cell, column) => (
                      <td
                        key={column}
                        style={{ textAlign: block.align[column] }}
                        className={host.styles?.td}
                      >
                        <Runs runs={cell} host={host} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      case "paragraph":
        return (
          <p key={i} className={host.styles?.paragraph}>
            {block.lines.map((line, j) => (
              <Fragment key={j}>
                {j > 0 && <br />}
                <Runs runs={line} host={host} />
              </Fragment>
            ))}
          </p>
        )
    }
  })
}
