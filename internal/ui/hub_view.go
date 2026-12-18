package ui

import (
	"fmt"
	"math"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func (m HubModel) View() tea.View {
	if m.screen == ScreenRecorder && m.recorder != nil {
		return m.recorder.View()
	}

	cw := m.cardWidth()

	var sections []string
	switch m.screen {
	case ScreenProjects:
		sections = append(sections, m.renderProjectsHeader(cw))
		sections = append(sections, m.renderProjectsCard(cw))
	case ScreenSessions:
		sections = append(sections, m.renderSessionsHeader(cw))
		sections = append(sections, m.renderSessionsCard(cw))
	}
	if m.prompt != promptNone {
		sections = append(sections, m.renderPromptBox(cw))
	}
	sections = append(sections, m.renderHubFooter(cw))

	content := lipgloss.JoinVertical(lipgloss.Left, sections...)
	placed := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)

	v := tea.NewView(placed)
	v.AltScreen = true
	v.WindowTitle = "pokapoka"
	return v
}

func (m HubModel) renderProjectsHeader(cw int) string {
	left := m.th.brand.Render("pokapoka") + " " + m.th.title.Render("projects")
	right := m.th.muted.Render(compactHome(m.ws.Dir()))
	gap := max(cw-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

func (m HubModel) renderProjectsCard(cw int) string {
	innerW := max(cw-6, 20)
	if len(m.projects) == 0 {
		empty := lipgloss.JoinVertical(
			lipgloss.Left,
			m.th.promptText.Render("no projects yet."),
			m.th.muted.Render("press n to create a project and start importing scripts."),
		)
		return m.th.cardArmed.Width(cw).Render(empty)
	}

	maxRows := max((m.height-12)/2, 3)
	start, end := windowRange(m.projIdx, len(m.projects), maxRows)

	var rows []string
	for i := start; i < end; i++ {
		p := m.projects[i]
		selected := i == m.projIdx

		cursor := "  "
		nameStyle := m.th.promptText
		if selected {
			cursor = m.th.segID.Render("▸ ")
			nameStyle = m.th.segID
		}

		sessLabel := fmt.Sprintf("%d sessions", len(p.Sessions))
		if len(p.Sessions) == 1 {
			sessLabel = "1 session"
		}
		left := cursor + nameStyle.Render(p.Meta.Name) + "  " + m.th.muted.Render(sessLabel)

		var statParts []string
		statParts = append(statParts, fmt.Sprintf("%d/%d", p.Kept, p.Total))
		if p.Flagged > 0 {
			statParts = append(statParts, fmt.Sprintf("%d flagged", p.Flagged))
		}
		if p.DurationSec > 0 {
			statParts = append(statParts, formatDurationShort(p.DurationSec))
		}
		right := m.th.muted.Render(strings.Join(statParts, " · "))

		bar := "  " + m.renderMiniBar(p.Kept, p.Total, min(innerW-4, 28))
		gap := max(innerW-lipgloss.Width(left)-lipgloss.Width(right), 2)
		line1 := left + strings.Repeat(" ", gap) + right
		rows = append(rows, line1+"\n"+bar)
	}

	body := strings.Join(rows, "\n\n")
	if len(m.projects) > maxRows {
		scroll := m.th.muted.Render(fmt.Sprintf("(%d-%d of %d)", start+1, end, len(m.projects)))
		body += "\n\n" + scroll
	}
	return m.th.cardArmed.Width(cw).Render(body)
}

func (m HubModel) renderSessionsHeader(cw int) string {
	p := m.activeProj
	left := m.th.brand.Render("pokapoka") + " " + m.th.title.Render(p.Meta.Name)

	stats := fmt.Sprintf("%d/%d kept", p.Kept, p.Total)
	if p.Flagged > 0 {
		stats += fmt.Sprintf(" · %d flagged", p.Flagged)
	}
	if p.DurationSec > 0 {
		stats += " · " + formatDurationShort(p.DurationSec)
	}
	right := m.th.muted.Render(stats)
	gap := max(cw-lipgloss.Width(left)-lipgloss.Width(right), 2)
	topLine := left + strings.Repeat(" ", gap) + right

	pct := 0.0
	if p.Total > 0 {
		pct = float64(p.Kept) / float64(p.Total)
	}
	barW := max(cw-8, 12)
	filled := min(max(int(math.Round(pct*float64(barW))), 0), barW)
	bar := m.th.progressBar.Render(strings.Repeat("━", filled)) +
		m.th.progressBg.Render(strings.Repeat("─", barW-filled)) +
		m.th.muted.Render(fmt.Sprintf(" %3.0f%%", pct*100))

	dirLine := m.th.muted.Render(compactHome(p.Dir))
	return lipgloss.JoinVertical(lipgloss.Left, topLine, bar, dirLine)
}

func (m HubModel) renderSessionsCard(cw int) string {
	innerW := max(cw-6, 20)
	sessions := m.activeProj.Sessions
	if len(sessions) == 0 {
		empty := lipgloss.JoinVertical(
			lipgloss.Left,
			m.th.promptText.Render("no sessions imported yet."),
			m.th.muted.Render("press i and enter a script file or folder path (tab completes)."),
		)
		return m.th.cardArmed.Width(cw).Render(empty)
	}

	maxRows := max(m.height-14, 4)
	start, end := windowRange(m.sessIdx, len(sessions), maxRows)

	var rows []string
	for i := start; i < end; i++ {
		s := sessions[i]
		selected := i == m.sessIdx

		cursor := "  "
		titleStyle := m.th.promptText
		if selected {
			cursor = m.th.segID.Render("▸ ")
			titleStyle = m.th.segID
		}

		var right string
		if s.Err != "" {
			right = m.th.toastErr.Render("unreadable")
		} else {
			miniBar := m.renderMiniBar(s.Kept, s.Total, 14)
			count := fmt.Sprintf("%3d/%-3d", s.Kept, s.Total)
			var extra string
			if s.Total > 0 && s.Kept == s.Total {
				extra = " " + m.th.badgeKept.Render("DONE")
			} else if s.Flagged > 0 {
				extra = " " + m.th.badgeFlag.Render(fmt.Sprintf("%d FLAG", s.Flagged))
			} else if s.DurationSec > 0 {
				extra = " " + m.th.muted.Render(formatDurationShort(s.DurationSec))
			}
			right = miniBar + " " + m.th.muted.Render(count) + extra
		}

		maxTitleW := max(innerW-lipgloss.Width(right)-4, 12)
		title := truncateRunes(s.Title, maxTitleW)
		left := cursor + titleStyle.Render(title)

		gap := max(innerW-lipgloss.Width(left)-lipgloss.Width(right), 2)
		rows = append(rows, left+strings.Repeat(" ", gap)+right)
	}

	body := strings.Join(rows, "\n")
	if len(sessions) > maxRows {
		scroll := m.th.muted.Render(fmt.Sprintf("(%d-%d of %d)", start+1, end, len(sessions)))
		body += "\n\n" + scroll
	}
	return m.th.cardArmed.Width(cw).Render(body)
}

func (m HubModel) renderPromptBox(cw int) string {
	var title string
	switch m.prompt {
	case promptNewProject:
		title = "new project"
	case promptImport:
		title = "import script file or folder"
	}
	content := lipgloss.JoinVertical(
		lipgloss.Left,
		m.th.toastWarn.Render(title),
		m.input.View(),
	)
	return m.th.cardEdit.Width(cw).Render(content)
}

func (m HubModel) renderHubFooter(cw int) string {
	var parts []string
	hint := func(k, desc string) {
		parts = append(parts, m.th.keyHint.Render(k)+" "+m.th.keyDesc.Render(desc))
	}

	if m.prompt != promptNone {
		hint("enter", "confirm")
		if m.prompt == promptImport {
			hint("tab", "complete")
		}
		hint("esc", "cancel")
	} else {
		switch m.screen {
		case ScreenProjects:
			if len(m.projects) > 0 {
				hint("enter", "open")
				hint("j/k", "move")
			}
			hint("n", "new project")
			hint("q", "quit")
		case ScreenSessions:
			if len(m.activeProj.Sessions) > 0 {
				hint("enter", "record")
				hint("j/k", "move")
			}
			hint("i", "import")
			hint("esc", "projects")
			hint("q", "quit")
		}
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

func (m HubModel) renderMiniBar(kept, total, width int) string {
	pct := 0.0
	if total > 0 {
		pct = float64(kept) / float64(total)
	}
	filled := min(max(int(math.Round(pct*float64(width))), 0), width)
	barStyle := m.th.progressBar
	if total > 0 && kept == total {
		barStyle = m.th.meterSafe
	}
	return barStyle.Render(strings.Repeat("━", filled)) +
		m.th.progressBg.Render(strings.Repeat("─", width-filled))
}

func windowRange(cursor, total, maxVisible int) (int, int) {
	if total <= maxVisible {
		return 0, total
	}
	start := cursor - maxVisible/2
	if start < 0 {
		start = 0
	}
	if start+maxVisible > total {
		start = total - maxVisible
	}
	return start, start + maxVisible
}

func compactHome(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home) {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

func formatDurationShort(sec float64) string {
	s := int(math.Round(sec))
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	mins := s / 60
	rem := s % 60
	if mins < 60 {
		return fmt.Sprintf("%dm%02ds", mins, rem)
	}
	hrs := mins / 60
	return fmt.Sprintf("%dh%02dm", hrs, mins%60)
}

func truncateRunes(s string, maxW int) string {
	runes := []rune(s)
	if len(runes) <= maxW {
		return s
	}
	if maxW <= 1 {
		return string(runes[:max(maxW, 0)])
	}
	return string(runes[:maxW-1]) + "…"
}
