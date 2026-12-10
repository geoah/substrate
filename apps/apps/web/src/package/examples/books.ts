// The app builder's worked example and the scripted model's first program:
// a whole books app over ~/library/book, using the record tools and the
// components an app is made of (a bar of screens, a wall of covers that is
// also a list, one segmented control to filter by, pills between two views
// of a screen, islands for the head's icons and the floating main action,
// a sheet for one book, a form, stars, facts). A builder copies the look
// of this, so it is the look wanted: the pictures first and large, one
// line of controls above them, and the rest behind icons in the head. It
// copies its habits too: a write is the Mutation alone (the renderer
// reads the queries again and says a refusal itself), Delete asks first,
// a list that shows only its first rows ends in a button for more, and
// several values of one property are a list in a Tags field.
// builder.test.ts parses it with the library's own parser.
export const BOOKS_PROGRAM = String.raw`# name: Books
# icon: book-open
# description: The books you want to read, are reading and have read.
root = Col([head, screens, bookSheet, formSheet, add], 4)
$screen = "Library"
$shelf = "Reading now"
$status = "all"
$search = ""
$layout = "grid"
$sort = "title"
$open = false
$id = ""
$stars = 0
$sure = ""
$shown = 200
$showForm = false
$formId = ""
$name = ""
$author = ""
$cover = ""
$newStatus = "want"
$finished = ""
$notes = ""
$tags = []
books = Query("list_records", {kind: "~/library/book", where: {status: $status == "all" ? null : $status}, search: $search, orderBy: $sort, first: $shown}, {rows: [], count: 0})
allBooks = Query("list_records", {kind: "~/library/book", first: 5000}, {rows: [], count: 0})
book = Query("get_record", {kind: "~/library/book", id: $id}, null)
createBook = Mutation("create_record", {kind: "~/library/book", properties: {name: $name, author: $author == "" ? null : $author, cover: $cover == "" ? null : $cover, status: $newStatus, finishedDate: $finished == "" ? ($newStatus == "read" ? @Today() : null) : $finished, notes: $notes == "" ? null : $notes, tags: $tags}})
updateBook = Mutation("update_record", {kind: "~/library/book", id: $formId, properties: {name: $name, author: $author == "" ? null : $author, cover: $cover == "" ? null : $cover, status: $newStatus, finishedDate: $finished == "" ? null : $finished, notes: $notes == "" ? null : $notes, tags: $tags}})
rateBook = Mutation("update_record", {kind: "~/library/book", id: $id, properties: {rating: $stars == 0 ? null : $stars}})
deleteBook = Mutation("delete_record", {kind: "~/library/book", id: $id})
labels = {want: "Want to read", reading: "Reading", read: "Read"}
wantCount = @Count(@Filter(allBooks.rows, "status", "==", "want"))
readingRows = @Filter(allBooks.rows, "status", "==", "reading")
readRows = @Filter(allBooks.rows, "status", "==", "read")
head = Row([Col([Title("Books", "3xl"), Caption(@Plural(allBooks.count, "book"))], 1), Spacer(), $screen == "Library" ? tools : null], 2)
tools = Island([Popover([Icon("arrow-up-down", "md", "muted")], [RadioGroup($sort, [{value: "title", label: "Title"}, {value: "author", label: "Author"}, {value: "createdAt:desc", label: "Newest first"}], "Sort by", "list")]), IconButton($layout == "grid" ? "list" : "layout-grid", @Set($layout, $layout == "grid" ? "list" : "grid"), $layout == "grid" ? "Show as a list" : "Show as covers", "ghost")])
addBook = Action([@Reset($name, $author, $cover, $finished, $notes, $tags), @Set($newStatus, "want"), @Set($formId, ""), @Set($showForm, true)])
add = Island([IconButton("plus", addBook, "Add a book", "solid")], "bottom-end")
screens = Tabs([Tab("Library", [filters, list], "library"), Tab("Reading", [shelves], "book-open", @Count(readingRows) == 0 ? null : @Count(readingRows)), Tab("Numbers", [numbers, byStatus], "chart-pie")], $screen, "bar")
filters = Col([Input($search, null, "text", "Title or author"), SegmentedControl($status, [{value: "all", label: "All"}, {value: "want", label: "Want"}, {value: "reading", label: "Reading"}, {value: "read", label: "Read"}], true)], 3)
shelves = Tabs([Tab("Reading now", [readingNow]), Tab("Finished", [finishedList])], $shelf, "pill")
list = allBooks.count == 0 ? Empty("No books yet", "Add the first book you want to read.", "book-open", [Button("Add a book", addBook, "solid", "primary", "md", "plus")]) : books.count == 0 ? Empty("No books match", "Try another status or search.", "search") : Col([Records(@Each(books.rows, "b", RecordItem(b.name, b.author, [Image(b.cover, b.name, 0.66, "md")], b.rating != null ? [Rating(b.rating)] : b.status == "reading" ? [Badge("Reading", "info", "book-open")] : null, Action([@Set($id, b.id), @Set($stars, b.rating == null ? 0 : b.rating), @Set($open, true)]))), $layout), books.count > $shown ? Button("Show more", @Set($shown, $shown + 200), "soft") : null], 3)
readingNow = @Count(readingRows) == 0 ? Empty("Nothing open", "Mark a book as Reading and it shows here.", "book-open") : Records(@Each(readingRows, "b", RecordItem(b.name, b.author, [Image(b.cover, b.name, 0.66, "sm")], null, Action([@Set($id, b.id), @Set($stars, b.rating == null ? 0 : b.rating), @Set($open, true)]))))
finishedList = Records(@Each(readRows, "b", RecordItem(b.name, b.author, [Image(b.cover, b.name, 0.66, "sm")], b.finishedDate == null ? null : @FormatDate(b.finishedDate, "short"), Action([@Set($id, b.id), @Set($stars, b.rating == null ? 0 : b.rating), @Set($open, true)]))))
numbers = Grid([Card([Caption("Want to read"), Title("" + wantCount, "2xl")], "soft"), Card([Caption("Reading"), Title("" + @Count(readingRows), "2xl")], "soft"), Card([Caption("Read"), Title("" + @Count(readRows), "2xl")], "soft")], 3, 120, 3)
byStatus = Card([Title("By status", "md"), Chart("donut", @Each(@GroupBy(allBooks.rows, "status"), "g", {status: labels[g.key], books: g.value}), "status", ["books"])])
bookSheet = Dialog(book == null ? "Book" : book.name, $open, book == null ? [Caption("Reading the book…")] : [bookTop, bookFacts, bookNotes, bookButtons])
bookTop = Row([Box([Image(book.cover, book.name, 0.66, "md")], "col", 0, 0, null, null, false, 96), Col([Text(book.author == null ? "No author" : book.author, "md", "muted"), Badge(labels[book.status], book.status == "read" ? "success" : book.status == "reading" ? "info" : "neutral"), Rating($stars, 5, @Run(rateBook))], 2)], 4, "start")
bookFacts = Facts([{label: "Finished", value: book.finishedDate == null ? null : @FormatDate(book.finishedDate)}, {label: "Tags", value: book.tags}, {label: "Added", value: @FormatDate(book.createdAt)}])
bookNotes = book.notes == null ? null : Markdown(book.notes)
bookButtons = $sure == book.id ? Row([Text("Delete this book?", "md", null, "medium"), Spacer(), Button("Keep", @Set($sure, ""), "ghost"), Button("Delete", Action([@Run(deleteBook), @Set($open, false)]), "solid", "danger")], 2, "center") : Row([Button("Edit", Action([@Set($formId, book.id), @Set($name, book.name), @Set($author, book.author == null ? "" : book.author), @Set($cover, book.cover == null ? "" : book.cover), @Set($newStatus, book.status), @Set($finished, book.finishedDate == null ? "" : book.finishedDate), @Set($notes, book.notes == null ? "" : book.notes), @Set($tags, book.tags == null ? [] : book.tags), @Set($open, false), @Set($showForm, true)]), "outline", "primary", "md", "pencil"), Spacer(), Button("Delete", @Set($sure, book.id), "ghost", "danger", "md", "trash-2")], 3)
formSheet = Dialog($formId == "" ? "Add a book" : "Edit the book", $showForm, [Form([Input($name, "Title", "text", "The book's title", {required: true}), Input($author, "Author", "text", "Who wrote it"), Tags($tags, "Tags", allBooks.rows.tags), Input($cover, "Cover", "text", "The address of a picture, https://…"), RadioGroup($newStatus, [{value: "want", label: "Want to read"}, {value: "reading", label: "Reading"}, {value: "read", label: "Read"}], "Status", "pills"), DatePicker($finished, "Finished"), TextArea($notes, "Notes", "What you thought of it"), formButtons])])
formButtons = Row([Spacer(), Button("Cancel", @Set($showForm, false), "ghost"), $formId == "" ? Button("Add the book", Action([@Run(createBook), @Set($showForm, false)]), "solid", "primary") : Button("Save", Action([@Run(updateBook), @Set($showForm, false)]), "solid", "primary")], 2)
`
