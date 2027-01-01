// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import type { KindInfo } from "@/lib/api/types"
import type { Plan } from "./recipes"
import { Workshop } from "./workshop"

const questions = {
  summary: "One book may have several editions.",
  questions: ["Do you want one entry per edition?", "Should we track ratings?"],
}
const more = {
  summary: "A numeric rating lets you sort favorites.",
  questions: ["How many stars?", "Should a review be optional?"],
}
const book = {
  package: "library",
  name: "book",
  description: "A book I’ve read.",
  fields: [{ name: "name", type: "string", example: "Little Women" }],
}
const collection: KindInfo = {
  identity: "~/library/book",
  name: "book",
  package: "library",
  authority: "~",
  source: "installed",
  version: 1,
  description: "Books",
  definition: {
    displayTemplate: "{name}",
    properties: {
      name: { type: "string" },
      stars: { type: "int" },
      labels: { type: "string", repeated: true },
      secret: { type: "secret" },
    },
  },
}
function open(...replies: unknown[]) {
  const requests: {
    thread: string
    message: string
    autonomy: string
    environment: string
    model: string
  }[] = []
  const fetch = vi.fn(async (path: string, init: RequestInit) => {
    expect(path.endsWith("/chat")).toBe(true)
    requests.push(JSON.parse(String(init.body)))
    const result = {
      status: "ok",
      thread: "chat-1",
      reply: JSON.stringify(replies.shift()),
    }
    return new Response(JSON.stringify({ kind: "done", result }) + "\n")
  })
  vi.stubGlobal("fetch", fetch)
  const review = vi.fn<(plan: Plan) => void>()
  const client = new QueryClient()
  const show = (
    local: KindInfo[],
    reviewing = false,
    revisionHint?: string
  ) => (
    <QueryClientProvider client={client}>
      <Workshop
        local={local}
        model="my-model"
        onPlan={review}
        reviewing={reviewing}
        revisionHint={revisionHint}
      />
    </QueryClientProvider>
  )
  const { rerender } = render(show([collection]))
  return {
    requests,
    review,
    change: (local: KindInfo[]) => rerender(show(local)),
    preview: () => rerender(show([collection], true)),
    revise: (hint: string) => rerender(show([collection], false, hint)),
  }
}

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }))
const answer = (name: string, value: string) =>
  fireEvent.change(screen.getByRole("textbox", { name }), { target: { value } })
const goal = "What would you like to build?"
const revision = "What would you like to change?"
const summary = () =>
  screen.getByRole("region", { name: "Current proposal" }).textContent

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("building with Moss", () => {
  it("uses Enter to send and keeps the owner's words in the planning chat", async () => {
    const { requests, review } = open(questions, book)
    const composer = screen.getByRole("textbox", { name: goal })
    answer(goal, "Track my books")
    fireEvent.keyDown(composer, { key: "Enter", shiftKey: true })
    fireEvent.keyDown(composer, { key: "Enter", isComposing: true })
    expect(requests).toHaveLength(0)
    fireEvent.keyDown(composer, { key: "Enter" })
    await screen.findByText(questions.questions[0])
    expect(document.activeElement).toBe(
      screen.getByRole("textbox", { name: questions.questions[0] })
    )
    const conversation = screen.getByRole("region", { name: "Planning chat" })
    expect(
      conversation.querySelector('[data-slot="user-message"]')?.textContent
    ).toBe("Track my books")
    answer(questions.questions[0], "Keep all editions together")
    click("Send answers")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    fireEvent.click(screen.getByText("Questions and revisions"))
    expect(screen.getByText("Keep all editions together")).toBeTruthy()
    expect(requests).toHaveLength(2)
  })

  it("asks relevant questions in one plan-only chat, keeps the preview and revises on request", async () => {
    const { requests, review } = open(questions, more, book, {
      ...book,
      package: "reading",
    })
    click("Books")
    expect(
      screen.getByRole<HTMLTextAreaElement>("textbox", { name: goal }).value
    ).toContain("books")
    expect(requests).toHaveLength(0)
    click("Plan with Moss")
    await screen.findByText(questions.questions[1])
    expect(review).not.toHaveBeenCalled()
    answer(questions.questions[1], "Yes, numerically")
    click("Send answers")
    await screen.findByText(more.questions[0])
    expect(document.activeElement).toBe(
      screen.getByRole("textbox", { name: more.questions[0] })
    )
    expect(requests[1].message).toContain("Yes, numerically")
    expect(screen.getByText(questions.questions[1])).toBeTruthy()
    expect(screen.getByText("Yes, numerically")).toBeTruthy()
    expect(screen.getByText("Use your judgment.")).toBeTruthy()
    answer(more.questions[0], "Five")
    click("Send answers")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(review.mock.calls[0][0].resultKind).toBe("~/library/book")
    expect(summary()).toContain("~/library/book")
    expect(document.activeElement).toBe(
      screen.getByRole("textbox", { name: revision })
    )
    expect(
      screen.getByRole("table", { name: "Example record" }).textContent
    ).toContain("Little Women")
    click("Review again")
    expect(review.mock.calls[1][0]).toBe(review.mock.calls[0][0])
    answer(revision, "Use a different package")
    click("Revise proposal")
    await waitFor(() => expect(review).toHaveBeenCalledTimes(3))
    expect(review.mock.calls[2][0].resultKind).toBe("~/reading/book")
    expect(summary()).toContain("~/reading/book")
    expect(requests[3].message).toContain("Use a different package")
    expect(requests.map((r) => r.thread)).toEqual([
      "",
      "chat-1",
      "chat-1",
      "chat-1",
    ])
    expect(
      requests.every(
        (r) =>
          r.autonomy === "plan" &&
          r.environment === "@none" &&
          r.model === "my-model"
      )
    ).toBe(true)
  })

  it("suggests an editable correction from review without sending it automatically", async () => {
    const { requests, preview, revise } = open(questions, book, book)
    click("Books")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    click("Let Moss choose")
    await screen.findByText("Current proposal")
    preview()
    expect(screen.queryByText("Little Women")).toBeNull()
    revise("Choose another package because library already exists.")
    expect(screen.getByDisplayValue(/Choose another package/)).toBeTruthy()
    expect(requests).toHaveLength(2)
    answer(revision, "Call the package novels.")
    click("Revise proposal")
    await waitFor(() => expect(requests).toHaveLength(3))
    expect(requests[2].message).toContain("Call the package novels.")
    expect(requests[2].message).not.toContain("library already exists")
  })

  it("sends only safe field guidance on the next explicit retry", async () => {
    const invalid = {
      ...book,
      fields: [
        ...book.fields,
        {
          name: "stars",
          type: "private-invalid-type",
          example: "private-value",
        },
      ],
    }
    const { requests, review } = open(questions, invalid, book)
    click("Books")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    click("Let Moss choose")
    const error = await screen.findByRole("alert")
    expect(error.textContent).toContain("Field 2")
    expect(error.textContent).not.toContain("private-")
    expect(requests).toHaveLength(2)
    click("Let Moss choose")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(requests[2].message).toContain("Field 2")
    expect(requests[2].message).not.toContain("private-")
  })

  it("preserves unsupported goals and revisions and never substitutes another task", async () => {
    const unsupported = { unsupported: "This function can only clean lists." }
    const config = { package: "tidy", name: "clean", unique: true, sort: false }
    const { requests, review } = open(
      unsupported,
      questions,
      config,
      unsupported
    )
    expect(screen.getByRole("group", { name: "Project" })).toBeTruthy()
    click("Create a function")
    expect(screen.getByText("list cleaner")).toBeTruthy()
    answer(goal, "Download the latest news")
    click("Plan with Moss")
    expect((await screen.findByRole("alert")).textContent).toContain(
      unsupported.unsupported
    )
    expect(screen.getByDisplayValue("Download the latest news")).toBeTruthy()
    expect(review).not.toHaveBeenCalled()
    answer(goal, "Remove duplicates")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    expect(requests[1].message).not.toContain(unsupported.unsupported)
    click("Let Moss choose")
    await screen.findByText("Current proposal")
    answer(revision, "Send an email")
    click("Revise proposal")
    await screen.findByRole("alert")
    expect(screen.getByDisplayValue("Send an email")).toBeTruthy()
    expect(summary()).toContain("~/tidy/clean")
    expect(review).toHaveBeenCalledOnce()
  })

  it("retries invalid first questions in one chat until the goal changes", async () => {
    const { review, requests } = open(
      book,
      {
        ...questions,
        questions: ["Same?", "Same?"],
      },
      questions
    )
    click("Travel logs")
    click("Plan with Moss")
    await screen.findByRole("alert")
    click("Plan with Moss")
    await screen.findByRole("alert")
    expect(review).not.toHaveBeenCalled()
    expect(requests[1].thread).toBe("chat-1")
    expect(requests[1].message).toContain("Correct the previous reply")
    answer(goal, "Track train journeys")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    expect(requests[2].thread).toBe("")
    expect(requests[2].message).not.toContain("Correct the previous reply")
  })

  it("refuses a third round without discarding the answers", async () => {
    const { review } = open(questions, more, questions)
    click("Recipes")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    answer(questions.questions[0], "One")
    click("Send answers")
    await screen.findByText(more.questions[0])
    answer(more.questions[0], "Five")
    click("Send answers")
    await screen.findByRole("alert")
    expect(screen.getByDisplayValue("Five")).toBeTruthy()
    expect(review).not.toHaveBeenCalled()
  })

  it("uses the chosen text field and refuses a model-supplied function", async () => {
    const { review, requests } = open(
      questions,
      { package: "flagged", keyword: "favorite", source: "do something" },
      { package: "flagged", keyword: "favorite" }
    )
    click("Create an automation")
    expect(screen.getByText("linked follow-up")).toBeTruthy()
    answer(goal, "Flag favorites")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    expect(requests[0].message).toContain("~/library/book, field name")
    click("Let Moss choose")
    await screen.findByRole("alert")
    expect(review).not.toHaveBeenCalled()
    click("Let Moss choose")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(review.mock.calls[0][0].watch).toEqual({
      sourceKind: "~/library/book",
      property: "name",
      keyword: "favorite",
    })
    expect(summary()).toContain("“favorite”")
    expect(summary()).toContain("~/flagged/followup")
  })

  it("turns list cleanup settings into a tool and rejects custom code", async () => {
    const config = {
      package: "tidy",
      name: "cleanlist",
      unique: true,
      sort: false,
    }
    const { review } = open(questions, { ...config, source: "pass" }, config)
    click("Create a function")
    answer(goal, "Deduplicate a list")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    click("Let Moss choose")
    await screen.findByRole("alert")
    expect(review).not.toHaveBeenCalled()
    click("Let Moss choose")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(review.mock.calls[0][0].tool).toEqual("~/tidy/cleanlist")
    expect(summary()).toContain("~/tidy/cleanlist")
    expect(summary()).toContain("Remove exact duplicates.")
    expect(summary()).toContain("Keep the original order.")
  })

  it("limits view columns and filters to choices on the selected collection", async () => {
    const view = { name: "Rated books", columns: ["stars"], sort: "stars:desc" }
    const { review, requests } = open(
      questions,
      { ...view, columns: ["unknown"] },
      { ...view, filter: "secret-yes" },
      { ...view, filter: { stars: { exists: true } } },
      { ...view, filter: "stars-yes" }
    )
    click("Create a view")
    answer(goal, "Show only rated books, favorites first")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    expect(requests[0].message).toContain('"stars-yes":"Stars is set"')
    expect(requests[0].message).not.toContain("secret-yes")
    for (let attempt = 0; attempt < 3; attempt++) {
      click("Let Moss choose")
      await screen.findByRole("alert")
      expect(review).not.toHaveBeenCalled()
    }
    click("Let Moss choose")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(review.mock.calls[0][0]).toEqual({
      declarations: [],
      view: {
        collection: collection.identity,
        ...view,
        filter: "stars-yes",
      },
    })
    expect(summary()).toContain("Rated books")
    expect(summary()).toContain("Name, Stars")
    expect(summary()).toContain("Stars is set")
    expect(summary()).toContain("Stars, descending")
  })

  it("does not change the selected collection under a pending conversation", async () => {
    const { change, requests } = open(questions)
    click("Create a view")
    answer(goal, "Recent books")
    click("Plan with Moss")
    await screen.findByText(questions.questions[0])
    change([{ ...collection, identity: "~/new/book", package: "new" }])
    expect(screen.getByRole("alert").textContent).toContain(
      "no longer available"
    )
    click("Let Moss choose")
    expect(requests).toHaveLength(1)
  })
})
