package check

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	linkRe    = regexp.MustCompile(`\[[^\]\n]*\]\(([^)\n]+)\)`)
	backticks = regexp.MustCompile("`+")
	// notAFile matches an address with a scheme, and a path that starts
	// with a variable that a runtime or a template fills in. One letter is a
	// Windows drive and no scheme, and notes.md:10 is a line in a file.
	notAFile = regexp.MustCompile(`://|^([A-Za-z][A-Za-z0-9+-]+:|\{[^}]*\}|\$)`)
	// mark is what starts a quote or a list item.
	mark = regexp.MustCompile(`^(?:>|(?:[-*+]|[0-9]{1,9}[.)])(?:[ \t]|$))`)
	// ownText matches a heading and a table row: neither shares its inline
	// code with the next line.
	ownText = regexp.MustCompile(`^(#{1,6}([ \t]|$)|\|)`)
)

// linkFindings reports the broken links of file: each one as an error in an
// own component, and all of them as one warning in a vendored one.
func linkFindings(file string, broken []string, own bool) []Finding {
	var out []Finding
	switch {
	case own:
		for _, l := range broken {
			out = append(out, errorf(GateStructural, file, "broken relative link %q", l))
		}
	case len(broken) == 1:
		out = append(out, warnf(GateStructural, file, "broken relative link %q", broken[0]))
	case len(broken) > 1:
		out = append(out, warnf(GateStructural, file, "%d broken relative links, the first is %q", len(broken), broken[0]))
	}
	return out
}

// brokenLinks lists the relative links in file that lead to nothing.
func brokenLinks(root, file string, resolves func(string) bool) ([]string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, link := range links(string(data)) {
		fields := strings.Fields(link)
		if len(fields) == 0 {
			continue // a blank target names no file, like [x]()
		}
		href := strings.Trim(fields[0], "<>")
		href, _, _ = strings.Cut(href, "#")
		if href == "" || href == "url" || href == "uri" || notAFile.MatchString(href) || filepath.IsAbs(href) {
			continue
		}
		target := filepath.Join(filepath.Dir(file), href)
		if !within(root, target) {
			// Links escaping the component's root (e.g. upstream repo root links like ../../README.md)
			// cannot resolve once the component is installed alone and are ignored by the local integrity check.
			continue
		}
		if !resolves(target) {
			out = append(out, link)
		}
	}
	return out, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

// links lists what the links in a Markdown text lead to. A link in inline
// code or in a code block is an example, not a reference.
func links(text string) []string {
	var m markdown
	for _, line := range strings.Split(text, "\n") {
		m.read(line)
	}
	m.end()
	return m.links
}

// markdown reads a text line by line. It is no whole Markdown parser: where
// it is in doubt it misses a link, since a wrong error would stop the
// install of everything.
type markdown struct {
	links []string
	para  strings.Builder // the open paragraph: inline code can run over its lines
	open  []container     // what the last line stands in, from the outside in
	block fence
}

// container is a quote or a list item. Its text starts in column col.
type container struct {
	quote bool
	col   int
}

// maxDepth is far above any real nesting. It keeps the time for a hostile
// file within bounds.
const maxDepth = 100

// end ends the open paragraph.
func (m *markdown) end() {
	for _, l := range linkRe.FindAllStringSubmatch(withoutCode(m.para.String()), -1) {
		m.links = append(m.links, l[1])
	}
	m.para.Reset()
}

func (m *markdown) read(line string) {
	var inside bool
	if m.block, inside = m.block.next(line); inside {
		return
	}
	at := m.place(line)
	run, own := "", false
	if !at.deep {
		run, own = fenceOf(at.text), ownText.MatchString(at.text)
	}
	if at.text != "" && len(at.inner) == 0 && run == "" && !own && m.para.Len() > 0 {
		// it goes on with the paragraph, also from outside its quote or item
		m.para.WriteString(at.text + "\n")
		return
	}
	m.end()
	m.open = append(m.open[:at.outer], at.inner...)
	switch {
	case at.text == "" || at.deep: // a line far in is an indented code block
	case run != "":
		m.block = fence{run: run, col: at.col}
		for _, c := range m.open {
			if c.quote {
				m.block.quotes++
			}
		}
	default:
		m.para.WriteString(at.text + "\n")
		if own {
			m.end()
		}
	}
}

// place is where the text of a line stands.
type place struct {
	text  string
	col   int
	deep  bool        // more than three columns further in than its container
	outer int         // how many of the open containers the line stands in
	inner []container // the ones that start on it
}

func (m *markdown) place(line string) (p place) {
	p.text, p.col = skip(line, 0)
	edge := 0 // where the text of the innermost container starts
	for _, c := range m.open {
		if c.quote {
			if !strings.HasPrefix(p.text, ">") {
				break
			}
			c, p.text, p.col = enter(p.text, p.col)
		} else if p.text != "" && p.col < c.col {
			break
		}
		edge = c.col
		p.outer++
	}
	for p.text != "" && p.col <= edge+3 && p.outer+len(p.inner) < maxDepth {
		c, text, col := enter(p.text, p.col)
		if c.col == 0 {
			break
		}
		p.inner, p.text, p.col, edge = append(p.inner, c), text, col, c.col
	}
	p.deep = p.col > edge+3
	return p
}

// enter reads the mark of a quote or list item before text, which starts in
// column col. Without a mark, the container has no column.
func enter(text string, col int) (c container, rest string, at int) {
	m := strings.TrimRight(mark.FindString(text), " \t")
	if m == "" {
		return c, text, col
	}
	after := col + len(m)
	rest, at = skip(text[len(m):], after)
	c = container{quote: m == ">", col: at}
	if at > after+4 { // indented code, one space behind the mark
		c.col = after + 1
	}
	return c, rest, at
}

// skip leaves out the white space before text, which starts in column col.
func skip(text string, col int) (rest string, at int) {
	for i := range len(text) {
		switch text[i] {
		case ' ', '\r':
			col++
		case '\t':
			col += 4 - col%4
		default:
			return text[i:], col
		}
	}
	return "", col
}

// fence is the start of a fenced code block. No run means no block.
type fence struct {
	run         string // its backticks or tildes
	quotes, col int    // how many quotes it stands in, and its column
}

// next reads a line below f. It returns the block that is open after that
// line, and whether the line is part of f. A block ends with the quote that
// it is in. It does not end with its list item: people forget to indent.
func (f fence) next(line string) (fence, bool) {
	if f.run == "" {
		return f, false
	}
	quotes := 0
	text, col := skip(line, 0)
	for strings.HasPrefix(text, ">") {
		quotes++
		text, col = skip(text[1:], col+1)
	}
	switch {
	case quotes < f.quotes:
		return fence{}, false
	case quotes == f.quotes && col <= f.col+3 && closes(text, f.run): // further in, it is a line of the example
		return fence{}, true
	}
	return f, true
}

// fenceOf is the run of backticks or tildes that opens a code block on
// line, or "". Backticks that close on the same line are inline code.
func fenceOf(line string) string {
	for _, c := range []string{"`", "~"} {
		rest := strings.TrimLeft(line, c)
		if n := len(line) - len(rest); n >= 3 && (c == "~" || !strings.Contains(rest, c)) {
			return line[:n]
		}
	}
	return ""
}

// closes reports whether line ends the code block that run opened: it holds
// the same character only, at least as often.
func closes(line, run string) bool {
	line = strings.TrimSpace(line)
	return len(line) >= len(run) && strings.Trim(line, run[:1]) == ""
}

// withoutCode is text without its inline code. A run of backticks opens it
// and the next run of the same length closes it; a run without one is text.
func withoutCode(text string) string {
	runs := backticks.FindAllStringIndex(text, -1)
	var out strings.Builder
	at := 0
	for i := 0; i < len(runs); i++ {
		if runs[i][1]-runs[i][0] == 1 && strings.HasSuffix(text[:runs[i][0]], `\`) {
			continue // an escaped backtick opens nothing
		}
		for j := i + 1; j < len(runs); j++ {
			if runs[j][1]-runs[j][0] == runs[i][1]-runs[i][0] {
				out.WriteString(text[at:runs[i][0]] + " ") // what is around it does not become a link
				at, i = runs[j][1], j
				break
			}
		}
	}
	return out.String() + text[at:]
}
