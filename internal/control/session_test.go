package control

import (
	"bytes"
	"testing"
)

type fakeWriter struct {
	buf bytes.Buffer
}

func (w *fakeWriter) WritePCM(p []byte) error {
	_, err := w.buf.Write(p)
	return err
}

func (w *fakeWriter) Close() error {
	return nil
}

func newTestSession(writer pcmWriter, jitterDepth int) *MediaSession {
	return &MediaSession{
		writer:      writer,
		jitterDepth: jitterDepth,
		pending:     make(map[uint16][]byte),
	}
}

func TestQueuePCMFrameReordersPacketsWithinJitterBuffer(t *testing.T) {
	writer := &fakeWriter{}
	session := newTestSession(writer, 3)

	if err := session.queuePCMFrame(100, []byte{1, 1}); err != nil {
		t.Fatalf("frame 100 error: %v", err)
	}
	if err := session.queuePCMFrame(102, []byte{3, 3}); err != nil {
		t.Fatalf("frame 102 error: %v", err)
	}
	if err := session.queuePCMFrame(101, []byte{2, 2}); err != nil {
		t.Fatalf("frame 101 error: %v", err)
	}

	want := []byte{
		1, 1,
		2, 2,
		3, 3,
	}
	if !bytes.Equal(writer.buf.Bytes(), want) {
		t.Fatalf("unexpected PCM output: got %v want %v", writer.buf.Bytes(), want)
	}
	if session.lost != 0 {
		t.Fatalf("unexpected lost count: got %d want 0", session.lost)
	}
}

func TestQueuePCMFrameInsertsSilenceAfterJitterWindow(t *testing.T) {
	writer := &fakeWriter{}
	session := newTestSession(writer, 2)

	if err := session.queuePCMFrame(10, []byte{1, 2}); err != nil {
		t.Fatalf("frame 10 error: %v", err)
	}
	if err := session.queuePCMFrame(12, []byte{5, 6}); err != nil {
		t.Fatalf("frame 12 error: %v", err)
	}
	if err := session.queuePCMFrame(13, []byte{7, 8}); err != nil {
		t.Fatalf("frame 13 error: %v", err)
	}

	want := []byte{
		1, 2,
		0, 0,
		5, 6,
		7, 8,
	}
	if !bytes.Equal(writer.buf.Bytes(), want) {
		t.Fatalf("unexpected PCM output: got %v want %v", writer.buf.Bytes(), want)
	}
	if session.lost != 1 {
		t.Fatalf("unexpected lost count: got %d want 1", session.lost)
	}
}

func TestFlushPendingForceWritesTrailingBufferedPackets(t *testing.T) {
	writer := &fakeWriter{}
	session := newTestSession(writer, 4)

	if err := session.queuePCMFrame(200, []byte{1, 1}); err != nil {
		t.Fatalf("frame 200 error: %v", err)
	}
	if err := session.queuePCMFrame(202, []byte{3, 3}); err != nil {
		t.Fatalf("frame 202 error: %v", err)
	}
	if err := session.flushPending(true); err != nil {
		t.Fatalf("force flush error: %v", err)
	}

	want := []byte{
		1, 1,
		0, 0,
		3, 3,
	}
	if !bytes.Equal(writer.buf.Bytes(), want) {
		t.Fatalf("unexpected PCM output: got %v want %v", writer.buf.Bytes(), want)
	}
	if session.lost != 1 {
		t.Fatalf("unexpected lost count: got %d want 1", session.lost)
	}
}

func TestQueuePCMFrameDropsLatePacketAfterConcealment(t *testing.T) {
	writer := &fakeWriter{}
	session := newTestSession(writer, 2)

	if err := session.queuePCMFrame(300, []byte{1, 1}); err != nil {
		t.Fatalf("frame 300 error: %v", err)
	}
	if err := session.queuePCMFrame(302, []byte{3, 3}); err != nil {
		t.Fatalf("frame 302 error: %v", err)
	}
	if err := session.queuePCMFrame(303, []byte{4, 4}); err != nil {
		t.Fatalf("frame 303 error: %v", err)
	}
	if err := session.queuePCMFrame(301, []byte{9, 9}); err != nil {
		t.Fatalf("late frame error: %v", err)
	}

	want := []byte{
		1, 1,
		0, 0,
		3, 3,
		4, 4,
	}
	if !bytes.Equal(writer.buf.Bytes(), want) {
		t.Fatalf("unexpected PCM output: got %v want %v", writer.buf.Bytes(), want)
	}
	if session.lost != 1 {
		t.Fatalf("unexpected lost count: got %d want 1", session.lost)
	}
}
