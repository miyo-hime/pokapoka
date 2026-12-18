package audio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/gophertribe/pulse"
)

type SourceInfo struct {
	ID      string
	Name    string
	Default bool
}

type Engine struct {
	client *pulse.Client
	source *pulse.Source

	mu          sync.Mutex
	recStream   *pulse.RecordStream
	recording   bool
	takeBuf     []int16
	takeStart   time.Time
	takeClipped bool
	liveLevel   Level
	armedAt     time.Time
	lastFrameAt time.Time

	playMu     sync.Mutex
	playCancel context.CancelFunc
	playDone   chan struct{}
	playStream *pulse.PlaybackStream
	playPos    int
	playTotal  int
	playing    bool
}

func Open(sourceID string) (*Engine, error) {
	c, err := pulse.NewClient(pulse.ClientApplicationName("pokapoka"))
	if err != nil {
		return nil, fmt.Errorf("connect pulseaudio: %w", err)
	}

	var src *pulse.Source
	if sourceID == "" {
		src, err = c.DefaultSource()
	} else {
		src, err = c.SourceByID(sourceID)
	}
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("resolve input source: %w", err)
	}
	if src == nil {
		c.Close()
		return nil, errors.New("resolved input source is nil")
	}

	return &Engine{
		client:    c,
		source:    src,
		liveLevel: Level{PeakDB: FloorDB, RMSDB: FloorDB},
	}, nil
}

func ListSources() ([]SourceInfo, error) {
	c, err := pulse.NewClient(pulse.ClientApplicationName("pokapoka"))
	if err != nil {
		return nil, fmt.Errorf("connect pulseaudio: %w", err)
	}
	defer c.Close()

	def, _ := c.DefaultSource()
	defID := ""
	if def != nil {
		defID = def.ID()
	}

	sources, err := c.ListSources()
	if err != nil {
		return nil, fmt.Errorf("list sources: %w", err)
	}
	out := make([]SourceInfo, 0, len(sources))
	for _, s := range sources {
		out = append(out, SourceInfo{
			ID:      s.ID(),
			Name:    s.Name(),
			Default: s.ID() == defID,
		})
	}
	return out, nil
}

func (e *Engine) SourceName() string {
	if e.source == nil {
		return ""
	}
	return e.source.ID()
}

func (e *Engine) Arm() error {
	e.StopPlayback()

	e.mu.Lock()
	if e.recStream != nil {
		e.mu.Unlock()
		return nil
	}
	e.mu.Unlock()

	sink := pulse.Int16Writer(func(buf []int16) (int, error) {
		lvl := Measure(buf)
		e.mu.Lock()
		e.liveLevel = lvl
		e.lastFrameAt = time.Now()
		if e.recording {
			// copy out of packet memory; gate on our own flag since Stop() can trickle frames
			e.takeBuf = append(e.takeBuf, buf...)
			if lvl.Clipped {
				e.takeClipped = true
			}
		}
		e.mu.Unlock()
		// pulse v0.5.1 kills the stream with an unlocked write if writer returns non-nil err
		return len(buf), nil
	})

	// RecordLatency must follow rate and channel options in pulse v0.5.1
	stream, err := e.client.NewRecord(
		sink,
		pulse.RecordSource(e.source),
		pulse.RecordSampleRate(SampleRate),
		pulse.RecordMono,
		pulse.RecordLatency(0.025),
	)
	if err != nil {
		return fmt.Errorf("open record stream: %w", err)
	}
	if stream.SampleRate() != SampleRate || stream.Channels() != 1 {
		stream.Close()
		return fmt.Errorf("unexpected stream format: %d Hz, %d ch", stream.SampleRate(), stream.Channels())
	}

	stream.Start()

	e.mu.Lock()
	e.recStream = stream
	e.armedAt = time.Now()
	e.lastFrameAt = time.Time{}
	e.liveLevel = Level{PeakDB: FloorDB, RMSDB: FloorDB}
	e.mu.Unlock()
	return nil
}

func (e *Engine) Disarm() {
	e.mu.Lock()
	e.recording = false
	stream := e.recStream
	e.recStream = nil
	e.liveLevel = Level{PeakDB: FloorDB, RMSDB: FloorDB}
	e.mu.Unlock()

	if stream != nil {
		stream.Stop()
		stream.Close()
	}
}

func (e *Engine) StartTake() error {
	if err := e.Arm(); err != nil {
		return err
	}
	e.mu.Lock()
	e.takeBuf = make([]int16, 0, SampleRate*10)
	e.takeStart = time.Now()
	e.takeClipped = false
	e.recording = true
	e.mu.Unlock()
	return nil
}

func (e *Engine) StopTake(startTrim, endTrim time.Duration) Take {
	e.mu.Lock()
	e.recording = false
	raw := e.takeBuf
	e.takeBuf = nil
	e.takeClipped = false
	e.mu.Unlock()

	e.Disarm()

	trimmed := TrimEdges(raw, SampleRate, startTrim, endTrim)
	lvl := Measure(trimmed)
	dur := time.Duration(len(trimmed)) * time.Second / SampleRate
	return Take{
		SampleRate: SampleRate,
		Samples:    trimmed,
		Duration:   dur,
		PeakDB:     lvl.PeakDB,
		RMSDB:      lvl.RMSDB,
		Clipped:    lvl.Clipped,
	}
}

func (e *Engine) CancelTake() {
	e.mu.Lock()
	e.recording = false
	e.takeBuf = nil
	e.takeClipped = false
	e.mu.Unlock()
}

func (e *Engine) Snapshot() MeterSnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()

	lvl := e.liveLevel
	waiting := e.recStream != nil && e.lastFrameAt.IsZero() && time.Since(e.armedAt) > 600*time.Millisecond
	if e.recStream == nil || e.lastFrameAt.IsZero() || time.Since(e.lastFrameAt) > 250*time.Millisecond {
		lvl = Level{PeakDB: FloorDB, RMSDB: FloorDB}
	}
	var elapsed time.Duration
	if e.recording {
		elapsed = time.Since(e.takeStart)
	}
	return MeterSnapshot{
		Level:       lvl,
		Recording:   e.recording,
		Elapsed:     elapsed,
		TakeClipped: e.takeClipped,
		Waiting:     waiting,
	}
}

func (e *Engine) StartPlayback(sampleRate int, samples []int16, onDone func(error)) error {
	if len(samples) == 0 {
		return errors.New("empty take")
	}
	e.StopPlayback()
	e.Disarm()

	buf := make([]int16, len(samples))
	copy(buf, samples)

	ctx, cancel := context.WithCancel(context.Background())

	var offset int
	doneCh := make(chan struct{})
	var closeOnce sync.Once
	signalDone := func() { closeOnce.Do(func() { close(doneCh) }) }

	reader := pulse.Int16Reader(func(dst []int16) (int, error) {
		if ctx.Err() != nil {
			signalDone()
			return 0, pulse.EndOfData
		}
		if offset >= len(buf) {
			signalDone()
			return 0, pulse.EndOfData
		}
		n := copy(dst, buf[offset:])
		offset += n

		e.playMu.Lock()
		e.playPos = offset
		e.playMu.Unlock()

		if offset >= len(buf) {
			signalDone()
			return n, pulse.EndOfData
		}
		return n, nil
	})

	stream, err := e.client.NewPlayback(
		reader,
		pulse.PlaybackSampleRate(sampleRate),
		pulse.PlaybackMono,
		pulse.PlaybackLatency(0.05),
	)
	if err != nil {
		cancel()
		return fmt.Errorf("open playback stream: %w", err)
	}

	playDone := make(chan struct{})
	e.playMu.Lock()
	e.playCancel = cancel
	e.playDone = playDone
	e.playStream = stream
	e.playPos = 0
	e.playTotal = len(buf)
	e.playing = true
	e.playMu.Unlock()

	if err := stream.StartContext(ctx); err != nil {
		e.clearPlayback(stream, cancel)
		close(playDone)
		return fmt.Errorf("start playback: %w", err)
	}

	go func() {
		defer close(playDone)
		defer e.clearPlayback(stream, cancel)
		select {
		case <-doneCh:
			_ = stream.DrainContext(ctx)
		case <-ctx.Done():
		}
		if onDone != nil && ctx.Err() == nil {
			onDone(stream.Error())
		}
	}()
	return nil
}

func (e *Engine) StopPlayback() {
	e.playMu.Lock()
	cancel := e.playCancel
	done := e.playDone
	e.playCancel = nil
	e.playDone = nil
	e.playStream = nil
	e.playing = false
	e.playPos = 0
	e.playTotal = 0
	e.playMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (e *Engine) clearPlayback(stream *pulse.PlaybackStream, cancel context.CancelFunc) {
	cancel()
	e.playMu.Lock()
	if e.playStream == stream {
		e.playStream = nil
		e.playCancel = nil
		e.playDone = nil
		e.playing = false
		e.playPos = 0
		e.playTotal = 0
	}
	e.playMu.Unlock()
	// pulse v0.5.1 PlaybackStream.Close is not concurrency-safe; only this owner closes it
	stream.Stop()
	_ = stream.Close()
}

func (e *Engine) PlaybackProgress() (playing bool, progress float64) {
	e.playMu.Lock()
	defer e.playMu.Unlock()
	if !e.playing || e.playTotal == 0 {
		return false, 0
	}
	p := float64(e.playPos) / float64(e.playTotal)
	if p > 1 {
		p = 1
	}
	return true, p
}

func (e *Engine) Close() {
	e.StopPlayback()
	e.Disarm()
	if e.client != nil {
		e.client.Close()
	}
}
