package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bpaic/rtp-call-recorder/internal/config"
)

type CallRecording struct {
	CallID       string
	FilePath     string
	InputName    string
	LocalNumber  string
	RemoteNumber string
	LocalName    string
	RemoteName   string
	Direction    string
	Codec        string
	ClosedReason string
	RecordedAt   string
}

type outboxItem struct {
	CallRecording
	AttemptCount  int    `json:"attempt_count"`
	NextAttemptAt string `json:"next_attempt_at"`
	LastError     string `json:"last_error,omitempty"`
}

type DeliveryService struct {
	cfg     config.Config
	logger  *log.Logger
	client  *http.Client
	enabled bool
}

func NewDeliveryService(cfg config.Config, logger *log.Logger) (*DeliveryService, error) {
	if strings.TrimSpace(cfg.IngestURL) == "" {
		return nil, nil
	}
	if logger == nil {
		logger = log.Default()
	}
	if err := os.MkdirAll(cfg.OutboxDir, 0o755); err != nil {
		return nil, fmt.Errorf("create outbox dir: %w", err)
	}
	return &DeliveryService{
		cfg:     cfg,
		logger:  logger,
		client:  &http.Client{Timeout: cfg.IngestRequestTimeout},
		enabled: true,
	}, nil
}

func (s *DeliveryService) Run(ctx context.Context) {
	if s == nil || !s.enabled {
		return
	}

	s.processDue(ctx)

	ticker := time.NewTicker(s.cfg.IngestRetryBase)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.processDue(ctx)
		}
	}
}

func (s *DeliveryService) Enqueue(recording CallRecording) error {
	if s == nil || !s.enabled {
		return nil
	}
	if strings.TrimSpace(recording.FilePath) == "" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	item := outboxItem{
		CallRecording: recording,
		NextAttemptAt: now,
	}
	filename := fmt.Sprintf("%s-%d.json", sanitizeToken(recording.CallID), time.Now().UTC().UnixNano())
	return s.writeItem(filepath.Join(s.cfg.OutboxDir, filename), item)
}

func (s *DeliveryService) processDue(ctx context.Context) {
	files, err := filepath.Glob(filepath.Join(s.cfg.OutboxDir, "*.json"))
	if err != nil {
		s.logger.Printf("ingest outbox glob error=%v", err)
		return
	}
	sort.Strings(files)

	for _, filePath := range files {
		item, err := s.readItem(filePath)
		if err != nil {
			s.logger.Printf("ingest outbox read error path=%s error=%v", filePath, err)
			continue
		}
		if !item.shouldAttempt() {
			continue
		}
		if err := s.send(ctx, item); err != nil {
			item.AttemptCount++
			item.LastError = err.Error()
			item.NextAttemptAt = time.Now().UTC().Add(backoffDelay(item.AttemptCount, s.cfg)).Format(time.RFC3339)
			if writeErr := s.writeItem(filePath, item); writeErr != nil {
				s.logger.Printf("ingest outbox rewrite error path=%s error=%v", filePath, writeErr)
			}
			s.logger.Printf("ingest deliver failed call_id=%s attempt=%d error=%v", item.CallID, item.AttemptCount, err)
			continue
		}
		if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
			s.logger.Printf("ingest outbox cleanup error path=%s error=%v", filePath, err)
		}
		s.logger.Printf("ingest deliver ok call_id=%s file=%s", item.CallID, item.FilePath)
	}
}

func (s *DeliveryService) send(ctx context.Context, item outboxItem) error {
	file, err := os.Open(item.FilePath)
	if err != nil {
		return fmt.Errorf("open recording: %w", err)
	}
	defer file.Close()

	reqCtx, cancel := context.WithTimeout(ctx, s.cfg.IngestRequestTimeout)
	defer cancel()

	pr, pw := io.Pipe()
	writer := multipart.NewWriter(pw)

	go func() {
		defer pw.Close()
		defer writer.Close()

		fields := map[string]string{
			"call_id":       item.CallID,
			"local_number":  item.LocalNumber,
			"remote_number": item.RemoteNumber,
			"local_name":    item.LocalName,
			"remote_name":   item.RemoteName,
			"direction":     item.Direction,
			"codec":         item.Codec,
			"closed_reason": item.ClosedReason,
			"recorded_at":   item.RecordedAt,
		}
		for key, value := range fields {
			if strings.TrimSpace(value) == "" {
				continue
			}
			if err := writer.WriteField(key, value); err != nil {
				_ = pw.CloseWithError(err)
				return
			}
		}

		fileName := strings.TrimSpace(item.InputName)
		if fileName == "" {
			fileName = filepath.Base(item.FilePath)
		}
		part, err := writer.CreateFormFile("file", filepath.Base(fileName))
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		if _, err := io.Copy(part, file); err != nil {
			_ = pw.CloseWithError(err)
			return
		}
	}()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.cfg.IngestURL, pr)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.cfg.IngestToken)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (s *DeliveryService) readItem(path string) (outboxItem, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return outboxItem{}, err
	}
	var item outboxItem
	if err := json.Unmarshal(raw, &item); err != nil {
		return outboxItem{}, err
	}
	return item, nil
}

func (s *DeliveryService) writeItem(path string, item outboxItem) error {
	payload, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, payload, 0o644); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func (i outboxItem) shouldAttempt() bool {
	if strings.TrimSpace(i.NextAttemptAt) == "" {
		return true
	}
	parsed, err := time.Parse(time.RFC3339, i.NextAttemptAt)
	if err != nil {
		return true
	}
	return !parsed.After(time.Now().UTC())
}

func backoffDelay(attempt int, cfg config.Config) time.Duration {
	delay := cfg.IngestRetryBase
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay >= cfg.IngestRetryMax {
			return cfg.IngestRetryMax
		}
	}
	if delay > cfg.IngestRetryMax {
		return cfg.IngestRetryMax
	}
	return delay
}

func sanitizeToken(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "call"
	}
	var b strings.Builder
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
	result := strings.Trim(b.String(), "._-")
	if result == "" {
		return "call"
	}
	return result
}
