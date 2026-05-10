package control

import (
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bpaic/rtp-call-recorder/internal/media"
	"github.com/bpaic/rtp-call-recorder/internal/rtp"
	"github.com/bpaic/rtp-call-recorder/internal/wav"
)

const (
	defaultFramePCMBytes = 320
	maxConcealmentFrames = 50
)

type pcmWriter interface {
	WritePCM([]byte) error
	Close() error
}

type SessionResult struct {
	Message      Message
	FilePath     string
	InputName    string
	Codec        string
	ClosedReason string
	RecordedAt   string
	Duration     time.Duration
	Packets      uint64
	Lost         uint64
	FileSize     int64
}

type MediaSession struct {
	logger      *log.Logger
	message     Message
	serverAddr  string
	outputDir   string
	idleTimeout time.Duration
	jitterDepth int
	port        int

	codec       media.Codec
	decoder     media.StreamDecoder
	conn        *net.UDPConn
	writer      pcmWriter
	filePath    string
	startedAt   time.Time
	lastPacket  time.Time
	packets     uint64
	lost        uint64
	frameBytes  int
	expectedSeq uint16
	hasExpected bool
	pending     map[uint16][]byte
	closed      bool
	closeOnce   sync.Once
	closeNotify chan struct{}
	onClosed    func(SessionResult)
	mu          sync.Mutex
}

func NewMediaSession(
	logger *log.Logger,
	msg Message,
	serverAddr string,
	outputDir string,
	idleTimeout time.Duration,
	jitterDepth int,
	port int,
	onClosed func(SessionResult),
) (*MediaSession, error) {
	codec, ok := media.ParseCodec(msg.Codec)
	if !ok {
		return nil, fmt.Errorf("unsupported codec %q", msg.Codec)
	}

	decoder, ok := media.NewStreamDecoder(codec)
	if !ok {
		return nil, fmt.Errorf("unsupported codec %q", msg.Codec)
	}

	ip := net.ParseIP(serverAddr)
	if ip == nil {
		ip = net.IPv4zero
	}

	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: ip, Port: port})
	if err != nil {
		return nil, fmt.Errorf("listen udp on %s:%d: %w", serverAddr, port, err)
	}

	filePath, writer, err := createWriter(outputDir, msg, codec, decoder.SampleRate())
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	now := time.Now()
	if jitterDepth < 1 {
		jitterDepth = 1
	}

	return &MediaSession{
		logger:      logger,
		message:     msg,
		serverAddr:  serverAddr,
		outputDir:   outputDir,
		idleTimeout: idleTimeout,
		jitterDepth: jitterDepth,
		port:        port,
		codec:       codec,
		decoder:     decoder,
		conn:        conn,
		writer:      writer,
		filePath:    filePath,
		startedAt:   now,
		lastPacket:  now,
		pending:     make(map[uint16][]byte, jitterDepth+1),
		closeNotify: make(chan struct{}),
		onClosed:    onClosed,
	}, nil
}

func (s *MediaSession) Start() {
	go s.loop()
}

func (s *MediaSession) Port() int {
	return s.port
}

func (s *MediaSession) Close(reason string) {
	s.closeWithReason(reason)
}

func (s *MediaSession) Done() <-chan struct{} {
	return s.closeNotify
}

func (s *MediaSession) loop() {
	buffer := make([]byte, 65535)

	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(time.Second))
		n, remote, err := s.conn.ReadFromUDP(buffer)
		if err != nil {
			select {
			case <-s.closeNotify:
				return
			default:
			}
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				s.mu.Lock()
				closed := s.closed
				idle := time.Since(s.lastPacket) >= s.idleTimeout
				s.mu.Unlock()
				if !closed && idle {
					s.closeWithReason("idle_timeout")
					return
				}
				continue
			}
			s.logger.Printf("session id=%s port=%d read error=%v", s.message.ID, s.port, err)
			s.closeWithReason("udp_error")
			return
		}

		s.handlePacket(buffer[:n], remote)
	}
}

func (s *MediaSession) handlePacket(raw []byte, remote *net.UDPAddr) {
	if rtp.LooksLikeRTCP(raw) {
		return
	}

	packet, err := rtp.ParsePacket(raw)
	if err != nil {
		s.logger.Printf("session id=%s port=%d remote=%s drop reason=%v", s.message.ID, s.port, remote.String(), err)
		return
	}

	pcm, ok := s.decoder.Decode(packet.Payload)
	if !ok {
		s.logger.Printf("session id=%s port=%d remote=%s unsupported codec=%s", s.message.ID, s.port, remote.String(), s.codec)
		s.closeWithReason("unsupported_codec")
		return
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.lastPacket = time.Now()
	s.packets++
	err = s.queuePCMFrame(packet.SequenceNumber, pcm)
	s.mu.Unlock()

	if err != nil {
		s.logger.Printf("session id=%s port=%d write error=%v", s.message.ID, s.port, err)
		s.closeWithReason("write_error")
	}
}

func (s *MediaSession) queuePCMFrame(seq uint16, pcm []byte) error {
	if len(pcm) == 0 {
		return nil
	}

	if !s.hasExpected {
		s.expectedSeq = seq
		s.hasExpected = true
	}

	if seqBefore(seq, s.expectedSeq) {
		return nil
	}

	if _, exists := s.pending[seq]; exists {
		return nil
	}

	s.pending[seq] = pcm
	s.frameBytes = len(pcm)

	return s.flushPending(false)
}

func (s *MediaSession) flushPending(force bool) error {
	if !s.hasExpected {
		return nil
	}

	for {
		if pcm, ok := s.pending[s.expectedSeq]; ok {
			delete(s.pending, s.expectedSeq)
			s.frameBytes = len(pcm)
			if err := s.writer.WritePCM(pcm); err != nil {
				return err
			}
			s.expectedSeq++
			continue
		}

		if len(s.pending) == 0 {
			return nil
		}
		if !force && len(s.pending) < s.jitterDepth {
			return nil
		}

		nextSeq, nextPCM, ok := s.nextPendingFrame()
		if !ok {
			return nil
		}

		gap := int(uint16(nextSeq - s.expectedSeq))
		if gap <= 0 {
			delete(s.pending, nextSeq)
			continue
		}

		if gap > maxConcealmentFrames {
			s.lost += uint64(gap)
			s.logger.Printf("session id=%s port=%d large seq gap=%d expected=%d next=%d resync=true",
				s.message.ID, s.port, gap, s.expectedSeq, nextSeq)
			s.expectedSeq = nextSeq
			continue
		}

		if err := s.writeSilenceFrames(gap, len(nextPCM)); err != nil {
			return err
		}
		s.lost += uint64(gap)
		s.expectedSeq = nextSeq
	}
}

func (s *MediaSession) nextPendingFrame() (uint16, []byte, bool) {
	var (
		bestSeq  uint16
		bestPCM  []byte
		bestDist int
		found    bool
	)

	for seq, pcm := range s.pending {
		dist := int(uint16(seq - s.expectedSeq))
		if !found || dist < bestDist {
			bestSeq = seq
			bestPCM = pcm
			bestDist = dist
			found = true
		}
	}

	return bestSeq, bestPCM, found
}

func (s *MediaSession) writeSilenceFrames(count int, frameSizeHint int) error {
	if count <= 0 {
		return nil
	}

	frameBytes := frameSizeHint
	if frameBytes <= 0 {
		frameBytes = s.frameBytes
	}
	if frameBytes <= 0 {
		frameBytes = defaultFramePCMBytes
	}

	silence := make([]byte, frameBytes)
	for i := 0; i < count; i++ {
		if err := s.writer.WritePCM(silence); err != nil {
			return err
		}
	}

	if s.frameBytes == 0 {
		s.frameBytes = frameBytes
	}
	return nil
}

func (s *MediaSession) closeWithReason(reason string) {
	s.closeOnce.Do(func() {
		close(s.closeNotify)
		_ = s.conn.Close()

		s.mu.Lock()
		s.closed = true
		flushErr := s.flushPending(true)
		closeErr := s.writer.Close()
		duration := s.lastPacket.Sub(s.startedAt).Truncate(time.Millisecond)
		packets := s.packets
		lost := s.lost
		filePath := s.filePath
		startedAt := s.startedAt
		inputName := filepath.Base(s.filePath)
		codecName := string(s.codec)
		callback := s.onClosed
		message := s.message
		s.mu.Unlock()

		if flushErr != nil {
			s.logger.Printf("session flush error id=%s reason=%s port=%d error=%v", s.message.ID, reason, s.port, flushErr)
		}
		if closeErr != nil {
			s.logger.Printf("session closed id=%s reason=%s port=%d packets=%d lost=%d duration=%s file=%s close_error=%v",
				s.message.ID, reason, s.port, packets, lost, duration, filePath, closeErr)
		} else {
			s.logger.Printf("session closed id=%s reason=%s port=%d packets=%d lost=%d duration=%s file=%s",
				s.message.ID, reason, s.port, packets, lost, duration, filePath)
		}

		if flushErr != nil || closeErr != nil || callback == nil {
			return
		}

		stat, err := os.Stat(filePath)
		if err != nil {
			s.logger.Printf("session upload skip id=%s reason=%s file=%s error=%v", s.message.ID, reason, filePath, err)
			return
		}
		if stat.Size() <= 44 {
			s.logger.Printf("session upload skip id=%s reason=%s file=%s file_size=%d", s.message.ID, reason, filePath, stat.Size())
			return
		}

		callback(SessionResult{
			Message:      message,
			FilePath:     filePath,
			InputName:    inputName,
			Codec:        codecName,
			ClosedReason: reason,
			RecordedAt:   startedAt.UTC().Format(time.RFC3339),
			Duration:     duration,
			Packets:      packets,
			Lost:         lost,
			FileSize:     stat.Size(),
		})
	})
}

func createWriter(outputDir string, msg Message, codec media.Codec, sampleRate int) (string, *wav.Writer, error) {
	dayDir := filepath.Join(outputDir, time.Now().Format("2006-01-02"))
	if err := os.MkdirAll(dayDir, 0o755); err != nil {
		return "", nil, fmt.Errorf("mkdir output dir: %w", err)
	}

	base := fmt.Sprintf("%s_%s_local-%s_remote-%s_id-%s_%s.wav",
		time.Now().UTC().Format("20060102T150405Z"),
		sanitizeFilename(strings.ToLower(msg.Dir)),
		sanitizeFilename(msg.LocalNumber),
		sanitizeFilename(msg.RemoteNumber),
		sanitizeFilename(msg.ID),
		codec,
	)
	path := filepath.Join(dayDir, base)

	writer, err := wav.NewWriter(path, sampleRate, 1, 16)
	if err != nil {
		return "", nil, fmt.Errorf("create wav writer: %w", err)
	}
	return path, writer, nil
}

func seqBefore(a, b uint16) bool {
	return int16(a-b) < 0
}

func sanitizeFilename(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}

	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}

	sanitized := strings.Trim(b.String(), "._-")
	if sanitized == "" {
		return "unknown"
	}
	return sanitized
}
