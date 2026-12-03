#!/usr/bin/env python3
"""One invented day, written into a dev substrate as real records.

Substrate Today is drawn from records, so trying it needs a repository that
holds a day: projects with flags, tasks, suggested tasks with the assistant's
advice, medication and routines with some logs, a calendar with overlaps,
what happened overnight, and a change the assistant suggests. This writes
one, dated today on this machine's clock. Every person, project, message and
health detail in it is made up.

Since version 8 of the today package it also writes what says where each
thing starts (write_next): how an open task or a suggestion begins and who
asked, two tasks the owner waits on someone for, two that look done, one
offered as done that the owner said is still open, three agent sessions and
two receipts of what was sent in the owner's name.

    apps/today/dev/server.sh up          # the dev server and its packages
    apps/today/dev/seed.py               # wipe the day's kinds, then write the day
    apps/today/dev/seed.py --keep        # write over what is there, wiping nothing
    apps/today/dev/seed.py urgent checked held unchecked   # put urgent marks on
    apps/today/dev/seed.py urgent none   # take them off again
    apps/today/dev/seed.py wipe          # only wipe

It reads the server and a token from .dev/today-dev.env (server.sh writes
it), or from --server and --token. A wipe purges EVERY record of the kinds
the day uses in that repository, so it refuses a server that is not on this
machine unless --allow-remote is given.

The ids of what it writes are derived from short names (uuid5), in the
shape a minted kind takes, so a second run writes the same records.
"""

from __future__ import annotations

import argparse
import datetime
import json
import pathlib
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from zoneinfo import ZoneInfo

ROOT = pathlib.Path(__file__).resolve().parents[3]
ENV_FILE = ROOT / ".dev" / "today-dev.env"

S = "substrate.reamde.dev"
TASK, LIST = f"{S}/tasks/task", f"{S}/tasks/list"
ROUTINE, LOG = f"{S}/routines/routine", f"{S}/routines/routinelog"
MEDICATION, SCHEDULE = f"{S}/health/medication", f"{S}/health/medicationschedule"
PREFERENCE, PLAN, ADVICE = f"{S}/today/preference", f"{S}/today/plan", f"{S}/today/advice"
DIGEST, REVIEWMARK, DOSSIER = f"{S}/today/digest", f"{S}/today/reviewmark", f"{S}/today/dossier"
RETURNPOINT, RULE, PREPARATION = f"{S}/today/returnpoint", f"{S}/today/rule", f"{S}/today/preparation"
CORRECTION = f"{S}/today/correction"
CONTACT, REQUEST, TRIGGER = f"{S}/core/contact", f"{S}/core/recordpatchrequest", f"{S}/core/trigger"
EVENT, SERIES, CALENDAR = "~/calendar/event", "~/calendar/series", "~/calendar/calendar"

# What a wipe purges whole: the kinds the day is written into and the app
# writes into. Patch requests are purged by the ids below only, because a
# repository holds others. Contacts are left, and written over: once the
# repository holds a provider that core maps onto contacts (the chat
# stand-in's, chat.py) the server assigns a new contact's id itself, so a
# purged one could not be written again under the id the day names it by
# (write_contacts, which then finds the person by their address instead).
WIPED = [ADVICE, CORRECTION, DOSSIER, DIGEST, REVIEWMARK, RETURNPOINT, PLAN, PREFERENCE, PREPARATION, RULE, LOG, TASK, LIST, SCHEDULE, MEDICATION, ROUTINE, EVENT, SERIES, CALENDAR]

# What version 8 of the today package adds (write_next, at the foot of this
# file): agent sessions, what was sent in the owner's name, and a stand-in
# for a code host's pull requests and reviews, declared by this script in the
# repository's own namespace as calendar.yaml stands in for a calendar.
SESSION, RECEIPT = f"{S}/today/session", f"{S}/today/receipt"
PULL, REVIEW = "~/code/pullrequest", "~/code/review"
WIPED += [SESSION, RECEIPT, REVIEW, PULL]

NAMESPACE = uuid.UUID("5f6b7a00-0000-4000-8000-746f64617921")


def uid(name: str) -> str:
    """The record id for a short name: a UUID's canonical text, which a
    minted kind takes from any writer."""
    return str(uuid.uuid5(NAMESPACE, name))


# ---------------------------------------------------------------- the day

PEOPLE = {
    "tomas": "Tomas Varga", "viktor": "Viktor Lund", "henrik": "Henrik Aalto", "karim": "Karim Saleh",
    "casey": "Casey Moreau", "callum": "Callum Reyes", "marcus": "Marcus Bell", "grant": "Grant Okafor",
    "patrick": "Patrick Doyle", "stefan": "Stefan Kovac", "kenji": "Kenji Mori", "peter": "Peter Lindqvist",
    "noor": "Noor Haddad", "marco": "Marco Rinaldi", "wei": "Wei Zhao", "leo": "Leo Marsh", "jun": "Jun Park",
    "ned": "Ned Carver", "tariq": "Tariq Nasser", "wes": "Wes Tanner", "milan": "Milan Petrov",
    "rahul": "Rahul Menon", "hao": "Hao Chen", "dana": "Dana Whitlock", "maya": "Maya Keller",
    "ben": "Ben Arnold", "farid": "Farid Aziz", "imran": "Imran Sheikh",
}
OWNER_EMAIL = "you@example.com"

# (key, name, priority, what it is and where it stands)
PROJECTS = [
    ("extapi", "External API reliability", "high", "For 35 minutes overnight about one request in five failed. A release was rolled back and it has been steady since. Your check of the safety vendor endpoints is a day late."),
    ("euai", "EU AI Act", "high", "You called a short call for today at 19:30 with the data platform group. You said you would find the relevant docs first."),
    ("lantern", "Lantern", "high", "Image registration is unblocked for now. Wei posted a backend refactor and a volume API proposal, and is on leave from Monday."),
    ("hiring", "Hiring", "medium", "You interview Grant Okafor at 18:30. Peter is waiting for feedback on two interviews."),
    ("ghorgs", "GitHub orgs", "medium", "You named this as something to look into this week. Nothing has started."),
    ("security", "Security hardening", "none", "Vigil filed over 90 cluster findings overnight and none is triaged in the sources checked."),
    ("northfield", "Northfield bring-up", "none", "Northfield asked for a list of nodes to be drained for a cable swap. Stefan has it."),
    ("bastion", "Bastion", "none", "Henrik posted a proposal for Bastion's future and invited your comments."),
    ("tally", "Tally", "none", "App review flagged the last submission and your fix is in review."),
    ("home", "Home", "none", "A desk lamp and a jacket are on the way. The supplements refill is overdue."),
    ("admin", "Paperwork", "none", "Twelve open and none has a date. The passport renewal is the only one you marked high."),
    ("other", "Everything else", "none", "Leo shared the decisions from the first Product Review. Marco finished the account rename."),
]

# Projects inside projects (tasks 6): two inside Home, one inside that, and
# one inside Security hardening. (key, name, parent, priority, about)
SUBPROJECTS = [
    ("kitchen", "Kitchen renovation", "home", "low", "The worktop is the next choice. The fitter comes in January."),
    ("garden", "Garden", "home", "none", "Nothing is planned before the spring."),
    ("appliances", "Appliances", "kitchen", "none", "Three dishwashers are on the shortlist."),
    ("lockdown", "Cluster lockdown", "security", "none", "The lockdown policy is ready for staging."),
]

# (key, name, project, priority, people, why, extra properties)
TASKS = [
    ("t-vigil", "Triage the Vigil findings and review the four lockdown PRs", "security", "high", ["patrick"], "Over 90 since 02:03 and no owner in the sources checked. Patrick asked for the PR review on Tuesday.", {}),
    ("t-proxy", "Get the proxy update PR approved and deployed", "security", "high", [], "Two published vulnerabilities. A bot approved; it needs a person.", {}),
    ("p-vendor", "Verify the safety vendor endpoint claims", "extapi", "high", [], "You said on Tuesday: “I will go over these tomorrow.”", {"due": -1}),
    ("t-incident", "Read the incident write-up", "extapi", "medium", [], "Due by noon.", {"dueAt": "12:00"}),
    ("t-henrik", "Read Henrik's Bastion proposal", "bastion", "medium", ["henrik"], "You see Henrik at 15:00, and comments were asked for.", {"due": 0}),
    ("t-leo", "Read the Product Review decisions", "other", "none", ["leo"], "Leo shared them at 01:52.", {}),
    ("t-lin", "Enter your score for Lin", "hiring", "medium", [], "Friday's debrief is at 21:00.", {"due": 1}),
    ("p-feedback", "Give Peter feedback on two interviews", "hiring", "none", ["peter"], "Peter is waiting before Friday's debrief.", {"due": 1}),
    ("t-pharmacy", "Order the supplements refill", "home", "low", [], "It is overdue.", {}),
    ("t-followup", "Book the follow-up visit", None, "none", ["dana"], "No date. Worth deciding on the 08:00 call.", {}),
    ("t-passport", "Renew the passport", "admin", "high", [], "The only task you ever marked high.", {"deferrals": 3}),
    ("t-tally", "Fix and resubmit Tally", "tally", "none", [], "App review flagged it.", {}),
    ("t-form", "Fill in the council form", "admin", "none", [], "Came by mail on Tuesday.", {}),
    ("t-contrib", "Reply to a contributor on PR 31", "tally", "none", [], "The contributor waits to know what goes into the next build.", {}),
    ("t-keys", "Buy security keys", "admin", "none", [], "You said it on 24 September.", {"deferrals": 5, "notBefore": 2}),
    ("t-rollout", "Roll out the lockdown policy to staging", "lockdown", "none", [], "The policy passed review.", {}),
    ("t-worktop", "Choose the worktop", "kitchen", "none", [], "The fitter needs it by the end of the month.", {}),
    ("t-dishwasher", "Compare three dishwashers", "appliances", "none", [], "The shortlist is in your notes.", {}),
    # Two that name Tomas and wait for later weeks: they share a person with his 1:1 and nothing else.
    ("t-offsite", "Send Tomas the offsite dates", None, "none", ["tomas"], "Tomas asked for them before the end of the month.", {"notBefore": 6}),
    ("t-budget", "Go through the tooling budget with Tomas", "lantern", "none", ["tomas"], "The budget round opens in December.", {"notBefore": 11}),
]

# A task's steps (tasks 6), each a task under it in its list, in `position`
# order: the Vigil triage has five, one done, one due today and one with a
# step of its own; the passport renewal has three, one done. A done step is
# written open and then closed, so the server stamps when.
# (key, name, parent, project, done, due today)
STEPS = [
    ("s-sort", "Sort the findings into one ticket", "t-vigil", "security", True, False),
    ("s-pr1", "Review lockdown PR 1", "t-vigil", "security", False, True),
    ("s-pr2", "Review lockdown PR 2", "t-vigil", "security", False, False),
    ("s-pr3", "Review lockdown PR 3", "t-vigil", "security", False, False),
    ("s-pr4", "Review lockdown PR 4", "t-vigil", "security", False, False),
    ("s-egress", "Ask Patrick about the egress rule", "s-pr4", "security", False, False),
    ("s-photo", "Get a new passport photo", "t-passport", "admin", True, False),
    ("s-oldpassport", "Find the old passport", "t-passport", "admin", False, False),
    ("s-appointment", "Book the appointment", "t-passport", "admin", False, False),
]

# The fourteen suggested tasks, each with the assistant's answer and what its
# check found (CHECKS): eleven to keep, one of which it is not sure of, and
# three it would drop.
# (key, name, project, priority, people, where it came from, due today?, answer, reason, said)
# `said` is when the words were said, as (days ago, time of day): the task's
# `originAt` (tasks 5), which is how old a suggestion is. `{when}` in the
# words becomes that moment as a date ("on Wednesday 18 November at 21:37"),
# never today, tomorrow or a weekday alone: what is written into a record is
# read on a later day. Most are a day or two old, three are a week or more,
# which is past the seven quiet days after which `fade` abandons one.
SUGGESTED = [
    ("p-kenji", "Sync with Kenji about the stopped VMs", "security", "high", ["kenji"], "You said {when}: “I will catch Kenji in the morning, we are in the same office”", True, "task", "You said in the morning.", (1, "21:37")),
    ("p-tomas", "Fix the 1:1 clash with Tomas", "other", "medium", ["tomas"], "You said {when}: “Yes. Fixing it.”", False, "task", "You see Tomas at 14:20, and Thursdays at 14:00 are free on your calendar.", (1, "15:06")),
    ("p-casey", "Get back to Casey on renaming the shared account", "other", "medium", ["casey"], "You said {when}: “I will find out what the options are for renaming the account, not making a new one, and come back to you”", False, "task", "Marco finished the rename at 00:42. A two line reply is ready.", (1, "15:10")),
    ("p-marcus", "Send Marcus a couple of projects people are working on", "lantern", "high", ["marcus"], "You said {when}: “I can send you a couple of projects people are working on now and next”", False, "task", "You see Marcus at 17:40.", (12, "10:20")),
    ("p-dataplatform", "Find the docs for the data platform meeting", "euai", "high", [], "You said {when}: “I will try to find the relevant docs”", False, "task", "The call is at 19:30 and the 16:30 gap is the only free time before it.", (1, "22:45")),
    ("p-ticket", "File an IT ticket about the platform group membership", "security", "medium", ["hao"], "You said {when}: “Let me file a ticket and talk to IT to see what is going on.”", False, "task", "The permissions sync is at 20:00.", (1, "20:54")),
    ("t-stefan", "Reply to Stefan on the inventory, Halden and Brightwell", "northfield", "high", ["stefan"], "Stefan asked you directly {when}.", False, "task", "Halden and Brightwell is Friday at 20:00.", (2, "11:05")),
    ("t-wei", "Review Wei's refactor, PR 4188", "lantern", "medium", ["wei"], "Wei asked on Slack {when}.", False, "task", "Wei is away from Monday until 22 January.", (0, "05:09")),
    ("p-marco", "A week of time off and a bottle for Marco", "other", "low", ["marco"], "You said {when}: “A week off and a bottle of something good are yours. What do you drink?”", False, "task", "No day was said.", (0, "00:36")),
    ("p-origin", "Ask where the encryption requirement came from", "security", "low", [], "You said {when}: “I will ask, though”", False, "task", "You said you would ask, and nothing since shows whether you did.", (2, "22:29")),
    ("o-farid", "Tell Farid what happened once the announcement is out", "other", "low", ["farid"], "You said {when}: “There will be an announcement, and I can give you the short version”", False, "dismiss", "The announcement has no date, so there is nothing to act on yet.", (8, "16:12")),
    ("o-ben", "Send Ben the retro action items", "other", "low", ["ben"], "You said {when}: “I will send some action items over after the weekend.”", False, "task", "No day was said.", (9, "17:48")),
    ("o-maya", "Offer Maya any free slot for the urgent candidate interview", "hiring", "low", ["maya"], "You said {when}: “Any time my calendar shows free on these two days will do.”", False, "done", "You offered it {day}, and the interview is on your calendar at 18:30 today.", (15, "09:30")),
    ("o-peter", "Send Peter your notes on the two interviews", "hiring", "low", ["peter"], "Peter asked {when}: “Can you send me your notes on both interviews?”", False, "dismiss", "It is the feedback you already have as a task.", (3, "11:20")),
]

# What the check of each suggestion against its source found (today 5): its
# `verdict`, and with it the sentence that makes it the owner's (`quote`), who
# is waiting (`waiting`, where `{since}` becomes the day the words were said),
# the record that settles it (`evidence`, a meeting here) or the task it is the
# same as (`mergeInto`). The app keeps the ones advised `show` in their
# project's group, with the one it is not sure of (`unsure`: no option is
# marked, and its reason is said as doubt), and puts the others in one closed
# group at the end of the page, "Moss would drop 3 suggestions". A quote that the description already
# holds is not drawn a second time.
CHECKS = {
    "p-kenji": {"verdict": "show", "quote": "I will catch Kenji in the morning, we are in the same office"},
    "p-tomas": {"verdict": "show", "quote": "Yes. Fixing it.", "waiting": "Tomas Varga, since {since}"},
    "p-casey": {"verdict": "show", "quote": "I will find out what the options are for renaming the account, not making a new one, and come back to you",
                "waiting": "Casey Moreau, since {since}"},
    "p-marcus": {"verdict": "show", "quote": "I can send you a couple of projects people are working on now and next", "waiting": "Marcus Bell, since {since}"},
    "p-dataplatform": {"verdict": "show", "quote": "I will try to find the relevant docs"},
    "p-ticket": {"verdict": "show", "quote": "Let me file a ticket and talk to IT to see what is going on."},
    "t-stefan": {"verdict": "show", "quote": "Can you reply on the inventory before Halden and Brightwell on Friday?", "waiting": "Stefan Kovac, since {since}"},
    "t-wei": {"verdict": "show", "quote": "Tagging you on the refactor. I am away from Monday, so a review this week would help.", "waiting": "Wei Zhao, since {since}"},
    "p-marco": {"verdict": "show", "quote": "A week off and a bottle of something good are yours. What do you drink?"},
    "p-origin": {"verdict": "unsure"},
    "o-ben": {"verdict": "show", "quote": "I will send some action items over after the weekend."},
    "o-farid": {"verdict": "drop"},
    "o-maya": {"verdict": "settled", "evidence": ("meeting", "interview")},
    "o-peter": {"verdict": "merge", "mergeInto": "p-feedback"},
}

# What the owner wrote about a suggestion that was wrong, kept for whoever
# suggests tasks to read (`today/correction`, today 4): the suggestion it is
# about was dismissed, and the words say what not to suggest again.
# (key, the suggestion's name, project, said, the owner's words)
CORRECTED = [
    ("x-standup", "Join the platform standup", "security", (3, "09:02"),
     "Going to a meeting that is already on my calendar is not a task. Do not suggest these."),
]

# (name, strength, unit, category)
MEDICATIONS = {
    "vitd": ("Vitamin D", 1000, "iu", "supplement"), "magnesium": ("Magnesium", 200, "mg", "supplement"),
    "omega3": ("Omega-3", None, None, "supplement"), "zinc": ("Zinc", 15, "mg", "supplement"),
    "probiotic": ("Probiotic", None, None, "supplement"), "iron": ("Iron", 14, "mg", "supplement"),
    "k2": ("Vitamin K2", 100, "mcg", "supplement"), "b12": ("Vitamin B12", None, None, "supplement"),
}
# (key, medication, time, window, group, unit)
SCHEDULES = [
    ("am-vitd", "vitd", "07:30", "morning", "Morning medication", "tablet"),
    ("am-magnesium", "magnesium", "07:30", "morning", "Morning medication", "tablet"),
    ("am-omega3", "omega3", "07:30", "morning", "Morning medication", "capsule"),
    ("am-zinc", "zinc", "07:30", "morning", "Morning medication", "tablet"),
    ("am-probiotic", "probiotic", "07:30", "morning", "Morning medication", "capsule"),
    ("pm-magnesium", "magnesium", "19:30", "evening", "Evening medication", "tablet"),
    ("pm-iron", "iron", "19:30", "evening", "Evening medication", "tablet"),
    ("pm-k2", "k2", "19:30", "evening", "Evening medication", "capsule"),
    ("pm-zinc", "zinc", "19:30", "evening", "Evening medication", "tablet"),
]
# (key, name, category, time, window, group, status)
# The steps of one group sit a minute apart, in the order they are done: the
# pane draws a group as one row a day whatever its slots.
ROUTINES = [
    ("am-cleanser", "Cleanser", "hygiene", "07:35", "morning", "Morning skincare", "active"),
    ("am-toner", "Toner", "hygiene", "07:36", "morning", "Morning skincare", "active"),
    ("am-serum", "Vitamin C serum", "hygiene", "07:37", "morning", "Morning skincare", "active"),
    ("am-moisturiser", "Moisturiser", "hygiene", "07:38", "morning", "Morning skincare", "active"),
    ("am-sunscreen", "Sunscreen", "hygiene", "07:39", "morning", "Morning skincare", "active"),
    ("am-meditate", "Meditate", "habit", "07:45", "morning", None, "active"),
    ("pm-cleanser", "Cleanser", "hygiene", "19:35", "evening", "Evening skincare", "active"),
    ("pm-toner", "Toner", "hygiene", "19:36", "evening", "Evening skincare", "active"),
    ("pm-moisturiser", "Moisturiser", "hygiene", "19:37", "evening", "Evening skincare", "active"),
    ("pm-read", "Read 20 pages", "habit", "22:00", "evening", None, "active"),
    ("stretch", "Stretch", "exercise", "13:00", "afternoon", None, "paused"),
]

# The day's meetings: sixteen, with four overlaps.
# (key, start, end, summary, project, people, where, calendar)
MEETINGS = [
    ("physio", "08:00", "08:15", "Physiotherapy call", None, ["dana"], "Telephone", "Personal"),
    ("tomas", "14:20", "14:40", "Tomas / George", "other", ["tomas"], "Google Meet", "Work"),
    ("viktor", "14:40", "15:00", "Viktor / George", "lantern", ["viktor"], "Room 2", "Work"),
    ("henrik", "15:00", "15:20", "Henrik / George", "bastion", ["henrik"], "Google Meet", "Work"),
    ("karim", "15:00", "15:30", "Karim / George", "other", ["karim"], "Room 2", "Work"),
    ("casey", "15:40", "16:00", "Casey / George", "other", ["casey"], "Room 2", "Work"),
    ("debrief", "16:00", "16:30", "Standing hiring debrief", "hiring", ["peter", "noor"], "Google Meet", "Work"),
    ("standup", "17:00", "17:30", "Lantern standup", "lantern", ["callum", "marcus", "wei", "tomas"], "Google Meet", "Work"),
    ("callum", "17:20", "17:40", "Callum / George", "lantern", ["callum"], "Google Meet", "Work"),
    ("weekly", "17:30", "18:15", "Beacon and Lantern weekly sync", "lantern", ["marcus", "wes", "tariq", "viktor"], "Google Meet", "Work"),
    ("marcus", "17:40", "18:00", "Marcus / George", "lantern", ["marcus"], "Room 2", "Work"),
    ("interview", "18:30", "19:30", "Distributed systems design, Grant Okafor", "hiring", ["grant"], "Room 1", "Work"),
    ("euai", "19:30", "20:00", "EU AI Act, Sprout, checkpoint service", "euai", ["jun", "patrick", "imran"], "Google Meet", "Work"),
    ("groups", "20:00", "20:30", "Groups and permissions sync", "security", ["hao", "ned"], "Google Meet", "Work"),
    ("cloud", "21:00", "21:30", "Cloud standup (external)", "other", ["rahul"], "Google Meet", "Work"),
    ("audit", "21:00", "21:30", "Audit tiger team", "security", ["patrick", "ned"], "Google Meet", "Work"),
]
# The calendars the account can see. Work is its own and Personal a second one
# it owns; Stefan's is a colleague's it may read, and nothing on it is drawn.
CALENDARS = {
    "Work": {"summary": "Work", "primary": True, "accessRole": "owner"},
    "Personal": {"summary": "Personal", "accessRole": "owner", "dataOwner": "you@example.com"},
    "Stefan": {"summary": "stefan@example.com", "accessRole": "reader"},
}
# What Stefan's calendar holds today, one of them across the owner's own 14:20.
# (key, start, end, summary, people, where)
NOT_MINE = [
    ("stefan-vendor", "14:20", "15:00", "Stefan's vendor call", ["rahul"], "Google Meet"),
    ("stefan-wes", "16:00", "16:30", "Stefan / Wes", ["wes"], "Room 2"),
]
# The two that repeat: read back as computed occurrences of a series.
REPEATING = {"standup": "FREQ=DAILY", "weekly": "FREQ=WEEKLY"}

# What belongs on four of them (docs/relevance.md, today 5). The app joins no
# task to a meeting itself: it draws what the dossier holds and nothing more.
#
# A link is (id, relation, label, record, title, said, quote, why, url,
# inferred). `record` is ("task", key) for a task the seed writes, else a path
# of a record this repository does not hold (no provider is connected), so
# such a link carries the `url` of its own page. `said` is (days ago, time).
#
#   tomas   a 1:1 as versions 5 and 6 wrote it: one link, what is open between
#           the two (`between`) and what only names Tomas (`held`), which the
#           card folds into one line. Version 7 writes one task and no `held`
#   euai    its purpose and three links, one arranged, one a guess (`inferred`)
#           and one a task, something to raise from one of them, and what the
#           invitation links
#   groups  only what its invitation links
#   henrik  written before today 5: no `checkedAt`, so it is not drawn, and
#           Henrik's meeting, like the twelve others, has no dossier
DOSSIERS = {
    "tomas": {
        "purpose": "Weekly 1:1. Tomas has asked twice for this slot to stop clashing with two other meetings.",
        "links": [
            ("l-tomas-slot", "subject", "Same subject", "providers.substrate.reamde.dev/slack/message/m-tomas-slot", "Direct messages with Tomas Varga", (1, "15:06"),
             "Can this slot stop clashing with the other two? It is the second time I ask.",
             "Tomas asked for this slot to move, and you answered that you were fixing it.",
             "https://example.slack.com/archives/D0TOMAS/p1763478360", False),
        ],
        "raise": [("Tomas sent core PR 4127 with no words. It reads as a review request.", None)],
        "between": ["p-tomas"], "held": ["t-offsite", "t-budget"]},
    "euai": {
        "purpose": "The checkpoint call you set up with the data platform group, to agree who keeps the custody records.",
        "links": [
            ("l-euai-setup", "arranged", "Arranged here", "providers.substrate.reamde.dev/slack/message/m-euai-setup", "#eu-ai-act, 6 messages", (2, "16:20"),
             "Thursday at 19:30 works for all of us. Send the invite and I will bring the custody question.",
             "The thread this call was set up in, where Jun said what the group wants settled.",
             "https://example.slack.com/archives/C0EUAIACT/p1763396400", False),
            ("l-euai-notes", "previous", "Previous occurrence", "providers.substrate.reamde.dev/google/drivefile/f-checkpoint", "Checkpoint call, notes", (14, "19:30"),
             "The retention period stays open until legal answers.",
             "The same group met two weeks ago under another title, and left one question open.",
             "https://docs.google.com/document/d/checkpointnotes/edit", True),
            ("l-euai-docs", "task", "Your task", ("task", "p-dataplatform"), "Find the docs for the data platform meeting", (1, "22:45"),
             None, "You said you would find the relevant docs before this call.", None, False),
        ],
        "raise": [("Whether legal has answered on the retention period.", "l-euai-notes")],
        "invite": [("Custody doc", "https://docs.google.com/document/d/custodydoc/edit"), ("Agenda", "https://docs.google.com/document/d/checkpointagenda/edit")]},
    "groups": {"invite": [("Permissions matrix", "https://docs.google.com/spreadsheets/d/permissionsmatrix/edit")]},
    "henrik": {"old": True, "purpose": "Weekly 1:1. Henrik will want your view on the proposal.",
               "raise": [("Peter and Henrik both asked about a candidate; you have not replied.", None)], "tasks": ["t-henrik"]},
}

# What happened, by project: (when, who, text). `when` is a time today, or
# "y HH:MM" for yesterday. Items later than now are left out.
NEWS = {
    "extapi": [("03:12", None, "The error rate rose to about one request in five. The alert fired."),
               ("03:47", None, "The on-call rolled back the 02:50 release. Errors are back to normal."),
               ("04:05", None, "First note from the on-call: the cause is not known yet. Write-up by noon."),
               ("12:02", None, "The write-up for last night's incident is posted."),
               ("20:12", "wes", "Wes posted the cause of both incidents: one config flag.")],
    "euai": [("00:56", "jun", "Jun left suggestions on the custody doc you sent."),
             ("13:05", None, "Two more people accepted your 19:30 call. Eight are coming.")],
    "lantern": [("00:24", "tomas", "Tomas unblocked image registration with a flag."),
                ("05:09", "wei", "Wei posted the backend refactor, PR 4188, with you tagged."),
                ("05:16", "wei", "Wei posted a volume API proposal that folds volume creation into the create call."),
                ("09:10", "callum", "Callum accepted Friday at 16:30. The 17:20 slot is free."),
                ("16:12", "marcus", "Marcus thanked you for the list and asked one follow-up question.")],
    "security": [("y 22:04", "patrick", "Patrick said Imran will manage the Vigil sensor."),
                 ("02:03", None, "Vigil filed over 90 cluster findings in one minute. None is triaged in the sources checked."),
                 ("05:40", "ned", "Ned reported the token probe on six clusters and opened 26 on-call tickets about noisy alerts."),
                 ("09:34", "ned", "Ned closed nine of the 26 noisy alert tickets."),
                 ("11:12", "kenji", "Kenji replied: the VMs can stay stopped until Monday.")],
    "northfield": [("04:17", None, "Northfield asked for a list of nodes to be drained for a cable swap."),
                   ("06:23", "stefan", "Stefan gave the go-ahead on one node.")],
    "hiring": [("01:03", "noor", "Noor questioned one interview role as unapproved."),
               ("10:15", None, "Grant's CV was updated before tonight's interview.")],
    "other": [("00:42", "marco", "Marco finished the account rename."),
              ("01:52", "leo", "Leo shared the decisions from the first Product Review."),
              ("17:05", None, "The Product Review moved to next Thursday.")],
    None: [("06:10", None, "A parcel with a desk lamp is out for delivery.")],
}
NEEDS_OWNER = {"security": "Over 90 new findings, and no owner in the sources checked."}

RULES = [
    ("A page from the on-call tool about a project flagged High is urgent.", "source", "on-call", "urgent"),
    ("Hold everything from the announcements channel until the end of the day.", "channel", "announcements", "hold"),
]

# What the assistant suggests changing: (key, target, priority, why).
SUGGESTED_FLAGS = [
    ("flag-security", ("list", "security"), "high", "Not on your list. Over 90 findings came in overnight with no owner in the sources checked."),
    ("flag-ghorgs", ("list", "ghorgs"), "low", "Nothing new on it this week."),
    ("flag-followup", ("task", "t-followup"), "medium", "Worth deciding on the 08:00 call."),
]


# ---------------------------------------------------------------- the server

class Server:
    def __init__(self, url: str, token: str):
        self.url, self.token = url.rstrip("/"), token

    def call(self, method: str, path: str, body=None, query=None):
        url = self.url + path + ("?" + urllib.parse.urlencode(query) if query else "")
        data = json.dumps(body).encode() if body is not None else None
        request = urllib.request.Request(url, data=data, method=method)
        request.add_header("Authorization", "Bearer " + self.token)
        if data is not None:
            request.add_header("Content-Type", "application/json")
        try:
            with urllib.request.urlopen(request) as response:
                raw = response.read()
                return response.status, json.loads(raw) if raw else None
        except urllib.error.HTTPError as error:
            raw = error.read()
            try:
                return error.code, json.loads(raw)
            except ValueError:
                return error.code, raw.decode("utf-8", "replace")

    def put(self, kind: str, id: str, properties: dict) -> None:
        status, body = self.call("PUT", f"/api/v1/{kind}/{id}", {"properties": properties})
        if status not in (200, 201):
            raise SystemExit(f"seed: PUT {kind}/{id}: {status} {json.dumps(body)[:600]}")

    def patch(self, kind: str, id: str, properties: dict) -> None:
        status, body = self.call("PATCH", f"/api/v1/{kind}/{id}", {"properties": properties})
        if status != 200:
            raise SystemExit(f"seed: PATCH {kind}/{id}: {status} {json.dumps(body)[:600]}")

    def records(self, kind: str) -> list[dict]:
        out, after = [], None
        while True:
            query = {"filter": json.dumps({"kinds": [kind]}), "first": "500"}
            if after:
                query["after"] = after
            status, body = self.call("GET", "/api/v1/records", query=query)
            if status == 404:
                return out  # the repository does not hold this kind
            if status != 200:
                raise SystemExit(f"seed: list {kind}: {status} {json.dumps(body)[:400]}")
            out += body.get("records") or []
            after = body.get("cursor")
            if not after:
                return out

    def ids(self, kind: str) -> list[str]:
        return [record["id"] for record in self.records(kind)]

    def create(self, kind: str, properties: dict) -> str:
        """A record under the id the server assigns it, which is answered."""
        status, body = self.call("POST", "/api/v1/records", {"kind": kind, "properties": properties})
        if status not in (200, 201) or not isinstance(body, dict) or not body.get("id"):
            raise SystemExit(f"seed: POST {kind}: {status} {json.dumps(body)[:600]}")
        return body["id"]

    def purge(self, kind: str, id: str) -> None:
        status, body = self.call("DELETE", f"/api/v1/{kind}/{id}", query={"purge": "true"})
        if status not in (200, 204, 404):
            raise SystemExit(f"seed: purge {kind}/{id}: {status} {json.dumps(body)[:400]}")


WEEKDAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")
MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October",
          "November", "December")


class Day:
    """The day being written: its date and zone, and times of day as instants."""

    def __init__(self, day: datetime.date, zone: ZoneInfo, now: datetime.datetime):
        self.date, self.zone, self.now = day, zone, now

    def at(self, clock: str, days: int = 0) -> datetime.datetime:
        hour, minute = (int(part) for part in clock.split(":"))
        local = datetime.datetime.combine(self.date + datetime.timedelta(days=days), datetime.time(hour, minute), self.zone)
        return local.astimezone(datetime.timezone.utc)

    def instant(self, clock: str, days: int = 0) -> str:
        return stamp(self.at(clock, days))

    def day(self, days: int = 0) -> str:
        return (self.date + datetime.timedelta(days=days)).isoformat()

    def said(self, days_ago: int, clock: str) -> datetime.datetime:
        """When words were said: that time of day, that many days ago, and
        a day earlier still where that would be later than now."""
        at = self.at(clock, -days_ago)
        return at if at <= self.now else at - datetime.timedelta(days=1)

    def date_words(self, at: datetime.datetime) -> str:
        """A moment's day as its date, "on Wednesday 18 November"."""
        local = at.astimezone(self.zone)
        return f"on {WEEKDAYS[local.weekday()]} {local.day} {MONTHS[local.month - 1]}"

    def when_words(self, at: datetime.datetime) -> str:
        return f"{self.date_words(at)} at {at.astimezone(self.zone):%H:%M}"


def stamp(at: datetime.datetime) -> str:
    return at.astimezone(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def slot(at: datetime.datetime) -> str:
    """An occurrence's slot as its id spells it."""
    return at.astimezone(datetime.timezone.utc).strftime("%Y%m%dT%H%M%SZ")


def email(person: str) -> str:
    return person + "@example.com"


def path(kind: str, key: str) -> str:
    return f"{kind}/{uid(key)}"


# ---------------------------------------------------------------- writing

def wipe(server: Server) -> None:
    for kind in WIPED:
        for id in server.ids(kind):
            server.purge(kind, id)
    for key, *_ in SUGGESTED_FLAGS:
        server.purge(REQUEST, uid("request/" + key))
    print("seed: wiped the day's kinds")


def write_contacts(server: Server) -> dict[str, str]:
    """The day's people as contacts, and the id each one is under.

    A person is written under the id derived from their short name, which is
    how a second run writes the same record. Where the repository holds a
    provider that core maps onto contacts (the chat stand-in's, chat.py), the
    server names every NEW contact itself and refuses a create under a chosen
    id: a person added to the seed since, or one whose contact was removed.
    The seed used to stop there, with a day half written. Now the person is
    found by their address among the contacts the repository holds (the one
    the provider's member was linked to, or one an earlier run made) and
    written over; where nobody has that address, the contact is created
    under the id the server assigns. Either way the day names the person by
    the id answered here, so a second run leaves the same, correct day."""
    ids: dict[str, str] = {}
    held: list[dict] | None = None
    found = created = 0
    for person, name in PEOPLE.items():
        given, _, family = name.partition(" ")
        properties = {"name": name, "givenName": given, "familyName": family, "emails": [email(person)]}
        derived = uid("person/" + person)
        status, body = server.call("PUT", f"/api/v1/{CONTACT}/{derived}", {"properties": properties})
        if status in (200, 201):
            ids[person] = derived
            continue
        if status != 422 or "server-assigned" not in json.dumps(body):
            raise SystemExit(f"seed: PUT {CONTACT}/{derived}: {status} {json.dumps(body)[:600]}")
        if held is None:
            held = sorted(server.records(CONTACT), key=lambda record: record["id"])
        match = next((record for record in held if email(person) in addresses(record)), None)
        if match is None:
            ids[person] = server.create(CONTACT, properties)
            held.append({"id": ids[person], "properties": properties})
            created += 1
        else:
            server.patch(CONTACT, match["id"], properties)
            ids[person] = match["id"]
            found += 1
    if found or created:
        print(f"seed: the server names new contacts itself here: {found} of the day's people were found by their address and written over, "
              f"and {created} created under the id it assigned")
    return ids


def addresses(record: dict) -> list[str]:
    """A contact's email addresses, lowercased, whichever shape holds them."""
    out = []
    for entry in (record.get("properties") or {}).get("emails") or []:
        value = entry.get("value") if isinstance(entry, dict) else entry
        if isinstance(value, str):
            out.append(value.strip().lower())
    return out


def write_day(server: Server, day: Day, assistant: bool, morning_done: bool) -> None:
    zone = day.zone.key

    contacts = write_contacts(server)

    def contact(person: str) -> str:
        return f"{CONTACT}/{contacts[person]}"

    for position, (key, name, priority, about) in enumerate(PROJECTS, start=1):
        server.put(LIST, uid("list/" + key), {"name": name, "position": str(position), "description": about, "priority": priority})
    # A project inside another names it, so it is written after it.
    for position, (key, name, parent, priority, about) in enumerate(SUBPROJECTS, start=1):
        server.put(LIST, uid("list/" + key), {"name": name, "position": str(position), "description": about, "priority": priority,
                                               "parent": uid("list/" + parent)})

    def task(key, name, project, priority, people, why, status):
        properties = {"name": name, "description": why, "priority": priority, "status": status,
                      "people": [contact(person) for person in people]}
        if project:
            properties["list"] = uid("list/" + project)
        return properties

    for key, name, project, priority, people, why, extra in TASKS:
        properties = task(key, name, project, priority, people, why, "open")
        if priority != "none":
            properties["prioritySetBy"] = "owner"
        if "due" in extra:
            properties["dueDay"] = day.day(extra["due"])
        if "dueAt" in extra:
            properties["dueDay"], properties["dueAt"] = day.day(), day.instant(extra["dueAt"])
        if "deferrals" in extra:
            properties["deferrals"] = extra["deferrals"]
        if "notBefore" in extra:
            properties["notBefore"] = day.instant("09:00", extra["notBefore"])
        server.put(TASK, uid("task/" + key), properties)

    siblings: dict[str, int] = {}
    for key, name, parent, project, done, due_today in STEPS:
        siblings[parent] = siblings.get(parent, 0) + 1
        properties = {"name": name, "status": "open", "priority": "none", "list": uid("list/" + project),
                      "parent": uid("task/" + parent), "position": str(siblings[parent])}
        if due_today:
            properties["dueDay"] = day.day()
        server.put(TASK, uid("task/" + key), properties)
        if done:
            server.patch(TASK, uid("task/" + key), {"status": "done"})

    # An advice that rests on a meeting is written once the meetings are.
    checked: list[tuple[str, dict]] = []
    for key, name, project, priority, people, source, due_today, answer, reason, said in SUGGESTED:
        at = day.said(*said)
        properties = task(key, name, project, priority, people, source.format(when=day.when_words(at)), "proposed")
        properties["prioritySetBy"] = "assistant"
        # When the words were said, which is not when this row is written.
        properties["originAt"] = stamp(at)
        if due_today:
            properties["dueDay"] = day.day()
        server.put(TASK, uid("task/" + key), properties)
        advice = {"task": path(TASK, "task/" + key), "answer": answer, "reason": reason.format(day=day.date_words(at))}
        check = dict(CHECKS.get(key, {}))
        if check:
            # "on Wednesday 18 November" without its "on": the day the words were said, as a date.
            if "waiting" in check:
                check["waiting"] = check["waiting"].format(since=day.date_words(at)[3:])
            if "mergeInto" in check:
                check["mergeInto"] = path(TASK, "task/" + check["mergeInto"])
            if "evidence" in check:
                checked.append((key, advice | check))
                continue
            check["checkedAt"] = day.instant("06:40")
            check["checkedThrough"] = day.instant("06:40")
        server.put(ADVICE, uid("task/" + key), advice | check)

    for key, name, project, said, words in CORRECTED:
        at = day.said(*said)
        properties = task(key, name, project, "none", [], f"The standup was on your calendar {day.when_words(at)}.", "abandoned")
        properties["originAt"] = stamp(at)
        server.put(TASK, uid("task/" + key), properties)
        server.put(CORRECTION, uid("correction/" + key), {"subject": path(TASK, "task/" + key), "text": words})

    for key, (name, strength, unit, category) in MEDICATIONS.items():
        properties = {"name": name, "category": category, "form": "tablet"}
        if strength:
            properties.update({"strengthAmount": strength, "strengthUnit": unit})
        server.put(MEDICATION, uid("medication/" + key), properties)

    series = {}  # key -> (kind, clock)
    for key, medication, clock, window, group, unit in SCHEDULES:
        server.put(SCHEDULE, uid("schedule/" + key), {
            "name": MEDICATIONS[medication][0], "medication": uid("medication/" + medication), "doseAmount": 1, "doseUnit": unit,
            "window": window, "group": group, "recurrence": "FREQ=DAILY", "timezone": zone, "at": day.instant(clock, -30)})
        series[key] = (SCHEDULE, "schedule/" + key, clock)
    # Weekly, on yesterday's weekday: the dose that yesterday left unlogged.
    server.put(SCHEDULE, uid("schedule/b12"), {
        "name": "Vitamin B12", "medication": uid("medication/b12"), "doseAmount": 1, "doseUnit": "tablet", "window": "morning",
        "recurrence": "FREQ=WEEKLY", "timezone": zone, "at": day.instant("07:30", -29)})
    for key, name, category, clock, window, group, status in ROUTINES:
        properties = {"name": name, "category": category, "window": window, "status": status,
                      "recurrence": "FREQ=DAILY", "timezone": zone, "at": day.instant(clock, -30)}
        if group:
            properties["group"] = group
        server.put(ROUTINE, uid("routine/" + key), properties)
        series[key] = (ROUTINE, "routine/" + key, clock)

    def log(key, days, status, minutes_late=3):
        kind, name, clock = series[key]
        due = day.at(clock, days)
        server.put(LOG, f"{uid(name)}_{slot(due)}", {
            "series": path(kind, name), "scheduledAt": stamp(due), "status": status,
            "at": stamp(due + datetime.timedelta(minutes=minutes_late))})

    # Yesterday: the morning done, the evening medication done but one skipped.
    for key in ("am-vitd", "am-magnesium", "am-omega3", "am-zinc", "am-probiotic", "am-cleanser", "am-toner", "am-serum", "am-moisturiser", "am-sunscreen", "am-meditate"):
        log(key, -1, "done")
    for key, status in (("pm-magnesium", "done"), ("pm-iron", "skipped"), ("pm-k2", "done"), ("pm-zinc", "done"), ("pm-cleanser", "done")):
        log(key, -1, status, minutes_late=64)
    if morning_done:
        for key in ("am-vitd", "am-magnesium", "am-omega3", "am-zinc", "am-probiotic"):
            log(key, 0, "done", minutes_late=1)

    def attendees(people):
        me = {"value": OWNER_EMAIL, "displayName": "George", "self": True, "responseStatus": "accepted"}
        return [me] + [{"value": email(person), "displayName": PEOPLE[person], "responseStatus": "accepted"} for person in people]

    for name, properties in CALENDARS.items():
        server.put(CALENDAR, uid("calendar/" + name), properties)
    # On a colleague's calendar `self` marks the colleague, not the owner.
    for key, start, end, summary, people, where in NOT_MINE:
        theirs = [{"value": email("stefan"), "displayName": PEOPLE["stefan"], "self": True, "responseStatus": "accepted"}]
        theirs += [{"value": email(person), "displayName": PEOPLE[person], "responseStatus": "accepted"} for person in people]
        server.put(EVENT, uid("event/" + key), {
            "summary": summary, "location": where, "calendarName": "Stefan", "calendar": path(CALENDAR, "calendar/Stefan"),
            "attendees": theirs, "status": "confirmed", "at": day.instant(start), "endsAt": day.instant(end)})

    occurrence = {}  # key -> the id a window read gives it
    # A calendar event names no project: `project` in the table is only what
    # the day's story files each meeting under.
    for key, start, end, summary, _project, people, where, calendar in MEETINGS:
        properties = {"summary": summary, "location": where, "calendarName": calendar, "calendar": path(CALENDAR, "calendar/" + calendar),
                      "attendees": attendees(people)}
        if where == "Google Meet":
            properties["hangoutLink"] = "https://meet.example.com/" + key
        if key in REPEATING:
            properties.update({"recurrence": REPEATING[key], "timezone": zone, "at": day.instant(start, -28), "endsAt": day.instant(end, -28)})
            server.put(SERIES, uid("series/" + key), properties)
            occurrence[key] = (f"{uid('series/' + key)}_{slot(day.at(start))}", f"{SERIES}/{uid('series/' + key)}")
        else:
            properties.update({"status": "confirmed", "at": day.instant(start), "endsAt": day.instant(end)})
            server.put(EVENT, uid("event/" + key), properties)
            occurrence[key] = (uid("event/" + key), f"{EVENT}/{uid('event/' + key)}")

    for key, advice in checked:
        advice["evidence"] = occurrence[advice["evidence"][1]][1]
        advice["checkedAt"] = advice["checkedThrough"] = day.instant("06:40")
        server.put(ADVICE, uid("task/" + key), advice)

    for key, dossier in DOSSIERS.items():
        id, event = occurrence[key]
        start, end = next((m[1], m[2]) for m in MEETINGS if m[0] == key)
        properties = {"event": event, "slot": day.instant(start), "writtenAt": day.instant("06:42")}
        if "purpose" in dossier:
            properties["purpose"] = dossier["purpose"]
        raises = dossier.get("raise", [])
        if raises:
            properties["raise"] = [text for text, _ in raises]
        if dossier.get("old"):
            # As a dossier was written before today 5: a task by who is in the meeting, and no `checkedAt`.
            properties["tasks"] = [path(TASK, "task/" + t) for t in dossier.get("tasks", [])]
            properties["writtenAt"] = day.instant("06:30")
            server.put(DOSSIER, id, properties)
            continue
        links = []
        for link, relation, label, record, title, said, quote, why, url, inferred in dossier.get("links", []):
            record = path(TASK, "task/" + record[1]) if isinstance(record, tuple) else record
            value = {"id": link, "relation": relation, "label": label, "record": record, "thread": record, "title": title,
                     "at": stamp(day.said(*said)), "why": why, "inferred": inferred}
            if quote:
                value["quote"] = quote
            if url:
                value["url"] = url
            links.append(value)
        properties.update({
            "links": links,
            "raiseFrom": [{"text": text, "link": link} for text, link in raises if link],
            "invite": [{"title": title, "url": url} for title, url in dossier.get("invite", [])],
            "between": [path(TASK, "task/" + t) for t in dossier.get("between", [])],
            "held": [path(TASK, "task/" + t) for t in dossier.get("held", [])],
            "heldCount": len(dossier.get("held", [])),
            "tasks": [link["record"] for link in links if link["relation"] == "task"],
            "checkedAt": day.instant("06:42"), "checkedThrough": day.instant("06:40"), "validUntil": day.instant(end)})
        server.put(DOSSIER, id, properties)

    for project, news in NEWS.items():
        items = []
        for when, who, text in news:
            at = day.at(when[2:], -1) if when.startswith("y ") else day.at(when)
            if at > day.now:
                continue
            item = {"at": stamp(at), "text": text}
            if who:
                item["people"] = [contact(who)]
            items.append(item)
        if not items:
            continue
        items.sort(key=lambda item: item["at"], reverse=True)
        properties = {"since": day.instant("22:00", -1), "until": items[0]["at"], "line": items[0]["text"], "count": len(items), "items": items}
        if project:
            properties["project"] = path(LIST, "list/" + project)
        if project in NEEDS_OWNER:
            properties.update({"needsOwner": True, "needsOwnerReason": NEEDS_OWNER[project]})
        server.put(DIGEST, uid("list/" + project) if project else "unfiled", properties)

    # Read through last night for two projects, so their overnight news is new
    # and the day before is not.
    for project in ("extapi", "lantern"):
        server.put(REVIEWMARK, uid("list/" + project), {"project": path(LIST, "list/" + project), "through": day.instant("22:00", -1)})

    server.put(PREFERENCE, "default", {"timezone": zone, "prepareAt": "06:30", "lastActiveAt": day.instant("01:57"), "urgentWait": "PT2M"})

    for text, scope, match, effect in RULES:
        server.put(RULE, uid("rule/" + match), {"text": text, "scope": scope, "match": match, "effect": effect})

    for key, (what, target), priority, why in SUGGESTED_FLAGS:
        kind, name = (LIST, "list/" + target) if what == "list" else (TASK, "task/" + target)
        server.put(REQUEST, uid("request/" + key), {"op": "patch", "target": path(kind, name), "diff": {"properties": {"priority": priority}}, "rationale": why})

    # The dev server holds no model key, so the preparer's runs would only
    # fail: its trigger is off unless asked for. An install turns it on
    # again, which is why server.sh turns it off after each one too.
    server.patch(TRIGGER, "today-preparer-on-preparation", {"enabled": assistant})
    print(f"seed: wrote {day.day()} ({zone}): {len(PROJECTS)} projects and {len(SUBPROJECTS)} inside them, {len(TASKS)} tasks and {len(STEPS)} steps, "
          f"{len(SUGGESTED)} suggested tasks, "
          f"{len(SCHEDULES) + 1} doses, {len(ROUTINES)} routines, {len(MEETINGS)} meetings")


# ---------------------------------------------------------------- today 8
#
# What to work on, and where each thing starts (proposal 111). Everything
# below is written by write_next, after write_day, and touches nothing of
# write_day's but by adding to it: an advice on an open task, more properties
# on a suggestion's advice, four tasks of its own, and the preference's two
# new properties.

# A code host's two kinds, as this dev server needs them: a task that looks
# done needs a record that shows it, and no provider is connected here. The
# properties carry the GitHub provider's names (`pullRequestTitle`, `htmlUrl`,
# `mergedAt`), so what reads a mirrored pull request reads these.
CODE_KINDS = [
    {"kind": f"{S}/core/package", "metadata": {"id": "~/code"}, "data": {"authority": "~", "package": "code", "version": 1}},
    {"kind": f"{S}/core/kind", "metadata": {"id": PULL}, "data": {
        "authority": "~", "package": "code", "purpose": "supporting",
        "description": "A pull request, standing in on the dev server for one a code host would mirror.",
        "names": {"singular": "pullrequest"}, "label": {"singular": "Pull request", "plural": "Pull requests"},
        "traits": [f"{S}/core/temporal(point)"], "displayTemplate": "#{number} {pullRequestTitle}",
        "properties": {
            "number": {"type": "int", "description": "its number in its repository"},
            "pullRequestTitle": {"type": "string", "description": "what it is called"},
            "state": {"type": "enum", "values": ["open", "closed"], "description": "whether it is open or closed"},
            "merged": {"type": "bool", "description": "whether it was merged"},
            "mergedAt": {"type": "datetime", "description": "when it was merged"},
            "closedAt": {"type": "datetime", "description": "when it was closed"},
            "htmlUrl": {"type": "url", "description": "its page"}}}},
    {"kind": f"{S}/core/kind", "metadata": {"id": REVIEW}, "data": {
        "authority": "~", "package": "code", "purpose": "supporting",
        "description": "A review someone left on a pull request, standing in on the dev server for a mirrored one.",
        "names": {"singular": "review"}, "label": {"singular": "Review", "plural": "Reviews"},
        "traits": [f"{S}/core/temporal(point)"], "displayTemplate": "{state}",
        "properties": {
            "pullRequest": {"type": "reference", "kind": PULL, "required": True, "mustExist": True, "onDelete": "cascade",
                            "description": "the pull request reviewed"},
            "state": {"type": "enum", "values": ["approved", "changesrequested", "commented"], "description": "what the review said"},
            "body": {"type": "markdown", "description": "its words"},
            "htmlUrl": {"type": "url", "description": "its place on the pull request's page"}}}},
]

# (key, number, title, opened, merged) with times as (days ago, time of day).
PULLS = [
    ("pr-4127", 4127, "Trim the feature flags the image registry no longer reads", (2, "09:40"), None),
    ("pr-212", 212, "Bastion: read the session timeout from config", (3, "14:00"), (0, "08:15")),
    ("pr-4201", 4201, "Lockdown policy: deny egress by default in staging", (1, "17:20"), None),
    ("pr-377", 377, "Retry budget: cap the retries of one request", (4, "11:00"), None),
    ("pr-388", 388, "Rate limiter: read the burst size from config", (3, "10:00"), (1, "11:30")),
]
# The owner's own review: (key, pull request, state, submitted, words).
REVIEWS = [("rv-4127", "pr-4127", "approved", (1, "16:12"), "Looks right. Ship it once the registry test is green.")]


def pull_url(number: int) -> str:
    return f"https://github.com/example/core/pull/{number}"


# Six tasks of this section's own, each open and made from a pull request,
# but the last, which was answered from the app and is done.
# (key, name, project, priority, people, why, origin, said)
NEXT_TASKS = [
    ("t-pr377", "Review the retry budget change, PR 377", "extapi", "none", ["rahul"], "Rahul asked {when} for a review of the retry budget change.", "pr-377", (4, "11:05")),
    ("t-pr4127", "Review Tomas's flag cleanup, PR 4127", "lantern", "none", ["tomas"], "Tomas sent the pull request with no words {when}.", "pr-4127", (2, "09:45")),
    ("t-pr212", "Get the Bastion timeout fix merged, PR 212", "bastion", "none", ["henrik"], "Henrik asked {when} for it to land before the proposal review.", "pr-212", (3, "14:10")),
    ("t-pr4201", "Check the staging egress policy, PR 4201", "lockdown", "medium", ["patrick"], "Patrick asked {when} whether denying egress breaks the image pulls.", "pr-4201", (1, "17:25")),
    ("t-pr388", "Get the burst size change out, PR 388", "extapi", "none", ["rahul"], "Rahul asked {when} for the burst size change to reach production.", "pr-388", (3, "10:05")),
    ("t-karim-room", "Tell Karim the offsite room is booked", None, "none", ["karim"], "Karim asked {when} whether the room is booked.", None, 200),
]

# The advice on an open task, as the check of version 8 writes it: the verdict
# with the line it rests on, how it starts (`step`, with a `question` for
# answer, and `facts` quoted from records this repository holds), who asked
# and when, and who the owner seems to be waiting on. `{since}`, `{day}` and
# `{answered}` become dates. A fact's record is ("task", key) or ("meeting",
# key). No chat is connected, so `quoteFrom` and `holderFrom` name no
# message.
#
# NO ADVICE CARRIES A BRIEF. The step `check` is what tells the app to offer
# "Start a session" first, and what that session is started with is the
# app's to compose, from the ask itself, its link and the owner's recipe
# (RECIPE, below): no check writes one (advise.yaml).
#
# WHO THE OWNER SEEMS TO BE WAITING ON IS A SUGGESTION (`holder` and its
# five properties), for the app to offer on the opened task, and never a
# state: NO TASK HERE IS HIDDEN BY ONE. `holderWhy` says which of the two
# shapes it is: the owner asked a named person (`asked`), or someone said
# they are on it (`taken`). A task is with someone else only by the owner's
# own word, a correction of it (OWNER_SAID, below).
NEXT_ADVICE = {
    "t-vigil": {"verdict": "show", "reason": "Patrick asked you {day} to review the four lockdown pull requests.",
                "quote": "Can you look at the four lockdown PRs this week? They block the staging rollout.",
                "waiting": "Patrick Doyle, since {since}", "asker": "Patrick Doyle", "asked": (2, "10:15"), "step": "open",
                "facts": [(("task", "t-rollout"), "Roll out the lockdown policy to staging")]},
    "p-vendor": {"verdict": "show", "reason": "You said {day} that you would go over the vendor's claims.", "quote": "I will go over these tomorrow.",
                 "asked": (2, "18:40"), "step": "check", "facts": [(("task", "t-incident"), "Read the incident write-up")]},
    "p-feedback": {"verdict": "show", "reason": "Peter asked you {day} for your notes on both interviews.",
                   "quote": "Can you send me your notes on both interviews?", "waiting": "Peter Lindqvist, since {since}",
                   "asker": "Peter Lindqvist", "asked": (3, "11:20"), "step": "answer",
                   "question": "Can you send Peter your notes on both interviews before Friday's debrief?",
                   "facts": [(("meeting", "debrief"), "Standing hiring debrief"), (("task", "t-lin"), "Enter your score for Lin")]},
    "t-contrib": {"verdict": "show", "reason": "Milan asked you {day} what goes into the next build.",
                  "quote": "What makes it into the next build? I would like to know before I rebase.", "waiting": "Milan Petrov, since {since}",
                  "asker": "Milan Petrov", "asked": (1, "13:30"), "step": "answer", "question": "What goes into the next Tally build?"},
    "t-henrik": {"verdict": "show", "reason": "Henrik asked {day} for comments on the proposal.", "quote": "Comments welcome before Thursday.",
                 "waiting": "Henrik Aalto, since {since}", "asker": "Henrik Aalto", "asked": (4, "16:00"), "step": "open",
                 "facts": [(("meeting", "henrik"), "Henrik / George")]},
    # The owner said "Waiting on Dana" (OWNER_SAID), and Dana has written
    # since: the reason says so, which is what tells the app the thing is
    # theirs again, and she is the one waiting on them once more.
    "t-followup": {"verdict": "show", "reason": "Dana asked you {day} to book it. Dana answered {answered}.", "quote": "Please book the follow-up when you can.",
                   "waiting": "Dana Whitlock, since {since}", "asker": "Dana Whitlock", "asked": (6, "08:20"), "step": "answer",
                   "question": "Which day suits you for the follow-up visit?"},
    "t-pr4201": {"verdict": "show", "reason": "Patrick asked you {day} whether denying egress breaks the image pulls.",
                 "quote": "Does denying egress by default break the image pulls in staging?", "waiting": "Patrick Doyle, since {since}",
                 "asker": "Patrick Doyle", "asked": (1, "17:25"), "step": "check",
                 "facts": [(("pull", "pr-4201"), "Lockdown policy: deny egress by default in staging")]},
    # TWO THAT ONLY SUGGEST who you are waiting on, by the last thing said in
    # the thread; neither has a word of yours, so both are yours and on your
    # list. ASKED: you asked Ned by name yesterday, in a line of your own, and
    # nothing was said since. TAKEN: Imran said five days ago that he is
    # checking and would come back; Patrick, who asked, is still the one
    # waiting on you, so `waiting` names him and never Imran.
    "t-proxy": {"verdict": "show", "reason": "You asked Ned {day} to approve the proxy update.", "quote": "A bot approved; it needs a person.",
                "asked": (2, "09:10"), "step": "none", "holder": "person", "holderName": "Ned Carver", "holderSince": (1, "15:20"), "holderWhy": "asked",
                "holderQuote": "Ned, can you approve the proxy update today? A bot approved it and it needs a person."},
    "t-rollout": {"verdict": "show", "reason": "Patrick asked {day} when the policy reaches staging, and Imran said he is checking the window.",
                  "quote": "When does the lockdown policy reach staging?", "waiting": "Patrick Doyle, since {since}",
                  "asker": "Patrick Doyle", "asked": (6, "09:30"), "step": "none", "holder": "person", "holderName": "Imran Sheikh",
                  "holderSince": (5, "11:00"), "holderWhy": "taken",
                  "holderQuote": "I am checking the staging window with the platform team and will come back to you."},
    # You said "Waiting on Milan" (OWNER_SAID), and Milan has not written
    # since: the check suggests nothing again, and writes nobody as waiting
    # on you.
    "t-tally": {"verdict": "show", "reason": "App review flagged the build {day}, and you asked Milan to resubmit it.",
                "quote": "The submission was flagged for the missing privacy label.", "asked": (3, "12:00"), "step": "none"},
    # Looks done: a review of yours, and the pull request itself merged.
    "t-pr4127": {"verdict": "settled", "reason": "You approved pull request 4127 {day}.", "asker": "Tomas Varga", "asked": (2, "09:45"),
                 "evidence": ("review", "rv-4127"), "at": (1, "16:12")},
    "t-pr212": {"verdict": "settled", "reason": "Pull request 212 was merged {day}.", "asker": "Henrik Aalto", "asked": (3, "14:10"),
                "evidence": ("pull", "pr-212"), "at": (0, "08:15")},
    # OFFERED AS DONE, AND THE OWNER SAID IT IS STILL OPEN (STILL_OPEN, below).
    # Its pull request was merged yesterday, which is what this check rests
    # on; merged is not out, and the owner said so after the check. A reader
    # offers it as done no more, and the next check is held to their word:
    # nothing older than it shows the task done.
    "t-pr388": {"verdict": "settled", "reason": "Pull request 388 was merged {day}.", "asker": "Rahul Menon", "asked": (3, "10:05"),
                "evidence": ("pull", "pr-388"), "at": (1, "11:30")},
}
# ADVICE FROM BEFORE, WHICH A READER IGNORES. An open task that still carries
# the advice it got as a suggestion, under version 7 of the package: settled
# by someone else's word, which settles a suggestion and never a task the
# owner took on, with the `answer` a suggestion's advice carries and no first
# step. It is no check of the open task: it does not say `checkedAs: open`.
# On an open task a reader ignores any advice that does not, and `prepare`
# asks for a check of it as a task no check ever read (`why: unchecked`),
# which writes over this.
# `at` is when the other person wrote, and `checked` when version 7 read it.
BEFORE_ADVICE = {
    "t-pr377": {"verdict": "settled", "answer": "done", "reason": "Rahul wrote {day} that Hao had already looked at it.", "at": (3, "16:30"),
                "checked": (2, "06:40")},
}
# What the check adds to the advice of a suggestion that stands: how it
# starts, and who asked where it was not the owner who said it.
NEXT_SUGGESTED = {
    "t-stefan": {"asker": "Stefan Kovac", "step": "answer", "question": "Can you reply on the inventory before Halden and Brightwell on Friday?"},
    "t-wei": {"asker": "Wei Zhao", "step": "open"},
    "p-casey": {"step": "answer", "question": "What are the options for renaming the shared account without making a new one?"},
    "p-dataplatform": {"step": "check", "facts": [(("meeting", "euai"), "EU AI Act, Sprout, checkpoint service")]},
    "p-ticket": {"step": "open"},
    "p-kenji": {"step": "none"},
}
# WHO HAS A TASK IS THE OWNER'S OWN WORD: a correction of it, "Waiting on
# <name>" (`waiting`, its text the name as the owner chose it) or "Give it
# to me" (`withme`), and the newer of the two stands. When a correction was
# said is when the server wrote it, so each is said now, in this order.
# (the task, [(reason, text)] as said)
OWNER_SAID = [
    # Waiting on Milan, who has not written since.
    ("t-tally", [("waiting", "Milan")]),
    # Waiting on Dana, who has answered since: its advice says so.
    ("t-followup", [("waiting", "Dana")]),
    # Waiting on Rahul, and then taken back: it is yours again.
    ("p-vendor", [("waiting", "Rahul"), ("withme", "Give it to me")]),
]
# "STILL OPEN" IS THE OWNER'S WORD TOO: a correction of a task offered as
# done (`stillopen`), which the app writes when the owner says so. It is said
# after the check that made the offer, which is how a reader tells the offer
# is the one already answered; `advise` then refuses to offer the task as
# done again on anything older than it.
# (the task, the words of the option)
STILL_OPEN = [("t-pr388", "Still open")]

# The owner's agent sessions, as a reader on their machine writes them. One
# runs and names the place of an open task in its `links`; one waits with a
# question and was never looked at; one finished after the owner last looked.
# A session's times are minutes before now, so they are today's and in order
# whatever the hour (`when`, below).
# (key, name, tool, project, state, started, active, visited, settled, last line, question, links)
SESSIONS = [
    ("s-egress", "Staging egress policy check", "claude", "cluster-lockdown", "running", 190, 4, 185, None,
     "Reading the image pull configuration for the six staging pools.", None, [4201]),
    ("s-vendor", "Vendor endpoint claims", "codex", "external-api", "waiting", 95, 22, None, None,
     "Two of the three endpoints answer. The third wants a token I do not have.",
     "The third endpoint needs a token. Shall I ask the vendor for one, or leave that claim unchecked?", []),
    ("s-notes", "Interview notes for Peter", "claude", "hiring", "finished", 240, 110, 215, 110,
     "Both sets of notes are in the hiring folder, with one open question on the second candidate.", None, []),
]
HOST = "studio"

# What was sent from the app in the owner's name today: one that went, and
# one whose answer never came, which may have gone.
# (key, task, to, text, channel, state, minutes ago, error)
RECEIPTS = [
    ("r-karim", "t-karim-room", "To Karim Saleh, direct message", "Booked: Room 2 on Friday at 10:00. The invite is out.", "D0KARIM", "sent", 45, None),
    ("r-peter", "p-feedback", "To Peter Lindqvist, direct message", "Notes on both are in the hiring doc. Short version: yes to Lin, not yet on the second.",
     "D0PETER", "unknown", 12, "The request timed out after 30 seconds."),
]
RECIPE = "Work in a fresh worktree. Read before you run anything. Give the file and line for every claim. Stop and ask before anything that writes."
SESSION_START = "https://agents.example.com/new?prompt={prompt}"


def when(day: Day, at) -> datetime.datetime:
    """A moment of the story: (days ago, time of day) as the suggestions
    spell one, or a number of minutes before now, which is never before the
    day began: what happened today stays today's at any hour."""
    if isinstance(at, tuple):
        return day.said(*at)
    return max(day.at("00:00"), day.now - datetime.timedelta(minutes=at))


def write_next(server: Server, day: Day, assistant: bool) -> None:
    """What version 8 of the today package adds to the day: where each thing
    starts, who has it, what looks done, the owner's agent sessions, and what
    was sent in their name."""
    status, body = server.call("POST", "/api/v1/vocabulary/apply", {"documents": CODE_KINDS})
    if status != 200:
        raise SystemExit(f"seed: declare the stand-in code host: {status} {json.dumps(body)[:600]}")

    for key, number, title, opened, merged in PULLS:
        properties = {"number": number, "pullRequestTitle": title, "state": "closed" if merged else "open", "merged": bool(merged),
                      "htmlUrl": pull_url(number), "at": stamp(day.said(*opened))}
        if merged:
            properties["mergedAt"] = properties["closedAt"] = stamp(day.said(*merged))
        server.put(PULL, uid("pull/" + key), properties)
    for key, on, state, at, words in REVIEWS:
        number = next(n for k, n, *_ in PULLS if k == on)
        server.put(REVIEW, uid("review/" + key), {"pullRequest": path(PULL, "pull/" + on), "state": state, "body": words,
                                                   "htmlUrl": pull_url(number) + "#pullrequestreview-1", "at": stamp(day.said(*at))})

    for key, name, project, priority, people, why, origin, said in NEXT_TASKS:
        at = when(day, said)
        properties = {"name": name, "description": why.format(when=day.when_words(at)), "priority": priority, "status": "open",
                      "people": [path(CONTACT, "person/" + person) for person in people], "originAt": stamp(at)}
        if priority != "none":
            properties["prioritySetBy"] = "owner"
        if project:
            properties["list"] = uid("list/" + project)
        if origin:
            properties["origin"] = path(PULL, "pull/" + origin)
        server.put(TASK, uid("task/" + key), properties)
    # Answered from the app this morning: closed by the Send that went.
    server.patch(TASK, uid("task/t-karim-room"), {"status": "done"})

    meetings = {m[0] for m in MEETINGS}

    def record_of(where) -> str:
        what, key = where
        if what == "meeting":
            assert key in meetings and key not in REPEATING, key
            return f"{EVENT}/{uid('event/' + key)}"
        return path({"task": TASK, "pull": PULL, "review": REVIEW}[what], what + "/" + key)

    def starts(extra: dict) -> dict:
        """The properties that say how a thing starts, of the ones given."""
        out = {name: extra[name] for name in ("step", "question") if name in extra}
        if "facts" in extra:
            out["facts"] = [{"record": record_of(where), "quote": quote} for where, quote in extra["facts"]]
        return out

    # WHEN THESE CHECKS READ. On a day written live that is this moment: after
    # the records they read were written, and after this version came to the
    # server. A check dated this morning would be older than both, and
    # `prepare` would ask for all of it again (a pull request written since
    # its check has moved, and a check with no first step from before this
    # version is advice from before). So what `prepare` asks for here is the
    # one task that carries advice from before. A named day is written whole,
    # as at its last minute, and keeps the morning.
    # A stamp holds whole seconds, so the next one: no record written a moment ago is later than it.
    this_moment = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(seconds=1)
    checked = stamp(this_moment) if (this_moment - day.now).total_seconds() < 3600 else day.instant("06:40")
    for key, advice in NEXT_ADVICE.items():
        asked = day.said(*advice["asked"])
        at = day.said(*advice["at"]) if "at" in advice else asked
        # As what it was checked: an open task. Advice that does not say so is no check of one.
        properties = {"task": path(TASK, "task/" + key), "verdict": advice["verdict"],
                      "reason": advice["reason"].format(day=day.date_words(at), answered=day.date_words(day.now)),
                      "checkedAt": checked, "checkedThrough": checked, "quietSince": stamp(asked), "checkedAs": "open"}
        properties.update(starts(advice))
        for name in ("quote", "holder", "holderName", "holderQuote", "holderWhy"):
            if name in advice:
                properties[name] = advice[name]
        if "waiting" in advice:
            properties["waiting"] = advice["waiting"].format(since=day.date_words(asked)[3:])
        if "asker" in advice:
            properties.update({"asker": advice["asker"], "askedAt": stamp(asked)})
        if "holderSince" in advice:
            properties["holderSince"] = stamp(day.said(*advice["holderSince"]))
        if "evidence" in advice:
            properties["evidence"] = record_of(advice["evidence"])
        server.put(ADVICE, uid("task/" + key), properties)

    for key, advice in BEFORE_ADVICE.items():
        seen = stamp(day.said(*advice["checked"]))
        at = day.said(*advice["at"])
        server.put(ADVICE, uid("task/" + key), {
            "task": path(TASK, "task/" + key), "verdict": advice["verdict"], "answer": advice["answer"],
            "reason": advice["reason"].format(day=day.date_words(at)), "checkedAt": seen, "checkedThrough": seen, "quietSince": stamp(at)})

    said = {key: said for key, *_, said in SUGGESTED}
    for key, extra in NEXT_SUGGESTED.items():
        properties = dict(starts(extra), checkedAs="proposed")
        if "asker" in extra:
            properties.update({"asker": extra["asker"], "askedAt": stamp(day.said(*said[key]))})
        server.patch(ADVICE, uid("task/" + key), properties)

    for key, words in OWNER_SAID:
        for reason, text in words:
            server.put(CORRECTION, uid("correction/%s-%s" % (reason, key)), {"subject": path(TASK, "task/" + key), "reason": reason, "text": text})
    # THE OWNER'S "STILL OPEN" IS SAID AFTER THE CHECK THAT OFFERED THE TASK AS
    # DONE. A correction is said when the server writes it, and on a day
    # written live these checks read a second from the moment this began
    # (above): what is left of that second is waited out, or their word
    # would be older than the offer it answers.
    wait = (this_moment - datetime.datetime.now(datetime.timezone.utc)).total_seconds()
    if 0 < wait < 5:
        time.sleep(wait + 0.1)
    for key, text in STILL_OPEN:
        server.put(CORRECTION, uid("correction/stillopen-" + key), {"subject": path(TASK, "task/" + key), "reason": "stillopen", "text": text})

    for key, name, tool, project, state, started, active, visited, settled, last, question, links in SESSIONS:
        properties = {"name": name, "tool": tool, "host": HOST, "project": project, "state": state, "startedAt": stamp(when(day, started)),
                      "at": stamp(when(day, active)), "lastLine": last, "url": f"https://agents.example.com/sessions/{uid('session/' + key)}",
                      "links": [pull_url(number) for number in links]}
        if visited:
            properties["visitedAt"] = stamp(when(day, visited))
        if settled:
            properties["settledAt"] = stamp(when(day, settled))
        if question:
            properties["question"] = question
        server.put(SESSION, f"{HOST}:{uid('session/' + key)}", properties)

    for key, task, to, text, channel, state, at, error in RECEIPTS:
        sent = when(day, at)
        properties = {"task": path(TASK, "task/" + task), "act": "reply", "to": to, "text": text, "state": state, "approved": "send", "at": stamp(sent),
                      "target": {"provider": "providers.substrate.reamde.dev/slack", "channel": channel, "thread": None}}
        if state == "sent":
            ts = f"{int(sent.timestamp())}.000200"
            properties.update({"result": {"ok": True, "channel": channel, "ts": ts},
                               "url": f"https://example.slack.com/archives/{channel}/p{ts.replace('.', '')}"})
        if error:
            properties["error"] = error
        server.put(RECEIPT, uid("receipt/" + key), properties)

    server.patch(PREFERENCE, "default", {"recipe": RECIPE, "sessionStart": SESSION_START})
    # No model key here, so a run of the checker would only fail, as the
    # preparer's would: its trigger is off unless asked for. `prepare` still
    # writes its preparation records, which is how to read what it would ask.
    server.patch(TRIGGER, "today-checker-on-preparation", {"enabled": assistant})
    held = [advice["holderWhy"] for advice in NEXT_ADVICE.values() if advice.get("holder") == "person"]
    still = {key for key, _ in STILL_OPEN}
    done = sum(1 for key, advice in NEXT_ADVICE.items() if advice["verdict"] == "settled" and key not in still)
    last = [words[-1][0] for _, words in OWNER_SAID]
    print(f"seed: wrote what version 8 adds: {len(NEXT_ADVICE)} open tasks with a check ({len(held)} that suggest who you are waiting on, "
          f"{held.count('asked')} asked and {held.count('taken')} taken, {done} that look done, {len(still)} offered as done that you said is still open), "
          f"{len(OWNER_SAID)} with your own word on who has it "
          f"({last.count('waiting')} waiting on someone, {last.count('withme')} taken back), {len(BEFORE_ADVICE)} with advice from before, "
          f"{len(NEXT_SUGGESTED)} suggestions with a first step, {len(SESSIONS)} sessions, {len(RECEIPTS)} receipts")


def urgent(server: Server, day: Day, states: list[str]) -> None:
    """Puts an urgent mark on, in each of its three states, or takes all off."""
    now = stamp(day.now)
    off = {"priorityReason": None, "priorityWas": None, "urgentCheckedAt": None, "urgentHeldAt": None, "urgentHeldReason": None, "prioritySetBy": "owner"}
    # Checked: the assistant set it itself. It interrupts.
    incident = uid("task/inc-2")
    if "checked" in states:
        server.put(TASK, incident, {
            "name": "External API is failing again", "list": uid("list/extapi"), "status": "open",
            "description": "About one request in ten fails. The on-call has it, and asks whether to roll back this morning's release.",
            "priority": "urgent", "prioritySetBy": "assistant", "priorityWas": "none",
            "priorityReason": "About one request in ten has failed for the last few minutes, on a project you flagged High."})
    else:
        server.purge(TASK, incident)
    # Held: a rule marked it, and the assistant thinks it can wait.
    wei = uid("task/t-wei")
    if "held" in states:
        server.patch(TASK, wei, {"status": "open"})
        server.patch(TASK, wei, {
            "priority": "urgent", "prioritySetBy": "automation", "priorityWas": "medium",
            "priorityReason": "Wei wrote again about the refactor review, and a rule on the message marked it urgent.",
            "urgentCheckedAt": None, "urgentHeldAt": now,
            "urgentHeldReason": "It is a task for Friday morning, and Wei is here until Monday."})
    else:
        server.patch(TASK, wei, dict(off, priority="medium"))
    # Not checked: the API set it and nobody has looked.
    drain = uid("task/t-drain")
    if "unchecked" in states:
        server.put(TASK, drain, {
            "name": "Confirm the drain list for Northfield", "list": uid("list/northfield"), "status": "open",
            "priority": "urgent", "prioritySetBy": "api", "priorityWas": "none",
            "priorityReason": "Marked by the on-call tool: a drain waits for your confirmation."})
    else:
        server.purge(TASK, drain)
    print("seed: urgent marks on: " + (", ".join(states) if states else "none"))


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("command", nargs="?", default="day", choices=["day", "wipe", "urgent"])
    parser.add_argument("states", nargs="*", help="for urgent: any of checked, held, unchecked, or none")
    parser.add_argument("--server")
    parser.add_argument("--token")
    parser.add_argument("--rehearsal", action="store_true", help="the second, empty repository of the env file")
    parser.add_argument("--day", help="the day to write, YYYY-MM-DD; today when absent")
    parser.add_argument("--timezone", help="an IANA zone; this machine's when absent")
    parser.add_argument("--keep", action="store_true", help="write over what is there instead of wiping first")
    parser.add_argument("--morning-done", action="store_true", help="log today's morning medication as taken")
    parser.add_argument("--assistant", action="store_true", help="leave the trigger that runs the preparer on")
    parser.add_argument("--allow-remote", action="store_true", help="run against a server that is not on this machine")
    args = parser.parse_args()

    env = {}
    if ENV_FILE.exists():
        for line in ENV_FILE.read_text().splitlines():
            if "=" in line and not line.startswith("#"):
                name, _, value = line.partition("=")
                env[name.strip()] = value.strip()
    url = args.server or env.get("TODAY_DEV_SERVER")
    token = args.token or env.get("TODAY_REHEARSAL_TOKEN" if args.rehearsal else "TODAY_DEV_TOKEN")
    if not url or not token:
        raise SystemExit("seed: no server or token; run apps/today/dev/server.sh up, or pass --server and --token")
    host = urllib.parse.urlparse(url).hostname or ""
    if host not in ("localhost", "127.0.0.1", "::1") and not args.allow_remote:
        raise SystemExit(f"seed: {url} is not on this machine; this writes an invented day and its wipe purges whole kinds (--allow-remote to insist)")

    zone_name = args.timezone or local_zone()
    zone = ZoneInfo(zone_name)
    now = datetime.datetime.now(datetime.timezone.utc)
    date = datetime.date.fromisoformat(args.day) if args.day else now.astimezone(zone).date()
    if args.day:  # a named day is written whole, as at its last minute
        now = datetime.datetime.combine(date, datetime.time(23, 59), zone).astimezone(datetime.timezone.utc)
    day, server = Day(date, zone, now), Server(url, token)

    if args.command == "urgent":
        states = [state for state in args.states if state != "none"]
        unknown = [state for state in states if state not in ("checked", "held", "unchecked")]
        if unknown or not args.states:
            raise SystemExit("seed: urgent takes any of checked, held, unchecked, or none")
        urgent(server, day, states)
        return 0
    if args.command == "wipe" or not args.keep:
        wipe(server)
    if args.command == "day":
        write_day(server, day, args.assistant, args.morning_done)
        write_next(server, day, args.assistant)
        __import__("chat").day_tasks(url, token)  # the tasks made from the chat stand-in's mirrored messages (chat.py)
    return 0


def local_zone() -> str:
    link = pathlib.Path("/etc/localtime")
    try:
        target = str(link.resolve())
    except OSError:
        return "UTC"
    return target.split("zoneinfo/", 1)[1] if "zoneinfo/" in target else "UTC"


if __name__ == "__main__":
    sys.exit(main())
