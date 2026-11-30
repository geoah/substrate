import Foundation
import SubstrateCore
import Testing

@testable import TasksCore

/// The contract every platform runs (apps/tasks/contract): each case's
/// declarations, grant and records read through the model, held to its
/// `expect`, and each command to its `writes` and `choices`.
@Suite("The Tasks contract", .timeLimit(.minutes(10)))
struct ContractTests {
    static let folder = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../contract")

    static var cases: [String] {
        ((try? FileManager.default.contentsOfDirectory(atPath: folder.path)) ?? []).filter { $0.hasSuffix(".json") }.sorted()
    }

    struct Case {
        var input: JSONValue
        var model: TasksModel
        var now: Date

        init(_ name: String) throws {
            let data = try Data(contentsOf: ContractTests.folder.appendingPathComponent(name))
            input = try JSONDecoder().decode(JSONValue.self, from: data)
            var calendar = Calendar(identifier: .gregorian)
            calendar.timeZone = try #require(input["timeZone"]?.text.flatMap(TimeZone.init(identifier:)))
            now = try #require(input["now"]?.text.flatMap(Timestamp.parse))
            let declarations = (input["declarations"]?.array ?? []).compactMap { entry -> TaskKindDeclaration? in
                guard let identity = entry["identity"]?.text else { return nil }
                return TaskKindDeclaration(
                    identity: identity, singular: entry["label"]?["singular"]?.text, plural: entry["label"]?["plural"]?.text,
                    definition: entry["definition"]?.object ?? [:])
            }
            let records = try JSONDecoder().decode([Record].self, from: JSONEncoder().encode(input["records"] ?? .array([])))
            let grant = Grants((input["grant"]?.array ?? []).compactMap(\.text))
            model = TasksModel(declarations: declarations, records: records, grant: grant, calendar: calendar)
        }

        var today: CivilDay { CivilDay(now, in: model.calendar) }
    }

    @Test func everyCaseIsHere() {
        #expect(Self.cases.count >= 4)
    }

    @Test(arguments: cases) func collections(_ name: String) throws {
        let c = try Case(name)
        let actual = c.model.collections.map { collection -> JSONValue in
            .object([
                "kind": .string(collection.kind), "enabled": .bool(collection.enabled), "viewOnly": .bool(collection.viewOnly),
                "creatable": .bool(collection.creatable), "title": text(collection.title), "due": text(collection.due),
                "dueDay": text(collection.dueDay), "priority": text(collection.priority), "order": text(collection.order),
                "group": collection.group.map { .object(["property": .string($0.property), "kind": .string($0.kind)]) } ?? .null,
            ])
        }
        #expect(JSONValue.array(actual) == c.input["expect"]?["collections"], "\(name)")
    }

    @Test(arguments: cases) func items(_ name: String) throws {
        let c = try Case(name)
        let expected = try #require(c.input["expect"]?["items"]?.object)
        #expect(Set(expected.keys) == Set(c.model.tasks.keys), "\(name)")
        for (path, want) in expected {
            let task = try #require(c.model.tasks[path], "\(name): \(path)")
            var actual: [String: JSONValue] = ["standing": .string(task.standing.rawValue)]
            for decision in TaskDecision.allCases { actual[decision.rawValue] = .array(task.actions[decision].map(JSONValue.string)) }
            actual["group"] =
                switch task.group {
                case nil: .null
                case .none?: "none"
                case .missing?: "missing"
                case let .record(path)?: .string(path)
                }
            actual["band"] = text(TasksModel.band(of: task, now: c.now, today: c.today, calendar: c.model.calendar)?.rawValue)
            #expect(JSONValue.object(JSONObject(actual)) == want, "\(name): \(path)")
        }
    }

    @Test(arguments: cases) func needsYouAndSuggestions(_ name: String) throws {
        let c = try Case(name)
        let banded = c.model.banded(filter: nil, now: c.now, today: c.today)
        let paths = { (band: TaskBand) in JSONValue.array(banded.filter { $0.band == band }.map { .string($0.task.id) }) }
        let actual: JSONValue = .object([
            "lateOrUrgent": paths(.lateOrUrgent), "comingUp": paths(.comingUp), "later": paths(.later),
            "noDate": number(banded.filter { $0.band == .noDate }.count), "suggestions": number(c.model.suggestions.count),
            "badge": number(c.model.lateOrUrgentCount(now: c.now, today: c.today)),
        ])
        #expect(actual == c.input["expect"]?["needsYou"], "\(name)")
        #expect(JSONValue.array(c.model.suggestions.map { .string($0.id) }) == c.input["expect"]?["suggestions"], "\(name)")
    }

    @Test(arguments: cases) func groupsAndPins(_ name: String) throws {
        let c = try Case(name)
        let actual = c.model.enabled.filter { $0.group != nil }.map { collection -> JSONValue in
            let rows = c.model.groupRows(of: collection).map { row -> JSONValue in
                let group: JSONValue =
                    switch row.group {
                    case let .record(path): .string(path)
                    case .none: "none"
                    case .missing: "missing"
                    }
                return .object(["group": group, "open": number(row.open)])
            }
            return .object(["collection": .string(collection.kind), "kind": .string(collection.group?.kind ?? ""), "rows": .array(rows)])
        }
        #expect(JSONValue.array(actual) == c.input["expect"]?["groups"], "\(name)")
        if let pins = c.input["expect"]?["pins"] {
            #expect(JSONValue.array(c.model.pins.map(JSONValue.string)) == pins, "\(name)")
        }
    }

    /// Steps and lists inside lists, where a case says it: each
    /// collection's parent reading and its group kind's, what each record
    /// is drawn under, each group row's open items as its list draws them,
    /// and how far each task's steps are.
    @Test(arguments: cases) func nesting(_ name: String) throws {
        let c = try Case(name)
        guard let want = c.input["expect"]?["nesting"] else { return }
        let model = c.model
        let readings = model.collections.map { collection -> JSONValue in
            .object([
                "collection": .string(collection.kind), "parent": text(collection.parent),
                "groups": text(collection.group.flatMap { model.declarations[$0.kind]?.selfReference }),
            ])
        }
        #expect(JSONValue.array(readings) == want["readings"], "\(name)")
        #expect(JSONValue.object(JSONObject(model.parents.mapValues(JSONValue.string))) == want["parents"], "\(name)")
        var lists: [JSONValue] = []
        for collection in model.enabled where collection.group != nil {
            for row in model.groupRows(of: collection) {
                let (group, selection): (JSONValue, ListSelection) =
                    switch row.group {
                    case let .record(path): (.string(path), .group(path))
                    case .none: ("none", .ungrouped(collection.kind))
                    case .missing: ("missing", .missing(collection.kind))
                    }
                let open = model.tasks(in: selection).filter { $0.kind == collection.kind && $0.isOpen }
                let drawn = model.taskTree(open, order: .manual).map { JSONValue.array([.string($0.item.id), number($0.depth)]) }
                lists.append(.object(["collection": .string(collection.kind), "group": group, "open": .array(drawn)]))
            }
        }
        #expect(JSONValue.array(lists) == want["lists"], "\(name)")
        var steps: [String: JSONValue] = [:]
        for path in model.tasks.keys {
            if let count = model.steps(of: path) { steps[path] = .array([number(count.closed), number(count.of)]) }
        }
        #expect(JSONValue.object(JSONObject(steps)) == want["steps"], "\(name)")
    }

    @Test(arguments: cases) func commands(_ name: String) throws {
        let c = try Case(name)
        for command in c.input["commands"]?.array ?? [] {
            let doing = try #require(command["do"]?.objectValue)
            var writes: [JSONValue] = []
            var choices: JSONValue?
            if let decision = TaskDecision.allCases.first(where: { doing[$0.rawValue] != nil }) {
                let path = try #require(doing[decision.rawValue]?.text)
                switch c.model.outcome(of: decision, on: path, to: doing["to"]?.text, edits: doing["edits"]?.objectValue ?? JSONObject()) {
                case let .write(task, properties):
                    // Closing a task closes its open steps in the same pass.
                    let value = properties[c.model.collection(task.kind)?.status.property ?? ""]?.text ?? ""
                    let steps = c.model.closing(decision, of: task.id, to: value)
                    writes = ([(task, properties)] + steps).map { step, properties in
                        json(TreeWrite(op: .patch, kind: step.kind, id: step.recordID, version: step.version, properties: properties))
                    }
                case let .choose(values):
                    choices = .array(values.map(JSONValue.string))
                case .none:
                    break
                }
            } else {
                writes = try tree(doing, in: c.model).map(json)
            }
            #expect(JSONValue.array(writes) == command["writes"], "\(name): \(doing)")
            #expect(choices == command["choices"], "\(name): \(doing)")
        }
    }

    /// The writes a command that moves a record among the tree makes,
    /// through what the app writes it with: a new step through the editor
    /// as the app seeds it, under the id the case names.
    private func tree(_ doing: JSONObject, in model: TasksModel) throws -> [TreeWrite] {
        let target = { (key: String) in doing[key].flatMap { $0 == .null ? nil : $0.text } }
        if let parent = doing["addStep"]?.text {
            let under = try #require(model.tasks[parent])
            let collection = try #require(model.collection(under.kind))
            let (lists, last) = TasksApp.groups(of: collection, in: model)
            let group: String? = if case let .record(path)? = under.group { path } else { nil }
            let editor = TaskEditor(
                original: nil, collection: collection, seedList: group, seedParent: parent, lists: lists, lastPositions: last,
                parents: TasksApp.parents(of: collection, in: model, for: nil))
            var state = editor.initialState
            state.draft.name = try #require(doing["name"]?.text)
            guard case let .saved(write, _) = editor.save(state, writes: TaskWrites(mint: { UUID() })), let entry = write.entries.first else {
                return []
            }
            return [TreeWrite(op: .create, kind: entry.kind, id: try #require(doing["id"]?.text), properties: entry.properties ?? [:])]
        }
        if let path = doing["move"]?.text { return model.moving(path, to: target("to")) }
        if let path = doing["setParent"]?.text { return model.stepping(path, under: target("to")) }
        if let name = doing["createList"]?.text {
            let list = model.newList(named: name, id: try #require(doing["id"]?.text), inside: target("inside"))
            return [TreeWrite(op: .create, kind: list.kind, id: list.recordID, properties: TasksCodec.create(list))]
        }
        if let path = doing["moveList"]?.text { return model.movingList(path, under: target("under")) }
        if let path = doing["deleteList"]?.text { return model.deletingList(path) }
        Issue.record("an unknown command: \(doing)")
        return []
    }

    private func json(_ write: TreeWrite) -> JSONValue {
        switch write.op {
        case .create: .object(["op": "create", "path": .string(write.path), "properties": .object(write.properties)])
        case .patch:
            .object([
                "op": "patch", "path": .string(write.path), "ifVersion": number(write.version ?? 0), "properties": .object(write.properties),
            ])
        case .delete: .object(["op": "delete", "path": .string(write.path), "ifVersion": number(write.version ?? 0)])
        }
    }

    private func text(_ value: String?) -> JSONValue { value.map(JSONValue.string) ?? .null }
    private func number(_ value: Int) -> JSONValue { .number(JSONNumber(Decimal(value))) }
}
