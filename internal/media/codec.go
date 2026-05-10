package media

import (
	"encoding/binary"
	"strings"

	"github.com/gotranspile/g722"
)

type Codec string

const (
	CodecPCMU Codec = "pcmu"
	CodecPCMA Codec = "pcma"
	CodecG722 Codec = "g722"
)

func ParseCodec(raw string) (Codec, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(CodecPCMU), "g711u", "mulaw", "mu-law", "ulaw", "u-law":
		return CodecPCMU, true
	case string(CodecPCMA), "g711a", "alaw", "a-law":
		return CodecPCMA, true
	case string(CodecG722), "g.722":
		return CodecG722, true
	default:
		return "", false
	}
}

type StreamDecoder interface {
	Codec() Codec
	SampleRate() int
	Decode(payload []byte) ([]byte, bool)
}

func NewStreamDecoder(codec Codec) (StreamDecoder, bool) {
	switch codec {
	case CodecPCMU:
		return pcmuDecoder{}, true
	case CodecPCMA:
		return pcmaDecoder{}, true
	case CodecG722:
		return &g722Decoder{decoder: g722.NewDecoder(g722.Rate64000, 0)}, true
	default:
		return nil, false
	}
}

func SampleRate(codec Codec) int {
	switch codec {
	case CodecG722:
		return 16000
	default:
		return 8000
	}
}

func DecodePayload(codec Codec, payload []byte) ([]byte, bool) {
	decoder, ok := NewStreamDecoder(codec)
	if !ok {
		return nil, false
	}
	return decoder.Decode(payload)
}

type pcmuDecoder struct{}

func (pcmuDecoder) Codec() Codec {
	return CodecPCMU
}

func (pcmuDecoder) SampleRate() int {
	return 8000
}

func (pcmuDecoder) Decode(payload []byte) ([]byte, bool) {
	return decodeMuLaw(payload), true
}

type pcmaDecoder struct{}

func (pcmaDecoder) Codec() Codec {
	return CodecPCMA
}

func (pcmaDecoder) SampleRate() int {
	return 8000
}

func (pcmaDecoder) Decode(payload []byte) ([]byte, bool) {
	return decodeALaw(payload), true
}

type g722Decoder struct {
	decoder *g722.Decoder
}

func (d *g722Decoder) Codec() Codec {
	return CodecG722
}

func (d *g722Decoder) SampleRate() int {
	return 16000
}

func (d *g722Decoder) Decode(payload []byte) ([]byte, bool) {
	if len(payload) == 0 {
		return nil, true
	}

	samples := make([]int16, len(payload)*2)
	count := d.decoder.Decode(samples, payload)
	out := make([]byte, count*2)
	for i, sample := range samples[:count] {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(sample))
	}
	return out, true
}

func decodeMuLaw(payload []byte) []byte {
	out := make([]byte, len(payload)*2)
	for i, b := range payload {
		sample := muLawToLinear(b)
		out[i*2] = byte(sample)
		out[i*2+1] = byte(sample >> 8)
	}
	return out
}

func decodeALaw(payload []byte) []byte {
	out := make([]byte, len(payload)*2)
	for i, b := range payload {
		sample := aLawToLinear(b)
		out[i*2] = byte(sample)
		out[i*2+1] = byte(sample >> 8)
	}
	return out
}

func muLawToLinear(v byte) int16 {
	v = ^v
	sign := v & 0x80
	exponent := (v >> 4) & 0x07
	mantissa := v & 0x0F

	sample := ((int(mantissa) << 3) + 0x84) << exponent
	sample -= 0x84

	if sign != 0 {
		return int16(-sample)
	}
	return int16(sample)
}

func aLawToLinear(v byte) int16 {
	v ^= 0x55

	sign := v & 0x80
	exponent := (v >> 4) & 0x07
	mantissa := v & 0x0F

	var sample int
	if exponent == 0 {
		sample = int(mantissa)<<4 + 8
	} else {
		sample = ((int(mantissa) << 4) + 0x108) << (exponent - 1)
	}

	if sign == 0 {
		return int16(-sample)
	}
	return int16(sample)
}
