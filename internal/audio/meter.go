package audio

import (
	"math"
	"time"
)

const (
	SampleRate    = 48000
	FloorDB       = -60.0
	ClipThreshold = 32760
	minKeptTake   = 250 * time.Millisecond
)

type Level struct {
	PeakDB  float64
	RMSDB   float64
	Clipped bool
}

type MeterSnapshot struct {
	Level       Level
	Recording   bool
	Elapsed     time.Duration
	TakeClipped bool
	Waiting     bool
}

type Take struct {
	SampleRate int
	Samples    []int16
	Duration   time.Duration
	PeakDB     float64
	RMSDB      float64
	Clipped    bool
}

func Measure(samples []int16) Level {
	if len(samples) == 0 {
		return Level{PeakDB: FloorDB, RMSDB: FloorDB}
	}
	var peak int
	var sum float64
	for _, s := range samples {
		v := int(s)
		if v < 0 {
			v = -v
		}
		if v > peak {
			peak = v
		}
		f := float64(s)
		sum += f * f
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	return Level{
		PeakDB:  toDBFS(float64(peak)),
		RMSDB:   toDBFS(rms),
		Clipped: peak >= ClipThreshold,
	}
}

func NormDB(db float64) float64 {
	if db <= FloorDB {
		return 0
	}
	if db >= 0 {
		return 1
	}
	return (db - FloorDB) / (0 - FloorDB)
}

func TrimEdges(samples []int16, sampleRate int, startTrim, endTrim time.Duration) []int16 {
	if len(samples) == 0 || sampleRate <= 0 {
		return nil
	}
	startN := int(startTrim * time.Duration(sampleRate) / time.Second)
	endN := int(endTrim * time.Duration(sampleRate) / time.Second)
	minN := int(minKeptTake * time.Duration(sampleRate) / time.Second)
	if startN < 0 {
		startN = 0
	}
	if endN < 0 {
		endN = 0
	}
	if startN+endN+minN > len(samples) {
		out := make([]int16, len(samples))
		copy(out, samples)
		return out
	}
	trimmed := samples[startN : len(samples)-endN]
	out := make([]int16, len(trimmed))
	copy(out, trimmed)
	return out
}

func toDBFS(v float64) float64 {
	if v <= 0 {
		return FloorDB
	}
	db := 20 * math.Log10(v/32768.0)
	if db < FloorDB {
		return FloorDB
	}
	return db
}
