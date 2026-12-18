package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"pokapoka/internal/session"
)

func TestCreateImportFolderAndAggregateProgress(t *testing.T) {
	wsDir := t.TempDir()
	ws, err := Open(wsDir)
	if err != nil {
		t.Fatalf("Open workspace: %v", err)
	}

	proj, err := ws.CreateProject("Warm Voice Set")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if proj.Meta.Slug != "warm-voice-set" {
		t.Fatalf("got slug %q, want warm-voice-set", proj.Meta.Slug)
	}

	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "01-intro.md"), []byte("# intro\n\n### A-001\nHello.\n\n### A-002\nWorld.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "02-more.md"), []byte("# more\n\n### B-001\nAnother line.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "ignore.bin"), []byte("not a script"), 0o644); err != nil {
		t.Fatal(err)
	}

	imported, err := ws.Import(proj.Meta.Slug, srcDir)
	if err != nil {
		t.Fatalf("Import dir: %v", err)
	}
	if len(imported) != 2 || imported[0] != "01-intro.md" || imported[1] != "02-more.md" {
		t.Fatalf("unexpected imported list: %v", imported)
	}

	// originals can vanish because scripts are copied into the project
	if err := os.RemoveAll(srcDir); err != nil {
		t.Fatal(err)
	}

	_, store, err := ws.OpenSession(proj.Meta.Slug, "01-intro.md")
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	if err := store.SaveTake("A-001", 48000, []int16{100, -100}, "Hello.", session.TakeMeta{DurationSec: 3.5, PeakDB: -8}, false); err != nil {
		t.Fatalf("SaveTake: %v", err)
	}

	list, err := ws.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 project, got %d", len(list))
	}
	p := list[0]
	if p.Kept != 1 || p.Total != 3 || p.DurationSec != 3.5 {
		t.Fatalf("unexpected aggregate: kept=%d total=%d dur=%.1f", p.Kept, p.Total, p.DurationSec)
	}
	if len(p.Sessions) != 2 || p.Sessions[0].Kept != 1 || p.Sessions[0].Total != 2 || p.Sessions[1].Kept != 0 || p.Sessions[1].Total != 1 {
		t.Fatalf("unexpected session summaries: %+v", p.Sessions)
	}

	// check 0644 permissions on written wav and metadata
	wavInfo, err := os.Stat(store.WavPath("A-001"))
	if err != nil {
		t.Fatal(err)
	}
	if wavInfo.Mode().Perm() != 0o644 {
		t.Fatalf("got wav perm %o, want 0644", wavInfo.Mode().Perm())
	}
}

func TestImportSingleFileAndDuplicateRejection(t *testing.T) {
	ws, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj, err := ws.CreateProject("Solo")
	if err != nil {
		t.Fatal(err)
	}

	f := filepath.Join(t.TempDir(), "lines.txt")
	if err := os.WriteFile(f, []byte("Line one.\nLine two.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Import(proj.Meta.Slug, f); err != nil {
		t.Fatalf("Import single file: %v", err)
	}
	if _, err := ws.Import(proj.Meta.Slug, f); err == nil {
		t.Fatal("expected duplicate single-file import error")
	}
}
