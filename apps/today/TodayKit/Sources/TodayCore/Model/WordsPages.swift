import Foundation

// The words the pages add: a real date with its clock time, a project's
// two letters, and a description as Markdown the kit's text draws.

extension Words {
    // MARK: Real dates

    /// A day as a real date: "Thu 19 Nov", with its year where that is not
    /// this one, "Thu 19 Nov 2025". Never a day named from today.
    static func date(_ date: Date, now: Date, _ calendar: Calendar) -> String {
        let short = shortDate(date, calendar)
        let (year, this) = (calendar.component(.year, from: date), calendar.component(.year, from: now))
        return year == this ? short : "\(short) \(year)"
    }

    /// A moment, as every line of the app says one: a real date and its
    /// clock time, "Tue 1 Dec 18:55", and for a moment of today "today
    /// 18:55". Never a weekday alone with a time, never a day named from
    /// today but today itself, and never today's date beside a time.
    static func stamp(_ date: Date, now: Date, _ calendar: Calendar) -> String {
        let time = clock(date, calendar)
        return calendar.isDate(date, inSameDayAs: now) ? "today \(time)" : "\(self.date(date, now: now, calendar)) \(time)"
    }

    // MARK: A project's letters

    /// The two letters a project is drawn by, which no project before it
    /// took: the first letters of its first two words (`initials`), else
    /// the first two of its first word, else its first letter with the
    /// first letter of a later word, then with any later letter of the
    /// name, then with a digit. So two projects never show the same two
    /// letters, however alike their names.
    static func letters(_ name: String, taken: Set<String>) -> String {
        let first = initials(name, last: false)
        if !taken.contains(first) { return first }
        let second = firstTwo(name)
        if !taken.contains(second) { return second }
        let parts = words(name)
        guard let lead = parts.first?.first.map({ String($0).uppercased() }) else { return first }
        var candidates: [String] = parts.dropFirst().compactMap { $0.first.map { lead + String($0).uppercased() } }
        let rest = parts.joined(separator: "").dropFirst().filter { $0.isLetter || $0.isNumber }
        candidates += rest.map { lead + String($0).uppercased() }
        candidates += (2 ... 9).map { lead + String($0) }
        candidates += "ABCDEFGHIJKLMNOPQRSTUVWXYZ".map { lead + String($0) }
        return candidates.first { !taken.contains($0) } ?? first
    }

    // MARK: A description, as Markdown

    /// How long a project's description may be and still stand whole on
    /// its page: longer, or of more lines than `descriptionWholeLines`, it
    /// is its opening words until all of it is asked for.
    static let descriptionWholeLimit = 280
    static let descriptionWholeLines = 4
    /// How much of a long description its opening holds: more than four
    /// lines of the widest page, which a view then cuts to four.
    static let descriptionOpeningLimit = 480

    /// A description as the kit's text draws it. That text reads inline
    /// Markdown, a paragraph at a time, so what Markdown says with a block
    /// is said here with what a paragraph can hold: a heading is a line in
    /// bold, an item of a list starts with a bullet, a box to tick is
    /// drawn as one, a rule and a fence of code are left out, and the
    /// lines of one paragraph are one line. No mark is left as written.
    /// - Parameter title: what the page already says over it: a first
    ///   heading that only says the same is left out.
    static func blocks(_ text: String, under title: String? = nil) -> String {
        var out: [String] = []
        var paragraph: [String] = []
        var fenced = false
        var first = true
        func flush() {
            if !paragraph.isEmpty { out.append(paragraph.joined(separator: " ")) }
            paragraph = []
        }
        for raw in prose(text).split(separator: "\n", omittingEmptySubsequences: false) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if line.hasPrefix("```") || line.hasPrefix("~~~") {
                flush()
                fenced.toggle()
                continue
            }
            if fenced {
                // Code keeps its lines, each as code where it holds no mark of its own.
                out.append(line.contains("`") || line.isEmpty ? line : "`\(line)`")
                continue
            }
            if line.isEmpty {
                flush()
                if out.last != "" { out.append("") }
                continue
            }
            // A heading's marks with no words after them say nothing.
            if line.allSatisfy({ $0 == "#" }) {
                flush()
                continue
            }
            if let words = headingWords(line) {
                flush()
                defer { first = false }
                if first, let title, same(words, title) { continue }
                if out.last.map({ !$0.isEmpty }) ?? false { out.append("") }
                out += ["**\(words)**", ""]
                continue
            }
            first = false
            if isRule(line) {
                flush()
                continue
            }
            if let entry = listItem(line) {
                flush()
                out.append(entry)
                continue
            }
            // A line that follows an item of a list goes on with it; any other goes on with its paragraph.
            if paragraph.isEmpty, let last = out.last, last.hasPrefix("\u{2022} ") || numbered(last) {
                out[out.count - 1] = last + " " + line
            } else {
                paragraph.append(line)
            }
        }
        flush()
        while out.last == "" { out.removeLast() }
        while out.first == "" { out.removeFirst() }
        return out.joined(separator: "\n")
    }

    /// The words of a heading line ("## Status"), without its marks.
    private static func headingWords(_ line: String) -> String? {
        let marks = line.prefix { $0 == "#" }
        guard (1 ... 6).contains(marks.count), line.dropFirst(marks.count).first == " " else { return nil }
        var words = line.dropFirst(marks.count).trimmingCharacters(in: .whitespaces)
        while words.hasSuffix("#") { words = String(words.dropLast()).trimmingCharacters(in: .whitespaces) }
        // Bold already: its own marks would close the ones put around it.
        words = words.replacingOccurrences(of: "**", with: "").replacingOccurrences(of: "__", with: "")
        return words.isEmpty ? nil : words
    }

    /// A line of three or more of one mark, alone: a rule between parts.
    private static func isRule(_ line: String) -> Bool {
        let marks = line.filter { $0 != " " }
        guard marks.count >= 3, let mark = marks.first, "-*_=".contains(mark) else { return false }
        return marks.allSatisfy { $0 == mark }
    }

    /// An item of a list as a line: its bullet in place of its mark, a box
    /// where it is one to tick. A numbered item keeps its number.
    private static func listItem(_ line: String) -> String? {
        if numbered(line) { return line }
        guard let mark = line.first, "-*+".contains(mark), line.dropFirst().first == " " else { return nil }
        let words = line.dropFirst(2).trimmingCharacters(in: .whitespaces)
        for (box, drawn) in [("[ ]", "\u{2610}"), ("[x]", "\u{2611}"), ("[X]", "\u{2611}")] where words.hasPrefix(box) {
            return drawn + " " + words.dropFirst(box.count).trimmingCharacters(in: .whitespaces)
        }
        return "\u{2022} " + words
    }

    /// Whether a line starts as a numbered item does: "1. ", "12) ".
    private static func numbered(_ line: String) -> Bool {
        let digits = line.prefix { $0.isNumber }
        guard (1 ... 3).contains(digits.count) else { return false }
        let rest = line.dropFirst(digits.count)
        return (rest.first == "." || rest.first == ")") && rest.dropFirst().first == " "
    }

    private static func same(_ a: String, _ b: String) -> Bool {
        func flat(_ text: String) -> String { text.lowercased().filter { $0.isLetter || $0.isNumber } }
        return flat(a) == flat(b)
    }

    /// How many words a text holds, as a person counts them.
    static func wordCount(_ text: String) -> Int {
        plain(text).split(whereSeparator: { $0.isWhitespace }).filter { $0.contains { $0.isLetter || $0.isNumber } }.count
    }
}
