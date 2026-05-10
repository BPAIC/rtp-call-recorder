package wav

import (
	"encoding/binary"
	"fmt"
	"os"
)

type Writer struct {
	file          *os.File
	sampleRate    int
	channels      int
	bitsPerSample int
	dataBytes     uint32
}

func NewWriter(path string, sampleRate, channels, bitsPerSample int) (*Writer, error) {
	file, err := os.Create(path)
	if err != nil {
		return nil, err
	}

	writer := &Writer{
		file:          file,
		sampleRate:    sampleRate,
		channels:      channels,
		bitsPerSample: bitsPerSample,
	}

	if err := writer.writeHeader(0); err != nil {
		_ = file.Close()
		return nil, err
	}

	return writer, nil
}

func (w *Writer) WritePCM(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	if len(p)%2 != 0 {
		return fmt.Errorf("PCM buffer length must be even, got %d", len(p))
	}
	if _, err := w.file.Write(p); err != nil {
		return err
	}
	w.dataBytes += uint32(len(p))
	return nil
}

func (w *Writer) Close() error {
	if _, err := w.file.Seek(0, 0); err != nil {
		_ = w.file.Close()
		return err
	}
	if err := w.writeHeader(w.dataBytes); err != nil {
		_ = w.file.Close()
		return err
	}
	return w.file.Close()
}

func (w *Writer) writeHeader(dataBytes uint32) error {
	byteRate := uint32(w.sampleRate * w.channels * w.bitsPerSample / 8)
	blockAlign := uint16(w.channels * w.bitsPerSample / 8)
	riffSize := 36 + dataBytes

	header := make([]byte, 44)
	copy(header[0:4], []byte("RIFF"))
	binary.LittleEndian.PutUint32(header[4:8], riffSize)
	copy(header[8:12], []byte("WAVE"))
	copy(header[12:16], []byte("fmt "))
	binary.LittleEndian.PutUint32(header[16:20], 16)
	binary.LittleEndian.PutUint16(header[20:22], 1)
	binary.LittleEndian.PutUint16(header[22:24], uint16(w.channels))
	binary.LittleEndian.PutUint32(header[24:28], uint32(w.sampleRate))
	binary.LittleEndian.PutUint32(header[28:32], byteRate)
	binary.LittleEndian.PutUint16(header[32:34], blockAlign)
	binary.LittleEndian.PutUint16(header[34:36], uint16(w.bitsPerSample))
	copy(header[36:40], []byte("data"))
	binary.LittleEndian.PutUint32(header[40:44], dataBytes)

	_, err := w.file.Write(header)
	return err
}
