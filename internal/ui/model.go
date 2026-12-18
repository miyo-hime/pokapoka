package ui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"

	"pokapoka/internal/audio"
	"pokapoka/internal/script"
	"pokapoka/internal/session"
)

type Mode string

const (
	ModeIdle      Mode = "idle"
	ModeArmed     Mode = "armed"
	ModeRecording Mode = "recording"
	ModeReview    Mode = "review"
	ModeEditing   Mode = "editing"
)

type toastKind string

const (
	toastOK   toastKind = "ok"
	toastWarn toastKind = "warn"
	toastErr  toastKind = "err"
)

type Recorder interface {
	SourceName() string
	Arm() error
	Disarm()
	StartTake() error
	StopTake(startTrim, endTrim time.Duration) audio.Take
	CancelTake()
	Snapshot() audio.MeterSnapshot
	StartPlayback(sampleRate int, samples []int16, onDone func(error)) error
	StopPlayback()
	PlaybackProgress() (playing bool, progress float64)
}

type Config struct {
	StartTrim time.Duration
	EndTrim   time.Duration
	ShowNotes bool
	CanReturn bool
}

type tickMsg time.Time

type backToHubMsg struct{}

type Model struct {
	sc    script.Script
	store *session.Store
	rec   Recorder
	cfg   Config
	th    theme

	mode         Mode
	editReturnTo Mode
	idx          int
	width        int
	height       int
	showNotes    bool

	vp     viewport.Model
	editor textarea.Model

	pendingTake *audio.Take
	playing     bool
	playProg    float64
	playDur     time.Duration
	rearmOnStop bool

	meterSpring    harmonica.Spring
	meterPos       float64
	meterVel       float64
	peakHoldDB     float64
	peakHoldAt     time.Time
	lastSnap       audio.MeterSnapshot
	progressSpring harmonica.Spring
	progressPos    float64
	progressVel    float64
	pulsePhase     int

	toastText string
	toastKind toastKind
}

func NewModel(sc script.Script, store *session.Store, rec Recorder, cfg Config) Model {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 0
	ta.SetStyles(textarea.DefaultStyles(true))

	vp := viewport.New()
	vp.SoftWrap = false

	kept, _, _, total := store.Counts()
	initProg := 0.0
	if total > 0 {
		initProg = float64(kept) / float64(total)
	}

	m := Model{
		sc:             sc,
		store:          store,
		rec:            rec,
		cfg:            cfg,
		th:             newTheme(),
		mode:           ModeArmed,
		idx:            store.ResumeIndex(),
		width:          90,
		height:         28,
		showNotes:      cfg.ShowNotes && sc.Notes != "",
		vp:             vp,
		editor:         ta,
		meterSpring:    harmonica.NewSpring(harmonica.FPS(60), 16.0, 0.95),
		peakHoldDB:     audio.FloorDB,
		lastSnap:       audio.MeterSnapshot{Level: audio.Level{PeakDB: audio.FloorDB, RMSDB: audio.FloorDB}},
		progressSpring: harmonica.NewSpring(harmonica.FPS(60), 10.0, 0.95),
		progressPos:    initProg,
	}

	if err := m.rec.Arm(); err != nil {
		m.mode = ModeIdle
		m.setToast(toastErr, fmt.Sprintf("mic error: %v", err))
	}
	m.layout()
	m.loadPromptContent()
	return m
}

func (m Model) Init() tea.Cmd {
	return tickCmd()
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second/60, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) Mode() Mode {
	return m.mode
}

func (m Model) Index() int {
	return m.idx
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.layout()
		m.loadPromptContent()
		return m, nil

	case tickMsg:
		m.onTick(time.Time(msg))
		return m, tickCmd()

	case tea.KeyPressMsg:
		return m.onKey(msg)
	}

	if m.mode == ModeEditing {
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) onTick(now time.Time) {
	m.pulsePhase = (m.pulsePhase + 1) % 60

	kept, _, _, total := m.store.Counts()
	targetProg := 0.0
	if total > 0 {
		targetProg = float64(kept) / float64(total)
	}
	m.progressPos, m.progressVel = m.progressSpring.Update(m.progressPos, m.progressVel, targetProg)

	if m.playing {
		playing, prog := m.rec.PlaybackProgress()
		m.playProg = prog
		if !playing {
			m.playing = false
			m.playProg = 0
			if m.rearmOnStop && m.mode == ModeArmed {
				m.rearmOnStop = false
				if err := m.rec.Arm(); err != nil {
					m.mode = ModeIdle
					m.setToast(toastErr, fmt.Sprintf("mic error: %v", err))
				}
			}
		}
	}

	if m.mode == ModeArmed || m.mode == ModeRecording {
		snap := m.rec.Snapshot()
		m.lastSnap = snap
		target := audio.NormDB(snap.Level.RMSDB)
		m.meterPos, m.meterVel = m.meterSpring.Update(m.meterPos, m.meterVel, target)

		if snap.Level.PeakDB >= m.peakHoldDB {
			m.peakHoldDB = snap.Level.PeakDB
			m.peakHoldAt = now
		} else if now.Sub(m.peakHoldAt) > 600*time.Millisecond {
			m.peakHoldDB -= 18.0 / 60.0
			if m.peakHoldDB < audio.FloorDB {
				m.peakHoldDB = audio.FloorDB
			}
		}
	} else {
		m.meterPos, m.meterVel = m.meterSpring.Update(m.meterPos, m.meterVel, 0)
		m.peakHoldDB = audio.FloorDB
	}
}

func (m Model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		m.rec.StopPlayback()
		m.rec.Disarm()
		return m, tea.Quit
	}

	switch m.mode {
	case ModeEditing:
		return m.onKeyEditing(msg, key)
	case ModeRecording:
		return m.onKeyRecording(key)
	case ModeReview:
		return m.onKeyReview(key)
	case ModeArmed, ModeIdle:
		return m.onKeyStandby(key)
	}
	return m, nil
}

func (m Model) onKeyStandby(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q":
		m.rec.StopPlayback()
		m.rec.Disarm()
		return m, tea.Quit

	case "esc", "b":
		if m.cfg.CanReturn {
			m.stopPlayIfActive()
			m.rec.Disarm()
			return m, func() tea.Msg { return backToHubMsg{} }
		}
		return m, nil

	case "space", " ":
		if m.mode == ModeIdle {
			m.stopPlayIfActive()
			if err := m.rec.Arm(); err != nil {
				m.setToast(toastErr, fmt.Sprintf("mic error: %v", err))
				return m, nil
			}
			m.mode = ModeArmed
			m.setToast(toastOK, "mic armed")
			return m, nil
		}
		m.stopPlayIfActive()
		if err := m.rec.StartTake(); err != nil {
			m.mode = ModeIdle
			m.setToast(toastErr, fmt.Sprintf("record error: %v", err))
			return m, nil
		}
		m.mode = ModeRecording
		m.peakHoldDB = audio.FloorDB
		m.clearToast()
		return m, nil

	case "m":
		m.stopPlayIfActive()
		if m.mode == ModeArmed {
			m.rec.Disarm()
			m.mode = ModeIdle
			m.setToast(toastWarn, "mic paused")
		} else {
			if err := m.rec.Arm(); err != nil {
				m.setToast(toastErr, fmt.Sprintf("mic error: %v", err))
				return m, nil
			}
			m.mode = ModeArmed
			m.setToast(toastOK, "mic armed")
		}
		return m, nil

	case "p":
		if m.playing {
			m.stopPlayIfActive()
			return m, nil
		}
		seg := m.currentSegment()
		if !m.store.HasWav(seg.ID) {
			m.setToast(toastWarn, "no saved take for "+seg.ID)
			return m, nil
		}
		rate, samples, err := m.store.ReadTake(seg.ID)
		if err != nil {
			m.setToast(toastErr, fmt.Sprintf("read take: %v", err))
			return m, nil
		}
		m.rearmOnStop = m.mode == ModeArmed
		if err := m.rec.StartPlayback(rate, samples, nil); err != nil {
			m.rearmOnStop = false
			m.setToast(toastErr, fmt.Sprintf("playback: %v", err))
			return m, nil
		}
		m.playing = true
		m.playProg = 0
		m.playDur = time.Duration(len(samples)) * time.Second / time.Duration(rate)
		m.clearToast()
		return m, nil

	case "e":
		seg := m.currentSegment()
		if !m.store.HasWav(seg.ID) {
			m.setToast(toastWarn, "record a take before editing transcript")
			return m, nil
		}
		m.stopPlayIfActive()
		cmd := m.beginEdit(m.mode)
		return m, cmd

	case "s":
		m.stopPlayIfActive()
		seg := m.currentSegment()
		if err := m.store.Skip(seg.ID); err != nil {
			m.setToast(toastErr, fmt.Sprintf("skip failed: %v", err))
			return m, nil
		}
		m.setToast(toastWarn, "skipped "+seg.ID)
		m.goTo(m.store.NextActionable(m.idx))
		return m, nil

	case "left", "h", "[":
		m.stopPlayIfActive()
		if m.idx > 0 {
			m.goTo(m.idx - 1)
		}
		return m, nil

	case "right", "l", "]":
		m.stopPlayIfActive()
		if m.idx < len(m.sc.Segments)-1 {
			m.goTo(m.idx + 1)
		}
		return m, nil

	case "g":
		m.stopPlayIfActive()
		next := m.store.NextActionable(m.idx)
		if next == m.idx {
			m.setToast(toastOK, "all segments complete")
			return m, nil
		}
		m.goTo(next)
		m.clearToast()
		return m, nil

	case "n":
		if m.sc.Notes != "" {
			m.showNotes = !m.showNotes
			m.layout()
			m.loadPromptContent()
		}
		return m, nil

	case "j", "down":
		m.vp.ScrollDown(1)
	case "k", "up":
		m.vp.ScrollUp(1)
	case "pgdown":
		m.vp.PageDown()
	case "pgup":
		m.vp.PageUp()
	}
	return m, nil
}

func (m Model) onKeyRecording(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "space", " ":
		take := m.rec.StopTake(m.cfg.StartTrim, m.cfg.EndTrim)
		if len(take.Samples) == 0 {
			m.setToast(toastWarn, "empty take discarded")
			m.rearmOrIdle()
			return m, nil
		}
		m.pendingTake = &take
		m.mode = ModeReview
		if take.Clipped {
			m.setToast(toastErr, "clipped take detected, retake recommended")
		} else {
			m.clearToast()
		}
		return m, nil

	case "esc":
		m.rec.CancelTake()
		m.mode = ModeArmed
		m.setToast(toastWarn, "take cancelled")
		return m, nil

	case "j", "down":
		m.vp.ScrollDown(1)
	case "k", "up":
		m.vp.ScrollUp(1)
	case "pgdown":
		m.vp.PageDown()
	case "pgup":
		m.vp.PageUp()
	}
	return m, nil
}

func (m Model) onKeyReview(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q":
		m.rec.StopPlayback()
		m.rec.Disarm()
		return m, tea.Quit

	case "p":
		if m.playing {
			m.stopPlayIfActive()
			return m, nil
		}
		if m.pendingTake == nil {
			return m, nil
		}
		if err := m.rec.StartPlayback(m.pendingTake.SampleRate, m.pendingTake.Samples, nil); err != nil {
			m.setToast(toastErr, fmt.Sprintf("playback: %v", err))
			return m, nil
		}
		m.playing = true
		m.playProg = 0
		m.playDur = m.pendingTake.Duration
		return m, nil

	case "enter", "k":
		m.stopPlayIfActive()
		if err := m.commitPendingTake(m.currentTranscript(), false); err != nil {
			m.setToast(toastErr, fmt.Sprintf("save failed: %v", err))
			return m, nil
		}
		segID := m.currentSegment().ID
		m.pendingTake = nil
		m.setToast(toastOK, "kept "+segID)
		m.advanceAndRearm()
		return m, nil

	case "f":
		m.stopPlayIfActive()
		if err := m.commitPendingTake(m.currentTranscript(), true); err != nil {
			m.setToast(toastErr, fmt.Sprintf("flag failed: %v", err))
			return m, nil
		}
		segID := m.currentSegment().ID
		m.pendingTake = nil
		m.setToast(toastWarn, "flagged "+segID+" for transcript fix")
		m.advanceAndRearm()
		return m, nil

	case "e":
		m.stopPlayIfActive()
		cmd := m.beginEdit(ModeReview)
		return m, cmd

	case "r", "esc":
		m.stopPlayIfActive()
		m.pendingTake = nil
		m.rearmOrIdle()
		m.setToast(toastWarn, "take discarded, ready to retake")
		return m, nil

	case "s":
		m.stopPlayIfActive()
		m.pendingTake = nil
		seg := m.currentSegment()
		if err := m.store.Skip(seg.ID); err != nil {
			m.setToast(toastErr, fmt.Sprintf("skip failed: %v", err))
			return m, nil
		}
		m.setToast(toastWarn, "skipped "+seg.ID)
		m.advanceAndRearm()
		return m, nil

	case "down":
		m.vp.ScrollDown(1)
	case "up":
		m.vp.ScrollUp(1)
	case "pgdown":
		m.vp.PageDown()
	case "pgup":
		m.vp.PageUp()
	}
	return m, nil
}

func (m Model) onKeyEditing(msg tea.KeyPressMsg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.editor.Blur()
		m.mode = m.editReturnTo
		if m.mode == ModeArmed {
			m.rearmOrIdle()
		}
		m.setToast(toastWarn, "edit cancelled")
		return m, nil

	case "ctrl+s":
		edited := strings.TrimSpace(m.editor.Value())
		if edited == "" {
			m.setToast(toastErr, "transcript cannot be empty")
			return m, nil
		}
		m.editor.Blur()
		seg := m.currentSegment()

		if m.editReturnTo == ModeReview && m.pendingTake != nil {
			if err := m.commitPendingTake(edited, false); err != nil {
				m.setToast(toastErr, fmt.Sprintf("save failed: %v", err))
				m.mode = ModeReview
				return m, nil
			}
			m.pendingTake = nil
			m.setToast(toastOK, "kept "+seg.ID+" with edited transcript")
			m.advanceAndRearm()
			return m, nil
		}

		if err := m.store.UpdateTranscript(seg.ID, edited); err != nil {
			m.setToast(toastErr, fmt.Sprintf("update failed: %v", err))
			m.mode = m.editReturnTo
			return m, nil
		}
		m.mode = m.editReturnTo
		if m.mode == ModeArmed {
			m.rearmOrIdle()
		}
		m.loadPromptContent()
		m.setToast(toastOK, "updated transcript for "+seg.ID)
		return m, nil
	}

	var cmd tea.Cmd
	m.editor, cmd = m.editor.Update(msg)
	return m, cmd
}

func (m *Model) beginEdit(returnTo Mode) tea.Cmd {
	m.rec.Disarm()
	m.editReturnTo = returnTo
	m.mode = ModeEditing
	m.editor.SetValue(m.currentTranscript())
	m.editor.CursorEnd()
	m.layout()
	return m.editor.Focus()
}

func (m *Model) commitPendingTake(transcript string, deviated bool) error {
	if m.pendingTake == nil {
		return fmt.Errorf("no pending take")
	}
	seg := m.currentSegment()
	meta := session.TakeMeta{
		DurationSec: m.pendingTake.Duration.Seconds(),
		PeakDB:      m.pendingTake.PeakDB,
		Clipped:     m.pendingTake.Clipped,
	}
	return m.store.SaveTake(seg.ID, m.pendingTake.SampleRate, m.pendingTake.Samples, transcript, meta, deviated)
}

func (m *Model) advanceAndRearm() {
	next := m.store.NextActionable(m.idx)
	if next != m.idx {
		m.idx = next
	} else if m.idx < len(m.sc.Segments)-1 {
		m.idx++
	}
	m.loadPromptContent()
	m.rearmOrIdle()
}

func (m *Model) rearmOrIdle() {
	if err := m.rec.Arm(); err != nil {
		m.mode = ModeIdle
		m.setToast(toastErr, fmt.Sprintf("mic error: %v", err))
		return
	}
	m.mode = ModeArmed
}

func (m *Model) stopPlayIfActive() {
	if !m.playing {
		return
	}
	m.rec.StopPlayback()
	m.playing = false
	m.playProg = 0
	if m.rearmOnStop && m.mode == ModeArmed {
		m.rearmOnStop = false
		_ = m.rec.Arm()
	}
}

func (m *Model) goTo(idx int) {
	if idx < 0 || idx >= len(m.sc.Segments) {
		return
	}
	m.idx = idx
	m.loadPromptContent()
}

func (m Model) currentSegment() script.Segment {
	return m.sc.Segments[m.idx]
}

func (m Model) currentTranscript() string {
	seg := m.currentSegment()
	if e := m.store.Entry(seg.ID); e.Transcript != "" {
		return e.Transcript
	}
	return seg.CleanText
}

func (m *Model) setToast(kind toastKind, text string) {
	m.toastKind = kind
	m.toastText = text
}

func (m *Model) clearToast() {
	m.toastText = ""
}

func (m Model) cardWidth() int {
	w := min(m.width-4, 92)
	if w < 44 {
		w = max(m.width-2, 24)
	}
	return w
}

func (m *Model) layout() {
	cw := m.cardWidth()
	innerW := max(cw-6, 20)

	notesH := 0
	if m.showNotes && m.sc.Notes != "" {
		renderedNotes := m.th.notesBox.Width(cw - 2).Render(m.sc.Notes)
		notesH = lipgloss.Height(renderedNotes) + 1
	}

	chromeH := 13 + notesH
	vpH := max(m.height-chromeH, 4)
	if vpH > 20 {
		vpH = 20
	}
	m.vp.SetWidth(innerW)
	m.vp.SetHeight(vpH)
	m.editor.SetWidth(innerW)
	m.editor.SetHeight(max(vpH-2, 3))
}

func (m *Model) loadPromptContent() {
	seg := m.currentSegment()
	entry := m.store.Entry(seg.ID)

	var body string
	if entry.Transcript != "" && entry.Transcript != seg.CleanText {
		body = m.th.promptText.Render(entry.Transcript)
	} else {
		body = renderPromptSpans(seg.RawText, m.th)
	}

	wrapped := lipgloss.NewStyle().Width(m.vp.Width()).Render(body)
	m.vp.SetContent(wrapped)
	m.vp.GotoTop()
}

func renderPromptSpans(raw string, th theme) string {
	spans := script.Spans(raw)
	var b strings.Builder
	for _, sp := range spans {
		if sp.Emph {
			b.WriteString(th.promptEmph.Render(sp.Text))
		} else {
			b.WriteString(th.promptText.Render(sp.Text))
		}
	}
	return b.String()
}
