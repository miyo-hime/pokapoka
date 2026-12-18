package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"pokapoka/internal/audio"
	"pokapoka/internal/script"
	"pokapoka/internal/session"
)

type fakeRecorder struct {
	armed      bool
	recording  bool
	playing    bool
	playCount  int
	nextTake   audio.Take
	liveLevel  audio.Level
	sourceName string
}

func (f *fakeRecorder) SourceName() string { return f.sourceName }
func (f *fakeRecorder) Arm() error         { f.armed = true; return nil }
func (f *fakeRecorder) Disarm()            { f.armed = false; f.recording = false }
func (f *fakeRecorder) StartTake() error   { f.armed = true; f.recording = true; return nil }
func (f *fakeRecorder) CancelTake()        { f.recording = false }
func (f *fakeRecorder) StopTake(_, _ time.Duration) audio.Take {
	f.recording = false
	f.armed = false
	return f.nextTake
}
func (f *fakeRecorder) Snapshot() audio.MeterSnapshot {
	return audio.MeterSnapshot{
		Level:     f.liveLevel,
		Recording: f.recording,
	}
}
func (f *fakeRecorder) StartPlayback(_ int, _ []int16, _ func(error)) error {
	f.playing = true
	f.playCount++
	return nil
}
func (f *fakeRecorder) StopPlayback() { f.playing = false }
func (f *fakeRecorder) PlaybackProgress() (bool, float64) {
	if !f.playing {
		return false, 0
	}
	return true, 0.5
}

func press(code rune, text string, mod tea.KeyMod) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text, Mod: mod}
}

func keyRune(r rune) tea.KeyPressMsg {
	return press(r, string(r), 0)
}

func TestRecorderLoopKeepFlagEditAndClipBanner(t *testing.T) {
	sc, err := script.Parse(strings.NewReader(
		"# cozy test\n\n### S-001\nHello *world*.\n\n### S-002 - Part Two\nSecond line here.\n\n### S-003\nThird line.\n",
	))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	dir := t.TempDir()
	st, err := session.Open(dir, sc.Segments)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}

	fake := &fakeRecorder{
		sourceName: "test-mic",
		liveLevel:  audio.Level{PeakDB: -10, RMSDB: -18},
		nextTake: audio.Take{
			SampleRate: 48000,
			Samples:    []int16{1000, -1000, 500, -500},
			Duration:   2 * time.Second,
			PeakDB:     -6.0,
			RMSDB:      -14.0,
			Clipped:    false,
		},
	}

	var model tea.Model = NewModel(sc, st, fake, Config{StartTrim: 120 * time.Millisecond, EndTrim: 100 * time.Millisecond})
	m, ok := model.(Model)
	if !ok || m.Mode() != ModeArmed || m.Index() != 0 {
		t.Fatalf("unexpected initial state: mode=%v idx=%d", m.Mode(), m.Index())
	}

	// space starts recording, space stops into review
	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	if m.Mode() != ModeRecording {
		t.Fatalf("expected recording mode, got %v", m.Mode())
	}

	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	if m.Mode() != ModeReview {
		t.Fatalf("expected review mode, got %v", m.Mode())
	}

	// p plays back the pending take
	model, _ = m.Update(keyRune('p'))
	m = mustModel(t, model)
	if fake.playCount != 1 {
		t.Fatalf("expected playback to start, count=%d", fake.playCount)
	}

	// enter keeps S-001 and advances to S-002 armed
	model, _ = m.Update(press(tea.KeyEnter, "", 0))
	m = mustModel(t, model)
	if m.Mode() != ModeArmed || m.Index() != 1 {
		t.Fatalf("after keep: mode=%v idx=%d", m.Mode(), m.Index())
	}
	if st.Entry("S-001").Status != session.StatusKept {
		t.Fatalf("S-001 not marked kept")
	}

	// record clipped take for S-002 and check clip banner in review
	fake.nextTake.Clipped = true
	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	if !strings.Contains(m.View().Content, "CLIPPED") {
		t.Fatalf("expected CLIPPED warning in review view")
	}

	// f flags S-002 for deviation and advances to S-003
	model, _ = m.Update(keyRune('f'))
	m = mustModel(t, model)
	if st.Entry("S-002").Status != session.StatusFlagged || m.Index() != 2 {
		t.Fatalf("S-002 flag failed: status=%v idx=%d", st.Entry("S-002").Status, m.Index())
	}

	// record S-003, edit inline transcript, ctrl+s keeps edited text
	fake.nextTake.Clipped = false
	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	model, _ = m.Update(press(tea.KeySpace, " ", 0))
	m = mustModel(t, model)
	model, _ = m.Update(keyRune('e'))
	m = mustModel(t, model)
	if m.Mode() != ModeEditing {
		t.Fatalf("expected editing mode, got %v", m.Mode())
	}
	m.editor.SetValue("Third line, actually said this.")
	model, _ = m.Update(press('s', "", tea.ModCtrl))
	m = mustModel(t, model)
	if st.Entry("S-003").Transcript != "Third line, actually said this." {
		t.Fatalf("edited transcript not saved: %q", st.Entry("S-003").Transcript)
	}

	csvBytes, err := os.ReadFile(filepath.Join(dir, "metadata.csv"))
	if err != nil {
		t.Fatalf("read metadata.csv: %v", err)
	}
	wantCSV := "S-001|Hello world.\nS-003|Third line, actually said this.\n"
	if string(csvBytes) != wantCSV {
		t.Fatalf("metadata.csv mismatch:\ngot:\n%s\nwant:\n%s", string(csvBytes), wantCSV)
	}
}

func mustModel(t *testing.T, model tea.Model) Model {
	t.Helper()
	m, ok := model.(Model)
	if !ok {
		t.Fatalf("unexpected model type %T", model)
	}
	return m
}
