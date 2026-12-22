import { describe, expect, it } from "vitest"

import { watchNoticeOf } from "./watch-notice"

const url = "https://github.com/org/project/pull/12"

function words(env: Record<string, unknown>) {
  const notice = watchNoticeOf({ role: "system", content: JSON.stringify(env) })
  if (!notice) return undefined
  const pull = notice.pull ? `PR #${notice.pull.number}` : ""
  return [notice.tone, `${notice.before}${pull}${notice.after}`]
}

describe("watchNoticeOf", () => {
  const pull = {
    event: "workspaceWatchEvent",
    kind: "githubci",
    prNumber: 12,
    prUrl: url,
    total: 40,
    passing: 40,
    next: "Tell the owner.",
  }

  it.each([
    [{ reason: "ci_passed" }, "ok", "All 40 checks passed on PR #12"],
    [{ reason: "ci_passed", total: 1 }, "ok", "The check passed on PR #12"],
    [
      { reason: "ci_failed", failing: 2, pending: 5 },
      "bad",
      "2 of 40 checks failed on PR #12 while others still run",
    ],
    [
      { reason: "ci_failed", failing: 1, total: 1 },
      "bad",
      "1 of 1 check failed on PR #12",
    ],
    [{ reason: "review_activity" }, "quiet", "New review activity on PR #12"],
    [{ reason: "pr_conflict" }, "bad", "PR #12 conflicts with its base branch"],
    [{ reason: "pr_merged" }, "ok", "PR #12 was merged"],
    [
      { reason: "pr_closed" },
      "quiet",
      "PR #12 was closed without being merged",
    ],
    [
      { reason: "poll_failed", error: "502" },
      "bad",
      "Stopped following PR #12, which could not be read",
    ],
    [
      { event: "workspaceWatchExpired", reason: undefined },
      "quiet",
      "Stopped following PR #12",
    ],
    // Rows an older server wrote, some without the number.
    [
      { reason: "base_changed" },
      "quiet",
      "The base branch moved on under PR #12",
    ],
    [
      { reason: "access_lost", prNumber: undefined },
      "bad",
      "Stopped following the pull request, which could not be read",
    ],
    [{ reason: "something_new" }, "quiet", "News on PR #12"],
  ])("a pull request: %j", (over, tone, line) => {
    expect(words({ ...pull, ...over })).toEqual([tone, line])
  })

  it("links the pull request only over https", () => {
    const of = (prUrl: unknown) =>
      watchNoticeOf({
        role: "system",
        content: JSON.stringify({ ...pull, reason: "pr_merged", prUrl }),
      })?.pull
    expect(of(url)).toEqual({ number: 12, url })
    expect(of("javascript:alert(1)")).toEqual({ number: 12, url: null })
  })

  const check = { event: "workspaceWatchCompleted", kind: "sandboxcheck" }
  it.each([
    [{ exitCode: 0, verified: true }, "ok", "The background check passed"],
    [{ exitCode: 2 }, "bad", "The background check failed with exit code 2"],
    [
      { state: "failed", phase: "check interrupted" },
      "bad",
      "The background check was interrupted",
    ],
    [
      { state: "failed", error: "connection refused" },
      "bad",
      "The background check was lost: the sandbox did not answer",
    ],
    [
      { kind: "sandboxexec", exitCode: 0 },
      "ok",
      "The background command finished",
    ],
    [
      { event: "workspaceWatchCanceled" },
      "quiet",
      "The background check was canceled",
    ],
    [
      { event: "workspaceWatchExpired", kind: "sandboxexec" },
      "bad",
      "The background command did not report back in time",
    ],
  ])("work in the sandbox: %j", (over, tone, line) => {
    expect(words({ ...check, ...over })).toEqual([tone, line])
  })

  it("reads no other row as one", () => {
    expect(
      words({ event: "workContinued", reason: "deadline" })
    ).toBeUndefined()
    expect(
      watchNoticeOf({
        role: "user",
        content: JSON.stringify({ ...pull, reason: "pr_merged" }),
      })
    ).toBeUndefined()
    expect(
      watchNoticeOf({ role: "system", content: "{not json" })
    ).toBeUndefined()
    expect(watchNoticeOf({ role: "system", content: "null" })).toBeUndefined()
  })
})
