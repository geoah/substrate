import { describe, expect, it } from "vitest"
import { extractProgram, readHeader, sameProgram } from "./program"

const PROGRAM = [
  "# name: Books",
  "# icon: book-open",
  "# description: The books I read",
  "root = Col([title])",
  'title = Text("Books")',
].join("\n")

describe("extractProgram", () => {
  it("takes a closed block out, with the prose before and after", () => {
    const reply = `Here is your app.\n\n\`\`\`openui-lang\n${PROGRAM}\n\`\`\`\n\nAsk for changes any time.`
    const parts = extractProgram(reply)
    expect(parts.before).toBe("Here is your app.")
    expect(parts.after).toBe("Ask for changes any time.")
    expect(parts.program).toBe(PROGRAM)
    expect(parts.open).toBe(false)
    expect(parts.lines).toBe(5)
  })

  it("answers an open block as far as it has arrived", () => {
    const reply = `Building it now.\n\`\`\`openui-lang\n${PROGRAM.split("\n").slice(0, 4).join("\n")}\n`
    const parts = extractProgram(reply)
    expect(parts.open).toBe(true)
    expect(parts.program).toBe(
      PROGRAM.split("\n").slice(0, 4).join("\n") + "\n"
    )
    expect(parts.lines).toBe(4)
    expect(parts.after).toBe("")
  })

  it("leaves a closing fence half arrived out of the program", () => {
    const parts = extractProgram(`\`\`\`openui-lang\n${PROGRAM}\n\`\``)
    expect(parts.open).toBe(true)
    expect(parts.program).toBe(PROGRAM)
  })

  it("answers an empty program while only the opening fence has arrived", () => {
    expect(extractProgram("Sure.\n```openui-lang")).toMatchObject({
      before: "Sure.",
      program: "",
      open: true,
    })
    expect(extractProgram("Sure.\n```openui-lang\n")).toMatchObject({
      program: "",
      open: true,
    })
  })

  it("answers no program for a reply with no block", () => {
    const parts = extractProgram("Which collection should it show?")
    expect(parts).toEqual({
      before: "Which collection should it show?",
      after: "",
      program: null,
      open: false,
      lines: 0,
    })
  })

  it("ignores a block of another language", () => {
    const parts = extractProgram("```json\n{}\n```")
    expect(parts.program).toBeNull()
  })

  it("takes the last block when a reply quotes an earlier one", () => {
    const reply =
      "```openui-lang\nold = 1\n```\nNow:\n```openui-lang\nroot = 2\n```"
    expect(extractProgram(reply).program).toBe("root = 2")
  })
})

describe("readHeader", () => {
  it("reads the three comments", () => {
    expect(readHeader(PROGRAM)).toEqual({
      name: "Books",
      icon: "book-open",
      description: "The books I read",
    })
  })

  it("answers an empty string for one that is missing or empty", () => {
    expect(readHeader("# name: Films\n# description:\nroot = x")).toEqual({
      name: "Films",
      icon: "",
      description: "",
    })
  })

  it("keeps the first of a repeated comment", () => {
    expect(readHeader("# name: A\n# name: B").name).toBe("A")
  })
})

describe("sameProgram", () => {
  it("ignores whitespace at the ends of the program and of its lines", () => {
    expect(sameProgram("root = 1  \n", "\nroot = 1")).toBe(true)
    expect(sameProgram("root = 1", "root = 2")).toBe(false)
  })
})
