package htmlscan

import (
	"testing"
)

func parse(t *testing.T, html string) *Node {
	t.Helper()
	doc, err := Parse([]byte(html))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestParseNestedStructure(t *testing.T) {
	doc := parse(t, `<html><body><div class="a"><p>hello <b>world</b></p></div></body></html>`)
	div := ByClass(doc, "a")
	if div == nil || div.Data != "div" {
		t.Fatal("div not found")
	}
	if got := Text(div); got != "hello world" {
		t.Fatalf("text = %q", got)
	}
}

func TestEntitiesDecoded(t *testing.T) {
	doc := parse(t, `<a href="x?a=1&amp;b=2">AT&amp;T &lt;hi&gt; &#169;</a>`)
	a := Tag(doc, "a")
	if got := Attr(a, "href"); got != "x?a=1&b=2" {
		t.Fatalf("href = %q", got)
	}
	if got := Text(doc); got != "AT&T <hi> ©" {
		t.Fatalf("text = %q", got)
	}
}

func TestVoidAndRawElements(t *testing.T) {
	doc := parse(t, `<div>a<br>b<script>if (a < b) { c(); }</script><style>.x{}</style></div>`)
	if got := Text(doc); got != "ab" {
		t.Fatalf("flat text = %q", got)
	}
	if got := BlockText(doc); got != "a\nb" {
		t.Fatalf("block text = %q", got)
	}
}

func TestCloseTagNesting(t *testing.T) {
	doc := parse(t, `<ul><li>one</li><li>two</li></ul>`)
	items := Nodes(doc, func(n *Node) bool { return n.Data == "li" })
	if len(items) != 2 || Text(items[0]) != "one" || Text(items[1]) != "two" {
		t.Fatalf("items = %d", len(items))
	}
}

func TestFindByIDTagClass(t *testing.T) {
	doc := parse(t, `<span id="x" class="a b">v</span><span class="b">w</span>`)
	if Text(ByID(doc, "x")) != "v" {
		t.Fatal("by id")
	}
	if Find(doc, "span", "b") == nil {
		t.Fatal("find")
	}
}

func TestSiblingAndParent(t *testing.T) {
	doc := parse(t, `<div><h6>Label</h6><p>value</p></div>`)
	h := Tag(doc, "h6")
	var sibling *Node
	for s := h.NextSibling; s != nil; s = s.NextSibling {
		if s.Type == ElementNode {
			sibling = s
			break
		}
	}
	if sibling == nil || sibling.Data != "p" || Text(sibling) != "value" {
		t.Fatal("sibling")
	}
	if h.Parent == nil || h.Parent.Data != "div" {
		t.Fatal("parent")
	}
}

func TestUnclosedAndMalformed(t *testing.T) {
	doc := parse(t, `<div><p>open`)
	if Text(doc) != "open" {
		t.Fatalf("text = %q", Text(doc))
	}
	unquoted := parse(t, `<input type=text value=x><span>after</span>`)
	input := Tag(unquoted, "input")
	if Attr(input, "value") != "x" || Text(unquoted) != "after" {
		t.Fatalf("unquoted attr: %q %q", Attr(input, "value"), Text(unquoted))
	}
}

func TestSelfClosingAndUppercase(t *testing.T) {
	doc := parse(t, `<DIV CLASS="Box"><BR/>text</DIV>`)
	if ByClass(doc, "Box") == nil {
		t.Fatal("uppercase class lookup")
	}
	if got := Text(doc); got != "text" {
		t.Fatalf("text = %q", got)
	}
}

func TestQuotedAttributeWithGtAndSlash(t *testing.T) {
	doc := parse(t, `<a href="x?a=1&gt;b=2">link</a><a href="/jobs/x/">slash</a>`)
	links := Nodes(doc, func(n *Node) bool { return n.Data == "a" })
	if len(links) != 2 {
		t.Fatalf("links = %d", len(links))
	}
	if got := Attr(links[1], "href"); got != "/jobs/x/" {
		t.Fatalf("trailing slash href = %q", got)
	}
	if Text(links[0]) != "link" || Text(links[1]) != "slash" {
		t.Fatalf("text: %q %q", Text(links[0]), Text(links[1]))
	}
}

func TestUnquotedAttributeKeepsSlash(t *testing.T) {
	doc := parse(t, `<a href=/jobs/view>x</a>`)
	if got := Attr(Tag(doc, "a"), "href"); got != "/jobs/view" {
		t.Fatalf("unquoted href = %q", got)
	}
}

func TestUnicodeWhitespaceCollapses(t *testing.T) {
	doc := parse(t, `<span>work</span><span>&nbsp;from home</span>`)
	if got := Text(doc); got != "work from home" {
		t.Fatalf("text = %q", got)
	}
}

func TestQuoteInsideUnquotedValueDoesNotSwallow(t *testing.T) {
	doc := parse(t, `<a title=It's><span>after</span></a>`)
	if Text(doc) != "after" {
		t.Fatalf("text = %q", Text(doc))
	}
	doc2 := parse(t, `<a href = "x?a=1&gt;b=2">link</a> <p>end</p>`)
	if Attr(Tag(doc2, "a"), "href") != "x?a=1>b=2" || Text(doc2) != "link end" {
		t.Fatalf("spaced equals: %q %q", Attr(Tag(doc2, "a"), "href"), Text(doc2))
	}
}
