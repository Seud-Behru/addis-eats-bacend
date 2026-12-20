package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/smtp"
	"net/textproto"
)

// SMTPConfig holds connection settings for SMTPNotifier.
type SMTPConfig struct {
	Host string
	Port string
	User string
	Pass string
	From string
}

// SMTPNotifier delivers notifications over SMTP (e.g. MailHog on localhost:1025).
type SMTPNotifier struct {
	cfg    SMTPConfig
	render func(Notification) ([]byte, error)
}

func NewSMTPNotifier(cfg SMTPConfig, tmpl *Templates) (*SMTPNotifier, error) {
	if cfg.Host == "" {
		cfg.Host = "localhost"
	}
	if cfg.Port == "" {
		cfg.Port = "1025"
	}
	if cfg.From == "" {
		cfg.From = "no-reply@addiseats.local"
	}
	if tmpl == nil {
		var err error
		tmpl, err = NewTemplates()
		if err != nil {
			return nil, err
		}
	}
	from := cfg.From
	return &SMTPNotifier{
		cfg: cfg,
		render: func(n Notification) ([]byte, error) {
			return tmpl.RenderMIME(from, n)
		},
	}, nil
}

func (s *SMTPNotifier) Send(ctx context.Context, n Notification) error {
	if n.To == "" {
		return PermanentError{Err: errors.New("recipient address is empty")}
	}

	var raw []byte
	var err error
	if s.render != nil {
		raw, err = s.render(n)
		if err != nil {
			return PermanentError{Err: err}
		}
	} else {
		raw = []byte("From: " + s.cfg.From + "\r\nTo: " + n.To + "\r\nSubject: Order update\r\n\r\nOrder " + n.OrderID + "\r\n")
	}

	addr := net.JoinHostPort(s.cfg.Host, s.cfg.Port)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}

	if s.cfg.User != "" {
		auth := smtp.PlainAuth("", s.cfg.User, s.cfg.Pass, s.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return wrapSMTPError(err)
		}
	}

	if err := client.Mail(s.cfg.From); err != nil {
		return wrapSMTPError(err)
	}
	if err := client.Rcpt(n.To); err != nil {
		return wrapSMTPError(err)
	}
	wc, err := client.Data()
	if err != nil {
		return wrapSMTPError(err)
	}
	if _, err := wc.Write(raw); err != nil {
		_ = wc.Close()
		return wrapSMTPError(err)
	}
	if err := wc.Close(); err != nil {
		return wrapSMTPError(err)
	}
	return client.Quit()
}

func wrapSMTPError(err error) error {
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) && tpErr.Code >= 500 {
		return PermanentError{Err: err}
	}
	return err
}
