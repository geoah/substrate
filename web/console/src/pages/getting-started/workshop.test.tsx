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
  const show = (local: KindInfo[]) => (
    <QueryClientProvider client={client}>
      <Workshop local={local} model="my-model" onPlan={review} />
    </QueryClientProvider>
  )
  const { rerender } = render(show([collection]))
  return {
    requests,
    review,
    change: (local: KindInfo[]) => rerender(show(local)),
  }
}

const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }))
const answer = (name: string, value: string) =>
  fireEvent.change(screen.getByRole("textbox", { name }), { target: { value } })
const goal = "What would you like to build?"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("building with Moss", () => {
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
    expect(requests[1].message).toContain("Yes, numerically")
    answer(more.questions[0], "Five")
    click("Send answers")
    await waitFor(() => expect(review).toHaveBeenCalledOnce())
    expect(review.mock.calls[0][0].resultKind).toBe("~/library/book")
    click("Review again")
    expect(review.mock.calls[1][0]).toBe(review.mock.calls[0][0])
    answer("What would you like to change?", "Use a different package")
    click("Revise proposal")
    await waitFor(() => expect(review).toHaveBeenCalledTimes(3))
    expect(review.mock.calls[2][0].resultKind).toBe("~/reading/book")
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

  it("requires two different questions before any proposal", async () => {
    const { review } = open(book, {
      ...questions,
      questions: ["Same?", "Same?"],
    })
    click("Travel logs")
    click("Plan with Moss")
    await screen.findByRole("alert")
    click("Plan with Moss")
    await screen.findByRole("alert")
    expect(review).not.toHaveBeenCalled()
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
