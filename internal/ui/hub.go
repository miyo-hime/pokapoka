package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"pokapoka/internal/workspace"
)

type Screen string

const (
	ScreenProjects Screen = "projects"
	ScreenSessions Screen = "sessions"
	ScreenRecorder Screen = "recorder"
)

type promptKind string

const (
	promptNone       promptKind = ""
	promptNewProject promptKind = "new_project"
	promptImport     promptKind = "import"
)

type HubModel struct {
	ws  *workspace.Workspace
	rec Recorder
	cfg Config
	th  theme

	screen Screen
	width  int
	height int

	projects   []workspace.ProjectSummary
	projIdx    int
	activeProj workspace.ProjectSummary
	sessIdx    int

	recorder *Model

	prompt promptKind
	input  textinput.Model

	toastText string
	toastKind toastKind
}

func NewHubModel(ws *workspace.Workspace, rec Recorder, cfg Config) (HubModel, error) {
	projects, err := ws.ListProjects()
	if err != nil {
		return HubModel{}, err
	}

	ti := textinput.New()
	ti.SetStyles(textinput.DefaultStyles(true))
	ti.CharLimit = 256

	cfg.CanReturn = true

	m := HubModel{
		ws:       ws,
		rec:      rec,
		cfg:      cfg,
		th:       newTheme(),
		screen:   ScreenProjects,
		width:    90,
		height:   28,
		projects: projects,
		input:    ti,
	}
	return m, nil
}

func (m HubModel) Init() tea.Cmd {
	return nil
}

func (m HubModel) Screen() Screen {
	return m.screen
}

func (m HubModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = sz.Width
		m.height = sz.Height
		m.input.SetWidth(max(m.cardWidth()-10, 20))
		if m.screen == ScreenRecorder && m.recorder != nil {
			updated, cmd := m.recorder.Update(msg)
			if rm, ok := updated.(Model); ok {
				m.recorder = &rm
			}
			return m, cmd
		}
		return m, nil
	}

	if _, ok := msg.(backToHubMsg); ok {
		m.recorder = nil
		m.screen = ScreenSessions
		if err := m.reloadActiveProject(); err != nil {
			m.setToast(toastErr, fmt.Sprintf("reload failed: %v", err))
		}
		return m, nil
	}

	if m.screen == ScreenRecorder && m.recorder != nil {
		updated, cmd := m.recorder.Update(msg)
		if rm, ok := updated.(Model); ok {
			m.recorder = &rm
		}
		return m, cmd
	}

	if m.prompt != promptNone {
		if key, ok := msg.(tea.KeyPressMsg); ok {
			return m.onPromptKey(key)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	if key, ok := msg.(tea.KeyPressMsg); ok {
		if key.String() == "ctrl+c" {
			m.rec.StopPlayback()
			m.rec.Disarm()
			return m, tea.Quit
		}
		switch m.screen {
		case ScreenProjects:
			return m.onProjectsKey(key.String())
		case ScreenSessions:
			return m.onSessionsKey(key.String())
		}
	}
	return m, nil
}

func (m HubModel) onProjectsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q":
		return m, tea.Quit

	case "j", "down":
		if m.projIdx < len(m.projects)-1 {
			m.projIdx++
		}
	case "k", "up":
		if m.projIdx > 0 {
			m.projIdx--
		}

	case "n":
		m.clearToast()
		m.prompt = promptNewProject
		m.input.Placeholder = "project name (e.g. voice-kit)"
		m.input.SetValue("")
		m.input.SetWidth(max(m.cardWidth()-10, 20))
		return m, m.input.Focus()

	case "enter":
		if len(m.projects) == 0 {
			return m, nil
		}
		m.activeProj = m.projects[m.projIdx]
		m.sessIdx = 0
		m.screen = ScreenSessions
		m.clearToast()
		if err := m.reloadActiveProject(); err != nil {
			m.setToast(toastErr, fmt.Sprintf("load project: %v", err))
		}
	}
	return m, nil
}

func (m HubModel) onSessionsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "q":
		return m, tea.Quit

	case "esc", "backspace", "h", "left":
		m.screen = ScreenProjects
		m.clearToast()
		if err := m.reloadProjects(); err != nil {
			m.setToast(toastErr, fmt.Sprintf("reload projects: %v", err))
		}

	case "j", "down":
		if m.sessIdx < len(m.activeProj.Sessions)-1 {
			m.sessIdx++
		}
	case "k", "up":
		if m.sessIdx > 0 {
			m.sessIdx--
		}

	case "i":
		m.clearToast()
		m.prompt = promptImport
		m.input.Placeholder = "path to script file or folder (tab completes)"
		m.input.SetValue("")
		m.input.SetWidth(max(m.cardWidth()-10, 20))
		return m, m.input.Focus()

	case "enter":
		if len(m.activeProj.Sessions) == 0 {
			return m, nil
		}
		sess := m.activeProj.Sessions[m.sessIdx]
		if sess.Err != "" {
			m.setToast(toastErr, sess.Err)
			return m, nil
		}
		sc, store, err := m.ws.OpenSession(m.activeProj.Meta.Slug, sess.Filename)
		if err != nil {
			m.setToast(toastErr, fmt.Sprintf("open session: %v", err))
			return m, nil
		}
		recModel := NewModel(sc, store, m.rec, m.cfg)
		updated, _ := recModel.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
		if rm, ok := updated.(Model); ok {
			recModel = rm
		}
		m.recorder = &recModel
		m.screen = ScreenRecorder
		m.clearToast()
		return m, m.recorder.Init()
	}
	return m, nil
}

func (m HubModel) onPromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit

	case "esc":
		m.input.Blur()
		m.prompt = promptNone
		return m, nil

	case "tab":
		if m.prompt == promptImport {
			completed, matches := completePath(m.input.Value())
			if completed != m.input.Value() {
				m.input.SetValue(completed)
				m.input.CursorEnd()
			}
			if matches > 1 {
				m.setToast(toastWarn, fmt.Sprintf("%d matching paths", matches))
			} else if matches == 0 {
				m.setToast(toastWarn, "no matching paths")
			} else {
				m.clearToast()
			}
		}
		return m, nil

	case "enter":
		val := strings.TrimSpace(m.input.Value())
		kind := m.prompt
		m.input.Blur()
		m.prompt = promptNone

		if val == "" {
			return m, nil
		}

		switch kind {
		case promptNewProject:
			proj, err := m.ws.CreateProject(val)
			if err != nil {
				m.setToast(toastErr, err.Error())
				return m, nil
			}
			_ = m.reloadProjects()
			for i, p := range m.projects {
				if p.Meta.Slug == proj.Meta.Slug {
					m.projIdx = i
					break
				}
			}
			m.activeProj = proj
			m.sessIdx = 0
			m.screen = ScreenSessions
			m.setToast(toastOK, "created "+proj.Meta.Name+" (press i to import scripts)")
			return m, nil

		case promptImport:
			imported, err := m.ws.Import(m.activeProj.Meta.Slug, val)
			if err != nil {
				m.setToast(toastErr, err.Error())
				return m, nil
			}
			if err := m.reloadActiveProject(); err != nil {
				m.setToast(toastErr, fmt.Sprintf("reload failed: %v", err))
				return m, nil
			}
			if len(imported) == 1 {
				m.setToast(toastOK, "imported "+imported[0])
			} else {
				m.setToast(toastOK, fmt.Sprintf("imported %d scripts", len(imported)))
			}
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *HubModel) reloadProjects() error {
	projects, err := m.ws.ListProjects()
	if err != nil {
		return err
	}
	m.projects = projects
	if m.projIdx >= len(m.projects) {
		m.projIdx = max(len(m.projects)-1, 0)
	}
	return nil
}

func (m *HubModel) reloadActiveProject() error {
	proj, err := m.ws.LoadProject(m.activeProj.Meta.Slug)
	if err != nil {
		return err
	}
	m.activeProj = proj
	if m.sessIdx >= len(m.activeProj.Sessions) {
		m.sessIdx = max(len(m.activeProj.Sessions)-1, 0)
	}
	return nil
}

func (m HubModel) cardWidth() int {
	w := min(m.width-4, 92)
	if w < 44 {
		w = max(m.width-2, 24)
	}
	return w
}

func (m *HubModel) setToast(kind toastKind, text string) {
	m.toastKind = kind
	m.toastText = text
}

func (m *HubModel) clearToast() {
	m.toastText = ""
}

func completePath(raw string) (string, int) {
	if raw == "" {
		return "", 0
	}
	useTilde := raw == "~" || strings.HasPrefix(raw, "~/")
	expanded, err := workspace.ExpandPath(raw)
	if err != nil {
		return raw, 0
	}
	matches, err := filepath.Glob(expanded + "*")
	if err != nil || len(matches) == 0 {
		return raw, 0
	}

	best := matches[0]
	for _, m := range matches[1:] {
		best = commonPrefix(best, m)
	}
	if len(matches) == 1 {
		if info, err := os.Stat(best); err == nil && info.IsDir() && !strings.HasSuffix(best, string(os.PathSeparator)) {
			best += string(os.PathSeparator)
		}
	}
	if useTilde {
		if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(best, home) {
			best = "~" + strings.TrimPrefix(best, home)
		}
	}
	return best, len(matches)
}

func commonPrefix(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return a[:i]
}
