package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

type palette struct {
	amber      color.Color
	peach      color.Color
	cream      color.Color
	sage       color.Color
	gold       color.Color
	coral      color.Color
	muted      color.Color
	dim        color.Color
	borderIdle color.Color
	ink        color.Color
}

var warmPalette = palette{
	amber:      lipgloss.Color("#F4B97A"),
	peach:      lipgloss.Color("#E89973"),
	cream:      lipgloss.Color("#F7F1E5"),
	sage:       lipgloss.Color("#9DC183"),
	gold:       lipgloss.Color("#E9C46A"),
	coral:      lipgloss.Color("#E76F51"),
	muted:      lipgloss.Color("#9A9086"),
	dim:        lipgloss.Color("#5E5750"),
	borderIdle: lipgloss.Color("#6B625A"),
	ink:        lipgloss.Color("#1E1A17"),
}

type theme struct {
	brand       lipgloss.Style
	title       lipgloss.Style
	muted       lipgloss.Style
	promptText  lipgloss.Style
	promptEmph  lipgloss.Style
	segID       lipgloss.Style
	segTitle    lipgloss.Style
	cardArmed   lipgloss.Style
	cardIdle    lipgloss.Style
	cardRec     lipgloss.Style
	cardReview  lipgloss.Style
	cardEdit    lipgloss.Style
	notesBox    lipgloss.Style
	badgeKept   lipgloss.Style
	badgeFlag   lipgloss.Style
	badgeSkip   lipgloss.Style
	badgeArmed  lipgloss.Style
	badgeIdle   lipgloss.Style
	badgeRec    lipgloss.Style
	badgePlay   lipgloss.Style
	badgeClip   lipgloss.Style
	toastOK     lipgloss.Style
	toastWarn   lipgloss.Style
	toastErr    lipgloss.Style
	keyHint     lipgloss.Style
	keyDesc     lipgloss.Style
	meterSafe   lipgloss.Style
	meterHot    lipgloss.Style
	meterClip   lipgloss.Style
	meterTrack  lipgloss.Style
	meterPeak   lipgloss.Style
	progressBar lipgloss.Style
	progressBg  lipgloss.Style
}

func newTheme() theme {
	p := warmPalette
	baseCard := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Padding(1, 2)

	pill := lipgloss.NewStyle().Padding(0, 1).Bold(true)

	return theme{
		brand:       lipgloss.NewStyle().Background(p.amber).Foreground(p.ink).Bold(true).Padding(0, 1),
		title:       lipgloss.NewStyle().Foreground(p.cream).Bold(true),
		muted:       lipgloss.NewStyle().Foreground(p.muted),
		promptText:  lipgloss.NewStyle().Foreground(p.cream),
		promptEmph:  lipgloss.NewStyle().Foreground(p.peach).Italic(true),
		segID:       lipgloss.NewStyle().Foreground(p.amber).Bold(true),
		segTitle:    lipgloss.NewStyle().Foreground(p.peach),
		cardArmed:   baseCard.BorderForeground(p.amber),
		cardIdle:    baseCard.BorderForeground(p.borderIdle),
		cardRec:     baseCard.BorderForeground(p.coral),
		cardReview:  baseCard.BorderForeground(p.sage),
		cardEdit:    baseCard.BorderForeground(p.gold),
		notesBox:    lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(p.dim).Padding(0, 2).Foreground(p.muted),
		badgeKept:   pill.Background(p.sage).Foreground(p.ink),
		badgeFlag:   pill.Background(p.gold).Foreground(p.ink),
		badgeSkip:   pill.Background(p.dim).Foreground(p.cream),
		badgeArmed:  pill.Background(p.amber).Foreground(p.ink),
		badgeIdle:   pill.Background(p.borderIdle).Foreground(p.cream),
		badgeRec:    pill.Background(p.coral).Foreground(p.ink),
		badgePlay:   pill.Background(p.peach).Foreground(p.ink),
		badgeClip:   pill.Background(p.coral).Foreground(p.cream),
		toastOK:     lipgloss.NewStyle().Foreground(p.sage),
		toastWarn:   lipgloss.NewStyle().Foreground(p.gold),
		toastErr:    lipgloss.NewStyle().Foreground(p.coral).Bold(true),
		keyHint:     lipgloss.NewStyle().Foreground(p.amber).Bold(true),
		keyDesc:     lipgloss.NewStyle().Foreground(p.muted),
		meterSafe:   lipgloss.NewStyle().Foreground(p.sage),
		meterHot:    lipgloss.NewStyle().Foreground(p.gold),
		meterClip:   lipgloss.NewStyle().Foreground(p.coral).Bold(true),
		meterTrack:  lipgloss.NewStyle().Foreground(p.dim),
		meterPeak:   lipgloss.NewStyle().Foreground(p.cream).Bold(true),
		progressBar: lipgloss.NewStyle().Foreground(p.amber),
		progressBg:  lipgloss.NewStyle().Foreground(p.dim),
	}
}
