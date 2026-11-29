package sanitize

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Email returns raw, an email's HTML, as HTML that is safe to render in the
// article page's typography: the email pass (see cleanEmail) cleans it, then
// it goes through exactly what HTML does, with no base, since an email has
// no address its relative links could resolve against.
func Email(raw, title string) Body {
	return HTML(cleanEmail(raw, title), nil, title)
}

// Preheader returns the email's preheader, the preview text mail clients
// show after the subject: the text of its first hidden element (see
// isHidden) that has any, whitespace collapsed and without the invisible
// characters senders pad it with (see isInvisible); "" when there's none.
func Preheader(raw string) string {
	root, err := parse(raw)
	if err != nil {
		return ""
	}
	return preheader(root)
}

// preheader returns the text of the first hidden element under n with any
// (see Preheader).
func preheader(n *html.Node) string {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || headOnly[c.DataAtom] {
			continue
		}
		if isHidden(c) {
			if text := visibleText(textContent(c)); text != "" {
				return text
			}
			continue
		}
		if text := preheader(c); text != "" {
			return text
		}
	}
	return ""
}

// cleanEmail returns raw with what's made for mail clients removed, so what's
// left reads like an article: the parts of a document's head, comments
// (Outlook's conditional ones among them), hidden elements, tracking pixels
// and spacers, links and images that aren't absolute, layout tables and
// <center> and <font> (unwrapped, see flatten), and blocks with nothing to
// read. Inline styles go with the policy, so links styled as buttons become
// plain links. If raw can't be parsed it returns "", since the email's
// relative links would otherwise reach the policy.
func cleanEmail(raw, title string) string {
	root, err := cleanTree(raw, title)
	if err != nil {
		return ""
	}
	dropEchoIcons(root)
	markIcons(root)
	joinIcons(root)
	quietFooter(root)
	var b strings.Builder
	for n := root.FirstChild; n != nil; n = n.NextSibling {
		if err := html.Render(&b, n); err != nil {
			return ""
		}
	}
	return b.String()
}

// cleanTree parses raw and removes what's made for mail clients, as
// cleanEmail describes, up to the footer's treatment.
func cleanTree(raw, title string) (*html.Node, error) {
	root, err := parse(raw)
	if err != nil {
		return nil, err
	}
	layout := classifyTables(root)
	strip(root)
	flatten(root, layout)
	unwrapBlockLinks(root)
	splitBreaks(root)
	dropBlank(root)
	dropTitle(root, title)
	return root, nil
}

// headOnly are the elements that belong in a document's head, which the
// fragment parser keeps as elements: their text isn't the email's.
var headOnly = map[atom.Atom]bool{
	atom.Head: true, atom.Title: true, atom.Style: true, atom.Meta: true,
	atom.Link: true, atom.Base: true, atom.Script: true, atom.Noscript: true,
}

// strip removes, under n, comments, head-only elements (see headOnly),
// hidden elements (see isHidden), tracking pixels and spacers (see
// IsTrackingPixel), every href and src that isn't absolute (see keepURLs),
// and the sender's classes and data attributes (see dropMarkers).
func strip(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch {
		case c.Type == html.CommentNode, c.Type == html.DoctypeNode:
			n.RemoveChild(c)
		case c.Type != html.ElementNode:
		case headOnly[c.DataAtom], isHidden(c):
			n.RemoveChild(c)
		case c.DataAtom == atom.Img && IsTrackingPixel(c.Attr):
			n.RemoveChild(c)
		default:
			keepURLs(c)
			dropMarkers(c)
			strip(c)
		}
		c = next
	}
}

// isHidden reports whether n is hidden in mail clients: it has the hidden
// attribute, or its inline style sets display:none, visibility:hidden,
// max-height:0, opacity:0 or font-size:0. A font-size:0 element with a
// descendant that sets a font size again isn't hidden: layouts set it on a
// row to remove the gaps between its inline-block columns. mso-hide:all
// alone isn't hidden either: it hides an element only in Outlook, whose
// version of it sits in a conditional comment this pass removes.
func isHidden(n *html.Node) bool {
	if _, ok := attr(n, "hidden"); ok {
		return true
	}
	style, ok := attr(n, "style")
	if !ok {
		return false
	}
	for _, d := range declarations(style) {
		switch d.property {
		case "display":
			if d.value == "none" {
				return true
			}
		case "visibility":
			if d.value == "hidden" {
				return true
			}
		case "max-height", "opacity":
			if isZero(d.value) {
				return true
			}
		case "font-size":
			if isZero(d.value) && !setsFontSize(n) {
				return true
			}
		}
	}
	return false
}

// setsFontSize reports whether an element under n sets a font size that
// isn't zero.
func setsFontSize(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if style, ok := attr(c, "style"); ok {
			for _, d := range declarations(style) {
				if d.property == "font-size" && !isZero(d.value) {
					return true
				}
			}
		}
		if setsFontSize(c) {
			return true
		}
	}
	return false
}

// declaration is one property of an inline style, lowercased, with
// "!important" and surrounding whitespace removed.
type declaration struct{ property, value string }

// declarations returns the declarations of an inline style.
func declarations(style string) []declaration {
	var ds []declaration
	for _, part := range strings.Split(style, ";") {
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(v)), "!important"))
		ds = append(ds, declaration{property: strings.TrimSpace(strings.ToLower(k)), value: v})
	}
	return ds
}

// styleValue returns the value of property in an inline style (see
// declarations), "" when it's not set.
func styleValue(style, property string) string {
	value := ""
	for _, d := range declarations(style) {
		if d.property == property {
			value = d.value // the last one wins, as in CSS
		}
	}
	return value
}

// isZero reports whether a CSS length or number is zero: "0", "0px", "0.0em".
func isZero(v string) bool {
	n, ok := pixels(v)
	return ok && n == 0
}

// pixels reads a size given as a number with an optional "px": "1", "1px",
// " 0 ", or a zero in any unit. ok is false for anything else, like "100%"
// or "auto".
func pixels(v string) (float64, bool) {
	v = strings.TrimSpace(strings.ToLower(v))
	v = strings.TrimSpace(strings.TrimSuffix(v, "px"))
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil {
		if zeroLength.MatchString(v) {
			return 0, true
		}
		return 0, false
	}
	return n, true
}

// zeroLength matches a zero in any unit: "0em", "0.0rem", "0%".
var zeroLength = regexp.MustCompile(`^(?:0+\.?0*|\.0+)(?:[a-z]+|%)$`)

// maxPixel is the largest an image can be, in either dimension, and still be
// a tracking pixel or a spacer rather than a picture.
const maxPixel = 3

// trackingURLs match the addresses of open-tracking pixels that come without
// a size. Each is specific enough that a picture never matches it.
var trackingURLs = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\.list-manage\.com/track/open\.php`),      // Mailchimp
	regexp.MustCompile(`(?i)\bsubstackcdn\.com/open\b`),               // Substack
	regexp.MustCompile(`(?i)^https?://[^/]+/wf/open\?`),               // SendGrid
	regexp.MustCompile(`(?i)^https?://[^/]+/ss/o/`),                   // SendGrid's newer links (beehiiv)
	regexp.MustCompile(`(?i)^https?://open\.(?:kit|convertkit)-mail`), // Kit
	regexp.MustCompile(`(?i)/e/o/[A-Za-z0-9_-]{16,}`),                 // Mailgun-style opens
}

// spacerNames match the file names of the transparent images layouts use as
// spacers.
var spacerNames = regexp.MustCompile(`(?i)/(?:spacer|blank|clear|transparent|pixel)\.(?:gif|png)(?:$|[?#])`)

// IsTrackingPixel reports whether an <img> with the attributes attrs is a
// tracking pixel or a spacer rather than a picture: it is maxPixel or less
// wide or tall, by its width or height attribute or its inline style; its
// file is named like a spacer (spacer.gif, blank.gif…); or it has no size
// and its src is a known open-tracking address (see trackingURLs). Email
// articles drop such images, and a newsletter's first image skips them.
func IsTrackingPixel(attrs []html.Attribute) bool {
	var src, width, height, style string
	for _, a := range attrs {
		if a.Namespace != "" {
			continue
		}
		switch a.Key {
		case "src":
			src = strings.TrimSpace(a.Val)
		case "width":
			width = a.Val
		case "height":
			height = a.Val
		case "style":
			style = a.Val
		}
	}
	sized := false
	for _, size := range []string{width, height, styleValue(style, "width"), styleValue(style, "height")} {
		if px, ok := pixels(size); ok {
			if px <= maxPixel {
				return true
			}
			sized = true
		}
	}
	if spacerNames.MatchString(src) {
		return true
	}
	if sized {
		return false
	}
	for _, re := range trackingURLs {
		if re.MatchString(src) {
			return true
		}
	}
	return false
}

// urlAttrs are the attributes keepURLs checks: those HTML reads a link or an
// image from.
var urlAttrs = []string{"href", "src", "data-src", "data-original", "data-lazy-src"}

// keepURLs removes n's href, src and lazy-loading src attributes unless they
// are absolute http(s) URLs, or for href a mailto: one. With no base, HTML
// would leave a relative href as it is, and the policy allows it, so an
// email's href="/settings/delete" would be a link inside the app. A link
// that loses its href keeps its text, and an image left without a source is
// removed later.
func keepURLs(n *html.Node) {
	for _, key := range urlAttrs {
		v, ok := attr(n, key)
		if !ok {
			continue
		}
		if !isAbsolute(v, key == "href") {
			removeAttrs(n, key)
		}
	}
}

// dropMarkers removes n's class and data-* attributes, except the lazy
// loaders' sources keepURLs checked and a code block's class, which names
// its language (see labelCode): the policy lets a few classes and data
// attributes through for the markup this package makes (post cards, video
// previews, newsletter icons and footers), which a sender mustn't be able to
// fake, like a video preview of their choosing.
func dropMarkers(n *html.Node) {
	code := n.DataAtom == atom.Pre || n.DataAtom == atom.Code
	attrs := n.Attr[:0]
	for _, a := range n.Attr {
		keep := a.Namespace != "" || (a.Key != "class" && !strings.HasPrefix(a.Key, "data-")) || slices.Contains(lazyAttrs, a.Key) || (code && a.Key == "class")
		if keep {
			attrs = append(attrs, a)
		}
	}
	n.Attr = attrs
}

// isAbsolute reports whether v is an absolute http(s) URL with a host, or,
// when mailto is true, a mailto: one.
func isAbsolute(v string, mailto bool) bool {
	u, err := url.Parse(strings.TrimSpace(v))
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return mailto && u.Opaque != ""
	}
	return false
}

// classifyTables returns the tables under root that are layout, not data:
// a table is data if it has a <th> of its own, or two or more rows that each
// hold two or more cells with text and no nested table. It reads the email
// before anything is unwrapped, since unwrapping a nested table would make
// its outer table's cells look like data.
func classifyTables(root *html.Node) map[*html.Node]bool {
	layout := map[*html.Node]bool{}
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			if c.DataAtom == atom.Table && !isDataTable(c) {
				layout[c] = true
			}
			walk(c)
		}
	}
	walk(root)
	return layout
}

// isDataTable reports whether the table t holds data (see classifyTables).
func isDataTable(t *html.Node) bool {
	textRows := 0
	for _, row := range rows(t) {
		textCells := 0
		for c := row.FirstChild; c != nil; c = c.NextSibling {
			if c.Type != html.ElementNode {
				continue
			}
			switch c.DataAtom {
			case atom.Th:
				return true
			case atom.Td:
				if visibleText(textContent(c)) != "" && !contains(c, atom.Table) {
					textCells++
				}
			}
		}
		if textCells >= 2 {
			textRows++
		}
	}
	return textRows >= 2
}

// rows returns the table t's own rows, in its sections or not.
func rows(t *html.Node) []*html.Node {
	var rs []*html.Node
	for c := t.FirstChild; c != nil; c = c.NextSibling {
		switch c.DataAtom {
		case atom.Tr:
			rs = append(rs, c)
		case atom.Thead, atom.Tbody, atom.Tfoot:
			for r := c.FirstChild; r != nil; r = r.NextSibling {
				if r.DataAtom == atom.Tr {
					rs = append(rs, r)
				}
			}
		}
	}
	return rs
}

// contains reports whether there's an a element under n.
func contains(n *html.Node, a atom.Atom) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.DataAtom == a || contains(c, a)) {
			return true
		}
	}
	return false
}

// unwrapped are the block elements flatten replaces with their content:
// layout tables' parts and the wrappers emails nest content in.
var unwrapped = map[atom.Atom]bool{
	atom.Tbody: true, atom.Thead: true, atom.Tfoot: true, atom.Tr: true,
	atom.Td: true, atom.Th: true, atom.Center: true, atom.Div: true,
	atom.Section: true, atom.Article: true, atom.Header: true,
	atom.Footer: true, atom.Main: true, atom.Table: true,
}

// flatten turns the email into one column of blocks: each layout table
// (see classifyTables), its rows and cells, and every <center>, <div> and
// sectioning element become their content, in order, with the loose text
// and inline elements between blocks made paragraphs (see paragraphs).
// <font> becomes its content. Data tables stay tables, though the wrappers
// in their cells are unwrapped too.
func flatten(n *html.Node, layout map[*html.Node]bool) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			flatten(c, layout)
			switch {
			case c.DataAtom == atom.Font:
				unwrap(c)
			case c.DataAtom == atom.Table && !layout[c]:
			case inDataTable(c, layout):
			case c.DataAtom == atom.Td, c.DataAtom == atom.Th:
				// Left for its row (see unwrapRow).
			case c.DataAtom == atom.Tr:
				unwrapRow(c)
			case unwrapped[c.DataAtom]:
				paragraphs(c)
				unwrap(c)
			}
		}
		c = next
	}
	if n.Parent == nil {
		paragraphs(n)
	}
}

// unwrapRow replaces the layout row tr with its cells' content: one line
// (see joinRow), or each cell's content in turn.
func unwrapRow(tr *html.Node) {
	if joinRow(tr) {
		return
	}
	for c := tr.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && (c.DataAtom == atom.Td || c.DataAtom == atom.Th) {
			paragraphs(c)
			unwrap(c)
		}
		c = next
	}
	paragraphs(tr)
	unwrap(tr)
}

// joinRow replaces the layout row tr with one paragraph of its cells'
// content, a space between cells, when every cell holds only text and inline
// elements (see isPhrasing): a line split into cells, like an avatar beside
// a name or a row of icons and links, reads as one line. It reports whether
// it did.
func joinRow(tr *html.Node) bool {
	var cells []*html.Node
	for c := tr.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.ElementNode && (c.DataAtom == atom.Td || c.DataAtom == atom.Th):
			for k := c.FirstChild; k != nil; k = k.NextSibling {
				if k.Type != html.CommentNode && !isPhrasing(k) {
					return false
				}
			}
			if !isBlankNode(c) {
				cells = append(cells, c)
			}
		case c.Type == html.TextNode && isBlankText(c), c.Type == html.CommentNode:
		default:
			return false
		}
	}
	if len(cells) < 2 {
		return false
	}
	p := newElement(atom.P)
	for i, cell := range cells {
		if i > 0 {
			p.AppendChild(&html.Node{Type: html.TextNode, Data: " "})
		}
		for k := cell.FirstChild; k != nil; {
			next := k.NextSibling
			cell.RemoveChild(k)
			p.AppendChild(k)
			k = next
		}
	}
	tr.Parent.InsertBefore(p, tr)
	tr.Parent.RemoveChild(tr)
	return true
}

// inDataTable reports whether n, a table part, belongs to a data table: a
// table that isn't layout, with no other table between them.
func inDataTable(n *html.Node, layout map[*html.Node]bool) bool {
	switch n.DataAtom {
	case atom.Tbody, atom.Thead, atom.Tfoot, atom.Tr, atom.Td, atom.Th:
	default:
		return false
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Table {
			return !layout[p]
		}
	}
	return false
}

// unwrap replaces n with its children.
func unwrap(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		n.RemoveChild(c)
		n.Parent.InsertBefore(c, n)
		c = next
	}
	n.Parent.RemoveChild(n)
}

// phrasing are the elements that sit in a line of text, besides
// inlineAtoms: paragraphs gathers them with the text around them.
var phrasing = map[atom.Atom]bool{
	atom.Img: true, atom.Br: true, atom.Picture: true, atom.Wbr: true,
}

// isPhrasing reports whether n sits in a line of text: a text node or an
// inline element (see inlineAtoms and phrasing) with no block in it.
func isPhrasing(n *html.Node) bool {
	switch n.Type {
	case html.TextNode:
		return true
	case html.ElementNode:
		return (inlineAtoms[n.DataAtom] || phrasing[n.DataAtom]) && !hasBlock(n)
	}
	return false
}

// paragraphs wraps each run of n's children that sit in a line of text (see
// isPhrasing) in a <p>, a new one after two <br>s in a row, unless n holds
// nothing else and is a block that already makes a paragraph of it (a <p>,
// a heading, a list item…). Runs with nothing to read are left for
// dropBlank.
func paragraphs(n *html.Node) {
	if !unwrapped[n.DataAtom] && n.Parent != nil {
		return
	}
	wrapRuns(n)
}

// wrapRuns wraps each run of n's children that sit in a line of text in a
// <p>, as paragraphs does, whatever n is.
func wrapRuns(n *html.Node) {
	var run []*html.Node
	flush := func() {
		if len(run) == 0 {
			return
		}
		p := newElement(atom.P)
		run[0].Parent.InsertBefore(p, run[0])
		for _, c := range run {
			c.Parent.RemoveChild(c)
			p.AppendChild(c)
		}
		run = nil
	}
	brs := 0
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch {
		case c.Type == html.CommentNode:
		case isBreak(c):
			brs++
			if brs >= 2 {
				// Drop the <br>s that end the paragraph.
				for len(run) > 0 && (isBreak(run[len(run)-1]) || isBlankText(run[len(run)-1])) {
					run = run[:len(run)-1]
				}
				flush()
				n.RemoveChild(c)
				c = next
				continue
			}
			run = append(run, c)
		case isPhrasing(c):
			if !isBlankText(c) {
				brs = 0
			}
			run = append(run, c)
		default:
			brs = 0
			flush()
		}
		c = next
	}
	flush()
}

// isBlankText reports whether n is a text node with nothing to read.
func isBlankText(n *html.Node) bool {
	return n.Type == html.TextNode && visibleText(n.Data) == ""
}

// dropBlank removes, under n, the elements with nothing to read or see (see
// isBlank): spacer cells and paragraphs holding only whitespace, &nbsp; or
// &zwnj;, empty links and spans, and the <br>s that start or end a
// paragraph.
func dropBlank(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			if !isBreak(c) && isBlankNode(c) {
				n.RemoveChild(c)
			} else {
				dropBlank(c)
				trimBreaks(c)
			}
		}
		c = next
	}
}

// shows are the elements that show something with no text in them.
var shows = map[atom.Atom]bool{
	atom.Img: true, atom.Hr: true, atom.Iframe: true, atom.Video: true,
	atom.Audio: true, atom.Picture: true, atom.Svg: true, atom.Object: true,
	atom.Embed: true, atom.Canvas: true, atom.Td: true, atom.Th: true,
}

// isBlankNode reports whether n has nothing to read or see: no text but
// whitespace and invisible characters (see visibleText), and no element
// that shows something on its own (see shows). A data table's empty cells
// count as something, so its columns stay in place.
func isBlankNode(n *html.Node) bool {
	switch n.Type {
	case html.TextNode:
		return visibleText(n.Data) == ""
	case html.ElementNode:
		if shows[n.DataAtom] {
			return false
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !isBlankNode(c) {
				return false
			}
		}
		return true
	}
	return true
}

// trimBreaks removes the <br>s, and blank text between them, that start or
// end n's content.
func trimBreaks(n *html.Node) {
	for c := n.FirstChild; c != nil && (isBreak(c) || isBlankText(c)); {
		next := c.NextSibling
		if isBreak(c) {
			n.RemoveChild(c)
		}
		c = next
	}
	for c := n.LastChild; c != nil && (isBreak(c) || isBlankText(c)); {
		prev := c.PrevSibling
		if isBreak(c) {
			n.RemoveChild(c)
		}
		c = prev
	}
}

// visibleText returns s without its invisible characters (see isInvisible),
// with each run of whitespace as one space, trimmed.
func visibleText(s string) string {
	s = strings.Map(func(r rune) rune {
		if isInvisible(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// isInvisible reports whether r is a character that shows nothing, which
// senders pad preheaders and spacer cells with: zero-width characters, the
// combining grapheme joiner, a soft hyphen or a byte order mark. Spaces,
// &nbsp; among them, count as whitespace instead.
func isInvisible(r rune) bool {
	switch r {
	case '\u00ad', '\u034f', '\u180e', '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff':
		return true
	}
	return unicode.Is(unicode.Cf, r) && !unicode.IsSpace(r)
}

// titleReach is how many blocks dropTitle looks through: an email's title
// comes after its header (a logo, the publication's name, a "view online"
// line), not first, as HTML's dropRepeatedTitle expects.
const titleReach = 6

// dropTitle removes the first heading or paragraph among root's first
// titleReach blocks whose text is title, compared as dropRepeatedTitle
// compares them, so the subject the page shows as its title isn't repeated
// under it. It stops at the first block with a sentence's worth of text,
// where the email's body has begun, and never removes the only block.
func dropTitle(root *html.Node, title string) {
	want := collapseSpace(title)
	bs := blocks(root)
	if want == "" || len(bs) < 2 {
		return
	}
	for i, b := range bs {
		if i == titleReach || b.Type != html.ElementNode {
			return
		}
		switch b.DataAtom {
		case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.P:
		default:
			continue
		}
		got := collapseSpace(textContent(b))
		if strings.EqualFold(got, want) || strings.EqualFold(trimPermalinkMark(got), want) {
			root.RemoveChild(b)
			return
		}
		if len(got) > 2*len(want)+80 {
			return
		}
	}
}

// unsubscribeWords match the text or address of a link that unsubscribes or
// manages a subscription, which every bulk email's footer holds.
var unsubscribeWords = regexp.MustCompile(`(?i)unsubscribe|opt[ -]?out|(?:email|subscription|your) preferences|manage (?:your )?subscription|update your profile|disable_email`)

// footerWords match the other things an email's footer says, a US postal
// address's state and ZIP code among them; a lone number isn't one, since
// the last paragraph of a letter may well hold one.
var footerWords = regexp.MustCompile(`(?i)©|&copy;|\bcopyright\b|all rights reserved|you(?:'re| are) receiving|you received this|(?:was|were) sent to|our mailing address|powered by|built with|sent (?:by|with)|view (?:it |this (?:email |post )?)?(?:online|in (?:your |a )?browser)|start writing|get the app|forwarded this|\b[A-Z]{2},? \d{5}(?:-\d{4})?\b`)

// footer returns the blocks of root that make the email's footer, in order:
// from the last block with an unsubscribe link or words (see
// unsubscribeWords) to the end, and the blocks right before it that read
// like a footer (see isFooterBlock). It returns nil when there is no
// unsubscribe block, or when the footer would be the whole email.
func footer(root *html.Node) []*html.Node {
	bs := blocks(root)
	last := -1
	for i, b := range bs {
		if mentionsUnsubscribe(b) {
			last = i
		}
	}
	if last < 0 {
		return nil
	}
	start := last
	for start > 0 && isFooterBlock(bs[start-1]) {
		start--
	}
	if start == 0 {
		return nil
	}
	return bs[start:]
}

// mentionsUnsubscribe reports whether the block n's text, or the address of
// a link in it, is about unsubscribing (see unsubscribeWords).
func mentionsUnsubscribe(n *html.Node) bool {
	if unsubscribeWords.MatchString(textContent(n)) {
		return true
	}
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.DataAtom == atom.A {
			if href, ok := attr(n, "href"); ok && unsubscribeWords.MatchString(href) {
				return true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if walk(c) {
				return true
			}
		}
		return false
	}
	return walk(n)
}

// isFooterBlock reports whether the block n reads like part of a footer: a
// rule, a short block whose text has footer words (see footerWords), a lone
// link asking to share the email (see shareWords), or a block of links with
// no text of their own (a row of social icons).
func isFooterBlock(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	if n.DataAtom == atom.Hr {
		return true
	}
	text := visibleText(textContent(n))
	if len(text) <= 400 && footerWords.MatchString(text) {
		return true
	}
	if shareWords.MatchString(text) && isLoneLink(n) {
		return true
	}
	return onlyLinks(n) && len(text) <= 80
}

// shareWords match the whole text of a link that asks the reader to pass the
// email on.
var shareWords = regexp.MustCompile(`(?i)^(?:share|forward|refer)\b.{0,40}$`)

// isLoneLink reports whether everything the block n shows is in one link.
func isLoneLink(n *html.Node) bool {
	var link *html.Node
	var walk func(*html.Node) bool
	walk = func(e *html.Node) bool {
		for c := e.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case isBlankText(c), c.Type == html.CommentNode:
			case c.Type == html.ElementNode && c.DataAtom == atom.A:
				if link != nil {
					return false
				}
				link = c
			case c.Type == html.ElementNode && inlineAtoms[c.DataAtom]:
				if !walk(c) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	return walk(n) && link != nil
}

// onlyLinks reports whether n is a row of links: everything it shows is
// inside links, and it holds two or more, or links with no text (icons). A
// lone link with text is a call to action, not a footer's row.
func onlyLinks(n *html.Node) bool {
	links, texts := 0, 0
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				if strings.Trim(visibleText(c.Data), " ·|•-–—") != "" {
					return false
				}
			case c.Type != html.ElementNode:
			case c.DataAtom == atom.A:
				links++
				if visibleText(textContent(c)) != "" {
					texts++
				}
			case c.DataAtom == atom.Img:
				return false
			default:
				if !walk(c) {
					return false
				}
			}
		}
		return true
	}
	return walk(n) && (links >= 2 || links > texts)
}

// maxIcon is the largest an image can be, in both dimensions, and sit in a
// line of text as an icon (a social network's logo, an avatar by a name).
const maxIcon = 48

// markIcons gives each image under n that is maxIcon or less wide and tall,
// by its attributes, the class "email-icon", so it sits in its line instead
// of on a line of its own as article images do.
func markIcons(n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		if c.DataAtom == atom.Img && isIcon(c) {
			setAttr(c, "class", "email-icon")
		}
		markIcons(c)
	}
}

// isIcon reports whether img is maxIcon or less wide and tall, by its width
// and height attributes or inline style.
func isIcon(img *html.Node) bool {
	style, _ := attr(img, "style")
	small := func(key string) bool {
		v, _ := attr(img, key)
		if px, ok := pixels(v); ok {
			return px <= maxIcon
		}
		px, ok := pixels(styleValue(style, key))
		return ok && px <= maxIcon
	}
	return small("width") && small("height")
}

// quietFooter moves the email's footer (see footer) into an
// <aside class="email-foot">, which the article page shows as small, quiet
// text after a rule: the unsubscribe link and the sender's address stay
// there for the reader, but don't read as part of the article. The lines
// near the top that only offer the email elsewhere (see isViewOnline) go
// first in it, and its pictures become their alt text (see textImages).
func quietFooter(root *html.Node) {
	foot := footer(root)
	if len(foot) == 0 {
		return
	}
	aside := newElement(atom.Aside)
	aside.Attr = []html.Attribute{{Key: "class", Val: "email-foot"}}
	root.InsertBefore(aside, foot[0])
	for i, b := range blocks(root) {
		if i == titleReach || b == aside {
			break
		}
		if isViewOnline(b) {
			root.RemoveChild(b)
			aside.AppendChild(b)
		}
	}
	for _, b := range foot {
		root.RemoveChild(b)
		aside.AppendChild(b)
	}
	textImages(aside)
	dropBlank(aside)
}

// unwrapBlockLinks replaces each link under n that holds blocks (a card
// whose title, description and picture are one link) with its blocks, the
// link kept on the content of the first one with something to read or see
// (see linkTarget): the page can't show a link around paragraphs, whose
// spacing it would lose.
func unwrapBlockLinks(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			unwrapBlockLinks(c)
			if c.DataAtom == atom.A && holdsBlock(c) {
				wrapRuns(c)
				if t := linkTarget(c); t != nil {
					link := &html.Node{Type: html.ElementNode, Data: c.Data, DataAtom: c.DataAtom, Attr: slices.Clone(c.Attr)}
					for k := t.FirstChild; k != nil; {
						kn := k.NextSibling
						t.RemoveChild(k)
						link.AppendChild(k)
						k = kn
					}
					t.AppendChild(link)
				}
				unwrap(c)
			}
		}
		c = next
	}
}

// holdsBlock reports whether there's a block element other than <br> under
// n.
func holdsBlock(n *html.Node) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && ((blockAtoms[c.DataAtom] && c.DataAtom != atom.Br) || holdsBlock(c)) {
			return true
		}
	}
	return false
}

// linkTarget returns the first paragraph, heading or caption under n with
// something to read or see and no link of its own, or nil.
func linkTarget(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		switch c.DataAtom {
		case atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Figcaption:
			if !isBlankNode(c) && !contains(c, atom.A) {
				return c
			}
			continue
		}
		if t := linkTarget(c); t != nil {
			return t
		}
	}
	return nil
}

// splitBreaks splits each <p> under n at two or more <br>s in a row, with
// only blank text between them: emails break paragraphs that way, which
// would otherwise show as an empty line inside one paragraph.
func splitBreaks(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			if c.DataAtom == atom.P {
				splitParagraph(c)
			} else {
				splitBreaks(c)
			}
		}
		c = next
	}
}

// splitParagraph splits the paragraph p as splitBreaks describes, each part
// after the first a new <p> after it. Parts with nothing to read are left
// for dropBlank.
func splitParagraph(p *html.Node) {
	var parts [][]*html.Node
	var part, gap []*html.Node
	brs := 0
	for c := p.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case isBreak(c):
			brs++
			gap = append(gap, c)
		case isBlankText(c) && len(gap) > 0:
			gap = append(gap, c)
		default:
			if brs >= 2 {
				parts = append(parts, part)
				part = nil
			} else {
				part = append(part, gap...)
			}
			gap, brs = nil, 0
			part = append(part, c)
		}
	}
	if len(parts) == 0 {
		return
	}
	parts = append(parts, append(part, gap...))
	for c := p.FirstChild; c != nil; c = p.FirstChild {
		p.RemoveChild(c)
	}
	for _, c := range parts[0] {
		p.AppendChild(c)
	}
	after := p
	for _, nodes := range parts[1:] {
		np := newElement(atom.P)
		for _, c := range nodes {
			np.AppendChild(c)
		}
		after.Parent.InsertBefore(np, after.NextSibling)
		after = np
	}
}

// dropEchoIcons removes, under n, each link that holds only decorative
// images (with an empty alt) beside a link to the same address that has
// text: an icon that repeats the link next to it, like a heart before
// "Like", which would otherwise show as a second link.
func dropEchoIcons(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode {
			if c.DataAtom == atom.A && isEchoIcon(c) {
				if next != nil && isBlankText(next) {
					next = next.NextSibling
					n.RemoveChild(c.NextSibling)
				}
				n.RemoveChild(c)
			} else {
				dropEchoIcons(c)
			}
		}
		c = next
	}
}

// isEchoIcon reports whether the link a is an icon that repeats a link next
// to it (see dropEchoIcons).
func isEchoIcon(a *html.Node) bool {
	href, ok := attr(a, "href")
	if !ok || visibleText(textContent(a)) != "" {
		return false
	}
	imgs := 0
	for c := a.FirstChild; c != nil; c = c.NextSibling {
		switch {
		case isBlankText(c):
		case c.Type == html.ElementNode && c.DataAtom == atom.Img:
			if alt, _ := attr(c, "alt"); visibleText(alt) != "" {
				return false
			}
			imgs++
		default:
			return false
		}
	}
	if imgs == 0 {
		return false
	}
	for _, s := range []*html.Node{previousElement(a), nextElement(a)} {
		if s != nil && s.DataAtom == atom.A && visibleText(textContent(s)) != "" {
			if h, _ := attr(s, "href"); h == href {
				return true
			}
		}
	}
	return false
}

// nextElement returns the sibling element after n when only whitespace text
// is between them, or nil.
func nextElement(n *html.Node) *html.Node {
	for c := n.NextSibling; c != nil; c = c.NextSibling {
		switch {
		case c.Type == html.ElementNode:
			return c
		case c.Type == html.TextNode && strings.Trim(c.Data, htmlSpace) == "":
		default:
			return nil
		}
	}
	return nil
}

// maxIconLine is the most text a line can have and take the lone icon
// before it (see joinIcons).
const maxIconLine = 80

// joinIcons puts root's paragraphs of icons (see icons) where they read as
// part of a line: paragraphs of only icons in a row become one (a row of
// social links split into tables), and a paragraph of one icon goes at the
// start of the short line of text after it (an avatar above a name, a logo
// above the publication's name), instead of standing alone as a stray mark.
func joinIcons(root *html.Node) {
	for c := root.FirstChild; c != nil; {
		next := c.NextSibling
		n := icons(c)
		if n == 0 {
			c = next
			continue
		}
		for s := nextElement(c); s != nil && icons(s) > 0; s = nextElement(c) {
			n += icons(s)
			c.AppendChild(&html.Node{Type: html.TextNode, Data: " "})
			moveChildren(s, c, nil)
			root.RemoveChild(s)
		}
		next = c.NextSibling
		if s := nextElement(c); n == 1 && s != nil && s.DataAtom == atom.P && !contains(s, atom.Img) {
			if text := visibleText(textContent(s)); text != "" && len(text) <= maxIconLine {
				first := s.FirstChild
				moveChildren(c, s, first)
				s.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, first)
				next = c.NextSibling
				root.RemoveChild(c)
			}
		}
		c = next
	}
}

// icons returns how many icons (images markIcons marked) the paragraph p
// holds when it holds nothing else but links and spans around them and
// blank text, and 0 otherwise.
func icons(p *html.Node) int {
	if p == nil || p.Type != html.ElementNode || p.DataAtom != atom.P {
		return 0
	}
	n := 0
	var walk func(*html.Node) bool
	walk = func(e *html.Node) bool {
		for c := e.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case isBlankText(c), c.Type == html.CommentNode:
			case c.Type != html.ElementNode:
				return false
			case c.DataAtom == atom.Img:
				if class, _ := attr(c, "class"); class != "email-icon" {
					return false
				}
				n++
			case c.DataAtom == atom.A, c.DataAtom == atom.Span:
				if !walk(c) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !walk(p) {
		return 0
	}
	return n
}

// moveChildren moves from's children into to, before the child before, or
// at the end when before is nil.
func moveChildren(from, to, before *html.Node) {
	for c := from.FirstChild; c != nil; c = from.FirstChild {
		from.RemoveChild(c)
		to.InsertBefore(c, before)
	}
}

// viewOnline matches the whole text of a line that only offers the email
// elsewhere: "View this email in your browser", "Open in app or view
// online".
var viewOnline = regexp.MustCompile(`(?i)^(?:(?:open in (?:the |our )?app|read online|view (?:it |this (?:email |post |newsletter )?)?(?:online|on the web|in (?:your |a |the )?browser))(?:\s*(?:or|[|·•–-])\s*)?)+$`)

// isViewOnline reports whether the block b is a line with a link that only
// offers the email elsewhere (see viewOnline).
func isViewOnline(b *html.Node) bool {
	return b.Type == html.ElementNode && b.DataAtom == atom.P && contains(b, atom.A) &&
		viewOnline.MatchString(visibleText(textContent(b)))
}

// textImages replaces each image under n that isn't an icon with its alt
// text, or removes it when it has none, with a space between that text and
// an element beside it: in the footer, a "Powered by" badge or a "Get the
// app" button reads as the quiet text around it.
func textImages(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch {
		case c.Type != html.ElementNode:
		case c.DataAtom == atom.Img:
			if class, _ := attr(c, "class"); class == "email-icon" {
				break
			}
			alt, _ := attr(c, "alt")
			alt = visibleText(alt)
			outer := c
			if n.DataAtom == atom.A && visibleText(textContent(n)) == "" && nextElement(c) == nil && previousElement(c) == nil {
				outer = n
			}
			if alt != "" {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: alt}, c)
				if s := outer.NextSibling; s != nil && s.Type == html.ElementNode {
					outer.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, s)
				}
				if s := outer.PrevSibling; s != nil && s.Type == html.ElementNode {
					outer.Parent.InsertBefore(&html.Node{Type: html.TextNode, Data: " "}, outer)
				}
			}
			n.RemoveChild(c)
		default:
			textImages(c)
		}
		c = next
	}
}
