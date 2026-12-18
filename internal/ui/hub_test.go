package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"pokapoka/internal/audio"
	"pokapoka/internal/workspace"
)

func TestHubCreateImportRecordAndRefreshProgress(t *testing.T) {
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open workspace: %v", err)
	}

	srcDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "session-1.md"), []byte("# warm session\n\n### S-001\nHello there.\n\n### S-002\nSecond line.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fake := &fakeRecorder{
		sourceName: "test-mic",
		nextTake: audio.Take{
			SampleRate: 48000,
			Samples:    []int16{500, -500, 250, -250},
			Duration:   3 * time.Second,
			PeakDB:     -7.0,
			RMSDB:      -15.0,
		},
	}

	hub, err := NewHubModel(ws, fake, Config{StartTrim: 120 * time.Millisecond, EndTrim: 100 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewHubModel: %v", err)
	}
	if hub.Screen() != ScreenProjects {
		t.Fatalf("expected ScreenProjects, got %v", hub.Screen())
	}

	// create new project
	var model tea.Model = hub
	model, _ = model.Update(keyRune('n'))
	hub = mustHub(t, model)
	hub.input.SetValue("My Voice Kit")
	model, _ = hub.Update(press(tea.KeyEnter, "", 0))
	hub = mustHub(t, model)
	if hub.Screen() != ScreenSessions {
		t.Fatalf("expected ScreenSessions after create, got %v", hub.Screen())
	}

	// import folder
	model, _ = hub.Update(keyRune('i'))
	hub = mustHub(t, model)
	hub.input.SetValue(srcDir)
	model, _ = hub.Update(press(tea.KeyEnter, "", 0))
	hub = mustHub(t, model)
	if len(hub.activeProj.Sessions) != 1 {
		t.Fatalf("expected 1 imported session, got %d", len(hub.activeProj.Sessions))
	}

	// enter opens recorder
	model, _ = hub.Update(press(tea.KeyEnter, "", 0))
	hub = mustHub(t, model)
	if hub.Screen() != ScreenRecorder || hub.recorder == nil {
		t.Fatalf("expected ScreenRecorder, got %v", hub.Screen())
	}

	// record and keep S-001
	model, _ = hub.Update(press(tea.KeySpace, " ", 0))
	hub = mustHub(t, model)
	model, _ = hub.Update(press(tea.KeySpace, " ", 0))
	hub = mustHub(t, model)
	model, _ = hub.Update(press(tea.KeyEnter, "", 0))
	hub = mustHub(t, model)

	// esc returns to sessions and refreshes progress
	model, cmd := hub.Update(press(tea.KeyEsc, "", 0))
	hub = mustHub(t, model)
	if cmd == nil {
		t.Fatal("expected backToHubMsg cmd on esc")
	}
	model, _ = hub.Update(cmd())
	hub = mustHub(t, model)
	if hub.Screen() != ScreenSessions {
		t.Fatalf("expected ScreenSessions after back, got %v", hub.Screen())
	}
	if hub.activeProj.Kept != 1 || hub.activeProj.Total != 2 {
		t.Fatalf("expected refreshed progress 1/2, got %d/%d", hub.activeProj.Kept, hub.activeProj.Total)
	}
	if !strings.Contains(hub.View().Content, "1/2 kept") {
		t.Fatalf("expected updated progress in sessions view")
	}
}

func mustHub(t *testing.T, model tea.Model) HubModel {
	t.Helper()
	h, ok := model.(HubModel)
	if !ok {
		t.Fatalf("unexpected model type %T", model)
	}
	return h
}
