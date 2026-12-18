package script

import (
	"strings"
	"testing"
)

func TestParseMarkdownSectionsAndEmphasis(t *testing.T) {
	input := `# warm morning set

read naturally, easy pace.
take a breath between lines.

### S-001
Hello there. This is *really* nice, and _quite_ cozy.

### S-002 - Cafe Rain
First line of the take.
Second line continues the thought.

Second paragraph stays separated.
`
	sc, err := Parse(strings.NewReader(input))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if sc.Format != FormatMarkdown {
		t.Fatalf("got format %q, want %q", sc.Format, FormatMarkdown)
	}
	if sc.Title != "warm morning set" {
		t.Fatalf("got title %q", sc.Title)
	}
	if !strings.Contains(sc.Notes, "read naturally") {
		t.Fatalf("missing notes: %q", sc.Notes)
	}
	if len(sc.Segments) != 2 {
		t.Fatalf("got %d segments, want 2", len(sc.Segments))
	}

	s0 := sc.Segments[0]
	if s0.ID != "S-001" || s0.Title != "" {
		t.Fatalf("unexpected seg 0 header: id=%q title=%q", s0.ID, s0.Title)
	}
	if s0.CleanText != "Hello there. This is really nice, and quite cozy." {
		t.Fatalf("unexpected clean text: %q", s0.CleanText)
	}

	s1 := sc.Segments[1]
	if s1.ID != "S-002" || s1.Title != "Cafe Rain" {
		t.Fatalf("unexpected seg 1 header: id=%q title=%q", s1.ID, s1.Title)
	}
	if !strings.Contains(s1.RawText, "\n\nSecond paragraph") {
		t.Fatalf("raw text lost paragraph break: %q", s1.RawText)
	}
	if s1.CleanText != "First line of the take. Second line continues the thought. Second paragraph stays separated." {
		t.Fatalf("unexpected clean text: %q", s1.CleanText)
	}
}

func TestParseDelimitedPipeAndTSV(t *testing.T) {
	pipeIn := "# comment\nA-001|First line here.\nA-002|Second *line* here.\n"
	sc, err := Parse(strings.NewReader(pipeIn))
	if err != nil {
		t.Fatalf("Parse pipe failed: %v", err)
	}
	if sc.Format != FormatDelimited || len(sc.Segments) != 2 {
		t.Fatalf("unexpected pipe result: %+v", sc)
	}
	if sc.Segments[1].CleanText != "Second line here." {
		t.Fatalf("got %q", sc.Segments[1].CleanText)
	}

	tsvIn := "B-001\tB-001.wav\tThree column manifest row.\nB-002\tTwo column row.\n"
	sc2, err := Parse(strings.NewReader(tsvIn))
	if err != nil {
		t.Fatalf("Parse tsv failed: %v", err)
	}
	if len(sc2.Segments) != 2 {
		t.Fatalf("got %d segments", len(sc2.Segments))
	}
	if sc2.Segments[0].CleanText != "Three column manifest row." || sc2.Segments[1].CleanText != "Two column row." {
		t.Fatalf("unexpected tsv clean texts: %+v", sc2.Segments)
	}
}

func TestParsePlainAutoNumbers(t *testing.T) {
	sc, err := Parse(strings.NewReader("\nLine one.\n\nLine two.\n"))
	if err != nil {
		t.Fatalf("Parse plain failed: %v", err)
	}
	if sc.Format != FormatPlain || len(sc.Segments) != 2 {
		t.Fatalf("unexpected plain result: %+v", sc)
	}
	if sc.Segments[0].ID != "0001" || sc.Segments[1].ID != "0002" {
		t.Fatalf("unexpected ids: %+v", sc.Segments)
	}
}

func TestParseRejectsDuplicatesAndBadIDs(t *testing.T) {
	if _, err := Parse(strings.NewReader("A-1|one\nA-1|two\n")); err == nil {
		t.Fatal("expected duplicate id error")
	}
	if _, err := Parse(strings.NewReader("../escape|nope\n")); err == nil {
		t.Fatal("expected path traversal id error")
	}
	if _, err := Parse(strings.NewReader("   \n# only comments\n")); err == nil {
		t.Fatal("expected empty script error")
	}
}

func TestSpansSplitsEmphasis(t *testing.T) {
	spans := Spans("say *this* and _that_ plus *unmatched")
	want := []Span{
		{Text: "say ", Emph: false},
		{Text: "this", Emph: true},
		{Text: " and ", Emph: false},
		{Text: "that", Emph: true},
		{Text: " plus *unmatched", Emph: false},
	}
	if len(spans) != len(want) {
		t.Fatalf("got %+v, want %+v", spans, want)
	}
	for i := range want {
		if spans[i] != want[i] {
			t.Fatalf("span %d: got %+v, want %+v", i, spans[i], want[i])
		}
	}
}
