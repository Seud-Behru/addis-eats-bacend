package notify

import (
	"context"
	"errors"
	"net"
	"net/textproto"
)

// Notification describes a single transactional message to send.
// Never log To or Data directly.
type Notification struct {
	To       string
	Template string
	OrderID  string
	Data     map[string]any
}

// Notifier delivers a notification.
type Notifier interface {
	Send(ctx context.Context, n Notification) error
}

// PermanentError marks a failure that must not be retried (e.g. 5xx SMTP rejection).
type PermanentError struct {
	Err error
}

func (e PermanentError) Error() string { return e.Err.Error() }
func (e PermanentError) Unwrap() error { return e.Err }

// IsTransient reports whether err represents a temporary failure worth retrying.
// Permanent 5xx SMTP rejections and PermanentError return false.
func IsTransient(err error) bool {
	if err == nil {
		return false
	}
	var perm PermanentError
	if errors.As(err, &perm) {
		return false
	}
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		return tpErr.Code >= 400 && tpErr.Code < 500
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return false
}
