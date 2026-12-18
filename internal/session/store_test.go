package session

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pokapoka/internal/script"
)

func TestWavRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wavs", "A-001.wav")
	want := []int16{0, 1234, -5678, 32767, -32768, 42}
	if err := WriteWav(path, 48000, want); err != nil {
		t.Fatalf("WriteWav failed: %v", err)
	}
	rate, got, err := ReadWav(path)
	if err != nil {
		t.Fatalf("ReadWav failed: %v", err)
	}
	if rate != 48000 {
		t.Fatalf("got rate %d, want 48000", rate)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("samples mismatch: got %v, want %v", got, want)
	}
}

func TestStoreSaveResumeAndMultiSessionManifest(t *testing.T) {
	dir := t.TempDir()
	sessionA := []script.Segment{
		{ID: "A-001", CleanText: "First line."},
		{ID: "A-002", CleanText: "Second line."},
		{ID: "A-003", CleanText: "Third line."},
	}
	st, err := Open(dir, sessionA)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	pcm := []int16{100, -100, 200, -200}
	if err := st.SaveTake("A-001", 48000, pcm, "First line.", TakeMeta{DurationSec: 1.2, PeakDB: -8}, false); err != nil {
		t.Fatalf("SaveTake A-001: %v", err)
	}
	if err := st.SaveTake("A-002", 48000, pcm, "Second line.", TakeMeta{DurationSec: 1.5, PeakDB: -6}, true); err != nil {
		t.Fatalf("SaveTake A-002 flagged: %v", err)
	}

	rawCSV, err := os.ReadFile(filepath.Join(dir, "metadata.csv"))
	if err != nil {
		t.Fatalf("read metadata.csv: %v", err)
	}
	if string(rawCSV) != "A-001|First line.\n" {
		t.Fatalf("flagged take leaked into metadata.csv: %q", string(rawCSV))
	}

	flaggedRaw, err := os.ReadFile(filepath.Join(dir, "flagged.tsv"))
	if err != nil {
		t.Fatalf("expected flagged.tsv: %v", err)
	}
	if !strings.Contains(string(flaggedRaw), "A-002\tSecond line.") {
		t.Fatalf("unexpected flagged.tsv: %q", string(flaggedRaw))
	}

	reopened, err := Open(dir, sessionA)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if got := reopened.ResumeIndex(); got != 2 {
		t.Fatalf("ResumeIndex got %d, want 2 (A-003)", got)
	}

	if err := reopened.UpdateTranscript("A-002", "Second line, corrected."); err != nil {
		t.Fatalf("UpdateTranscript failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "flagged.tsv")); !os.IsNotExist(err) {
		t.Fatalf("expected flagged.tsv removed once resolved, err=%v", err)
	}

	sessionB := []script.Segment{
		{ID: "B-001", CleanText: "Next session line."},
	}
	stB, err := Open(dir, sessionB)
	if err != nil {
		t.Fatalf("Open session B: %v", err)
	}
	if err := stB.SaveTake("B-001", 48000, pcm, "Next session line.", TakeMeta{DurationSec: 1.0, PeakDB: -10}, false); err != nil {
		t.Fatalf("SaveTake B-001: %v", err)
	}

	finalCSV, err := os.ReadFile(filepath.Join(dir, "metadata.csv"))
	if err != nil {
		t.Fatalf("read final metadata.csv: %v", err)
	}
	wantCSV := "A-001|First line.\nA-002|Second line, corrected.\nB-001|Next session line.\n"
	if string(finalCSV) != wantCSV {
		t.Fatalf("final metadata.csv:\ngot:\n%s\nwant:\n%s", string(finalCSV), wantCSV)
	}
}
