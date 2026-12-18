// Command pokapoka is a cozy terminal recorder for building voice datasets.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"pokapoka/internal/audio"
	"pokapoka/internal/script"
	"pokapoka/internal/session"
	"pokapoka/internal/ui"
	"pokapoka/internal/workspace"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("pokapoka", flag.ContinueOnError)
	dataDir := fs.String("data", "", "workspace directory for projects (default: $POKAPOKA_DIR or ~/.local/share/pokapoka)")
	outDir := fs.String("o", "out", "output directory when launching directly with a script file")
	sourceID := fs.String("source", "", "pulseaudio/pipewire input source id (default: system default)")
	listSources := fs.Bool("list-sources", false, "list available audio input sources and exit")
	trimStart := fs.Duration("trim-start", 120*time.Millisecond, "lead trim after pressing record to avoid key clicks")
	trimEnd := fs.Duration("trim-end", 100*time.Millisecond, "tail trim before stopping to avoid key clicks")
	showNotes := fs.Bool("notes", true, "show script header notes if present")

	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: pokapoka [flags] [script-file]\n\n")
		fmt.Fprintf(os.Stderr, "run with no script-file to open the project hub, or pass a script-file to record directly.\n\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		return 2
	}

	if *listSources {
		sources, err := audio.ListSources()
		if err != nil {
			fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
			return 1
		}
		for _, s := range sources {
			mark := " "
			if s.Default {
				mark = "*"
			}
			fmt.Printf("%s %s\t%s\n", mark, s.ID, s.Name)
		}
		return 0
	}

	if fs.NArg() > 1 {
		fs.Usage()
		return 2
	}

	eng, err := audio.Open(*sourceID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
		return 1
	}
	defer eng.Close()

	cfg := ui.Config{
		StartTrim: *trimStart,
		EndTrim:   *trimEnd,
		ShowNotes: *showNotes,
	}

	var model tea.Model
	if fs.NArg() == 1 {
		sc, err := script.Load(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
			return 1
		}
		store, err := session.Open(*outDir, sc.Segments)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
			return 1
		}
		model = ui.NewModel(sc, store, eng, cfg)
	} else {
		dir := *dataDir
		if dir == "" {
			dir, err = workspace.DefaultDataDir()
			if err != nil {
				fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
				return 1
			}
		}
		ws, err := workspace.Open(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
			return 1
		}
		hub, err := ui.NewHubModel(ws, eng, cfg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
			return 1
		}
		model = hub
	}

	prog := tea.NewProgram(model)
	if _, err := prog.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "pokapoka: %v\n", err)
		return 1
	}
	return 0
}
