// The page builder's worked example over records: flashcards of
// ~/language/word, which reads and writes through the record tools.
// builder.test.ts parses it with OpenUI's own parser.
export const WORD_CARDS = String.raw`# name: Word cards
# icon: languages
# description: Flashcards of the words you are learning.
root = Col([head, deck, addCard])
$show = "learning"
$word = ""
$meaning = ""
$markId = ""
words = Query("list_records", {kind: "~/language/word", where: {known: $show == "all" ? null : false}, orderBy: "createdAt:desc", first: 200}, {rows: [], count: 0})
addWord = Mutation("create_record", {kind: "~/language/word", properties: {name: $word, meaning: $meaning, known: false}})
markKnown = Mutation("update_record", {kind: "~/language/word", id: $markId, properties: {known: true}})
head = Row([Col([Title("Word cards", "xl"), Caption(@Plural(words.count, "word") + ($show == "all" ? " in all" : " to practise"))], 1), Spacer(), SegmentedControl($show, [{value: "learning", label: "Learning"}, {value: "all", label: "All"}])], 3)
deck = words.count == 0 ? Card([Text("No words here yet. Add one below.", "sm", "muted")], "soft") : Grid(@Each(words.rows, "w", Col([Flashcard(w.name, w.meaning), Button("I know this", Action([@Set($markId, w.id), @Run(markKnown), @Run(words)]), "soft", "success", "sm", "check", w.known == true)], 2)), 3, 220, 4)
addCard = Card([Title("Add a word", "md"), Row([Input($word, "Word", "text", "serendipity"), Input($meaning, "Meaning", "text", "a happy accident")], 3, "end", null, true), Button("Add", Action([@Run(addWord), @Run(words), @Reset($word, $meaning)]), "solid", "primary", "md", "plus", $word == "" || $meaning == "")])
`
