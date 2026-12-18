// The dashboard builder's worked example: a reading dashboard over
// ~/library/book, every number read through list_records and reduced in
// the program. builder.test.ts parses it with OpenUI's own parser.
export const READING_DASHBOARD = String.raw`# name: Reading
# icon: chart-column
# description: What you have read: how many, when, and how you rated it.
root = Dashboard([filters, lead, trends, detail])
$range = "12m"
$search = ""
$filterAuthor = ""
span = @DateRange($range)
read = Query("list_records", {kind: "~/library/book", where: {status: "read", author: $filterAuthor}, date: "finishedDate", range: $range, orderBy: "finishedDate:desc", first: 5000}, {rows: [], count: 0})
before = Query("list_records", {kind: "~/library/book", where: {status: "read", author: $filterAuthor}, date: "finishedDate", range: $range, period: "previous", first: 5000}, {rows: [], count: 0})
all = Query("list_records", {kind: "~/library/book", first: 5000}, {rows: [], count: 0})
authors = @Each(@Unique(@Filter(all.rows, "author", "!=", "").author), "a", {value: a, label: a})
rated = @Filter(read.rows, "rating", ">", 0)
ratedBefore = @Filter(before.rows, "rating", ">", 0)
byMonth = @Bucket(read.rows, "finishedDate", "month")
byStatus = @GroupBy(all.rows, "status")
statusLabels = {want: "Want to read", reading: "Reading", read: "Read"}
filters = FilterBar([SearchFilter($search, "Search finished books"), SelectFilter($filterAuthor, [{value: "", label: "All authors"}, authors], "Author"), DateRangeFilter($range, [{value: "qtd", label: "This quarter"}, {value: "30d", label: "Last 30 days"}, {value: "90d", label: "Last 90 days"}, {value: "12m", label: "Last 12 months"}, {value: "ytd", label: "This year"}], "Finished"), CompareToggle("Previous period", true)])
lead = Section("", [Kpis([Kpi("Books finished", @Count(read.rows), "number", @Count(before.rows)), Kpi("Average rating", @Count(rated) == 0 ? null : @Round(@Avg(rated.rating), 1), {type: "number", decimals: 1, suffix: " / 5"}, @Count(ratedBefore) == 0 ? null : @Round(@Avg(ratedBefore.rating), 1)), Kpi("On the shelf", all.count, "number", null, null, "Every book you track")])])
trends = Section("Reading", [Row([Card("Finished by month", [TimeSeries(@Each(byMonth, "m", @FormatDate(m.key + "-01", "month")), [Series("Books", byMonth.value)], "area", "number")], "two-thirds", "Books finished"), Card("Where your books stand", [Donut(@Each(byStatus, "s", statusLabels[s.key]), byStatus.value, "number", "Books")], "third", "All books")])])
detail = Section("Finished from " + span.start + " to " + span.end, [Row([Card("Books", [Table([Column("Title", read.rows.title, "primary"), Column("Author", read.rows.author, "text"), Column("Finished", read.rows.finishedDate, "date"), Column("Rating", read.rows.rating, "number")], 10, false, $search)], "full")])])
`
