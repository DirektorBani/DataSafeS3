package siem

import (
	"context"
	"sync"

	"github.com/DirektorBani/datasafe/internal/events"
	"github.com/DirektorBani/datasafe/internal/observability"
)

// Sink delivers outbox events to the SIEM collector.
type Sink struct {
	mu      sync.Mutex
	cfg     Config
	client  *Client
	lastErr string
	fails   int
}

// NewSink builds a sink. A disabled config still constructs; Publish is a no-op.
func NewSink(cfg Config) *Sink {
	cfg = cfg.Normalize()
	s := &Sink{cfg: cfg}
	if cfg.EnabledTarget() {
		s.client = NewClient(cfg)
	}
	return s
}

func (s *Sink) Name() string { return "siem" }

func (s *Sink) Publish(ctx context.Context, e events.Event) error {
	if s == nil || !s.cfg.EnabledTarget() {
		return nil
	}
	ev := Event{
		ID:           e.ID,
		Timestamp:    e.CreatedAt,
		Action:       e.Type,
		ResourceType: "object",
		ResourceName: e.Bucket,
		Severity:     6,
	}
	if e.Key != "" {
		ev.ResourceName = e.Bucket + "/" + e.Key
	}
	if e.Payload != nil {
		if u, ok := e.Payload["user"].(string); ok {
			ev.User = u
		}
		if ip, ok := e.Payload["ip"].(string); ok {
			ev.IPAddress = ip
		}
	}
	return s.deliver(ctx, ev)
}

// DeliverActivity sends one sealed activity row.
func (s *Sink) DeliverActivity(ctx context.Context, ev Event) error {
	if s == nil || !s.cfg.EnabledTarget() {
		return nil
	}
	return s.deliver(ctx, ev)
}

func (s *Sink) deliver(ctx context.Context, ev Event) error {
	frame := FormatMessage(s.cfg, ev)
	s.mu.Lock()
	client := s.client
	if client == nil {
		client = NewClient(s.cfg)
		s.client = client
	}
	retry := s.fails > 0
	s.mu.Unlock()
	if retry {
		observability.AddSIEMRetry()
	}
	err := client.Send(ctx, frame)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.lastErr = err.Error()
		s.fails++
		observability.AddSIEMFailed()
		return err
	}
	s.lastErr = ""
	s.fails = 0
	observability.AddSIEMDelivered()
	return nil
}

func (s *Sink) Health(context.Context) (string, string) {
	if s == nil || !s.cfg.EnabledTarget() {
		return "disabled", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastErr != "" {
		return "degraded", s.lastErr
	}
	return "connected", ""
}

func (s *Sink) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil {
		return nil
	}
	return s.client.Close()
}

// Reconfigure replaces the target. The next Publish dials again.
func (s *Sink) Reconfigure(cfg Config) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		_ = s.client.Close()
	}
	s.cfg = cfg.Normalize()
	s.client = nil
	s.lastErr = ""
	s.fails = 0
	if s.cfg.EnabledTarget() {
		s.client = NewClient(s.cfg)
	}
}
