package upload

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"

	_ "golang.org/x/image/webp"
)

const (
	MaxFileBytes      = 5 << 20    // 5 MiB
	MaxMultipartBytes = 6 << 20    // 5 MiB + multipart overhead
	MaxDimension      = 4096       // max width or height in pixels
	MaxPixels         = 16_777_216 // 16 MP decompression bomb cap
)

var (
	ErrTooLarge       = errors.New("uploaded file exceeds maximum size")
	ErrDisallowedType = errors.New("only JPEG, PNG and WebP images are allowed")
	ErrBadDimensions  = errors.New("image dimensions are invalid or exceed maximum allowed")
	ErrBadMultipart   = errors.New("invalid multipart upload")
)

var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
}

// Result holds the validated image bytes, sniffed MIME type, and server-generated key.
type Result struct {
	Key         string
	ContentType string
	Reader      io.Reader
}

// ValidateImage sniffs the first 512 bytes, stitches them back, checks the type
// whitelist, size cap, and image dimensions, and generates a random storage key.
func ValidateImage(r io.Reader) (Result, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return Result{}, err
	}
	head = head[:n]
	if len(head) == 0 {
		return Result{}, ErrBadMultipart
	}

	contentType := http.DetectContentType(head)
	ext, ok := allowedTypes[contentType]
	if !ok {
		return Result{}, ErrDisallowedType
	}

	// Stitch the 512 sniffed bytes back in front of the remaining stream.
	stitched := io.MultiReader(bytes.NewReader(head), r)
	data, err := io.ReadAll(io.LimitReader(stitched, MaxFileBytes+1))
	if err != nil {
		return Result{}, err
	}
	if len(data) > MaxFileBytes {
		return Result{}, ErrTooLarge
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrBadDimensions
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > MaxDimension || cfg.Height > MaxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Result{}, ErrBadDimensions
	}

	key, err := newKey(ext)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Key:         key,
		ContentType: contentType,
		Reader:      bytes.NewReader(data),
	}, nil
}

func newKey(ext string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b) + ext, nil
}
