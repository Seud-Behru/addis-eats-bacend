package notify

import (
	"context"
	"log/slog"
)

// LogNotifier is the development default: it records only non-PII metadata.
type LogNotifier struct {
	Logger *slog.Logger
}

func (l *LogNotifier) Send(_ context.Context, n Notification) error {
	logger := l.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.Info("notification logged (dev)",
		"template", n.Template,
		"order_id", n.OrderID,
		"outcome", "logged")
	return nil
}
