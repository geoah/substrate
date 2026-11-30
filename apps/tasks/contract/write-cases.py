#!/usr/bin/env python3
"""Writes the contract's cases. The expectations are worked out by hand from
README.md's rules, not computed: this script only spares the cases from
being typed as JSON. Run it from this folder after changing a case:

    python3 write-cases.py
"""

import json
import pathlib

HERE = pathlib.Path(__file__).parent
PACKAGE = json.loads((HERE / "../TasksKit/Sources/TasksCore/Resources/Package/tasks.json").read_text())


def own(name):
    for doc in PACKAGE["documents"]:
        if doc["metadata"]["id"] == f"substrate.reamde.dev/tasks/{name}":
            data = doc["data"]
            return {"identity": doc["metadata"]["id"], **({"label": data["label"]} if "label" in data else {}), "definition": data}
    raise KeyError(name)


TASK, LIST, COLLECTION, PREFERENCE = (f"substrate.reamde.dev/tasks/{n}" for n in ("task", "list", "collection", "preference"))
OWN = [own("task"), own("list"), own("collection"), own("preference")]
BASE_GRANT = ["write:substrate.reamde.dev/tasks/*", "read:implements(substrate.reamde.dev/core/lifecycle)"]
NOW, ZONE = "2026-11-09T09:41:00Z", "Europe/London"

CHORE, AREA, TICKET = "ada.example.com/work/chore", "ada.example.com/work/area", "ada.example.com/flow/ticket"
CHORE_DECL = {
    "identity": CHORE,
    "label": {"singular": "Chore", "plural": "Chores"},
    "definition": {
        "authority": "ada.example.com", "package": "work", "names": {"singular": "chore"},
        "traits": ["substrate.reamde.dev/core/temporal(point: dueAt)", "substrate.reamde.dev/core/lifecycle(status: state)"],
        "displayTemplate": "{summary} · {code}",
        "properties": {
            "summary": {"type": "string", "required": True},
            "code": {"type": "string"},
            "state": {"type": "enum", "values": ["suggested", "todo", "doing", "closed", "skipped"],
                      "done": ["closed"], "dropped": ["skipped"], "proposed": ["suggested"]},
            "priority": {"type": "enum", "values": ["low", "normal", "high"]},
            "area": {"type": "reference", "kind": AREA},
            "tags": {"type": "string", "repeated": True},
        },
    },
}
AREA_DECL = {
    "identity": AREA,
    "label": {"singular": "Area", "plural": "Areas"},
    "definition": {"authority": "ada.example.com", "package": "work", "names": {"singular": "area"},
                   "displayTemplate": "{name}", "properties": {"name": {"type": "string"}}},
}
TICKET_DECL = {
    "identity": TICKET,
    "definition": {
        "authority": "ada.example.com", "package": "flow", "names": {"singular": "ticket"},
        "traits": ["substrate.reamde.dev/core/lifecycle"],
        "displayTemplate": "{headline}",
        "properties": {
            "headline": {"type": "string", "required": True},
            "dueAt": {"type": "datetime"},
            "closedAt": {"type": "datetime"},
            "status": {
                "type": "state", "states": ["suggested", "backlog", "active", "resolved", "wontfix"], "initial": "backlog",
                "transitions": [
                    {"from": "suggested", "to": "backlog"}, {"from": "suggested", "to": "active"},
                    {"from": "suggested", "to": "wontfix"}, {"from": "backlog", "to": "active"},
                    {"from": "backlog", "to": "wontfix"},
                    {"from": "active", "to": "resolved", "stamps": {"closedAt": "now"}},
                    {"from": "resolved", "to": "active"},
                ],
                "done": ["resolved"], "dropped": ["wontfix"], "proposed": ["suggested"],
            },
        },
    },
}


def rec(record_kind, rid, created, version=1, **props):
    return {"kind": record_kind, "id": rid, "version": version, "createdAt": created, "properties": props}


def task(rid, created, name, **props):
    props.setdefault("status", "open")
    return rec(TASK, rid, created, name=name, title=name, **props)


def lst(rid, name, position, **props):
    return rec(LIST, rid, "2026-10-01T08:00:00Z", name=name, title=name, position=position, **props)


def acts(accept=(), dismiss=(), complete=(), wontDo=(), reopen=()):
    return {"accept": list(accept), "dismiss": list(dismiss), "complete": list(complete),
            "wontDo": list(wontDo), "reopen": list(reopen)}


OPEN_OWN = acts(complete=["done"], wontDo=["abandoned"])


def item(standing, actions, group, band):
    return {"standing": standing, **actions, "group": group, "band": band}


def collection(kind, enabled, viewOnly, creatable, title, due, dueDay, priority, order, group):
    return {"kind": kind, "enabled": enabled, "viewOnly": viewOnly, "creatable": creatable, "title": title,
            "due": due, "dueDay": dueDay, "priority": priority, "order": order, "group": group}


OWN_COLLECTION = collection(TASK, True, False, True, "name", "dueAt", "dueDay", "priority", "position",
                            {"property": "list", "kind": LIST})


def patch(path, version, **props):
    return {"op": "patch", "path": path, "ifVersion": version, "properties": props}


def create(path, **props):
    return {"op": "create", "path": path, "properties": props}


def delete(path, version):
    return {"op": "delete", "path": path, "ifVersion": version}


T = lambda rid: f"{TASK}/{rid}"
L = lambda rid: f"{LIST}/{rid}"
C = lambda rid: f"{CHORE}/{rid}"
K = lambda rid: f"{TICKET}/{rid}"

CASES = {}

# 1. The app's own tasks: every band, a suggestion, a done task, a list that
#    is gone, a finished list still holding an open task; another collection
#    found but off. The app's own list binds `lifecycle` and is never a
#    candidate.
CASES["own-tasks"] = {
    "name": "the app's own tasks in every band, with a suggestion and a missing list",
    "now": NOW, "timeZone": ZONE, "grant": BASE_GRANT,
    "declarations": OWN + [CHORE_DECL],
    "records": [
        lst("l1", "Home", "1", status="active"), lst("l2", "Groceries", "2", status="done"),
        task("t1", "2026-11-01T08:00:00Z", "Pay rent", dueDay="2026-11-05", priority="urgent", list=L("l1"), position="1"),
        task("t2", "2026-11-02T08:00:00Z", "Call the plumber", dueAt="2026-11-09T08:00:00Z", dueDay="2026-11-09",
             priority="high", list=L("l1"), position="2"),
        task("t3", "2026-11-03T08:00:00Z", "Renew the passport", priority="urgent"),
        task("t4", "2026-11-03T09:00:00Z", "Replace the shower head", priority="none", list=L("l1"), position="3"),
        task("t5", "2026-11-04T08:00:00Z", "Book the dentist", dueDay="2026-11-10", list=L("l1"), position="4"),
        task("t6", "2026-11-04T09:00:00Z", "Renew the insurance", dueDay="2026-11-30", list=L("l2"), position="1"),
        task("t7", "2026-11-09T07:00:00Z", "Reply to Maya Chen", status="proposed"),
        task("t8", "2026-11-05T08:00:00Z", "Water the plants", status="done", completedAt="2026-11-08T10:00:00Z", list=L("l2")),
        task("t9", "2026-11-06T08:00:00Z", "Pick up the parcel", list=L("l9")),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(CHORE, False, True, False, None, "dueAt", None, "priority", None, None),
        ],
        "items": {
            T("t1"): item("open", OPEN_OWN, L("l1"), "lateOrUrgent"),
            T("t2"): item("open", OPEN_OWN, L("l1"), "lateOrUrgent"),
            T("t3"): item("open", OPEN_OWN, "none", "lateOrUrgent"),
            T("t4"): item("open", OPEN_OWN, L("l1"), "noDate"),
            T("t5"): item("open", OPEN_OWN, L("l1"), "comingUp"),
            T("t6"): item("open", OPEN_OWN, L("l2"), "later"),
            T("t7"): item("proposed", acts(accept=["open"], dismiss=["abandoned"]), "none", None),
            T("t8"): item("done", acts(reopen=["open"]), L("l2"), None),
            T("t9"): item("open", OPEN_OWN, "missing", "noDate"),
        },
        "needsYou": {"lateOrUrgent": [T("t1"), T("t2"), T("t3")], "comingUp": [T("t5")], "later": [T("t6")],
                     "noDate": 2, "suggestions": 1, "badge": 3},
        "suggestions": [T("t7")],
        "groups": [{"collection": TASK, "kind": LIST, "rows": [
            {"group": L("l1"), "open": 4}, {"group": L("l2"), "open": 1},
            {"group": "none", "open": 1}, {"group": "missing", "open": 1}]}],
    },
    "commands": [
        {"do": {"accept": T("t7")}, "writes": [patch(T("t7"), 1, status="open")]},
        {"do": {"accept": T("t7"), "edits": {"list": L("l1"), "priority": "high"}},
         "writes": [patch(T("t7"), 1, status="open", list=L("l1"), priority="high")]},
        {"do": {"dismiss": T("t7")}, "writes": [patch(T("t7"), 1, status="abandoned")]},
        {"do": {"complete": T("t1")}, "writes": [patch(T("t1"), 1, status="done")]},
        {"do": {"reopen": T("t8")}, "writes": [patch(T("t8"), 1, status="open", completedAt=None)]},
        {"do": {"accept": T("t1")}, "writes": []},
    ],
}

# 2. A second collection: a renamed enum status, a template title, a group
#    kind with no status read under an exact scope, the same id in two kinds.
CASES["second-collection"] = {
    "name": "a second collection with a renamed enum status, its own group kind, and an id another kind shares",
    "now": NOW, "timeZone": ZONE,
    "grant": BASE_GRANT + [f"write:{CHORE}", f"read:{AREA}"],
    "declarations": OWN + [CHORE_DECL, AREA_DECL],
    "records": [
        rec(COLLECTION, "c-chore", "2026-11-01T08:00:00Z", kind=CHORE, enabled=True, title=CHORE),
        rec(AREA, "a1", "2026-10-01T08:00:00Z", name="Garden", title="Garden"),
        task("x1", "2026-11-01T08:00:00Z", "Pay rent", dueDay="2026-11-05"),
        rec(CHORE, "x1", "2026-11-02T08:00:00Z", summary="Clean the gutters", code="C-1", title="Clean the gutters · C-1",
            state="todo", dueAt="2026-11-08T12:00:00Z", area=f"{AREA}/a1"),
        rec(CHORE, "x2", "2026-11-09T06:00:00Z", summary="Fix the fence", code="C-2", title="Fix the fence · C-2",
            state="suggested", area=f"{AREA}/a1"),
        rec(CHORE, "x3", "2026-11-03T08:00:00Z", summary="Sharpen the mower", code="C-3", title="Sharpen the mower · C-3",
            state="doing", priority="high", area=f"{AREA}/a9"),
        rec(CHORE, "x4", "2026-11-03T09:00:00Z", summary="Rake the leaves", code="C-4", title="Rake the leaves · C-4",
            state="closed", area=f"{AREA}/a1"),
        rec(CHORE, "x5", "2026-11-04T08:00:00Z", summary="Oil the hinges", code="C-5", title="Oil the hinges · C-5",
            state="todo", priority="normal"),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(CHORE, True, False, False, None, "dueAt", None, "priority", None, {"property": "area", "kind": AREA}),
        ],
        "items": {
            T("x1"): item("open", OPEN_OWN, "none", "lateOrUrgent"),
            C("x1"): item("open", acts(complete=["closed"], wontDo=["skipped"]), f"{AREA}/a1", "lateOrUrgent"),
            C("x2"): item("proposed", acts(accept=["todo", "doing"], dismiss=["skipped"]), f"{AREA}/a1", None),
            C("x3"): item("open", acts(complete=["closed"], wontDo=["skipped"]), "missing", "lateOrUrgent"),
            C("x4"): item("done", acts(reopen=["todo", "doing"]), f"{AREA}/a1", None),
            C("x5"): item("open", acts(complete=["closed"], wontDo=["skipped"]), "none", "noDate"),
        },
        "needsYou": {"lateOrUrgent": [T("x1"), C("x1"), C("x3")], "comingUp": [], "later": [],
                     "noDate": 1, "suggestions": 1, "badge": 3},
        "suggestions": [C("x2")],
        "groups": [
            {"collection": TASK, "kind": LIST, "rows": [{"group": "none", "open": 1}]},
            {"collection": CHORE, "kind": AREA, "rows": [
                {"group": f"{AREA}/a1", "open": 1}, {"group": "none", "open": 1}, {"group": "missing", "open": 1}]},
        ],
    },
    "commands": [
        {"do": {"accept": C("x2")}, "choices": ["todo", "doing"], "writes": []},
        {"do": {"accept": C("x2"), "to": "doing"}, "writes": [patch(C("x2"), 1, state="doing")]},
        {"do": {"complete": C("x1")}, "writes": [patch(C("x1"), 1, state="closed")]},
        {"do": {"reopen": C("x4")}, "choices": ["todo", "doing"], "writes": []},
        {"do": {"complete": T("x1")}, "writes": [patch(T("x1"), 1, status="done")]},
    ],
}

# 3. A machine with two ways to accept, a stamp a reopen clears, and a move
#    the machine does not declare.
CASES["two-destinations"] = {
    "name": "a state machine that accepts into two states and stamps its close",
    "now": NOW, "timeZone": ZONE,
    "grant": BASE_GRANT + [f"write:{TICKET}"],
    "declarations": OWN + [TICKET_DECL],
    "records": [
        rec(COLLECTION, "c-ticket", "2026-11-01T08:00:00Z", kind=TICKET, enabled=True, title=TICKET),
        rec(TICKET, "k1", "2026-11-08T08:00:00Z", headline="Rotate the keys", title="Rotate the keys", status="suggested"),
        rec(TICKET, "k2", "2026-11-02T08:00:00Z", version=3, headline="Patch the router", title="Patch the router",
            status="resolved", closedAt="2026-11-07T08:00:00Z"),
        rec(TICKET, "k3", "2026-11-03T08:00:00Z", headline="Renew the certificate", title="Renew the certificate",
            status="backlog", dueAt="2026-11-12T10:00:00Z"),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(TICKET, True, False, False, "headline", "dueAt", None, None, None, None),
        ],
        "items": {
            K("k1"): item("proposed", acts(accept=["backlog", "active"], dismiss=["wontfix"]), None, None),
            K("k2"): item("done", acts(reopen=["active"]), None, None),
            K("k3"): item("open", acts(wontDo=["wontfix"]), None, "comingUp"),
        },
        "needsYou": {"lateOrUrgent": [], "comingUp": [K("k3")], "later": [], "noDate": 0, "suggestions": 1, "badge": 0},
        "suggestions": [K("k1")],
        "groups": [{"collection": TASK, "kind": LIST, "rows": []}],
    },
    "commands": [
        {"do": {"accept": K("k1")}, "choices": ["backlog", "active"], "writes": []},
        {"do": {"accept": K("k1"), "to": "active", "edits": {"dueAt": "2026-11-20T09:00:00Z"}},
         "writes": [patch(K("k1"), 1, status="active", dueAt="2026-11-20T09:00:00Z")]},
        {"do": {"reopen": K("k2")}, "writes": [patch(K("k2"), 3, status="active", closedAt=None)]},
        {"do": {"complete": K("k3")}, "writes": []},
        {"do": {"accept": K("k1"), "to": "resolved"}, "writes": []},
    ],
}

# 4. A collection the grant only reads, the app's group kind out of reach for
#    the other, and pins that are gone or out of reach.
CASES["view-only-and-pins"] = {
    "name": "a view-only collection, and pins that are deleted or out of reach",
    "now": NOW, "timeZone": ZONE, "grant": BASE_GRANT,
    "declarations": OWN + [CHORE_DECL],
    "records": [
        rec(COLLECTION, "c-chore", "2026-11-01T08:00:00Z", kind=CHORE, enabled=True, title=CHORE),
        rec(PREFERENCE, "p", "2026-11-01T08:00:00Z", pins=[L("l1"), L("l4"), f"{AREA}/a1"]),
        lst("l1", "Home", "1"),
        {**lst("l4", "Old", "2"), "deletedAt": "2026-11-05T08:00:00Z"},
        task("t1", "2026-11-01T08:00:00Z", "Replace the shower head", list=L("l1")),
        rec(CHORE, "y1", "2026-11-09T06:00:00Z", summary="Fix the fence", code="C-2", title="Fix the fence · C-2",
            state="suggested", area=f"{AREA}/a1"),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(CHORE, True, True, False, None, "dueAt", None, "priority", None, None),
        ],
        "items": {
            T("t1"): item("open", OPEN_OWN, L("l1"), "noDate"),
            C("y1"): item("proposed", acts(), None, None),
        },
        "needsYou": {"lateOrUrgent": [], "comingUp": [], "later": [], "noDate": 1, "suggestions": 1, "badge": 0},
        "suggestions": [C("y1")],
        "groups": [{"collection": TASK, "kind": LIST, "rows": [{"group": L("l1"), "open": 1}]}],
        "pins": [L("l1")],
    },
    "commands": [
        {"do": {"accept": C("y1")}, "writes": []},
        {"do": {"dismiss": C("y1")}, "writes": []},
    ],
}

# 5. The edges a review found the two platforms reading apart: priority
#    ladders of different lengths, positions beyond a float's precision, two
#    settings records for one kind, and a reading override naming a property
#    the declaration no longer holds.
ERRAND = "ada.example.com/home/errand"
ERRAND_DECL = {
    "identity": ERRAND,
    "definition": {
        "authority": "ada.example.com", "package": "home", "names": {"singular": "errand"},
        "traits": ["substrate.reamde.dev/core/lifecycle"],
        "displayTemplate": "{name}",
        "properties": {
            "name": {"type": "string"},
            "status": {"type": "enum", "values": ["todo", "done"], "done": ["done"]},
            "priority": {"type": "enum", "values": ["normal", "high"]},
        },
    },
}
E = lambda rid: f"{ERRAND}/{rid}"
CASES["edges"] = {
    "name": "uneven priority ladders, exact positions, two settings records for one kind, and a stale override",
    "now": NOW, "timeZone": ZONE,
    "grant": BASE_GRANT + [f"write:{ERRAND}"],
    "declarations": OWN + [ERRAND_DECL],
    "records": [
        # The older record, under another id, says off; the one under the
        # derived id says on, and names `dueOld`, which the errand does not
        # declare, as its due.
        rec(COLLECTION, "c-errand-old", "2026-10-01T08:00:00Z", kind=ERRAND, enabled=False),
        rec(COLLECTION, "d4226584-6472-859a-b734-bf13f599b8cc", "2026-11-01T08:00:00Z",
            kind=ERRAND, enabled=True, due="dueOld"),
        task("u1", "2026-11-01T08:00:00Z", "Renew the passport", priority="high"),
        rec(ERRAND, "e1", "2026-11-02T08:00:00Z", name="Collect the dry cleaning", title="Collect the dry cleaning",
            status="todo", priority="high"),
        task("p1", "2026-11-03T08:00:00Z", "Book the dentist", dueDay="2026-11-10", position="9007199254740993"),
        task("p2", "2026-11-04T08:00:00Z", "Book the optician", dueDay="2026-11-10", position="9007199254740992"),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(ERRAND, True, False, False, "name", None, None, "priority", None, None),
        ],
        "items": {
            T("u1"): item("open", OPEN_OWN, "none", "lateOrUrgent"),
            E("e1"): item("open", acts(complete=["done"]), None, "lateOrUrgent"),
            T("p1"): item("open", OPEN_OWN, "none", "comingUp"),
            T("p2"): item("open", OPEN_OWN, "none", "comingUp"),
        },
        "needsYou": {"lateOrUrgent": [E("e1"), T("u1")], "comingUp": [T("p2"), T("p1")], "later": [],
                     "noDate": 0, "suggestions": 0, "badge": 2},
        "suggestions": [],
        "groups": [{"collection": TASK, "kind": LIST, "rows": [{"group": "none", "open": 3}]}],
    },
    "commands": [
        {"do": {"complete": E("e1")}, "writes": [patch(E("e1"), 1, status="done")]},
    ],
}

# 6. Steps and lists inside lists, the app's own: a step in another list
#    than its task's, drawn under it all the same; a parent that is gone, a
#    task its own parent, and two that name each other; lists that loop and
#    one whose parent is gone; a list with nothing open of its own shown
#    because one inside it holds some. The writes: closing a task closes its
#    open steps, a new step, a move that takes the steps along, a task made a
#    step and made a task of its own again, and the lists' own moves.
CASES["nesting"] = {
    "name": "steps under tasks and lists inside lists, drawn as trees, with the writes that move them",
    "now": NOW, "timeZone": ZONE, "grant": BASE_GRANT,
    "declarations": OWN,
    "records": [
        lst("l1", "Work", "1"), lst("l2", "Launch", "1", parent=L("l1")), lst("l4", "Archive", "2", parent=L("l1")),
        lst("l8", "Launch week", "1", parent=L("l2")),
        lst("l3", "Home", "2"),
        lst("l5", "Loop A", "3", parent=L("l6")), lst("l6", "Loop B", "4", parent=L("l5")),
        lst("l7", "Orphan", "5", parent=L("l9")),
        task("t1", "2026-11-01T08:00:00Z", "Plan the launch", list=L("l2"), position="1"),
        task("t2", "2026-11-01T09:00:00Z", "Write the brief", list=L("l2"), parent=T("t1"), position="2.5"),
        task("t3", "2026-11-01T10:00:00Z", "Book the venue", status="done", completedAt="2026-11-08T10:00:00Z",
             list=L("l2"), parent=T("t1"), position="1"),
        task("t4", "2026-11-01T11:00:00Z", "Call the caterer", list=L("l3"), parent=T("t1"), position="3"),
        task("t5", "2026-11-01T12:00:00Z", "Compare menus", list=L("l3"), parent=T("t4"), position="1"),
        task("t6", "2026-11-09T07:00:00Z", "Ask Maya about the date", status="proposed", list=L("l2"), parent=T("t1"),
             position="4"),
        task("t7", "2026-11-02T08:00:00Z", "Fix the sink", list=L("l3"), position="1"),
        task("t8", "2026-11-02T09:00:00Z", "Hang the mirror", list=L("l3"), parent=T("t99"), position="2"),
        task("u1", "2026-11-02T10:00:00Z", "Paint the hall", list=L("l3"), parent=T("u2"), position="3"),
        task("u2", "2026-11-02T11:00:00Z", "Buy the paint", list=L("l3"), parent=T("u1"), position="4"),
        task("t12", "2026-11-02T12:00:00Z", "Oil the gate", list=L("l3"), parent=T("t12"), position="5"),
        task("t13", "2026-11-03T08:00:00Z", "Close the loop", list=L("l6"), position="1"),
        # A task held deleted takes its step with it, which the server's
        # cascade will delete; a list held deleted leaves the list inside it
        # at the top.
        {**task("t21", "2026-11-03T09:00:00Z", "Old plan", list=L("l3"), position="8"), "deletedAt": "2026-11-09T08:00:00Z"},
        task("t20", "2026-11-03T10:00:00Z", "Book the ferry", list=L("l3"), parent=T("t21"), position="1"),
        {**lst("l11", "Gone", "7"), "deletedAt": "2026-11-09T08:00:00Z"},
        lst("l10", "Side project", "6", parent=L("l11")),
    ],
    "expect": {
        "collections": [OWN_COLLECTION],
        "items": {
            T("t1"): item("open", OPEN_OWN, L("l2"), "noDate"),
            T("t2"): item("open", OPEN_OWN, L("l2"), "noDate"),
            T("t3"): item("done", acts(reopen=["open"]), L("l2"), None),
            T("t4"): item("open", OPEN_OWN, L("l2"), "noDate"),
            T("t5"): item("open", OPEN_OWN, L("l2"), "noDate"),
            T("t6"): item("proposed", acts(accept=["open"], dismiss=["abandoned"]), L("l2"), None),
            T("t7"): item("open", OPEN_OWN, L("l3"), "noDate"),
            T("t8"): item("open", OPEN_OWN, L("l3"), "noDate"),
            T("u1"): item("open", OPEN_OWN, L("l3"), "noDate"),
            T("u2"): item("open", OPEN_OWN, L("l3"), "noDate"),
            T("t12"): item("open", OPEN_OWN, L("l3"), "noDate"),
            T("t13"): item("open", OPEN_OWN, L("l6"), "noDate"),
        },
        "needsYou": {"lateOrUrgent": [], "comingUp": [], "later": [], "noDate": 10, "suggestions": 1, "badge": 0},
        "suggestions": [T("t6")],
        "groups": [{"collection": TASK, "kind": LIST, "rows": [
            {"group": L("l1"), "open": 0}, {"group": L("l2"), "open": 4}, {"group": L("l3"), "open": 5},
            {"group": L("l5"), "open": 0}, {"group": L("l6"), "open": 1}]}],
        "nesting": {
            "readings": [{"collection": TASK, "parent": "parent", "groups": "parent"}],
            "parents": {
                L("l2"): L("l1"), L("l4"): L("l1"), L("l8"): L("l2"), L("l6"): L("l5"),
                T("t2"): T("t1"), T("t3"): T("t1"), T("t4"): T("t1"), T("t5"): T("t4"), T("t6"): T("t1"),
                T("u2"): T("u1"),
            },
            "lists": [
                {"collection": TASK, "group": L("l1"), "open": []},
                {"collection": TASK, "group": L("l2"), "open": [[T("t1"), 0], [T("t2"), 1], [T("t4"), 1], [T("t5"), 2]]},
                {"collection": TASK, "group": L("l3"),
                 "open": [[T("t7"), 0], [T("t8"), 0], [T("u1"), 0], [T("u2"), 1], [T("t12"), 0]]},
                {"collection": TASK, "group": L("l5"), "open": []},
                {"collection": TASK, "group": L("l6"), "open": [[T("t13"), 0]]},
            ],
            "steps": {T("t1"): [1, 3], T("t4"): [0, 1], T("u1"): [0, 1]},
        },
    },
    "commands": [
        {"do": {"complete": T("t1")}, "writes": [
            patch(T("t1"), 1, status="done"), patch(T("t2"), 1, status="done"), patch(T("t4"), 1, status="done"),
            patch(T("t5"), 1, status="done")]},
        {"do": {"wontDo": T("t4")}, "writes": [patch(T("t4"), 1, status="abandoned"), patch(T("t5"), 1, status="abandoned")]},
        {"do": {"reopen": T("t3")}, "writes": [patch(T("t3"), 1, status="open", completedAt=None)]},
        {"do": {"addStep": T("t1"), "name": "Print the badges", "id": "n1"},
         "writes": [create(T("n1"), name="Print the badges", list=L("l2"), parent=T("t1"), position="5")]},
        {"do": {"move": T("t1"), "to": L("l3")}, "writes": [
            patch(T("t1"), 1, list=L("l3"), position="6"), patch(T("t3"), 1, list=L("l3")), patch(T("t2"), 1, list=L("l3")),
            patch(T("t6"), 1, list=L("l3"))]},
        {"do": {"move": T("t4"), "to": L("l1")}, "writes": [
            patch(T("t4"), 1, list=L("l1"), parent=None, position="1"), patch(T("t5"), 1, list=L("l1"))]},
        {"do": {"setParent": T("t7"), "to": T("t1")}, "writes": [patch(T("t7"), 1, list=L("l2"), parent=T("t1"), position="5")]},
        {"do": {"setParent": T("t2"), "to": None}, "writes": [patch(T("t2"), 1, parent=None, position="2")]},
        {"do": {"setParent": T("t5"), "to": None}, "writes": [patch(T("t5"), 1, list=L("l2"), parent=None, position="2")]},
        {"do": {"setParent": T("t1"), "to": T("t5")}, "writes": []},
        {"do": {"setParent": T("t8"), "to": None}, "writes": [patch(T("t8"), 1, parent=None)]},
        {"do": {"createList": "Q3", "id": "n2", "inside": L("l1")},
         "writes": [create(L("n2"), name="Q3", position="3", parent=L("l1"))]},
        {"do": {"moveList": L("l3"), "under": L("l1")}, "writes": [patch(L("l3"), 1, parent=L("l1"), position="3")]},
        {"do": {"moveList": L("l1"), "under": L("l8")}, "writes": []},
        {"do": {"moveList": L("l7"), "under": None}, "writes": [patch(L("l7"), 1, parent=None)]},
        {"do": {"deleteList": L("l1")}, "writes": [
            patch(L("l2"), 1, parent=None), patch(L("l4"), 1, parent=None), delete(L("l1"), 1)]},
        {"do": {"deleteList": L("l2")}, "writes": [patch(L("l8"), 1, parent=L("l1")), delete(L("l2"), 1)]},
    ],
}

# 7. Steps over other kinds: the parent reading guessed (the one single
#    reference to the kind itself), chosen in the collection record, `-`
#    for none, and a choice of a reference to another kind ignored; a group
#    kind with a reference to itself nests as the app's own lists do; a step
#    in another group than its task's is drawn under it.
JOB, TEAM, BUG, STORY, QUEST = ("ada.example.com/work/job", "ada.example.com/work/team", "ada.example.com/flow/bug",
                               "ada.example.com/flow/story", "ada.example.com/work/quest")
LIFECYCLE = "substrate.reamde.dev/core/lifecycle"


def enum_kind(identity, title, values, done, dropped, **extra):
    authority, package, name = identity.split("/")
    status = {"type": "enum", "values": values, "done": done}
    if dropped:
        status["dropped"] = dropped
    return {
        "identity": identity,
        "definition": {
            "authority": authority, "package": package, "names": {"singular": name}, "traits": [LIFECYCLE],
            "displayTemplate": "{" + title + "}",
            "properties": {title: {"type": "string", "required": True}, "status": status, **extra},
        },
    }


JOB_DECL = enum_kind(JOB, "summary", ["todo", "done", "dropped"], ["done"], ["dropped"],
                     epic={"type": "reference", "kind": JOB}, team={"type": "reference", "kind": TEAM},
                     position={"type": "decimal"})
BUG_DECL = enum_kind(BUG, "headline", ["open", "fixed", "wontfix"], ["fixed"], ["wontfix"],
                     dupOf={"type": "reference", "kind": BUG}, blockedBy={"type": "reference", "kind": BUG})
STORY_DECL = enum_kind(STORY, "name", ["todo", "done"], ["done"], None, parentStory={"type": "reference", "kind": STORY})
QUEST_DECL = enum_kind(QUEST, "name", ["todo", "done"], ["done"], None,
                       partOf={"type": "reference", "kind": QUEST},
                       owner={"type": "reference", "kind": "substrate.reamde.dev/core/contact"})
TEAM_DECL = {
    "identity": TEAM,
    "label": {"singular": "Team", "plural": "Teams"},
    "definition": {"authority": "ada.example.com", "package": "work", "names": {"singular": "team"},
                   "displayTemplate": "{name}",
                   "properties": {"name": {"type": "string"}, "parentTeam": {"type": "reference", "kind": TEAM},
                                  "position": {"type": "decimal"}}},
}
J = lambda rid: f"{JOB}/{rid}"
TM = lambda rid: f"{TEAM}/{rid}"
B = lambda rid: f"{BUG}/{rid}"
S = lambda rid: f"{STORY}/{rid}"
Q = lambda rid: f"{QUEST}/{rid}"
OPEN_ENUM = acts(complete=["done"], wontDo=["dropped"])
OPEN_BUG = acts(complete=["fixed"], wontDo=["wontfix"])
OPEN_TWO = acts(complete=["done"])
CASES["nesting-other-kinds"] = {
    "name": "steps of other kinds, by the guess, a choice and none, under groups that nest",
    "now": NOW, "timeZone": ZONE,
    "grant": BASE_GRANT + [f"write:{JOB}", f"read:{TEAM}", f"write:{BUG}", f"write:{STORY}", f"write:{QUEST}"],
    "declarations": OWN + [JOB_DECL, TEAM_DECL, BUG_DECL, STORY_DECL, QUEST_DECL],
    "records": [
        rec(COLLECTION, "c-job", "2026-11-01T08:00:00Z", kind=JOB, enabled=True, group="team"),
        rec(COLLECTION, "c-bug", "2026-11-01T08:00:00Z", kind=BUG, enabled=True, parent="blockedBy"),
        rec(COLLECTION, "c-story", "2026-11-01T08:00:00Z", kind=STORY, enabled=True, parent="-"),
        rec(COLLECTION, "c-quest", "2026-11-01T08:00:00Z", kind=QUEST, enabled=True, parent="owner"),
        rec(TEAM, "tm1", "2026-10-01T08:00:00Z", name="Platform", title="Platform", position="1"),
        rec(TEAM, "tm2", "2026-10-01T08:00:00Z", name="Payments", title="Payments", position="1", parentTeam=TM("tm1")),
        rec(TEAM, "tm3", "2026-10-01T08:00:00Z", name="Old", title="Old", position="2", parentTeam=TM("tm1")),
        rec(JOB, "j1", "2026-11-01T08:00:00Z", summary="Ship the API", title="Ship the API", status="todo",
            team=TM("tm1"), position="1"),
        rec(JOB, "j2", "2026-11-01T09:00:00Z", summary="Write the docs", title="Write the docs", status="todo",
            team=TM("tm2"), epic=J("j1"), position="1"),
        rec(JOB, "j3", "2026-11-01T10:00:00Z", summary="Proofread", title="Proofread", status="todo",
            team=TM("tm2"), epic=J("j2"), position="1"),
        rec(JOB, "j4", "2026-11-01T11:00:00Z", summary="Rotate the keys", title="Rotate the keys", status="todo",
            team=TM("tm2"), epic=J("j99"), position="5"),
        rec(BUG, "b1", "2026-11-02T08:00:00Z", headline="Crash on save", title="Crash on save", status="open",
            blockedBy=B("b2")),
        rec(BUG, "b2", "2026-11-02T09:00:00Z", headline="Disk full", title="Disk full", status="open", dupOf=B("b1")),
        rec(STORY, "s1", "2026-11-02T08:00:00Z", name="Sign up", title="Sign up", status="todo", parentStory=S("s2")),
        rec(STORY, "s2", "2026-11-02T09:00:00Z", name="Onboarding", title="Onboarding", status="todo"),
        rec(QUEST, "q1", "2026-11-02T08:00:00Z", name="Find the key", title="Find the key", status="todo", partOf=Q("q2")),
        rec(QUEST, "q2", "2026-11-02T09:00:00Z", name="Open the door", title="Open the door", status="todo"),
    ],
    "expect": {
        "collections": [
            OWN_COLLECTION,
            collection(BUG, True, False, False, "headline", None, None, None, None, None),
            collection(STORY, True, False, False, "name", None, None, None, None, None),
            collection(JOB, True, False, False, "summary", None, None, None, "position", {"property": "team", "kind": TEAM}),
            collection(QUEST, True, False, False, "name", None, None, None, None, None),
        ],
        "items": {
            J("j1"): item("open", OPEN_ENUM, TM("tm1"), "noDate"),
            J("j2"): item("open", OPEN_ENUM, TM("tm1"), "noDate"),
            J("j3"): item("open", OPEN_ENUM, TM("tm1"), "noDate"),
            J("j4"): item("open", OPEN_ENUM, TM("tm2"), "noDate"),
            B("b1"): item("open", OPEN_BUG, None, "noDate"),
            B("b2"): item("open", OPEN_BUG, None, "noDate"),
            S("s1"): item("open", OPEN_TWO, None, "noDate"),
            S("s2"): item("open", OPEN_TWO, None, "noDate"),
            Q("q1"): item("open", OPEN_TWO, None, "noDate"),
            Q("q2"): item("open", OPEN_TWO, None, "noDate"),
        },
        "needsYou": {"lateOrUrgent": [], "comingUp": [], "later": [], "noDate": 10, "suggestions": 0, "badge": 0},
        "suggestions": [],
        "groups": [
            {"collection": TASK, "kind": LIST, "rows": []},
            {"collection": JOB, "kind": TEAM, "rows": [{"group": TM("tm1"), "open": 3}, {"group": TM("tm2"), "open": 1}]},
        ],
        "nesting": {
            "readings": [
                {"collection": TASK, "parent": "parent", "groups": "parent"},
                {"collection": BUG, "parent": "blockedBy", "groups": None},
                {"collection": STORY, "parent": None, "groups": None},
                {"collection": JOB, "parent": "epic", "groups": "parentTeam"},
                {"collection": QUEST, "parent": "partOf", "groups": None},
            ],
            "parents": {
                J("j2"): J("j1"), J("j3"): J("j2"), B("b1"): B("b2"), Q("q1"): Q("q2"), TM("tm2"): TM("tm1"), TM("tm3"): TM("tm1"),
            },
            "lists": [
                {"collection": JOB, "group": TM("tm1"), "open": [[J("j1"), 0], [J("j2"), 1], [J("j3"), 2]]},
                {"collection": JOB, "group": TM("tm2"), "open": [[J("j4"), 0]]},
            ],
            "steps": {J("j1"): [0, 1], J("j2"): [0, 1], B("b2"): [0, 1], Q("q2"): [0, 1]},
        },
    },
    "commands": [
        {"do": {"complete": J("j1")}, "writes": [
            patch(J("j1"), 1, status="done"), patch(J("j2"), 1, status="done"), patch(J("j3"), 1, status="done")]},
        {"do": {"wontDo": B("b2")}, "writes": [patch(B("b2"), 1, status="wontfix"), patch(B("b1"), 1, status="wontfix")]},
        {"do": {"complete": Q("q2")}, "writes": [patch(Q("q2"), 1, status="done"), patch(Q("q1"), 1, status="done")]},
        {"do": {"setParent": J("j4"), "to": J("j1")}, "writes": [patch(J("j4"), 1, team=TM("tm1"), epic=J("j1"), position="2")]},
        {"do": {"setParent": S("s1"), "to": S("s2")}, "writes": []},
    ],
}

for name, case in CASES.items():
    (HERE / f"{name}.json").write_text(json.dumps(case, indent=2, ensure_ascii=False) + "\n")
print("\n".join(sorted(CASES)))
