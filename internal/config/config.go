package config

import (
	"flag"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	ListenAddr              string
	ServerAddr              string
	OutputDir               string
	OutboxDir               string
	IdleTimeout             time.Duration
	JitterDepth             int
	MediaStartPort          int
	MediaEndPort            int
	AdvertiseMediaStartPort int
	AdvertiseMediaEndPort   int
	IngestURL               string
	IngestToken             string
	IngestRequestTimeout    time.Duration
	IngestRetryBase         time.Duration
	IngestRetryMax          time.Duration
}

func Parse() (Config, error) {
	var (
		listenAddr         = flag.String("listen", ":10000", "TCP control listen address")
		serverAddr         = flag.String("server-addr", "", "server address returned to SIP phones")
		outputDir          = flag.String("output", "./recordings", "directory for WAV files")
		outboxDir          = flag.String("outbox", "", "directory for queued ingest uploads (default: <output>/_outbox)")
		idleTimeout        = flag.Duration("idle-timeout", 12*time.Second, "RTP session close timeout after last packet")
		jitterDepth        = flag.Int("jitter-buffer", 4, "number of RTP packets to buffer for reordering before concealing loss")
		mediaStartPort     = flag.Int("media-start-port", 10100, "first UDP RTP media port to allocate")
		mediaEndPort       = flag.Int("media-end-port", 10998, "last UDP RTP media port to allocate")
		advertiseStartPort = flag.Int("advertise-media-start-port", 0, "first UDP RTP port advertised to phones when recorder is behind NAT")
		advertiseEndPort   = flag.Int("advertise-media-end-port", 0, "last UDP RTP port advertised to phones when recorder is behind NAT")
		ingestURL          = flag.String("ingest-url", "", "HTTP ingest URL for finished recordings")
		ingestToken        = flag.String("ingest-token", "", "bearer token for the ingest endpoint")
		requestTimeout     = flag.Duration("ingest-timeout", 2*time.Minute, "HTTP timeout for ingest requests")
		retryBase          = flag.Duration("ingest-retry-base", 15*time.Second, "base retry delay for ingest failures")
		retryMax           = flag.Duration("ingest-retry-max", 15*time.Minute, "max retry delay for ingest failures")
	)

	flag.Parse()

	if err := validateListen(*listenAddr); err != nil {
		return Config{}, err
	}
	if err := validateServerAddr(*serverAddr); err != nil {
		return Config{}, err
	}
	if *mediaStartPort <= 0 || *mediaStartPort > 65535 {
		return Config{}, fmt.Errorf("invalid media-start-port: %d", *mediaStartPort)
	}
	if *mediaEndPort <= 0 || *mediaEndPort > 65535 {
		return Config{}, fmt.Errorf("invalid media-end-port: %d", *mediaEndPort)
	}
	if *advertiseStartPort < 0 || *advertiseStartPort > 65535 {
		return Config{}, fmt.Errorf("invalid advertise-media-start-port: %d", *advertiseStartPort)
	}
	if *advertiseEndPort < 0 || *advertiseEndPort > 65535 {
		return Config{}, fmt.Errorf("invalid advertise-media-end-port: %d", *advertiseEndPort)
	}
	if *jitterDepth <= 0 {
		return Config{}, fmt.Errorf("jitter-buffer must be > 0")
	}
	if *mediaStartPort > *mediaEndPort {
		return Config{}, fmt.Errorf("media-start-port must be <= media-end-port")
	}
	if (*advertiseStartPort == 0) != (*advertiseEndPort == 0) {
		return Config{}, fmt.Errorf("advertise-media-start-port and advertise-media-end-port must be set together")
	}
	if strings.TrimSpace(*ingestURL) != "" && strings.TrimSpace(*ingestToken) == "" {
		return Config{}, fmt.Errorf("ingest-token is required when ingest-url is set")
	}
	if *requestTimeout <= 0 {
		return Config{}, fmt.Errorf("ingest-timeout must be > 0")
	}
	if *retryBase <= 0 || *retryMax <= 0 {
		return Config{}, fmt.Errorf("ingest retry delays must be > 0")
	}
	if *retryBase > *retryMax {
		return Config{}, fmt.Errorf("ingest-retry-base must be <= ingest-retry-max")
	}

	startPort := *mediaStartPort
	if startPort%2 != 0 {
		startPort++
	}
	advertiseStart := *advertiseStartPort
	advertiseEnd := *advertiseEndPort
	if advertiseStart != 0 {
		if advertiseStart > advertiseEnd {
			return Config{}, fmt.Errorf("advertise-media-start-port must be <= advertise-media-end-port")
		}
		if advertiseStart%2 != 0 {
			advertiseStart++
		}
		internalSlots := usablePortSlots(startPort, *mediaEndPort)
		advertiseSlots := usablePortSlots(advertiseStart, advertiseEnd)
		if advertiseSlots != internalSlots {
			return Config{}, fmt.Errorf(
				"advertise-media range must expose exactly %d RTP ports, got %d",
				internalSlots,
				advertiseSlots,
			)
		}
	}

	resolvedOutbox := strings.TrimSpace(*outboxDir)
	if resolvedOutbox == "" {
		resolvedOutbox = filepath.Join(*outputDir, "_outbox")
	}

	return Config{
		ListenAddr:              *listenAddr,
		ServerAddr:              strings.TrimSpace(*serverAddr),
		OutputDir:               *outputDir,
		OutboxDir:               resolvedOutbox,
		IdleTimeout:             *idleTimeout,
		JitterDepth:             *jitterDepth,
		MediaStartPort:          startPort,
		MediaEndPort:            *mediaEndPort,
		AdvertiseMediaStartPort: advertiseStart,
		AdvertiseMediaEndPort:   advertiseEnd,
		IngestURL:               strings.TrimSpace(*ingestURL),
		IngestToken:             strings.TrimSpace(*ingestToken),
		IngestRequestTimeout:    *requestTimeout,
		IngestRetryBase:         *retryBase,
		IngestRetryMax:          *retryMax,
	}, nil
}

func validateListen(value string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("listen address cannot be empty")
	}
	_, _, err := net.SplitHostPort(value)
	if err != nil {
		return fmt.Errorf("invalid listen address %q: %w", value, err)
	}
	return nil
}

func validateServerAddr(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("server-addr is required")
	}
	if strings.Contains(value, ":") {
		if ip := net.ParseIP(value); ip == nil {
			return fmt.Errorf("server-addr must be a plain IP or hostname without port, got %q", value)
		}
	}
	return nil
}

func usablePortSlots(start, end int) int {
	if end < start {
		return 0
	}
	return ((end - start) / 2) + 1
}
