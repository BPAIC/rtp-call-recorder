package rtp

import "testing"

func TestParsePacket(t *testing.T) {
	raw := []byte{
		0x80, 0x08,
		0x12, 0x34,
		0x01, 0x02, 0x03, 0x04,
		0x11, 0x22, 0x33, 0x44,
		0xD5, 0x55, 0x42,
	}

	packet, err := ParsePacket(raw)
	if err != nil {
		t.Fatalf("ParsePacket returned error: %v", err)
	}

	if packet.PayloadType != 8 {
		t.Fatalf("unexpected payload type: %d", packet.PayloadType)
	}
	if packet.SequenceNumber != 0x1234 {
		t.Fatalf("unexpected sequence number: %d", packet.SequenceNumber)
	}
	if packet.Timestamp != 0x01020304 {
		t.Fatalf("unexpected timestamp: %d", packet.Timestamp)
	}
	if packet.SSRC != 0x11223344 {
		t.Fatalf("unexpected ssrc: %08x", packet.SSRC)
	}
	if len(packet.Payload) != 3 {
		t.Fatalf("unexpected payload length: %d", len(packet.Payload))
	}
}

func TestLooksLikeRTCP(t *testing.T) {
	raw := []byte{0x80, 200, 0x00, 0x06}
	if !LooksLikeRTCP(raw) {
		t.Fatal("expected packet to look like RTCP")
	}
}
