package session

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func WriteWav(path string, sampleRate int, samples []int16) error {
	if sampleRate <= 0 {
		return fmt.Errorf("invalid sample rate %d", sampleRate)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create wav dir: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".wav-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp wav: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	dataBytes := uint32(len(samples) * 2)
	header := [44]byte{}
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:8], 36+dataBytes)
	copy(header[8:12], "WAVE")
	copy(header[12:16], "fmt ")
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], 1)
	binary.LittleEndian.PutUint32(header[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], uint32(sampleRate*2))
	binary.LittleEndian.PutUint16(header[32:34], 2)
	binary.LittleEndian.PutUint16(header[34:36], 16)
	copy(header[36:40], "data")
	binary.LittleEndian.PutUint32(header[40:44], dataBytes)

	if _, err := tmp.Write(header[:]); err != nil {
		cleanup()
		return fmt.Errorf("write wav header: %w", err)
	}
	pcm := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(s))
	}
	if _, err := tmp.Write(pcm); err != nil {
		cleanup()
		return fmt.Errorf("write wav pcm: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync wav: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		cleanup()
		return fmt.Errorf("chmod wav: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close wav: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename wav: %w", err)
	}
	return nil
}

func ReadWav(path string) (int, []int16, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, nil, fmt.Errorf("open wav %s: %w", path, err)
	}
	defer f.Close()

	var riff [12]byte
	if _, err := io.ReadFull(f, riff[:]); err != nil {
		return 0, nil, fmt.Errorf("read riff header: %w", err)
	}
	if string(riff[0:4]) != "RIFF" || string(riff[8:12]) != "WAVE" {
		return 0, nil, errors.New("not a RIFF/WAVE file")
	}

	var sampleRate int
	var hasFmt bool
	var samples []int16
	var hasData bool

	for {
		var chunkHdr [8]byte
		_, err := io.ReadFull(f, chunkHdr[:])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, nil, fmt.Errorf("read chunk header: %w", err)
		}
		chunkID := string(chunkHdr[0:4])
		chunkSize := int64(binary.LittleEndian.Uint32(chunkHdr[4:8]))

		switch chunkID {
		case "fmt ":
			if chunkSize < 16 {
				return 0, nil, errors.New("short fmt chunk")
			}
			buf := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0, nil, fmt.Errorf("read fmt chunk: %w", err)
			}
			audioFmt := binary.LittleEndian.Uint16(buf[0:2])
			channels := binary.LittleEndian.Uint16(buf[2:4])
			rate := binary.LittleEndian.Uint32(buf[4:8])
			bits := binary.LittleEndian.Uint16(buf[14:16])
			if audioFmt != 1 || channels != 1 || bits != 16 {
				return 0, nil, fmt.Errorf("unsupported wav format: pcm=%d ch=%d bits=%d", audioFmt, channels, bits)
			}
			sampleRate = int(rate)
			hasFmt = true
		case "data":
			if chunkSize%2 != 0 {
				return 0, nil, errors.New("odd pcm data chunk length")
			}
			buf := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, buf); err != nil {
				return 0, nil, fmt.Errorf("read data chunk: %w", err)
			}
			samples = make([]int16, len(buf)/2)
			for i := range samples {
				samples[i] = int16(binary.LittleEndian.Uint16(buf[i*2:]))
			}
			hasData = true
		default:
			if _, err := io.CopyN(io.Discard, f, chunkSize); err != nil {
				return 0, nil, fmt.Errorf("skip chunk %q: %w", chunkID, err)
			}
		}
		if chunkSize%2 == 1 {
			if _, err := io.CopyN(io.Discard, f, 1); err != nil && !errors.Is(err, io.EOF) {
				return 0, nil, fmt.Errorf("skip pad byte: %w", err)
			}
		}
	}

	if !hasFmt || !hasData {
		return 0, nil, errors.New("wav missing fmt or data chunk")
	}
	return sampleRate, samples, nil
}
