package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"pokapoka/internal/script"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusKept    Status = "kept"
	StatusFlagged Status = "flagged"
	StatusSkipped Status = "skipped"
)

type TakeMeta struct {
	DurationSec float64 `json:"duration_sec"`
	PeakDB      float64 `json:"peak_db"`
	Clipped     bool    `json:"clipped"`
}

type Entry struct {
	Status     Status   `json:"status"`
	Transcript string   `json:"transcript"`
	Meta       TakeMeta `json:"meta"`
}

type persistedState struct {
	Entries map[string]Entry `json:"entries"`
}

type Store struct {
	dir      string
	segments []script.Segment
	entries  map[string]Entry
}

func Open(dir string, segments []script.Segment) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "wavs"), 0o755); err != nil {
		return nil, fmt.Errorf("create output dirs: %w", err)
	}

	st := &Store{
		dir:      dir,
		segments: segments,
		entries:  make(map[string]Entry),
	}

	if err := st.loadState(); err != nil {
		return nil, err
	}
	if err := st.reconcileManifest(); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) WavPath(id string) string {
	return filepath.Join(s.dir, "wavs", id+".wav")
}

func (s *Store) Entry(id string) Entry {
	if e, ok := s.entries[id]; ok {
		return e
	}
	return Entry{Status: StatusPending}
}

func (s *Store) HasWav(id string) bool {
	_, err := os.Stat(s.WavPath(id))
	return err == nil
}

func (s *Store) ReadTake(id string) (int, []int16, error) {
	return ReadWav(s.WavPath(id))
}

func (s *Store) SaveTake(id string, sampleRate int, samples []int16, transcript string, meta TakeMeta, deviated bool) error {
	if err := WriteWav(s.WavPath(id), sampleRate, samples); err != nil {
		return err
	}
	status := StatusKept
	if deviated {
		status = StatusFlagged
	}
	s.entries[id] = Entry{
		Status:     status,
		Transcript: sanitizeManifestText(transcript),
		Meta:       meta,
	}
	return s.flush()
}

func (s *Store) UpdateTranscript(id, transcript string) error {
	e := s.Entry(id)
	if !s.HasWav(id) {
		return fmt.Errorf("cannot update transcript for %s: no wav recorded", id)
	}
	e.Transcript = sanitizeManifestText(transcript)
	e.Status = StatusKept
	s.entries[id] = e
	return s.flush()
}

func (s *Store) FlagTake(id, transcript string) error {
	e := s.Entry(id)
	if !s.HasWav(id) {
		return fmt.Errorf("cannot flag %s: no wav recorded", id)
	}
	if transcript != "" {
		e.Transcript = sanitizeManifestText(transcript)
	}
	e.Status = StatusFlagged
	s.entries[id] = e
	return s.flush()
}

func (s *Store) Skip(id string) error {
	e := s.Entry(id)
	e.Status = StatusSkipped
	s.entries[id] = e
	return s.flush()
}

func (s *Store) Counts() (kept, flagged, skipped, total int) {
	total = len(s.segments)
	for _, seg := range s.segments {
		switch s.Entry(seg.ID).Status {
		case StatusKept:
			kept++
		case StatusFlagged:
			flagged++
		case StatusSkipped:
			skipped++
		}
	}
	return kept, flagged, skipped, total
}

func (s *Store) DurationSec() float64 {
	var total float64
	for _, seg := range s.segments {
		e := s.Entry(seg.ID)
		if e.Status == StatusKept || e.Status == StatusFlagged {
			total += e.Meta.DurationSec
		}
	}
	return total
}

func (s *Store) ResumeIndex() int {
	for i, seg := range s.segments {
		if s.Entry(seg.ID).Status == StatusPending {
			return i
		}
	}
	for i, seg := range s.segments {
		if s.Entry(seg.ID).Status == StatusFlagged {
			return i
		}
	}
	return 0
}

func (s *Store) NextActionable(from int) int {
	n := len(s.segments)
	if n == 0 {
		return 0
	}
	for offset := 1; offset <= n; offset++ {
		idx := (from + offset) % n
		st := s.Entry(s.segments[idx].ID).Status
		if st == StatusPending || st == StatusFlagged {
			return idx
		}
	}
	return from
}

func (s *Store) statePath() string {
	return filepath.Join(s.dir, ".pokapoka-state.json")
}

func (s *Store) manifestPath() string {
	return filepath.Join(s.dir, "metadata.csv")
}

func (s *Store) flaggedPath() string {
	return filepath.Join(s.dir, "flagged.tsv")
}

func (s *Store) loadState() error {
	data, err := os.ReadFile(s.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read state: %w", err)
	}
	var ps persistedState
	if err := json.Unmarshal(data, &ps); err != nil {
		return fmt.Errorf("decode state: %w", err)
	}
	if ps.Entries != nil {
		s.entries = ps.Entries
	}
	return nil
}

func (s *Store) reconcileManifest() error {
	rows, err := readManifest(s.manifestPath())
	if err != nil {
		return err
	}
	for _, row := range rows {
		if _, exists := s.entries[row.id]; !exists && s.HasWav(row.id) {
			s.entries[row.id] = Entry{
				Status:     StatusKept,
				Transcript: row.text,
			}
		}
	}
	return nil
}

func (s *Store) flush() error {
	if err := s.writeState(); err != nil {
		return err
	}
	if err := s.writeManifest(); err != nil {
		return err
	}
	return s.writeFlagged()
}

func (s *Store) writeState() error {
	data, err := json.MarshalIndent(persistedState{Entries: s.entries}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	data = append(data, '\n')
	return writeAtomic(s.statePath(), data)
}

type manifestRow struct {
	id   string
	text string
}

func readManifest(path string) ([]manifestRow, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open metadata.csv: %w", err)
	}
	defer f.Close()

	var rows []manifestRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			continue
		}
		id, text, ok := strings.Cut(line, "|")
		if !ok || id == "" {
			continue
		}
		rows = append(rows, manifestRow{id: id, text: text})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read metadata.csv: %w", err)
	}
	return rows, nil
}

func (s *Store) writeManifest() error {
	existing, err := readManifest(s.manifestPath())
	if err != nil {
		return err
	}

	pos := make(map[string]int, len(existing))
	for i, row := range existing {
		pos[row.id] = i
	}

	dropped := make(map[string]bool)
	for _, seg := range s.segments {
		e := s.Entry(seg.ID)
		if e.Status == StatusKept {
			text := e.Transcript
			if text == "" {
				text = sanitizeManifestText(seg.CleanText)
			}
			if idx, ok := pos[seg.ID]; ok {
				existing[idx].text = text
			} else {
				pos[seg.ID] = len(existing)
				existing = append(existing, manifestRow{id: seg.ID, text: text})
			}
		} else if _, ok := pos[seg.ID]; ok {
			dropped[seg.ID] = true
		}
	}

	var b strings.Builder
	for _, row := range existing {
		if dropped[row.id] {
			continue
		}
		b.WriteString(row.id)
		b.WriteByte('|')
		b.WriteString(row.text)
		b.WriteByte('\n')
	}
	return writeAtomic(s.manifestPath(), []byte(b.String()))
}

func (s *Store) writeFlagged() error {
	var ids []string
	for id, e := range s.entries {
		if e.Status == StatusFlagged {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		err := os.Remove(s.flaggedPath())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove empty flagged.tsv: %w", err)
		}
		return nil
	}
	slices.Sort(ids)
	var b strings.Builder
	for _, id := range ids {
		b.WriteString(id)
		b.WriteByte('\t')
		b.WriteString(strings.ReplaceAll(s.entries[id].Transcript, "\t", " "))
		b.WriteByte('\n')
	}
	return writeAtomic(s.flaggedPath(), []byte(b.String()))
}

func sanitizeManifestText(s string) string {
	s = strings.ReplaceAll(s, "|", " ")
	return script.CleanTranscript(s)
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pokapoka-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp %s: %w", filepath.Base(path), err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("sync temp %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp %s: %w", filepath.Base(path), err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename %s: %w", filepath.Base(path), err)
	}
	return nil
}
