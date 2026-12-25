// Package htmlscan provides narrow, allocation-light HTML scanning primitives:
// a fast byte-level parser plus tag/class/id search and normalized text extraction.
// Unlike x/net/html it parses directly from bytes without copying the input into a
// string first and skips the HTML5 tree-construction state machine, which is the
// dominant cost of a full spec-compliant parse. It is meant for well-formed public
// markup (job boards, guest APIs), not arbitrary hostile HTML.
package htmlscan

import (
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

type NodeType int

const (
	DocumentNode NodeType = iota
	ElementNode
	TextNode
)

type Attribute struct {
	Key string
	Val string
}

type Node struct {
	Type        NodeType
	Data        string
	Attr        []Attribute
	Parent      *Node
	FirstChild  *Node
	NextSibling *Node
}

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var rawTextElements = map[string]bool{"script": true, "style": true, "textarea": true, "title": true}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// byteString references the input bytes without copying. Nodes hold substrings
// of the original document, so the input must not be mutated after parsing;
// retaining it is already the common case because extracted text shares it.
func byteString(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

func lowerASCII(s string) string {
	hasUpper := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			hasUpper = true
			break
		}
	}
	if !hasUpper {
		return s
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// Parse parses HTML from bytes without copying the input into a string.
// The returned tree mirrors the shape of golang.org/x/net/html nodes closely
// enough for scanning: elements nest by explicit close tags, void elements never
// have children, and script/style content is raw text.
type parser struct {
	chunks [][]Node
	used   int
	intern map[string]string
}

const nodeChunk = 256

func (p *parser) alloc() *Node {
	if len(p.chunks) == 0 || p.used == nodeChunk {
		p.chunks = append(p.chunks, make([]Node, nodeChunk))
		p.used = 0
	}
	node := &p.chunks[len(p.chunks)-1][p.used]
	p.used++
	return node
}

// share interns repeated strings such as tag names and attribute keys so one
// copy serves every element in the document.
func (p *parser) share(s string) string {
	if interned, ok := p.intern[s]; ok {
		return interned
	}
	p.intern[s] = s
	return s
}

func Parse(b []byte) (*Node, error) {
	p := &parser{intern: make(map[string]string, 32)}
	doc := p.alloc()
	doc.Type = DocumentNode
	current := doc
	pos := 0
	n := len(b)
	for pos < n {
		if b[pos] != '<' {
			start := pos
			for pos < n && b[pos] != '<' {
				pos++
			}
			p.appendText(current, b[start:pos])
			continue
		}
		if pos+1 >= n {
			p.appendText(current, b[pos:])
			break
		}
		switch b[pos+1] {
		case '!':
			// comment or doctype: skip to '>'
			end := pos + 2
			if pos+3 < n && b[pos+2] == '-' && b[pos+3] == '-' {
				end = indexBytes(b, []byte("-->"), pos+4)
				if end < 0 {
					pos = n
					continue
				}
				pos = end + 3
				continue
			}
			for end < n && b[end] != '>' {
				end++
			}
			pos = end + 1
			continue
		case '?':
			end := pos + 2
			for end < n && b[end] != '>' {
				end++
			}
			pos = end + 1
			continue
		case '/':
			// close tag
			end := pos + 2
			for end < n && b[end] != '>' {
				end++
			}
			name := ""
			if end > pos+2 {
				fields := strings.Fields(string(b[pos+2 : end]))
				if len(fields) > 0 {
					name = lowerASCII(fields[0])
				}
			}
			pos = end + 1
			if name == "" {
				continue
			}
			// walk up to matching open element
			for node := current; node != nil && node != doc; node = node.Parent {
				if node.Data == name {
					current = node.Parent
					break
				}
			}
			continue
		}
		if !isASCIILetter(b[pos+1]) {
			// stray '<', treat as text
			p.appendText(current, b[pos:pos+1])
			pos++
			continue
		}
		// open tag: scan for '>' respecting quoted attribute values
		end := pos + 1
		var quote byte
		for end < n {
			c := b[end]
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				// a quote only opens a quoted section at the start of an
				// attribute value; elsewhere (unquoted values, tag or attribute
				// names) it is an ordinary character.
				k := end - 1
				for k > pos && isSpace(b[k]) {
					k--
				}
				if b[k] == '=' {
					quote = c
				}
			case c == '>':
				goto tagScanned
			}
			end++
		}
	tagScanned:
		selfClosing := false
		tagEnd := end
		if end > pos+1 && b[end-1] == '/' {
			selfClosing = true
			tagEnd = end - 1
		}
		inside := b[pos+1 : tagEnd]
		name, attrs := p.parseTag(inside)
		pos = end + 1
		if name == "" {
			continue
		}
		elem := p.alloc()
		elem.Type = ElementNode
		elem.Data = p.share(name)
		elem.Attr = attrs
		elem.Parent = current
		appendChild(current, elem)
		if selfClosing || voidElements[name] {
			continue
		}
		if rawTextElements[name] {
			// consume raw text until matching close tag
			closeTag := []byte("</" + name)
			idx := indexClose(b, closeTag, pos)
			if idx < 0 {
				p.appendText(elem, b[pos:])
				pos = n
				continue
			}
			p.appendText(elem, b[pos:idx])
			pos = idx
			continue
		}
		current = elem
	}
	return doc, nil
}

func indexBytes(b, sep []byte, from int) int {
	for i := from; i+len(sep) <= len(b); i++ {
		match := true
		for j := range sep {
			if b[i+j] != sep[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// indexClose finds a close tag case-insensitively.
func indexClose(b, closeTag []byte, from int) int {
	need := len(closeTag)
	for i := from; i+need < len(b); i++ {
		match := true
		for j := 0; j < need; j++ {
			c := b[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			if c != closeTag[j] {
				match = false
				break
			}
		}
		if match {
			// next char must be whitespace, '/', or '>'
			if nc := b[i+need]; nc == '>' || nc == '/' || isSpace(nc) {
				return i
			}
		}
	}
	return -1
}

func appendChild(parent, child *Node) {
	if parent.FirstChild == nil {
		parent.FirstChild = child
		return
	}
	last := parent.FirstChild
	for last.NextSibling != nil {
		last = last.NextSibling
	}
	last.NextSibling = child
}

func (p *parser) appendText(parent *Node, data []byte) {
	if len(data) == 0 {
		return
	}
	text := decodeEntities(byteString(data))
	if text == "" {
		return
	}
	node := p.alloc()
	node.Type = TextNode
	node.Data = text
	node.Parent = parent
	appendChild(parent, node)
}

func (p *parser) parseTag(inside []byte) (string, []Attribute) {
	pos := 0
	n := len(inside)
	start := pos
	for pos < n && !isSpace(inside[pos]) && inside[pos] != '/' {
		pos++
	}
	name := lowerASCII(byteString(inside[start:pos]))
	var attrs []Attribute
	for pos < n {
		for pos < n && isSpace(inside[pos]) {
			pos++
		}
		if pos >= n || inside[pos] == '/' {
			break
		}
		keyStart := pos
		for pos < n && !isSpace(inside[pos]) && inside[pos] != '=' && inside[pos] != '/' {
			pos++
		}
		key := lowerASCII(byteString(inside[keyStart:pos]))
		for pos < n && isSpace(inside[pos]) {
			pos++
		}
		value := ""
		if pos < n && inside[pos] == '=' {
			pos++
			for pos < n && isSpace(inside[pos]) {
				pos++
			}
			if pos < n && (inside[pos] == '"' || inside[pos] == '\'') {
				quote := inside[pos]
				pos++
				valStart := pos
				for pos < n && inside[pos] != quote {
					pos++
				}
				value = byteString(inside[valStart:pos])
				if pos < n {
					pos++
				}
			} else {
				valStart := pos
				for pos < n && !isSpace(inside[pos]) {
					pos++
				}
				value = byteString(inside[valStart:pos])
			}
		}
		if key != "" {
			attrs = append(attrs, Attribute{Key: p.share(key), Val: decodeEntities(value)})
		}
	}
	return name, attrs
}

// decodeEntities decodes the small set of HTML entities that appear in real
// board markup: the five named XML entities, common typographic entities, and
// numeric character references. Inputs without '&' return unchanged.
func decodeEntities(s string) string {
	idx := strings.IndexByte(s, '&')
	if idx < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	b.WriteString(s[:idx])
	for i := idx; i < len(s); {
		if s[i] != '&' {
			b.WriteByte(s[i])
			i++
			continue
		}
		end := strings.IndexByte(s[i:], ';')
		if end < 0 || end > 32 {
			b.WriteByte(s[i])
			i++
			continue
		}
		entity := s[i+1 : i+end]
		repl, ok := entityText(entity)
		if !ok {
			b.WriteByte(s[i])
			i++
			continue
		}
		b.WriteString(repl)
		i += end + 1
	}
	return b.String()
}

func entityText(entity string) (string, bool) {
	switch entity {
	case "amp":
		return "&", true
	case "lt":
		return "<", true
	case "gt":
		return ">", true
	case "quot":
		return "\"", true
	case "apos", "#39":
		return "'", true
	case "nbsp":
		return "\u00a0", true
	case "mdash":
		return "\u2014", true
	case "ndash":
		return "\u2013", true
	case "lsquo":
		return "\u2018", true
	case "rsquo":
		return "\u2019", true
	case "ldquo":
		return "\u201c", true
	case "rdquo":
		return "\u201d", true
	case "hellip":
		return "\u2026", true
	case "middot":
		return "\u00b7", true
	case "bull":
		return "\u2022", true
	case "copy":
		return "\u00a9", true
	case "reg":
		return "\u00ae", true
	case "trade":
		return "\u2122", true
	case "deg":
		return "\u00b0", true
	case "plusmn":
		return "\u00b1", true
	case "times":
		return "\u00d7", true
	case "divide":
		return "\u00f7", true
	case "euro":
		return "\u20ac", true
	case "pound":
		return "\u00a3", true
	case "yen":
		return "\u00a5", true
	case "cent":
		return "\u00a2", true
	}
	if len(entity) > 1 && entity[0] == '#' {
		hex := false
		digits := entity[1:]
		if digits != "" && (digits[0] == 'x' || digits[0] == 'X') {
			hex = true
			digits = digits[1:]
		}
		if digits == "" {
			return "", false
		}
		value := 0
		for _, c := range digits {
			var d int
			switch {
			case c >= '0' && c <= '9':
				d = int(c - '0')
			case hex && c >= 'a' && c <= 'f':
				d = int(c-'a') + 10
			case hex && c >= 'A' && c <= 'F':
				d = int(c-'A') + 10
			default:
				return "", false
			}
			value = value*map[bool]int{true: 16, false: 10}[hex] + d
			if value > 0x10FFFF {
				return "", false
			}
		}
		return string(rune(value)), true
	}
	return "", false
}

// Attr returns the trimmed value of the given attribute, or "".
func Attr(n *Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

// HasClass reports whether the node's class attribute contains the given token.
func HasClass(n *Node, class string) bool {
	if n == nil {
		return false
	}
	for _, a := range n.Attr {
		if a.Key != "class" {
			continue
		}
		for _, token := range strings.Fields(a.Val) {
			if token == class {
				return true
			}
		}
	}
	return false
}

// EachDescendant iterates descendants of root in document order (preorder),
// calling fn for each element. Returning false from fn stops iteration.
func EachDescendant(root *Node, fn func(*Node) bool) {
	if root == nil {
		return
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != ElementNode {
			continue
		}
		if !fn(child) {
			return
		}
		if !eachDescendant(child, fn) {
			return
		}
	}
}

func eachDescendant(node *Node, fn func(*Node) bool) bool {
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != ElementNode {
			continue
		}
		if !fn(child) {
			return false
		}
		if !eachDescendant(child, fn) {
			return false
		}
	}
	return true
}

// Nodes returns all descendant elements matching fn in document order.
func Nodes(root *Node, match func(*Node) bool) []*Node {
	var found []*Node
	EachDescendant(root, func(n *Node) bool {
		if match(n) {
			found = append(found, n)
		}
		return true
	})
	return found
}

// First returns the first descendant element matching fn in document order.
func First(root *Node, match func(*Node) bool) *Node {
	var found *Node
	EachDescendant(root, func(n *Node) bool {
		if match(n) {
			found = n
			return false
		}
		return true
	})
	return found
}

// Tag returns the first descendant element with the given tag name.
func Tag(root *Node, name string) *Node {
	return First(root, func(n *Node) bool { return n.Data == name })
}

// ByClass returns the first descendant element carrying the given class token.
func ByClass(root *Node, class string) *Node {
	return First(root, func(n *Node) bool { return HasClass(n, class) })
}

// ByID returns the first descendant element with the given id.
func ByID(root *Node, id string) *Node {
	return First(root, func(n *Node) bool { return Attr(n, "id") == id })
}

// Find returns the first descendant element matching tag and class; an empty
// tag or class matches anything.
func Find(root *Node, tag, class string) *Node {
	return First(root, func(n *Node) bool {
		return (tag == "" || n.Data == tag) && (class == "" || HasClass(n, class))
	})
}

var blockElements = map[string]bool{
	"p": true, "div": true, "br": true, "li": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"section": true, "tr": true, "ul": true, "ol": true,
}

type textState struct {
	b       strings.Builder
	pending bool
	started bool
}

func (t *textState) write(s string) {
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			if t.started {
				t.pending = true
			}
			i += size
			continue
		}
		if t.pending {
			t.b.WriteByte(' ')
			t.pending = false
		}
		start := i
		for i < len(s) {
			r, size = utf8.DecodeRuneInString(s[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += size
		}
		t.b.WriteString(s[start:i])
		t.started = true
	}
}

func (t *textState) newline() {
	t.b.WriteByte('\n')
	t.pending = false
	t.started = false
}

// Text returns the flat normalized text content of a node: all descendant text
// concatenated with whitespace runs collapsed to single spaces. Script and style
// content is excluded. Allocation-light: one builder for the whole subtree.
func Text(n *Node) string {
	if n == nil {
		return ""
	}
	var t textState
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Type == TextNode {
			t.write(node.Data)
			return
		}
		if node.Type == ElementNode && (node.Data == "script" || node.Data == "style") {
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return strings.TrimSpace(t.b.String())
}

// BlockText returns normalized text with line breaks at block element
// boundaries (p, div, li, headings, section, br), empty lines dropped.
func BlockText(n *Node) string {
	if n == nil {
		return ""
	}
	var t textState
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Type == TextNode {
			t.write(node.Data)
			return
		}
		if node.Type == ElementNode && (node.Data == "script" || node.Data == "style") {
			return
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.Type == ElementNode && blockElements[node.Data] {
			t.newline()
		}
	}
	walk(n)
	lines := strings.Split(t.b.String(), "\n")
	out := lines[:0]
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
