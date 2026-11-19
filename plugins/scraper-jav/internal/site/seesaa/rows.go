package seesaa

import (
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/mavioai/mavio/libs/jav"
	"github.com/mavioai/mavio/plugins/scraper-jav/internal/source"
)

// rows are the works on a page of the wiki, one row each.
func (w *wiki) rows(p *source.Page) ([]row, error) {
	u, err := w.pageURL(p.URL)
	if err != nil {
		return nil, err
	}
	doc, err := parse(p.Body)
	if err != nil {
		return nil, source.Fail(source.ReasonParse, "%s: %v", p.URL, err)
	}
	area := userArea(doc)
	if area == nil {
		return nil, nil
	}
	if w.names {
		return w.nameRows(u, area), nil
	}
	return w.tableRows(u, area), nil
}

// cells are a table row's own th and td cells.
func cells(tr *html.Node) []*html.Node {
	var out []*html.Node
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		if isElement(c, "th", "td") {
			out = append(out, c)
		}
	}
	return out
}

// tableRows reads sougouwiki's tables of works: only a table whose first
// row names the NO and ACTRESS columns, and only rows without merged
// cells.
func (w *wiki) tableRows(u string, area *html.Node) []row {
	var out []row
	for _, table := range source.FindAll(area, source.Element("table")) {
		trs := source.FindAll(table, source.Element("tr"))
		if len(trs) == 0 {
			continue
		}
		var columns []string
		for _, c := range cells(trs[0]) {
			columns = append(columns, strings.ToUpper(getText(c, " ")))
		}
		if !slices.Contains(columns, "NO") || !slices.Contains(columns, "ACTRESS") {
			continue
		}
		for i, tr := range trs[1:] {
			cs := cells(tr)
			if len(cs) != len(columns) || slices.ContainsFunc(cs, func(c *html.Node) bool {
				return hasAttr(c, "rowspan") || hasAttr(c, "colspan")
			}) {
				continue
			}
			byName := map[string]*html.Node{}
			for j, c := range cs {
				byName[columns[j]] = c
			}
			if r, ok := w.tableRow(u, table, i+1, byName); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

func (w *wiki) tableRow(u string, table *html.Node, index int, byName map[string]*html.Node) (row, bool) {
	code, ok := rowCode(getText(byName["NO"], " "))
	if !ok {
		return row{}, false
	}
	actress := byName["ACTRESS"]
	performers, links, remainder := w.cast([]*html.Node{actress})
	text := func(column string) string { return getText(byName[column], " ") }
	r := row{
		source: w.config.Name, code: code, url: u, title: text("TITLE"),
		date:  strings.ReplaceAll(text("RELEASE"), "/", "-"),
		links: links, complete: remainder == "", actressText: getText(actress, " "),
		table: attr(table, "id"), index: index,
	}
	if r.complete {
		r.performers = performers
	}
	if _, ok := byName["NOTE"]; ok {
		r.notes = text("NOTE")
	}
	if a := source.Find(byName["NO"], func(n *html.Node) bool { return isElement(n, "a") && hasAttr(n, "href") }); a != nil {
		r.product = attr(a, "href")
	}
	if cell := byName["PHOTO"]; cell != nil {
		for a := range cell.Descendants() {
			if isElement(a, "a") && hasAttr(a, "href") && photo.MatchString(attr(a, "href")) {
				r.covers = []string{attr(a, "href")}
				break
			}
		}
	}
	return r, true
}

// rowCode is a row's code, normalized, when it is one.
func rowCode(text string) (string, bool) {
	return searchable(jav.Normalize(text))
}

// cast reads the names of a cast that link to a person page of the wiki,
// their links, and what is left of the cast without them: separators
// aside, an unidentified or uncertain name.
func (w *wiki) cast(roots []*html.Node) ([]source.Performer, []personLink, string) {
	var (
		performers []source.Performer
		links      []personLink
		accepted   []string
	)
	for _, root := range roots {
		for a := range withDescendants(root) {
			if !isElement(a, "a") || !hasAttr(a, "href") {
				continue
			}
			name := getText(a, " ")
			target, err := w.pageURL(attr(a, "href"))
			if err != nil || name == "" || uncertain.MatchString(name) {
				continue
			}
			performers = append(performers, source.Performer{Name: w.stageName(name)})
			links = append(links, personLink{Name: name, URL: target})
			accepted = append(accepted, name)
		}
	}
	residual := rawText(roots, func(n *html.Node) bool {
		return isElement(n, "a") && slices.Contains(accepted, getText(n, " "))
	})
	if w.names {
		residual = reading.ReplaceAllString(castLabel.ReplaceAllString(residual, ""), "")
	}
	return performers, links, separators.ReplaceAllString(residual, "")
}

// withDescendants yields n and its descendants in document order.
func withDescendants(n *html.Node) func(func(*html.Node) bool) {
	return func(yield func(*html.Node) bool) {
		if !yield(n) {
			return
		}
		for d := range n.Descendants() {
			if !yield(d) {
				return
			}
		}
	}
}

// stageName is the name a person page gives, without the other writing
// av_name adds in brackets.
func (w *wiki) stageName(name string) string {
	if w.names {
		if m := altSpelling.FindStringSubmatch(name); m != nil {
			return m[1]
		}
	}
	return name
}

// nameRows reads a name wiki's entries: a code page's key-value table, and
// the h5 sections of label, series and month pages. Only the cast is a
// candidate; the title and date stay evidence.
func (w *wiki) nameRows(u string, area *html.Node) []row {
	var out []row
	for _, table := range source.FindAll(area, source.Element("table")) {
		fields := map[string]*html.Node{}
		var keys []string
		for _, tr := range source.FindAll(table, source.Element("tr")) {
			head, cell := source.Find(tr, source.Element("th")), source.Find(tr, source.Element("td"))
			if head == nil || cell == nil {
				continue
			}
			if k := getText(head, ""); fields[k] == nil {
				fields[k] = cell
				keys = append(keys, k)
			}
		}
		if fields[codeHeader] == nil || fields[castHeader] == nil {
			continue
		}
		details := map[string]string{}
		for _, k := range keys {
			if k != castHeader {
				details[k] = getText(fields[k], " ")
			}
		}
		if r, ok := w.entry(u, getText(fields[codeHeader], " "), []*html.Node{fields[castHeader]}); ok {
			r.table, r.details = attr(table, "id"), details
			out = append(out, r)
		}
	}
	for _, block := range source.FindAll(area, classed("wiki-section-3")) {
		var heading *html.Node
		for _, t := range source.FindAll(block, classed("title-3")) {
			if heading = source.Find(t, source.Element("h5")); heading != nil {
				break
			}
		}
		body := source.Find(block, classed("wiki-section-body-3"))
		if heading == nil || body == nil {
			continue
		}
		cast := castLine(body)
		if cast == nil {
			continue
		}
		code, _, _ := strings.Cut(getText(heading, " "), "|")
		if r, ok := w.entry(u, code, cast); ok {
			r.section = attr(heading, "id")
			text := []rune(getText(body, " "))
			r.entryText = string(text[:min(len(text), 1000)])
			out = append(out, r)
		}
	}
	return out
}

func (w *wiki) entry(u, codeText string, cast []*html.Node) (row, bool) {
	code, ok := rowCode(whitespace.ReplaceAllString(codeText, ""))
	if !ok {
		return row{}, false
	}
	performers, links, remainder := w.cast(cast)
	var parts []string
	for _, n := range cast {
		if t := getText(n, " "); t != "" {
			parts = append(parts, t)
		}
	}
	r := row{
		source: w.config.Name, code: code, url: u, links: links, complete: remainder == "",
		actressText: pyStrip(castLabel.ReplaceAllString(strings.Join(parts, " "), "")),
	}
	if r.complete {
		r.performers = performers
	}
	return r, true
}

// castLine is a work section's cast line, nil when it has none (a person
// page's history). On av_name it is the list item 「出演女優:」; on av_neme
// the paragraph of <b>名前(女優名)</b>, up to the next <br>, with the 「？」
// or 「▲」 after the names.
func castLine(body *html.Node) []*html.Node {
	for _, li := range source.FindAll(body, source.Element("li")) {
		if castLabel.MatchString(rawText([]*html.Node{li}, nil)) {
			return []*html.Node{li}
		}
	}
	for _, b := range source.FindAll(body, source.Element("b")) {
		if !castLabel.MatchString(rawText([]*html.Node{b}, nil)) {
			continue
		}
		top := b
		for top.Parent != nil && top.Parent != body {
			top = top.Parent
		}
		parts := []*html.Node{top}
		for s := top.NextSibling; s != nil && !isElement(s, "br"); s = s.NextSibling {
			parts = append(parts, s)
		}
		return parts
	}
	return nil
}
