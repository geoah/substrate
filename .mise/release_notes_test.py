"""Exercise the release workflow without GitHub credentials or a model."""
import base64
import json
import io
import unittest
from unittest.mock import patch

import release_notes as notes

CHANGELOG = """# Changelog
## [0.141.0](compare) (2026-12-18)
### ⚠ BREAKING CHANGES
* Stop the server.
### Added
* **apps:** search ([#21](https://github.com/geoah/substrate/issues/21)) ([abcdef1](https://github.com/geoah/substrate/commit/abcdef1234567890abcdef1234567890abcdef12))
* filter ([bbbbbbb](https://github.com/geoah/substrate/commit/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb))
### Fixed
* **engine:** index cleanup ([ccccccc](https://github.com/geoah/substrate/commit/cccccccccccccccccccccccccccccccccccccccc))
### Documentation
* Ignore this.
## [0.140.1](compare) (2026-12-17)
### Fixed
* already read
"""
SECTION = next(notes.sections(CHANGELOG))
BASE = {"version": notes.BASELINE, "date": "2026-12-17"}
SEARCH, FILTER, CLEANUP = SECTION[2]
NOTE = {"scope": "Apps", "text": "Search and filter dashboards.", "ids": [0, 1]}


def context(entry):
    return {"title": entry[1]}, None


def completion(kind, batch):
    if kind == "added":
        return json.dumps({"notes": [NOTE], "omitted": []})
    return '{"notes":[],"omitted":[0]}'


class ReleaseNotes(unittest.TestCase):
    def setUp(self):
        notes.pull_request.cache_clear()
        notes.titled_overrides.cache_clear()

    @patch.dict("os.environ", OPENROUTER_API_KEY="test")
    def test_structured_request(self):
        response = {"choices": [{"message": {"content": "draft"}}]}
        with patch.object(notes.urllib.request, "urlopen", return_value=io.BytesIO(json.dumps(response).encode())) as call:
            self.assertEqual(notes.complete("added", [{"id": 0, "title": "Search"}]), "draft")
            request = call.call_args.args[0]
            payload = json.loads(request.data)
            self.assertEqual(payload["response_format"]["json_schema"]["schema"], notes.RESPONSE)
            self.assertEqual(json.loads(payload["messages"][1]["content"])["added"][0]["title"], "Search")
            self.assertEqual(request.get_header("Authorization"), "Bearer test")

    def test_selection_and_context(self):
        self.assertEqual(SEARCH, "#21@abcdef123456")
        self.assertEqual(FILTER, "bbbbbbbbbbbb")
        with patch.object(notes, "gh", side_effect=[
            "Search\nBREAKING CHANGE: stop the server", "<!--\nRelease-note: omit\n-->UI\n## How it was checked\nRelease-note: Apps | Search."
        ]):
            data, override = notes.context(SECTION[2][SEARCH])
        self.assertEqual(data, {"title": "**apps:** search", "commit": "Search", "description": "UI"})
        self.assertEqual(override, "Apps | Search.")
        with self.assertRaises(ValueError):
            next(notes.sections(CHANGELOG.replace("* filter", "* missing reference\n* filter")))

    @patch.object(notes, "context", context)
    def test_one_commit_with_several_entries(self):
        line = CHANGELOG.splitlines()[6]
        section = next(notes.sections(CHANGELOG.replace(
            line, line + "\n" + line.replace("filter", "sort"))))
        self.assertEqual(list(section[2]), [SEARCH, FILTER, FILTER + "/2", CLEANUP])
        self.assertEqual(section[2][FILTER + "/2"][1], "sort")
        answers = [json.dumps({"notes": [NOTE], "omitted": [2]}), '{"notes":[],"omitted":[0]}']
        with patch.object(notes, "complete", side_effect=answers):
            draft = notes.draft(section, {})
        self.assertEqual(draft["omitted"], [FILTER + "/2", CLEANUP])
        draft["omitted"].remove(FILTER + "/2")
        with self.assertRaises(ValueError):
            notes.validate(draft, section)

    def test_override_one_change_of_a_squash(self):
        line = CHANGELOG.splitlines()[6]
        section = next(notes.sections(CHANGELOG.replace(line, "\n".join(
            line.replace("filter", title) for title in ["filter", "**apps:** sort (a to z)", "group", "hide"]))))
        body = ("Release-note: Apps | Not for these.\r\n"
                "Release-note (apps: sort (a to z)): Apps | Sort and group dashboards.\r\n"
                "<!-- Release-note (filter): omit -->\r\n"
                "Release-note (group): Apps | Sort and group dashboards.\r\n"
                "Release-note (hide): omit\r\n")

        def api(path, *_):
            return "22\n" if path.endswith("b/pulls") else body if path.endswith("/pulls/22") else ""

        answers = [json.dumps({"notes": [NOTE], "omitted": []}), '{"notes":[],"omitted":[0]}']
        with patch.object(notes, "gh", side_effect=api), patch.object(notes, "complete", side_effect=answers) as model:
            draft = notes.draft(section, {})
        self.assertEqual(draft["added"], [
            {"scope": "Apps", "text": "Sort and group dashboards.", "sources": [FILTER + "/2", FILTER + "/3"]},
            {"scope": "Apps", "text": NOTE["text"], "sources": [SEARCH, FILTER]}])
        self.assertEqual(draft["omitted"], [FILTER + "/4", CLEANUP])
        self.assertEqual([change["title"] for change in model.call_args_list[0].args[1]], ["**apps:** search", "filter"])
        twice = body + "Release-note (hide): omit\n"
        notes.pull_request.cache_clear()
        notes.titled_overrides.cache_clear()
        with patch.object(notes, "gh", side_effect=lambda path, *_: "22" if path.endswith("b/pulls") else twice), \
                self.assertRaises(ValueError):
            notes.context(section[2][FILTER])

    @patch.object(notes, "context", context)
    def test_reuse_grouped_and_omitted_sources_after_version_bump(self):
        with patch.object(notes, "complete", side_effect=completion) as model:
            draft = notes.draft(SECTION, {})
            self.assertEqual(model.call_count, 2)
            self.assertEqual(draft["added"][0]["sources"], [SEARCH, FILTER])
            self.assertEqual(draft["omitted"], [CLEANUP])
            model.reset_mock()
            new = notes.draft(("0.142.0", SECTION[1], SECTION[2]), draft)
            model.assert_not_called()
            self.assertEqual(new, dict(draft, version="0.142.0"))
            draft["inputs"][FILTER] = "outdated"
            notes.draft(SECTION, draft)
            model.assert_called_once()
            self.assertEqual(model.call_args.args[0], "added")

    def test_source_overrides_need_no_model(self):
        with patch.object(notes, "context", side_effect=[
                ({}, "Apps | Search all dashboards."), ({}, "omit"), ({}, "omit")]), \
                patch.object(notes, "complete") as model:
            release = notes.draft(SECTION, {})
            self.assertEqual(release["added"][0]["text"], "Search all dashboards.")
            self.assertEqual(release["omitted"], [FILTER, CLEANUP])
            model.assert_not_called()
        with patch.object(notes, "context", return_value=({}, "engine | Internal.")), self.assertRaises(ValueError):
            notes.draft(SECTION, {})

    @patch.object(notes, "context", context)
    def test_reject_unknown_duplicate_missing_or_unsafe_model_output(self):
        for change in [dict(scope="engine"), dict(ids=[0, 0, 1]), dict(ids=[0]),
                       dict(ids=[-1, 0]), dict(ids=[True, 0]), dict(text="See https://example.com"),
                       dict(text="\n"), dict(text="a" * 221)]:
            result = json.dumps({"notes": [dict(NOTE, **change)], "omitted": []})
            with self.subTest(change=change), patch.object(notes, "complete", return_value=result), \
                    self.assertRaises(ValueError):
                notes.draft(SECTION, {})
        with patch.object(notes, "complete", side_effect=TimeoutError), self.assertRaises(TimeoutError):
            notes.draft(SECTION, {})

    @patch.object(notes, "context", context)
    @patch.object(notes, "complete", completion)
    @patch.dict("os.environ", GITHUB_REPOSITORY="geoah/substrate")
    def test_write_only_the_reviewed_file_at_the_exact_head(self):
        head = "a" * 40
        draft = notes.draft(SECTION, {})
        with patch.object(notes, "gh", side_effect=[json.dumps([BASE]), CHANGELOG, ""]) as api:
            notes.write(head, draft)
            args = json.loads(api.call_args.kwargs["payload"])["variables"]["input"]
            self.assertEqual(args["expectedHeadOid"], head)
            self.assertEqual(args["branch"]["branchName"], notes.BRANCH)
            addition, = args["fileChanges"]["additions"]
            self.assertEqual(addition["path"], notes.NOTES)
            self.assertEqual(json.loads(base64.b64decode(addition["contents"])), [draft, BASE])
        with patch.object(notes, "gh", side_effect=[json.dumps([draft, BASE]), CHANGELOG]):
            notes.write(head, draft)  # No third call to push identical notes.
        with patch.object(notes, "gh", side_effect=[json.dumps([BASE]), CHANGELOG]), self.assertRaises(ValueError):
            notes.write(head, dict(draft, version="0.142.0"))


if __name__ == "__main__":
    unittest.main()
