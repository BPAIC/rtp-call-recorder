package media

import (
	"testing"

	"github.com/gotranspile/g722"
)

func TestDecodePayload(t *testing.T) {
	tests := []struct {
		name    string
		codec   Codec
		payload []byte
	}{
		{name: "pcmu", codec: CodecPCMU, payload: []byte{0xFF, 0x7F}},
		{name: "pcma", codec: CodecPCMA, payload: []byte{0xD5, 0x55}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, ok := DecodePayload(tt.codec, tt.payload)
			if !ok {
				t.Fatal("codec not supported")
			}
			if len(out) != len(tt.payload)*2 {
				t.Fatalf("unexpected decoded length: got %d want %d", len(out), len(tt.payload)*2)
			}
		})
	}
}

func TestParseCodecSupportsG722(t *testing.T) {
	codec, ok := ParseCodec("G722")
	if !ok {
		t.Fatal("expected G722 to be supported")
	}
	if codec != CodecG722 {
		t.Fatalf("unexpected codec: got %q want %q", codec, CodecG722)
	}
	if SampleRate(codec) != 16000 {
		t.Fatalf("unexpected sample rate: got %d want 16000", SampleRate(codec))
	}
}

func TestStreamDecoderG722(t *testing.T) {
	decoder, ok := NewStreamDecoder(CodecG722)
	if !ok {
		t.Fatal("expected G722 decoder")
	}

	pcm := []int16{0, 500, -500, 1200, -1200, 2000, -2000, 0}
	encoded := g722.Encode(pcm, g722.Rate64000, 0)
	out, ok := decoder.Decode(encoded)
	if !ok {
		t.Fatal("decode failed")
	}
	if len(out) == 0 {
		t.Fatal("decoded PCM is empty")
	}
	if len(out)%2 != 0 {
		t.Fatalf("decoded PCM length must be even, got %d", len(out))
	}
	if decoder.SampleRate() != 16000 {
		t.Fatalf("unexpected sample rate: got %d want 16000", decoder.SampleRate())
	}
}
