package pages

// The page Project shows the plan row by row. It
// is read from two tables of the project documents, which have the same numbers:
// the order says what each row is to deliver, and where each piece stands says
// what is on main, under way and next. Nothing is said that they do not say.

import (
	"regexp"
	"slices"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	alignment "github.com/davecarr1024/denden/internal/upkeep"
)

// orderPath is the document that has the order.
const orderPath = "docs/roadmap.md"

// planRunes is how much of a cell stands beside the title of a row.
const planRunes = 36

var planNumber = regexp.MustCompile(`^([0-9]+)\.\s+(.+)$`)

// planBoard is what Project and the world say of the plan.
type planBoard struct {
	// Problems say which of the two tables cannot be shown, and why.
	Problems []string
	Rows     []planRow
	// Stands says that the second table was read, so that each row can say
	// where it stands. Total counts the rows of the order, Under those of them
	// that have something under way, and Unlisted those that the second table
	// does not have. Added counts the rows that only the second table has.
	// Without the order, Total counts those.
	Stands                        bool
	Total, Under, Unlisted, Added int
	Sources                       []planSource
}

// planSource is the edition of a document that a table was read from.
type planSource struct {
	Path, Revision string
	ReadAt         *timestamppb.Timestamp
}

// planRow is one row of the order.
type planRow struct {
	Number, Title string
	Deliver       planText
	Lines         []planLine
	// Where says in words where the row stands.
	Where string
	// Now are the requests at work for the row, and quoted is what a choice may
	// have quoted of it.
	Now    []planRequest
	quoted []planQuote
	// Pieces are those of the section of the roadmap that the title links to,
	// and Shown is what is known of each.
	section string
	Pieces  []alignment.Written
	Shown   []planPiece
	// ordered says that the order has the row, and Unbroken that its pieces were
	// looked for and that it has none.
	ordered, Unbroken bool
}

// planLine is one line of where the pieces stand.
type planLine struct {
	Title             string
	Main, Under, Next planText
}

// planText is a cell. A long one begins with First, and opens for Rest.
type planText struct{ First, Rest string }

// planEntry is a row of one of the tables, with a cell for each column that is
// read of it. The text has every cell, as the document does.
type planEntry struct {
	number, title, text string
	// link is the name of the section that the title links to, if any.
	link  string
	cells []string
}

// planFrom reads the two tables. The rows are matched by number, which only one
// edition of the two documents keeps true.
func planFrom(roadmap, standing projectDocument) planBoard {
	board := planBoard{}
	order := planTable(&board, roadmap, orderPath, "The Order", "What to deliver on Den")
	stands := planTable(&board, standing, outsidePath, "Where Each Piece Stands", "On main", "Under way", "Next")
	for _, e := range order {
		board.Rows = append(board.Rows, planRow{Number: e.number, Title: e.title, Deliver: planTextOf(e.cells[0]),
			quoted: []planQuote{{orderPath, e.text}}, section: e.link, ordered: true})
	}
	for _, e := range stands {
		at := slices.IndexFunc(board.Rows, func(r planRow) bool { return r.Number == e.number })
		if at < 0 {
			at = len(board.Rows)
			board.Rows = append(board.Rows, planRow{Number: e.number, Title: e.title})
		}
		board.Rows[at].quoted = append(board.Rows[at].quoted, planQuote{outsidePath, e.text})
		board.Rows[at].Lines = append(board.Rows[at].Lines,
			planLine{Title: e.title, Main: planTextOf(e.cells[0]), Under: planTextOf(e.cells[1]), Next: planTextOf(e.cells[2])})
	}
	if len(stands) == 0 {
		return board
	}
	board.Stands = true
	board.Total = len(order)
	if board.Total == 0 {
		board.Total = len(board.Rows)
	}
	board.Added = len(board.Rows) - board.Total
	for i := range board.Rows {
		row := &board.Rows[i]
		under := slices.IndexFunc(row.Lines, func(l planLine) bool { return l.Under.First != "" })
		next := slices.IndexFunc(row.Lines, func(l planLine) bool { return l.Next.First != "" })
		switch {
		case len(row.Lines) == 0:
			row.Where = "Not listed in where each piece stands"
			board.Unlisted++
		case under >= 0:
			row.Where = planBeside("Under way", row.Lines[under].Under)
			if i < board.Total {
				board.Under++
			}
		case next >= 0:
			row.Where = planBeside("Next", row.Lines[next].Next)
		default:
			row.Where = "No work named under way or next"
		}
	}
	return board
}

// planBeside says in the first words of a cell what a row has. An article goes on
// in a small letter. Any other first word may be a name, and stays as it is.
func planBeside(what string, cell planText) string {
	said := cutWords(cell.First, planRunes)
	for _, article := range []string{"A ", "An ", "The "} {
		if rest, found := strings.CutPrefix(said, article); found {
			said = strings.ToLower(article) + rest
			break
		}
	}
	return what + ": " + said
}

// planTable reads the table of one section, whose first column has the number and
// the title of a row, and whose next columns have the given heads. What keeps it
// from being shown is noted on the board.
func planTable(board *planBoard, read projectDocument, path, section string, heads ...string) []planEntry {
	// What keeps both documents from being read is said once.
	problem := func(said string) []planEntry {
		if !slices.Contains(board.Problems, said) {
			board.Problems = append(board.Problems, said)
		}
		return nil
	}
	if read.Problem != "" {
		return problem(read.Problem)
	}
	lines, found := sectionOf(strings.Split(read.Text, "\n"), section, false)
	if !found {
		return problem(path + " has no section “" + section + "”.")
	}
	entries, ok := planEntries(lines, heads)
	if !ok {
		return problem("The section “" + section + "” of " + path + " does not hold the table that the plan is read from.")
	}
	board.Sources = append(board.Sources, planSource{Path: path, Revision: read.Revision, ReadAt: read.RecordedAt})
	return entries
}

// planEntries reads the first table of a section. It reports false if there is
// none, or if it is not of the expected form, so that no cell is shown under a
// name that is not its own.
func planEntries(lines, heads []string) ([]planEntry, bool) {
	var table [][]string
	fenced := false
	for i, line := range lines {
		if fences(line) {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(strings.TrimSpace(line), "|") {
			table, _ = tableAt(lines, i)
			break
		}
	}
	if len(table) < 2 || len(table[0]) <= len(heads) {
		return nil, false
	}
	for i, head := range heads {
		if strings.ReplaceAll(plain(table[0][i+1]), "`", "") != head {
			return nil, false
		}
	}
	var entries []planEntry
	for _, row := range table[1:] {
		named := planNumber.FindStringSubmatch(plain(row[0]))
		// A cell too many comes of a line that would split one in two.
		if named == nil || len(row) > len(table[0]) {
			return nil, false
		}
		e := planEntry{number: named[1], title: named[2], cells: make([]string, len(heads)),
			text: spaced("| " + strings.Join(row, " | ") + " |")}
		copy(e.cells, row[1:])
		if link := pieceLink.FindStringSubmatch(row[0]); link != nil {
			e.link = link[1]
		}
		entries = append(entries, e)
	}
	return entries, true
}

// planTextOf divides a long cell after its first sentence.
func planTextOf(cell string) planText {
	said := strings.ReplaceAll(plain(cell), "`", "")
	sentences := sentencesOf(".md", said)
	if len([]rune(said)) <= summaryRunes || len(sentences) < 2 {
		return planText{First: said}
	}
	return planText{First: sentences[0], Rest: strings.Join(sentences[1:], " ")}
}
