import Foundation
import SubstrateCore
import Testing

@testable import SubstrateChatCore

/// The words of a system turn the engine wrote about something the chat waits
/// for.
private func words(_ env: String) -> String? {
    let turn = Turn(id: "s1", role: .system, content: env)
    guard case let .system(text) = TurnPresenter.present(turn, agent: nil, live: false, decided: [], titles: [:]).body else { return nil }
    return text
}

@Suite("News of a pull request and of work in the background")
struct WatchNotices {
    @Test(arguments: [
        (#""reason":"ci_passed","total":40"#, "All 40 checks passed on PR #12"),
        (#""reason":"ci_passed","total":1"#, "The check passed on PR #12"),
        (#""reason":"ci_failed","failing":2,"total":40,"pending":5"#, "2 of 40 checks failed on PR #12 while others still run"),
        (#""reason":"ci_failed","failing":1,"total":1,"pending":0"#, "1 of 1 check failed on PR #12"),
        (#""reason":"review_activity""#, "New review activity on PR #12"),
        (#""reason":"pr_conflict""#, "PR #12 conflicts with its base branch"),
        (#""reason":"pr_merged","next":"Finish the plan.""#, "PR #12 was merged"),
        (#""reason":"pr_closed""#, "PR #12 was closed without being merged"),
        (#""reason":"poll_failed","error":"502""#, "Stopped following PR #12, which could not be read"),
        (#""reason":"base_changed""#, "The base branch moved on under PR #12"),
        (#""reason":"something_new""#, "News on PR #12"),
    ])
    func aPullRequest(_ said: String, _ line: String) {
        #expect(words(#"{"event":"workspaceWatchEvent","kind":"githubci","prNumber":12,\#(said)}"#) == line)
    }

    @Test func aPullRequestNoLongerFollowed() {
        #expect(words(#"{"event":"workspaceWatchExpired","kind":"githubci","prNumber":12}"#) == "Stopped following PR #12")
        // An older server's row did not name the pull request.
        #expect(words(#"{"event":"workspaceWatchExpired","kind":"githubci"}"#) == "Stopped following the pull request")
        #expect(
            words(#"{"event":"workspaceWatchEvent","kind":"githubci","reason":"pr_merged"}"#) == "The pull request was merged")
    }

    @Test(arguments: [
        (#""event":"workspaceWatchCompleted","kind":"sandboxcheck","exitCode":0"#, "The background check passed"),
        (#""event":"workspaceWatchCompleted","kind":"sandboxcheck","exitCode":2"#, "The background check failed with exit code 2"),
        (#""event":"workspaceWatchCompleted","kind":"sandboxcheck","phase":"check interrupted""#, "The background check was interrupted"),
        (
            #""event":"workspaceWatchCompleted","kind":"sandboxcheck","error":"refused""#,
            "The background check was lost: the sandbox did not answer"
        ),
        (#""event":"workspaceWatchCompleted","kind":"sandboxexec","exitCode":0"#, "The background command finished"),
        (#""event":"workspaceWatchCanceled","kind":"sandboxcheck""#, "The background check was canceled"),
        (#""event":"workspaceWatchExpired","kind":"sandboxexec""#, "The background command did not report back in time"),
    ])
    func workInTheSandbox(_ said: String, _ line: String) {
        #expect(words("{\(said)}") == line)
    }

    @Test func anotherRowIsLeftAsItIs() {
        #expect(words(#"{"event":"somethingElse"}"#) == #"{"event":"somethingElse"}"#)
    }
}
