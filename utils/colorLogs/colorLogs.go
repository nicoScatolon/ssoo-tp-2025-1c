package colorLogs

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
)

var levelColors = map[slog.Level]string{
	slog.LevelDebug: "\033[36m", // Cyan
	slog.LevelInfo:  "\033[32m", // Green
	slog.LevelWarn:  "\033[33m", // Yellow
	slog.LevelError: "\033[31m", // Red
}

type ColorHandler struct {
	Handler slog.Handler
	Level   slog.Level
}

func (h *ColorHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return lvl >= h.Level && h.Handler.Enabled(ctx, lvl)
}

func (h *ColorHandler) Handle(ctx context.Context, r slog.Record) error {
	color := levelColors[r.Level]
	if color == "" {
		color = "\033[0m"
	}

	timestamp := r.Time.Format("15:04:05")
	level := strings.ToUpper(r.Level.String())

	var b strings.Builder
	r.Attrs(func(a slog.Attr) bool {
		b.WriteString(fmt.Sprintf(" \033[34m%s\033[0m=\033[37m%v\033[0m", a.Key, a.Value))
		return true
	})
	attrs := b.String()

	msg := fmt.Sprintf("%s[%s] %-5s %s%s\033[0m\n", color, timestamp, level, r.Message, attrs)
	_, err := os.Stderr.Write([]byte(msg))
	return err
}

func (h *ColorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ColorHandler{
		Handler: h.Handler.WithAttrs(attrs),
		Level:   h.Level,
	}
}

func (h *ColorHandler) WithGroup(name string) slog.Handler {
	return &ColorHandler{
		Handler: h.Handler.WithGroup(name),
		Level:   h.Level,
	}
}

type TeeHandler struct {
	Handlers []slog.Handler
}

func (t *TeeHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	for _, h := range t.Handlers {
		if h.Enabled(ctx, lvl) {
			return true
		}
	}
	return false
}

func (t *TeeHandler) Handle(ctx context.Context, r slog.Record) error {
	for _, h := range t.Handlers {
		if h.Enabled(ctx, r.Level) {
			_ = h.Handle(ctx, r)
		}
	}
	return nil
}

func (t *TeeHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make([]slog.Handler, len(t.Handlers))
	for i, h := range t.Handlers {
		out[i] = h.WithAttrs(attrs)
	}
	return &TeeHandler{Handlers: out}
}

func (t *TeeHandler) WithGroup(name string) slog.Handler {
	out := make([]slog.Handler, len(t.Handlers))
	for i, h := range t.Handlers {
		out[i] = h.WithGroup(name)
	}
	return &TeeHandler{Handlers: out}
}
