package script

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Format string

const (
	FormatMarkdown  Format = "markdown"
	FormatDelimited Format = "delimited"
	FormatPlain     Format = "plain"
)

type Segment struct {
	ID        string
	Title     string
	RawText   string
	CleanText string
}

type Script struct {
	Title    string
	Notes    string
	Format   Format
	Segments []Segment
}

type Span struct {
	Text string
	Emph bool
}

func Load(path string) (Script, error) {
	f, err := os.Open(path)
	if err != nil {
		return Script{}, fmt.Errorf("open script %s: %w", path, err)
	}
	defer f.Close()

	sc, err := Parse(f)
	if err != nil {
		return Script{}, fmt.Errorf("parse script %s: %w", path, err)
	}
	if sc.Title == "" {
		base := filepath.Base(path)
		sc.Title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return sc, nil
}

func Parse(r io.Reader) (Script, error) {
	var lines []string
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		lines = append(lines, strings.TrimRight(scanner.Text(), "\r"))
	}
	if err := scanner.Err(); err != nil {
		return Script{}, fmt.Errorf("read script: %w", err)
	}

	var sc Script
	switch detectFormat(lines) {
	case FormatMarkdown:
		sc = parseMarkdown(lines)
	case FormatDelimited:
		sc = parseDelimited(lines)
	case FormatPlain:
		sc = parsePlain(lines)
	}

	if len(sc.Segments) == 0 {
		return Script{}, errors.New("script contains no segments")
	}

	seen := make(map[string]struct{}, len(sc.Segments))
	for _, seg := range sc.Segments {
		if err := validateID(seg.ID); err != nil {
			return Script{}, err
		}
		if _, dup := seen[seg.ID]; dup {
			return Script{}, fmt.Errorf("duplicate segment id %q", seg.ID)
		}
		seen[seg.ID] = struct{}{}
	}
	return sc, nil
}

func detectFormat(lines []string) Format {
	for _, line := range lines {
		if strings.HasPrefix(line, "### ") {
			return FormatMarkdown
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.ContainsRune(trimmed, '|') || strings.ContainsRune(trimmed, '\t') {
			return FormatDelimited
		}
	}
	return FormatPlain
}

func parseMarkdown(lines []string) Script {
	sc := Script{Format: FormatMarkdown}
	var preamble []string
	var curID, curTitle string
	var body []string

	flush := func() {
		if curID == "" {
			return
		}
		raw := joinMarkdownParagraphs(body)
		if raw == "" {
			curID, curTitle, body = "", "", nil
			return
		}
		sc.Segments = append(sc.Segments, Segment{
			ID:        curID,
			Title:     curTitle,
			RawText:   raw,
			CleanText: CleanTranscript(raw),
		})
		curID, curTitle, body = "", "", nil
	}

	for _, line := range lines {
		if strings.HasPrefix(line, "### ") {
			flush()
			curID, curTitle = splitHeading(strings.TrimSpace(line[4:]))
			continue
		}
		if strings.HasPrefix(line, "#") {
			if curID == "" && sc.Title == "" && strings.HasPrefix(line, "# ") {
				sc.Title = strings.TrimSpace(line[2:])
			}
			continue
		}
		if curID == "" {
			preamble = append(preamble, line)
			continue
		}
		body = append(body, line)
	}
	flush()

	sc.Notes = strings.TrimSpace(strings.Join(preamble, "\n"))
	return sc
}

func splitHeading(s string) (id, title string) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return "", ""
	}
	id = fields[0]
	rest := strings.TrimSpace(strings.TrimPrefix(s, id))
	rest = strings.TrimLeft(rest, "-:")
	title = strings.TrimSpace(rest)
	return id, title
}

func joinMarkdownParagraphs(lines []string) string {
	var paras []string
	var cur []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if len(cur) > 0 {
				paras = append(paras, strings.Join(cur, " "))
				cur = nil
			}
			continue
		}
		cur = append(cur, trimmed)
	}
	if len(cur) > 0 {
		paras = append(paras, strings.Join(cur, " "))
	}
	return strings.Join(paras, "\n\n")
}

func parseDelimited(lines []string) Script {
	sc := Script{Format: FormatDelimited}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		var id, text string
		if strings.ContainsRune(trimmed, '\t') {
			parts := strings.Split(trimmed, "\t")
			id = strings.TrimSpace(parts[0])
			if len(parts) >= 3 && strings.HasSuffix(strings.ToLower(strings.TrimSpace(parts[1])), ".wav") {
				text = strings.TrimSpace(strings.Join(parts[2:], " "))
			} else {
				text = strings.TrimSpace(strings.Join(parts[1:], " "))
			}
		} else if i := strings.IndexByte(trimmed, '|'); i >= 0 {
			id = strings.TrimSpace(trimmed[:i])
			text = strings.TrimSpace(trimmed[i+1:])
		} else {
			continue
		}
		if id == "" || text == "" {
			continue
		}
		sc.Segments = append(sc.Segments, Segment{
			ID:        id,
			RawText:   text,
			CleanText: CleanTranscript(text),
		})
	}
	return sc
}

func parsePlain(lines []string) Script {
	var rawLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		rawLines = append(rawLines, trimmed)
	}
	width := max(4, len(fmt.Sprintf("%d", len(rawLines))))
	sc := Script{Format: FormatPlain, Segments: make([]Segment, 0, len(rawLines))}
	for i, text := range rawLines {
		sc.Segments = append(sc.Segments, Segment{
			ID:        fmt.Sprintf("%0*d", width, i+1),
			RawText:   text,
			CleanText: CleanTranscript(text),
		})
	}
	return sc
}

func CleanTranscript(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch r {
		case '*', '_':
		case '\n', '\r', '\t':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func Spans(raw string) []Span {
	if raw == "" {
		return nil
	}
	runes := []rune(raw)
	var spans []Span
	var buf strings.Builder
	flush := func(emph bool) {
		if buf.Len() == 0 {
			return
		}
		spans = append(spans, Span{Text: buf.String(), Emph: emph})
		buf.Reset()
	}

	i := 0
	for i < len(runes) {
		if runes[i] == '*' || runes[i] == '_' {
			delim := runes[i]
			end := -1
			for j := i + 1; j < len(runes); j++ {
				if runes[j] == delim {
					end = j
					break
				}
				if runes[j] == '\n' {
					break
				}
			}
			if end > i+1 {
				flush(false)
				spans = append(spans, Span{Text: string(runes[i+1 : end]), Emph: true})
				i = end + 1
				continue
			}
		}
		buf.WriteRune(runes[i])
		i++
	}
	flush(false)
	return spans
}

func validateID(id string) error {
	if id == "" {
		return errors.New("empty segment id")
	}
	if strings.ContainsAny(id, "/\\\x00|") || id == "." || id == ".." || strings.Contains(id, "..") {
		return fmt.Errorf("invalid segment id %q", id)
	}
	return nil
}
