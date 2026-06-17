// Package adf builds Atlassian Document Format documents — the rich-text
// format Jira uses for issue descriptions, comment bodies, and similar
// fields. The OpenAPI spec leaves those fields untyped (any /
// map[string]any), so construct an [Node] here and assign it:
//
//	body := adf.Doc(
//		adf.Paragraph(
//			adf.Text("Shipped "),
//			adf.Strong(adf.Text("v1.0")),
//			adf.Text(" — see "),
//			adf.Link("https://example.com", adf.Text("the notes")),
//			adf.Text("."),
//		),
//		adf.BulletList(
//			adf.ListItem(adf.Paragraph(adf.Text("fast"))),
//			adf.ListItem(adf.Paragraph(adf.Text("typed"))),
//		),
//	)
//	comment := jira.Comment{Body: body}
//
// An [Node] marshals straight to ADF JSON, so assigning one to an any-typed
// field produces a valid document. Node types this package does not model
// can be built with [Raw].
package adf

// Node is a single ADF node (a document, block, or inline node). Build nodes
// with the constructors rather than by hand; the zero value is not valid ADF.
type Node struct {
	Type    string         `json:"type"`
	Content []Node         `json:"content,omitempty"`
	Text    string         `json:"text,omitempty"`
	Marks   []Mark         `json:"marks,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Version int            `json:"version,omitempty"`
}

// Mark is an inline formatting mark applied to a text node (strong, em, link…).
type Mark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

// withMark returns a copy of n with m appended to its marks.
func (n Node) withMark(m Mark) Node {
	marks := make([]Mark, len(n.Marks), len(n.Marks)+1)
	copy(marks, n.Marks)
	n.Marks = append(marks, m)
	return n
}

// WithAttrs returns a copy of n with attrs set, for customizing a node beyond
// what its constructor exposes.
func (n Node) WithAttrs(attrs map[string]any) Node {
	n.Attrs = attrs
	return n
}

// Doc is the top-level document. Its children are block-level nodes.
func Doc(blocks ...Node) Node {
	return Node{Type: "doc", Version: 1, Content: blocks}
}

// Raw builds a node of an arbitrary type — an escape hatch for ADF nodes this
// package does not model. Set attributes with [Node.WithAttrs].
func Raw(nodeType string, content ...Node) Node {
	return Node{Type: nodeType, Content: content}
}

// --- block nodes ---

// Paragraph is a block of inline content.
func Paragraph(inline ...Node) Node {
	return Node{Type: "paragraph", Content: inline}
}

// Heading is a heading of the given level (1–6).
func Heading(level int, inline ...Node) Node {
	return Node{Type: "heading", Attrs: map[string]any{"level": level}, Content: inline}
}

// BulletList is an unordered list of [ListItem] nodes.
func BulletList(items ...Node) Node {
	return Node{Type: "bulletList", Content: items}
}

// OrderedList is a numbered list of [ListItem] nodes.
func OrderedList(items ...Node) Node {
	return Node{Type: "orderedList", Content: items}
}

// ListItem is one item of a bullet or ordered list; its children are blocks.
func ListItem(blocks ...Node) Node {
	return Node{Type: "listItem", Content: blocks}
}

// CodeBlock is a preformatted code block. An empty language is allowed.
func CodeBlock(language, code string) Node {
	n := Node{Type: "codeBlock", Content: []Node{Text(code)}}
	if language != "" {
		n.Attrs = map[string]any{"language": language}
	}
	return n
}

// Blockquote is a quoted block; its children are blocks.
func Blockquote(blocks ...Node) Node {
	return Node{Type: "blockquote", Content: blocks}
}

// Panel is a callout block. panelType is one of info, note, warning, success,
// or error.
func Panel(panelType string, blocks ...Node) Node {
	return Node{Type: "panel", Attrs: map[string]any{"panelType": panelType}, Content: blocks}
}

// Rule is a horizontal divider.
func Rule() Node { return Node{Type: "rule"} }

// --- inline nodes ---

// Text is a plain text inline node. Apply marks by wrapping it, e.g.
// Strong(Text("hi")).
func Text(s string) Node {
	return Node{Type: "text", Text: s}
}

// HardBreak is an inline line break.
func HardBreak() Node { return Node{Type: "hardBreak"} }

// Mention is an inline @-mention of the account with the given id; text is the
// rendered display text (e.g. "@Jane").
func Mention(accountID, text string) Node {
	return Node{Type: "mention", Attrs: map[string]any{"id": accountID, "text": text}}
}

// Emoji is an inline emoji referenced by its short name (e.g. ":smile:").
func Emoji(shortName string) Node {
	return Node{Type: "emoji", Attrs: map[string]any{"shortName": shortName}}
}

// --- marks (wrap a text node) ---

// Strong applies bold to a text node.
func Strong(n Node) Node { return n.withMark(Mark{Type: "strong"}) }

// Em applies italics to a text node.
func Em(n Node) Node { return n.withMark(Mark{Type: "em"}) }

// Code applies inline-code styling to a text node.
func Code(n Node) Node { return n.withMark(Mark{Type: "code"}) }

// Strike applies strikethrough to a text node.
func Strike(n Node) Node { return n.withMark(Mark{Type: "strike"}) }

// Underline underlines a text node.
func Underline(n Node) Node { return n.withMark(Mark{Type: "underline"}) }

// Subscript renders a text node as subscript.
func Subscript(n Node) Node {
	return n.withMark(Mark{Type: "subsup", Attrs: map[string]any{"type": "sub"}})
}

// Superscript renders a text node as superscript.
func Superscript(n Node) Node {
	return n.withMark(Mark{Type: "subsup", Attrs: map[string]any{"type": "sup"}})
}

// TextColor applies a hex color (e.g. "#ff0000") to a text node.
func TextColor(hex string, n Node) Node {
	return n.withMark(Mark{Type: "textColor", Attrs: map[string]any{"color": hex}})
}

// Link turns a text node into a hyperlink to href.
func Link(href string, n Node) Node {
	return n.withMark(Mark{Type: "link", Attrs: map[string]any{"href": href}})
}
