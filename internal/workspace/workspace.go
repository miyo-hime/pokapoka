package workspace

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"pokapoka/internal/script"
	"pokapoka/internal/session"
)

type ProjectMeta struct {
	Slug      string    `json:"slug"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Scripts   []string  `json:"scripts"`
}

type SessionSummary struct {
	Filename    string
	Path        string
	Title       string
	Kept        int
	Flagged     int
	Skipped     int
	Total       int
	DurationSec float64
	Err         string
}

type ProjectSummary struct {
	Meta        ProjectMeta
	Dir         string
	Sessions    []SessionSummary
	Kept        int
	Flagged     int
	Skipped     int
	Total       int
	DurationSec float64
}

type Workspace struct {
	dir string
}

func DefaultDataDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv("POKAPOKA_DIR")); env != "" {
		return ExpandPath(env)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "pokapoka"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".local", "share", "pokapoka"), nil
}

func Open(dir string) (*Workspace, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("empty workspace directory")
	}
	if err := os.MkdirAll(filepath.Join(dir, "projects"), 0o755); err != nil {
		return nil, fmt.Errorf("create workspace dir: %w", err)
	}
	return &Workspace{dir: dir}, nil
}

func (w *Workspace) Dir() string {
	return w.dir
}

func (w *Workspace) ProjectDir(slug string) string {
	return filepath.Join(w.dir, "projects", slug)
}

func (w *Workspace) ListProjects() ([]ProjectSummary, error) {
	entries, err := os.ReadDir(filepath.Join(w.dir, "projects"))
	if err != nil {
		return nil, fmt.Errorf("read projects dir: %w", err)
	}
	var out []ProjectSummary
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		metaPath := filepath.Join(w.ProjectDir(ent.Name()), "project.json")
		if _, err := os.Stat(metaPath); errors.Is(err, os.ErrNotExist) {
			continue
		}
		summary, err := w.LoadProject(ent.Name())
		if err != nil {
			continue
		}
		out = append(out, summary)
	}
	slices.SortFunc(out, func(a, b ProjectSummary) int {
		return cmp.Compare(strings.ToLower(a.Meta.Name), strings.ToLower(b.Meta.Name))
	})
	return out, nil
}

func (w *Workspace) LoadProject(slug string) (ProjectSummary, error) {
	pdir := w.ProjectDir(slug)
	meta, err := readMeta(filepath.Join(pdir, "project.json"))
	if err != nil {
		return ProjectSummary{}, err
	}
	if meta.Slug == "" {
		meta.Slug = slug
	}

	summary := ProjectSummary{
		Meta: meta,
		Dir:  pdir,
	}

	seenIDs := make(map[string]bool)
	for _, filename := range meta.Scripts {
		spath := filepath.Join(pdir, "scripts", filename)
		ss := SessionSummary{
			Filename: filename,
			Path:     spath,
			Title:    strings.TrimSuffix(filename, filepath.Ext(filename)),
		}
		sc, err := script.Load(spath)
		if err != nil {
			ss.Err = err.Error()
			summary.Sessions = append(summary.Sessions, ss)
			continue
		}
		ss.Title = sc.Title
		st, err := session.Open(pdir, sc.Segments)
		if err != nil {
			ss.Err = err.Error()
			summary.Sessions = append(summary.Sessions, ss)
			continue
		}
		ss.Kept, ss.Flagged, ss.Skipped, ss.Total = st.Counts()
		ss.DurationSec = st.DurationSec()
		summary.Sessions = append(summary.Sessions, ss)

		for _, seg := range sc.Segments {
			if seenIDs[seg.ID] {
				continue
			}
			seenIDs[seg.ID] = true
			summary.Total++
			e := st.Entry(seg.ID)
			switch e.Status {
			case session.StatusKept:
				summary.Kept++
				summary.DurationSec += e.Meta.DurationSec
			case session.StatusFlagged:
				summary.Flagged++
				summary.DurationSec += e.Meta.DurationSec
			case session.StatusSkipped:
				summary.Skipped++
			}
		}
	}
	return summary, nil
}

func (w *Workspace) CreateProject(name string) (ProjectSummary, error) {
	trimmed := strings.TrimSpace(name)
	slug := slugify(trimmed)
	if slug == "" {
		return ProjectSummary{}, errors.New("project name must contain letters or digits")
	}
	pdir := w.ProjectDir(slug)
	if _, err := os.Stat(filepath.Join(pdir, "project.json")); err == nil {
		return ProjectSummary{}, fmt.Errorf("project %q already exists", slug)
	}
	if err := os.MkdirAll(filepath.Join(pdir, "scripts"), 0o755); err != nil {
		return ProjectSummary{}, fmt.Errorf("create scripts dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(pdir, "wavs"), 0o755); err != nil {
		return ProjectSummary{}, fmt.Errorf("create wavs dir: %w", err)
	}
	meta := ProjectMeta{
		Slug:      slug,
		Name:      trimmed,
		CreatedAt: time.Now().UTC(),
		Scripts:   []string{},
	}
	if err := writeMeta(filepath.Join(pdir, "project.json"), meta); err != nil {
		return ProjectSummary{}, err
	}
	return w.LoadProject(slug)
}

func (w *Workspace) Import(slug, rawPath string) ([]string, error) {
	resolved, err := ExpandPath(rawPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", rawPath, err)
	}

	pdir := w.ProjectDir(slug)
	metaPath := filepath.Join(pdir, "project.json")
	meta, err := readMeta(metaPath)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]bool, len(meta.Scripts))
	for _, s := range meta.Scripts {
		existing[s] = true
	}

	var candidates []string
	var isDir bool
	if info.IsDir() {
		isDir = true
		entries, err := os.ReadDir(resolved)
		if err != nil {
			return nil, fmt.Errorf("read dir %s: %w", rawPath, err)
		}
		for _, ent := range entries {
			if ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			if !isScriptExt(ent.Name()) {
				continue
			}
			candidates = append(candidates, filepath.Join(resolved, ent.Name()))
		}
		slices.Sort(candidates)
	} else {
		candidates = []string{resolved}
	}

	if len(candidates) == 0 {
		return nil, fmt.Errorf("no script files found in %s", rawPath)
	}

	var imported []string
	skippedExisting := 0
	for _, src := range candidates {
		base := filepath.Base(src)
		if existing[base] {
			skippedExisting++
			if !isDir {
				return nil, fmt.Errorf("script %q is already imported", base)
			}
			continue
		}
		if _, err := script.Load(src); err != nil {
			if !isDir {
				return nil, err
			}
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", base, err)
		}
		dst := filepath.Join(pdir, "scripts", base)
		if err := writeAtomicFile(dst, data); err != nil {
			return nil, err
		}
		meta.Scripts = append(meta.Scripts, base)
		existing[base] = true
		imported = append(imported, base)
	}

	if len(imported) == 0 {
		if skippedExisting > 0 {
			return nil, fmt.Errorf("all scripts in %s are already imported", rawPath)
		}
		return nil, fmt.Errorf("no valid scripts found in %s", rawPath)
	}

	if err := writeMeta(metaPath, meta); err != nil {
		return nil, err
	}
	return imported, nil
}

func (w *Workspace) OpenSession(slug, filename string) (script.Script, *session.Store, error) {
	pdir := w.ProjectDir(slug)
	spath := filepath.Join(pdir, "scripts", filename)
	sc, err := script.Load(spath)
	if err != nil {
		return script.Script{}, nil, err
	}
	store, err := session.Open(pdir, sc.Segments)
	if err != nil {
		return script.Script{}, nil, err
	}
	return sc, store, nil
}

func ExpandPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", errors.New("empty path")
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home dir: %w", err)
		}
		if p == "~" {
			return home, nil
		}
		return filepath.Join(home, p[2:]), nil
	}
	return p, nil
}

func isScriptExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".txt", ".tsv", ".csv":
		return true
	default:
		return false
	}
}

func slugify(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func readMeta(path string) (ProjectMeta, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ProjectMeta{}, fmt.Errorf("read project.json: %w", err)
	}
	var m ProjectMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return ProjectMeta{}, fmt.Errorf("decode project.json: %w", err)
	}
	return m, nil
}

func writeMeta(path string, meta ProjectMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("encode project.json: %w", err)
	}
	data = append(data, '\n')
	return writeAtomicFile(path, data)
}

func writeAtomicFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}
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
