package colorLogs

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"bytes"
)

const (
	Reset       = "\033[0m"
	Grey        = "\033[90m"
	Cyan        = "\033[36m"
	Red         = "\033[31m"
	Green       = "\033[32m"
	Yellow      = "\033[33m"
	Blue        = "\033[34m"
	Magenta     = "\033[35m"
	White       = "\033[97m"
)


// Mapea nivel a color
func nivelColor(level slog.Level) string {
	switch level {
	case slog.LevelDebug:
		return Blue
	case slog.LevelInfo:
		return Green
	case slog.LevelWarn:
		return Yellow
	case slog.LevelError:
		return Red
	default:
		return Reset
	}
}

var levelColors = map[slog.Level]string{
	slog.LevelDebug: "\033[36m", // Cyan
	slog.LevelInfo:  "\033[32m", // Green
	slog.LevelWarn:  "\033[33m", // Yellow
	slog.LevelError: "\033[31m", // Red
}

// ColorHandler: handler que aplica colores a los logs para consola
type ColorHandler struct {
	Handler slog.Handler
}

func (h *ColorHandler) Enabled(_ context.Context, level slog.Level) bool {
	return h.Handler.Enabled(context.Background(), level)
}

func (h *ColorHandler) Handle(_ context.Context, r slog.Record) error {
	var b bytes.Buffer

	// Timestamp en gris claro
	timestamp := r.Time.Format("15:04:05")
	b.WriteString(fmt.Sprintf("%s[%s]%s ", White, timestamp, Reset))

	// Nivel y mensaje en color según nivel
	color := nivelColor(r.Level)
	b.WriteString(fmt.Sprintf("%s%-5s %s%s", color, strings.ToUpper(r.Level.String()), r.Message, Reset))

	attrColor := Cyan
	if r.Level == slog.LevelError {
		attrColor = Red
	}

	// Atributos todos en cian (clave=valor)
	if r.NumAttrs() > 0 {
		b.WriteString(" ")
		r.Attrs(func(a slog.Attr) bool {
			b.WriteString(fmt.Sprintf("%s%s=%v%s ", attrColor, a.Key, a.Value, Reset))
			return true
		})
	}

	// Imprimir en consola
	fmt.Fprintln(os.Stdout, b.String())

	return nil
}

func (h *ColorHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ColorHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h *ColorHandler) WithGroup(name string) slog.Handler {
	return &ColorHandler{Handler: h.Handler.WithGroup(name)}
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
