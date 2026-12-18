# pokapoka

terminal voice-dataset recorder for linux (pipewire-pulse / pulseaudio). built in Go with bubbletea v2 and pure-Go pulse capture, no cgo.

it reads a prompt script one segment at a time, shows a live level meter with clip detection, plays takes back before you keep them, writes 48kHz mono s16 WAVs (`wavs/<ID>.wav`), and maintains an LJSpeech `metadata.csv` as you go.

## install

```sh
go build -o ~/.local/bin/pokapoka .
```

## usage

run `pokapoka` with no arguments to open the project hub. projects live under `~/.local/share/pokapoka/projects/<slug>/` (override with `POKAPOKA_DIR` or `-data`), each holding its copied scripts, shared `wavs/`, `metadata.csv`, `flagged.tsv`, and resume state. press `n` to make a project and `i` to import a script file or a whole folder of scripts.

for a one-off session without a project:

```sh
pokapoka -o ./out script.md
```

useful flags: `-source <id>` to pick a non-default input (`-list-sources` prints them), `-trim-start 120ms` and `-trim-end 100ms` to shave spacebar clicks off the edges.

## script formats

auto-detected on load:

- markdown sections starting with `### ID` (or `### ID - Title`); `*italic*` / `_emphasis_` renders styled on screen and strips out when written to `metadata.csv`. optional `# title` and preamble notes above the first section show up as session notes (`n` to toggle).
- delimited lines: `id|text`, `id<tab>text`, or `id<tab>file.wav<tab>text`.
- plain text: one segment per non-empty line, auto-numbered (`0001`, ...).

## keys

in the hub: `n` new project, `i` import file or folder (`tab` completes paths), `enter` open, `esc` back.

in the recorder: `space` record / stop, `m` pause mic, `p` play back take (in review or on an already-saved segment), `enter` / `k` keep, `r` retake, `e` edit transcript inline (`ctrl+s` saves), `f` keep wav and flag for later transcript cleanup (omits the row from `metadata.csv` until edited), `s` skip, `←`/`→` navigate, `g` jump to next unfinished segment, `j`/`k` or arrows scroll long prompts even while recording, `esc` back to sessions.

## license

Apache-2.0. see [LICENSE](LICENSE).
