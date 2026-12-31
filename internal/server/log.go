package server

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	logRate, logBurst = 2, 50
	maxLogMessages    = 64
	otherMessages     = "\x00"
)

type limitedLog struct {
	slog.Handler
	state *logState
}

type logState struct {
	mu        sync.Mutex
	byMessage map[string]*bucket
	dropped   int
	every     time.Duration
	out       slog.Handler
}

func LimitLog(h slog.Handler) slog.Handler { return newLimitedLog(h, 10*time.Second) }

func Unlimited(log *slog.Logger) *slog.Logger {
	if l, ok := log.Handler().(limitedLog); ok {
		return slog.New(l.Handler)
	}
	return log
}

func newLimitedLog(h slog.Handler, every time.Duration) limitedLog {
	return limitedLog{h, &logState{byMessage: map[string]*bucket{}, every: every, out: h}}
}

func (l limitedLog) Handle(ctx context.Context, r slog.Record) error {
	if !l.state.allow(r.Message) {
		return nil
	}
	return l.Handler.Handle(ctx, r)
}

func (l limitedLog) WithAttrs(attrs []slog.Attr) slog.Handler {
	return limitedLog{l.Handler.WithAttrs(attrs), l.state}
}

func (l limitedLog) WithGroup(name string) slog.Handler {
	return limitedLog{l.Handler.WithGroup(name), l.state}
}

func (s *logState) allow(message string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.byMessage[message]
	if b == nil && len(s.byMessage) >= maxLogMessages {
		message = otherMessages
		b = s.byMessage[message]
	}
	if b == nil {
		b = &bucket{rate: logRate, burst: logBurst}
		s.byMessage[message] = b
	}
	if b.allow(time.Now()) {
		return true
	}
	if s.dropped++; s.dropped == 1 {
		time.AfterFunc(s.every, s.report)
	}
	return false
}

func (s *logState) report() {
	s.mu.Lock()
	count := s.dropped
	s.dropped = 0
	s.mu.Unlock()
	if count > 0 {
		slog.New(s.out).Warn("records are dropped from the log", "count", count)
	}
}
