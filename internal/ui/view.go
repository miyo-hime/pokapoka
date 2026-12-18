package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"pokapoka/internal/audio"
	"pokapoka/internal/session"
)

func (m Model) View() tea.View {
	cw := m.cardWidth()

	var sections []string
	sections = append(sections, m.renderHeader(cw))
	if m.showNotes && m.sc.Notes != "" {
		sections = append(sections, m.th.notesBox.Width(cw-2).Render(m.sc.Notes))
	}
	sections = append(sections, m.renderCard(cw))
	sections = append(sections, m.renderFooter(cw))

	content := lipgloss.JoinVertical(lipgloss.Left, sections...)
	placed := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)

	v := tea.NewView(placed)
	v.AltScreen = true
	v.WindowTitle = "pokapoka"
	return v
}

func (m Model) renderHeader(cw int) string {
	kept, flagged, skipped, total := m.store.Counts()

	left := m.th.brand.Render("pokapoka") + " " + m.th.title.Render(m.sc.Title)
	stats := fmt.Sprintf("%d/%d kept", kept, total)
	if flagged > 0 {
		stats += fmt.Sprintf(" · %d flagged", flagged)
	}
	if skipped > 0 {
		stats += fmt.Sprintf(" · %d skipped", skipped)
	}
	right := m.th.muted.Render(stats)

	gap := max(cw-lipgloss.Width(left)-lipgloss.Width(right), 2)
	topLine := left + strings.Repeat(" ", gap) + right

	barW := max(cw-8, 12)
	pct := clamp01(m.progressPos)
	filled := int(math.Round(pct * float64(barW)))
	filled = min(max(filled, 0), barW)
	bar := m.th.progressBar.Render(strings.Repeat("━", filled)) +
		m.th.progressBg.Render(strings.Repeat("─", barW-filled))
	pctLabel := m.th.muted.Render(fmt.Sprintf(" %3.0f%%", pct*100))

	return lipgloss.JoinVertical(lipgloss.Left, topLine, bar+pctLabel)
}

func (m Model) renderCard(cw int) string {
	seg := m.currentSegment()
	entry := m.store.Entry(seg.ID)
	innerW := max(cw-6, 20)

	idPart := m.th.segID.Render(seg.ID)
	if seg.Title != "" {
		idPart += "  " + m.th.segTitle.Render(seg.Title)
	}
	posPart := m.th.muted.Render(fmt.Sprintf(" (%d/%d)", m.idx+1, len(m.sc.Segments)))
	leftMeta := idPart + posPart

	var badges []string
	if m.playing {
		badges = append(badges, m.th.badgePlay.Render("▶ PLAYING"))
	} else {
		badges = append(badges, m.renderModeBadge())
	}
	if sb := m.renderStatusBadge(entry.Status); sb != "" {
		badges = append(badges, sb)
	}
	rightMeta := strings.Join(badges, " ")

	metaGap := max(innerW-lipgloss.Width(leftMeta)-lipgloss.Width(rightMeta), 2)
	headerLine := leftMeta + strings.Repeat(" ", metaGap) + rightMeta
	divider := m.th.muted.Render(strings.Repeat("─", innerW))

	var body string
	if m.mode == ModeEditing {
		label := m.th.toastWarn.Render("edit transcript (ctrl+s save, esc cancel)")
		body = lipgloss.JoinVertical(lipgloss.Left, label, "", m.editor.View())
	} else {
		body = m.vp.View()
		if m.vp.TotalLineCount() > m.vp.VisibleLineCount() {
			scrollInfo := m.th.muted.Render(fmt.Sprintf("↕ %3.0f%%", m.vp.ScrollPercent()*100))
			pad := max(innerW-lipgloss.Width(scrollInfo), 0)
			body += "\n" + strings.Repeat(" ", pad) + scrollInfo
		}
	}

	strip := m.renderStrip(innerW, entry)

	cardContent := lipgloss.JoinVertical(
		lipgloss.Left,
		headerLine,
		divider,
		"",
		body,
		"",
		divider,
		strip,
	)

	var style lipgloss.Style
	switch m.mode {
	case ModeRecording:
		style = m.th.cardRec
	case ModeReview:
		style = m.th.cardReview
	case ModeEditing:
		style = m.th.cardEdit
	case ModeIdle:
		style = m.th.cardIdle
	default:
		style = m.th.cardArmed
	}
	return style.Width(cw).Render(cardContent)
}

func (m Model) renderModeBadge() string {
	switch m.mode {
	case ModeRecording:
		dot := "●"
		if m.pulsePhase >= 30 {
			dot = "○"
		}
		return m.th.badgeRec.Render(fmt.Sprintf("%s REC %s", dot, formatElapsed(m.lastSnap.Elapsed)))
	case ModeReview:
		return m.th.badgeKept.Render("REVIEW")
	case ModeEditing:
		return m.th.badgeFlag.Render("EDIT")
	case ModeIdle:
		return m.th.badgeIdle.Render("◌ PAUSED")
	default:
		return m.th.badgeArmed.Render("◉ ARMED")
	}
}

func (m Model) renderStatusBadge(st session.Status) string {
	switch st {
	case session.StatusKept:
		return m.th.badgeKept.Render("KEPT")
	case session.StatusFlagged:
		return m.th.badgeFlag.Render("FLAGGED")
	case session.StatusSkipped:
		return m.th.badgeSkip.Render("SKIPPED")
	default:
		return ""
	}
}

func (m Model) renderStrip(innerW int, entry session.Entry) string {
	if m.playing {
		return m.renderPlaybackBar(innerW)
	}
	if m.mode == ModeReview && m.pendingTake != nil {
		return m.renderReviewSummary(innerW, *m.pendingTake)
	}
	if m.mode == ModeArmed || m.mode == ModeRecording {
		return m.renderMeter(innerW)
	}
	if entry.Meta.DurationSec > 0 {
		info := fmt.Sprintf("saved take: %.1fs · peak %.1f dBFS", entry.Meta.DurationSec, entry.Meta.PeakDB)
		if entry.Meta.Clipped {
			info += "  " + m.th.badgeClip.Render("CLIPPED")
		}
		return m.th.muted.Render(info)
	}
	src := m.rec.SourceName()
	if src == "" {
		return m.th.muted.Render("mic paused")
	}
	return m.th.muted.Render("mic paused · " + src)
}

func (m Model) renderMeter(innerW int) string {
	if m.lastSnap.Waiting {
		msg := "MIC waiting for signal"
		if src := m.rec.SourceName(); src != "" {
			msg += " (" + src + ")"
		}
		return m.th.toastWarn.Render(msg)
	}

	readout := fmt.Sprintf(" %5.1f dB", m.lastSnap.Level.RMSDB)
	if m.lastSnap.Level.RMSDB <= audio.FloorDB+0.5 {
		readout = "   -inf dB"
	}

	clipTag := ""
	if m.lastSnap.TakeClipped || m.lastSnap.Level.Clipped {
		clipTag = " " + m.th.badgeClip.Render("CLIP")
	}

	label := m.th.muted.Render("MIC ")
	barW := max(innerW-lipgloss.Width(label)-lipgloss.Width(readout)-lipgloss.Width(clipTag), 10)

	level := clamp01(m.meterPos)
	filled := int(math.Round(level * float64(barW)))
	peakPos := int(math.Round(audio.NormDB(m.peakHoldDB) * float64(barW-1)))

	hotCut := int(math.Round(audio.NormDB(-12.0) * float64(barW)))
	clipCut := int(math.Round(audio.NormDB(-3.0) * float64(barW)))

	var b strings.Builder
	for i := range barW {
		if i == peakPos && m.peakHoldDB > audio.FloorDB+1 {
			b.WriteString(m.th.meterPeak.Render("┃"))
			continue
		}
		if i < filled {
			switch {
			case i >= clipCut:
				b.WriteString(m.th.meterClip.Render("█"))
			case i >= hotCut:
				b.WriteString(m.th.meterHot.Render("█"))
			default:
				b.WriteString(m.th.meterSafe.Render("█"))
			}
		} else {
			b.WriteString(m.th.meterTrack.Render("░"))
		}
	}
	return label + b.String() + m.th.muted.Render(readout) + clipTag
}

func (m Model) renderReviewSummary(innerW int, take audio.Take) string {
	stats := fmt.Sprintf("take: %.2fs · peak %.1f dBFS · rms %.1f dBFS", take.Duration.Seconds(), take.PeakDB, take.RMSDB)
	line := m.th.title.Render(stats)
	if take.Clipped {
		warn := m.th.badgeClip.Render("! CLIPPED") + " " + m.th.toastErr.Render("retake recommended")
		if lipgloss.Width(line)+lipgloss.Width(warn)+2 <= innerW {
			return line + "  " + warn
		}
		return lipgloss.JoinVertical(lipgloss.Left, line, warn)
	}
	return line
}

func (m Model) renderPlaybackBar(innerW int) string {
	cur := time.Duration(float64(m.playDur) * clamp01(m.playProg))
	label := m.th.badgePlay.Render("▶") + " "
	times := m.th.muted.Render(fmt.Sprintf(" %s / %s", formatElapsed(cur), formatElapsed(m.playDur)))
	barW := max(innerW-lipgloss.Width(label)-lipgloss.Width(times), 10)
	filled := int(math.Round(clamp01(m.playProg) * float64(barW)))
	filled = min(max(filled, 0), barW)
	bar := m.th.progressBar.Render(strings.Repeat("━", filled)) +
		m.th.progressBg.Render(strings.Repeat("─", barW-filled))
	return label + bar + times
}

func (m Model) renderFooter(cw int) string {
	var parts []string
	hint := func(k, desc string) {
		parts = append(parts, m.th.keyHint.Render(k)+" "+m.th.keyDesc.Render(desc))
	}

	switch m.mode {
	case ModeArmed:
		hint("space", "record")
		hint("m", "pause")
		if m.store.HasWav(m.currentSegment().ID) {
			hint("p", "play")
			hint("e", "edit")
		}
		hint("s", "skip")
		hint("←/→", "nav")
		hint("g", "next todo")
		if m.sc.Notes != "" {
			hint("n", "notes")
		}
		if m.cfg.CanReturn {
			hint("esc", "sessions")
		}
		hint("q", "quit")
	case ModeIdle:
		hint("space/m", "arm mic")
		if m.store.HasWav(m.currentSegment().ID) {
			hint("p", "play")
			hint("e", "edit")
		}
		hint("←/→", "nav")
		hint("g", "next todo")
		if m.cfg.CanReturn {
			hint("esc", "sessions")
		}
		hint("q", "quit")
	case ModeRecording:
		hint("space", "stop")
		hint("esc", "cancel")
		hint("j/k", "scroll")
	case ModeReview:
		hint("enter/k", "keep")
		hint("p", "play")
		hint("r", "retake")
		hint("e", "edit text")
		hint("f", "keep+flag")
		hint("s", "skip")
		hint("q", "quit")
	case ModeEditing:
		hint("ctrl+s", "save & keep")
		hint("esc", "cancel")
	}

	legend := lipgloss.NewStyle().Width(cw).Render(strings.Join(parts, "  "))
	if m.toastText == "" {
		return legend
	}

	var toast string
	switch m.toastKind {
	case toastErr:
		toast = m.th.toastErr.Render(m.toastText)
	case toastWarn:
		toast = m.th.toastWarn.Render(m.toastText)
	default:
		toast = m.th.toastOK.Render(m.toastText)
	}
	return lipgloss.JoinVertical(lipgloss.Left, toast, legend)
}

func formatElapsed(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	sec := d.Seconds()
	mins := int(sec) / 60
	rem := sec - float64(mins*60)
	return fmt.Sprintf("%02d:%04.1f", mins, rem)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
