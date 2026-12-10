/** A program in the app library with its data written in: screens in a
 * bar, a list of records, numbers and a chart, and a form. An app with no
 * program draws it, which shows the renderer working before any build. */
export const SAMPLE_PROGRAM = `# name: Reading log
# icon: book-open
# description: A sample of what an app is made of, drawn before any build.
root = Col([head, screens], 4)
$screen = "Books"
$title = ""
$author = ""
$status = "reading"
head = Col([Title("Reading log", "2xl"), Caption("A sample, with its books written in")], 1)
screens = Tabs([Tab("Books", [books], "library"), Tab("Pace", [numbers, pace], "chart-column"), Tab("Add a book", [addForm], "plus")], $screen, "bar")
books = Records([RecordItem("The Dispossessed", "Ursula K. Le Guin", [Icon("book-open")], [Rating(5)]), RecordItem("Piranesi", "Susanna Clarke", [Icon("book-open")], [Rating(4)]), RecordItem("A Psalm for the Wild-Built", "Becky Chambers", [Icon("book-open")], [Badge("Reading", "info")])])
numbers = Grid([Card([Caption("Books"), Title("3", "2xl")], "soft"), Card([Caption("Pages"), Title("819", "2xl")], "soft")], 2, 120, 3)
pace = Card([Title("Pages read", "md"), Chart("bar", [{month: "Aug", pages: 310}, {month: "Sep", pages: 420}, {month: "Oct", pages: 275}, {month: "Nov", pages: 390}], "month", ["pages"])])
addForm = Card([Input($title, "Title", "text", "The book's title"), Input($author, "Author", "text", "Who wrote it"), RadioGroup($status, [{value: "reading", label: "Reading"}, {value: "done", label: "Finished"}, {value: "later", label: "Later"}], "Status", "pills"), Notice("A sample saves nothing", "Build an app from Apps and its forms write your records.")])
`
