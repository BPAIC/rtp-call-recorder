package control

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"github.com/bpaic/rtp-call-recorder/internal/config"
	"github.com/bpaic/rtp-call-recorder/internal/ingest"
)

type Server struct {
	cfg      config.Config
	logger   *log.Logger
	delivery *ingest.DeliveryService
	portMu   sync.Mutex
	nextPort int
}

func NewServer(cfg config.Config, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.Default()
	}
	if err := os.MkdirAll(cfg.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}
	delivery, err := ingest.NewDeliveryService(cfg, logger)
	if err != nil {
		return nil, fmt.Errorf("init ingest delivery: %w", err)
	}
	return &Server{
		cfg:      cfg,
		logger:   logger,
		delivery: delivery,
		nextPort: cfg.MediaStartPort,
	}, nil
}

func (s *Server) Run(ctx context.Context) error {
	if s.delivery != nil {
		go s.delivery.Run(ctx)
	}
	listener, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen tcp: %w", err)
	}
	defer listener.Close()

	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if ne, ok := err.(net.Error); ok && ne.Temporary() {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			return fmt.Errorf("accept tcp: %w", err)
		}

		go s.handleConn(ctx, conn)
	}
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()

	remote := conn.RemoteAddr().String()
	s.logger.Printf("control connected remote=%s", remote)

	var session *MediaSession
	defer func() {
		if session != nil {
			session.Close("control_closed")
			<-session.Done()
		}
		s.logger.Printf("control disconnected remote=%s", remote)
	}()

	buffer := make([]byte, 4096)
	for {
		_ = conn.SetReadDeadline(time.Now().Add(30 * time.Second))
		n, err := conn.Read(buffer)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				continue
			}
			if err == io.EOF {
				return
			}
			s.logger.Printf("control read error remote=%s error=%v", remote, err)
			return
		}

		raw := string(buffer[:n])
		msg, err := ParseMessage(raw)
		if err != nil {
			s.logger.Printf("control parse error remote=%s error=%v raw=%q", remote, err, raw)
			return
		}

		s.logger.Printf("control message remote=%s cmd=%s id=%s codec=%s device=%s", remote, msg.Cmd, msg.ID, msg.Codec, msg.Device)

		switch msg.Cmd {
		case cmdRecordStartRequest:
			if session != nil {
				session.Close("replaced")
				<-session.Done()
			}

			newSession, err := s.startSession(msg)
			if err != nil {
				reply := msg.StartResponse("failed", err.Error(), s.cfg.ServerAddr, 0)
				_, _ = conn.Write([]byte(reply))
				s.logger.Printf("start failed remote=%s id=%s error=%v", remote, msg.ID, err)
				continue
			}

			session = newSession
			session.Start()

			advertisedPort, err := s.advertisedPortFor(session.Port())
			if err != nil {
				session.Close("config_error")
				<-session.Done()
				session = nil
				reply := msg.StartResponse("failed", err.Error(), s.cfg.ServerAddr, 0)
				_, _ = conn.Write([]byte(reply))
				s.logger.Printf("start failed remote=%s id=%s error=%v", remote, msg.ID, err)
				continue
			}

			reply := msg.StartResponse("success", "", s.cfg.ServerAddr, advertisedPort)
			if _, err := conn.Write([]byte(reply)); err != nil {
				s.logger.Printf("control write error remote=%s id=%s error=%v", remote, msg.ID, err)
				return
			}
			s.logger.Printf(
				"start ok remote=%s id=%s media_port=%d advertised_port=%d codec=%s",
				remote,
				msg.ID,
				session.Port(),
				advertisedPort,
				msg.Codec,
			)

		case cmdRecordStopRequest, cmdRecordStopResponse:
			if session != nil {
				session.Close("stop_command")
				<-session.Done()
			}
			reply := msg.StopResponse("success")
			if _, err := conn.Write([]byte(reply)); err != nil {
				s.logger.Printf("stop write error remote=%s id=%s error=%v", remote, msg.ID, err)
			}
			return

		default:
			s.logger.Printf("control unsupported cmd remote=%s cmd=%s", remote, msg.Cmd)
			return
		}
	}
}

func (s *Server) startSession(msg Message) (*MediaSession, error) {
	var lastErr error

	s.portMu.Lock()
	start := s.nextPort
	s.portMu.Unlock()

	for candidate := start; candidate <= s.cfg.MediaEndPort; candidate += 2 {
		session, err := NewMediaSession(
			s.logger,
			msg,
			"0.0.0.0",
			s.cfg.OutputDir,
			s.cfg.IdleTimeout,
			s.cfg.JitterDepth,
			candidate,
			s.handleSessionClosed,
		)
		if err == nil {
			s.portMu.Lock()
			next := candidate + 2
			if next > s.cfg.MediaEndPort {
				next = s.cfg.MediaStartPort
			}
			s.nextPort = next
			s.portMu.Unlock()
			return session, nil
		}
		lastErr = err
	}

	return nil, fmt.Errorf("no media port available in range %d-%d: %v",
		s.cfg.MediaStartPort, s.cfg.MediaEndPort, lastErr)
}

func (s *Server) handleSessionClosed(result SessionResult) {
	if s.delivery == nil {
		return
	}
	recording := ingest.CallRecording{
		CallID:       result.Message.ID,
		FilePath:     result.FilePath,
		InputName:    result.InputName,
		LocalNumber:  result.Message.LocalNumber,
		RemoteNumber: result.Message.RemoteNumber,
		LocalName:    result.Message.LocalName,
		RemoteName:   result.Message.RemoteName,
		Direction:    result.Message.Dir,
		Codec:        result.Codec,
		ClosedReason: result.ClosedReason,
		RecordedAt:   result.RecordedAt,
	}
	if err := s.delivery.Enqueue(recording); err != nil {
		s.logger.Printf("ingest enqueue failed id=%s file=%s error=%v", result.Message.ID, result.FilePath, err)
		return
	}
	s.logger.Printf(
		"ingest enqueue ok id=%s file=%s local=%s remote=%s reason=%s",
		result.Message.ID,
		result.FilePath,
		result.Message.LocalNumber,
		result.Message.RemoteNumber,
		result.ClosedReason,
	)
}

func (s *Server) advertisedPortFor(internalPort int) (int, error) {
	if s.cfg.AdvertiseMediaStartPort == 0 {
		return internalPort, nil
	}

	offset := internalPort - s.cfg.MediaStartPort
	advertisedPort := s.cfg.AdvertiseMediaStartPort + offset
	if advertisedPort < s.cfg.AdvertiseMediaStartPort || advertisedPort > s.cfg.AdvertiseMediaEndPort {
		return 0, fmt.Errorf(
			"no advertised RTP port for internal port %d in range %d-%d",
			internalPort,
			s.cfg.AdvertiseMediaStartPort,
			s.cfg.AdvertiseMediaEndPort,
		)
	}
	return advertisedPort, nil
}
