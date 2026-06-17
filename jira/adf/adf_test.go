package adf

import (
	"encoding/json"
	"fmt"
	"testing"
)

func ExampleDoc() {
	doc := Doc(
		Paragraph(Text("See "), Link("https://example.com", Text("the docs"))),
	)
	b, _ := json.Marshal(doc)
	fmt.Println(string(b))
	// Output: {"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"See "},{"type":"text","text":"the docs","marks":[{"type":"link","attrs":{"href":"https://example.com"}}]}]}],"version":1}
}

func TestDocMarshal(t *testing.T) {
	doc := Doc(
		Paragraph(
			Text("Hi "),
			Strong(Text("bold")),
		),
	)
	got, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hi "},{"type":"text","text":"bold","marks":[{"type":"strong"}]}]}],"version":1}`
	if string(got) != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}

func TestMarksCompose(t *testing.T) {
	n := Link("https://x", Strong(Em(Text("x"))))
	if len(n.Marks) != 3 {
		t.Fatalf("got %d marks, want 3", len(n.Marks))
	}
	want := []string{"em", "strong", "link"}
	for i, m := range n.Marks {
		if m.Type != want[i] {
			t.Errorf("mark[%d] = %q, want %q", i, m.Type, want[i])
		}
	}
}

// TestMarkCopySemantics ensures wrapping a shared node with different marks
// does not let the derivations corrupt each other's mark slice.
func TestMarkCopySemantics(t *testing.T) {
	base := Strong(Text("x"))
	a := Em(base)
	b := Code(base)
	if len(base.Marks) != 1 {
		t.Errorf("base mutated: %d marks", len(base.Marks))
	}
	if len(a.Marks) != 2 || a.Marks[1].Type != "em" {
		t.Errorf("a marks = %+v", a.Marks)
	}
	if len(b.Marks) != 2 || b.Marks[1].Type != "code" {
		t.Errorf("b marks = %+v", b.Marks)
	}
}

func TestLeafNodesOmitEmpty(t *testing.T) {
	got, _ := json.Marshal(Rule())
	if string(got) != `{"type":"rule"}` {
		t.Errorf("rule = %s", got)
	}
	got, _ = json.Marshal(Heading(2, Text("Title")))
	want := `{"type":"heading","content":[{"type":"text","text":"Title"}],"attrs":{"level":2}}`
	if string(got) != want {
		t.Errorf("\n got: %s\nwant: %s", got, want)
	}
}
