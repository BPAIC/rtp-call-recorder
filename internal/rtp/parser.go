package rtp

import (
	"encoding/binary"
	"fmt"
)

type Packet struct {
	PayloadType    uint8
	SequenceNumber uint16
	Timestamp      uint32
	SSRC           uint32
	Marker         bool
	Payload        []byte
}

func ParsePacket(raw []byte) (Packet, error) {
	if len(raw) < 12 {
		return Packet{}, fmt.Errorf("packet too short: %d", len(raw))
	}

	version := raw[0] >> 6
	if version != 2 {
		return Packet{}, fmt.Errorf("unsupported RTP version: %d", version)
	}

	cc := int(raw[0] & 0x0F)
	hasExtension := raw[0]&0x10 != 0
	hasPadding := raw[0]&0x20 != 0

	headerLen := 12 + cc*4
	if len(raw) < headerLen {
		return Packet{}, fmt.Errorf("packet shorter than header: %d < %d", len(raw), headerLen)
	}

	if hasExtension {
		if len(raw) < headerLen+4 {
			return Packet{}, fmt.Errorf("packet too short for extension header")
		}
		extWords := int(binary.BigEndian.Uint16(raw[headerLen+2 : headerLen+4]))
		headerLen += 4 + extWords*4
		if len(raw) < headerLen {
			return Packet{}, fmt.Errorf("packet too short for extension data")
		}
	}

	payloadEnd := len(raw)
	if hasPadding {
		paddingLen := int(raw[len(raw)-1])
		if paddingLen == 0 || paddingLen > len(raw)-headerLen {
			return Packet{}, fmt.Errorf("invalid padding length: %d", paddingLen)
		}
		payloadEnd -= paddingLen
	}

	if payloadEnd < headerLen {
		return Packet{}, fmt.Errorf("packet payload end before header")
	}

	payload := raw[headerLen:payloadEnd]
	if len(payload) == 0 {
		return Packet{}, fmt.Errorf("empty RTP payload")
	}

	return Packet{
		PayloadType:    raw[1] & 0x7F,
		SequenceNumber: binary.BigEndian.Uint16(raw[2:4]),
		Timestamp:      binary.BigEndian.Uint32(raw[4:8]),
		SSRC:           binary.BigEndian.Uint32(raw[8:12]),
		Marker:         raw[1]&0x80 != 0,
		Payload:        payload,
	}, nil
}

func LooksLikeRTCP(raw []byte) bool {
	if len(raw) < 2 {
		return false
	}
	if raw[0]>>6 != 2 {
		return false
	}
	return raw[1] >= 200 && raw[1] <= 204
}
