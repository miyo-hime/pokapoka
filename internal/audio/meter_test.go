package audio

import (
	"math"
	"testing"
	"time"
)

func TestMeasureSilenceNominalAndClip(t *testing.T) {
	silent := Measure(make([]int16, 480))
	if silent.PeakDB != FloorDB || silent.RMSDB != FloorDB || silent.Clipped {
		t.Fatalf("unexpected silence metrics: %+v", silent)
	}

	nominal := make([]int16, 480)
	for i := range nominal {
		nominal[i] = int16(16384 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
	}
	lvl := Measure(nominal)
	if lvl.Clipped {
		t.Fatalf("nominal sine flagged as clipped: %+v", lvl)
	}
	if lvl.PeakDB < -6.5 || lvl.PeakDB > -5.5 {
		t.Fatalf("expected peak around -6 dBFS, got %.2f", lvl.PeakDB)
	}
	if lvl.RMSDB < -9.5 || lvl.RMSDB > -8.5 {
		t.Fatalf("expected rms around -9 dBFS, got %.2f", lvl.RMSDB)
	}

	clipped := Measure([]int16{100, -32768, 50})
	if !clipped.Clipped {
		t.Fatalf("expected full-scale negative sample to latch clip: %+v", clipped)
	}
}

func TestTrimEdgesRespectsMinimumTakeLength(t *testing.T) {
	oneSec := make([]int16, SampleRate)
	for i := range oneSec {
		oneSec[i] = int16(i % 1000)
	}
	trimmed := TrimEdges(oneSec, SampleRate, 120*time.Millisecond, 100*time.Millisecond)
	wantLen := SampleRate - int(220*time.Millisecond*SampleRate/time.Second)
	if len(trimmed) != wantLen {
		t.Fatalf("got trimmed len %d, want %d", len(trimmed), wantLen)
	}

	tiny := make([]int16, SampleRate/5)
	untouched := TrimEdges(tiny, SampleRate, 120*time.Millisecond, 100*time.Millisecond)
	if len(untouched) != len(tiny) {
		t.Fatalf("short take should not be trimmed: got %d, want %d", len(untouched), len(tiny))
	}
}

func TestNormDBBounds(t *testing.T) {
	if NormDB(-90) != 0 || NormDB(FloorDB) != 0 {
		t.Fatalf("expected 0 at floor")
	}
	if NormDB(0) != 1 || NormDB(3) != 1 {
		t.Fatalf("expected 1 at ceiling")
	}
	mid := NormDB(FloorDB / 2)
	if math.Abs(mid-0.5) > 0.001 {
		t.Fatalf("expected 0.5 at midpoint, got %f", mid)
	}
}
