package notify

import (
	"bytes"
	"embed"
	"fmt"
	htmltmpl "html/template"
	"mime"
	"mime/multipart"
	"net/textproto"
	texttmpl "text/template"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

// Templates holds pre-parsed notification templates.
// Plain and subject use text/template; HTML uses html/template for auto-escaping.
type Templates struct {
	text *texttmpl.Template
	html *htmltmpl.Template
}

// NewTemplates parses all embedded templates once at startup.
func NewTemplates() (*Templates, error) {
	txt, err := texttmpl.ParseFS(templateFS, "templates/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parse text templates: %w", err)
	}
	htm, err := htmltmpl.ParseFS(templateFS, "templates/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("parse html templates: %w", err)
	}
	return &Templates{text: txt, html: htm}, nil
}

// RenderParts renders subject, plain text, and HTML bodies for a notification.
func (t *Templates) RenderParts(n Notification) (subject, plain, html string, err error) {
	if n.Template != "order.confirmed" {
		return "", "", "", fmt.Errorf("unknown template %q", n.Template)
	}

	var subBuf, plainBuf, htmlBuf bytes.Buffer
	if err := t.text.ExecuteTemplate(&subBuf, "subject", n.Data); err != nil {
		return "", "", "", err
	}
	if err := t.text.ExecuteTemplate(&plainBuf, "plain", n.Data); err != nil {
		return "", "", "", err
	}
	if err := t.html.ExecuteTemplate(&htmlBuf, "html", n.Data); err != nil {
		return "", "", "", err
	}
	return subBuf.String(), plainBuf.String(), htmlBuf.String(), nil
}

// RenderMIME builds a UTF-8 multipart/alternative email message.
func (t *Templates) RenderMIME(from string, n Notification) ([]byte, error) {
	subject, plain, html, err := t.RenderParts(n)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)

	encodedSubj := mime.QEncoding.Encode("utf-8", subject)
	fmt.Fprintf(&buf, "From: %s\r\n", from)
	fmt.Fprintf(&buf, "To: %s\r\n", n.To)
	fmt.Fprintf(&buf, "Subject: %s\r\n", encodedSubj)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", mw.Boundary())

	// Plain part
	pw, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/plain; charset=UTF-8"},
		"Content-Transfer-Encoding": {"8bit"},
	})
	if err != nil {
		return nil, err
	}
	if _, err := pw.Write([]byte(plain)); err != nil {
		return nil, err
	}

	// HTML part
	hw, err := mw.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/html; charset=UTF-8"},
		"Content-Transfer-Encoding": {"8bit"},
	})
	if err != nil {
		return nil, err
	}
	if _, err := hw.Write([]byte(html)); err != nil {
		return nil, err
	}

	if err := mw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
