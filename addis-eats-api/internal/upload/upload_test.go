package upload

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
)

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// makePNGBomb crafts a minimal valid PNG header with huge IHDR dimensions.
func makePNGBomb(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // color type RGB

	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], 13)
	buf.Write(lenBuf[:])
	buf.WriteString("IHDR")
	buf.Write(ihdr)
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	binary.BigEndian.PutUint32(lenBuf[:], crc)
	buf.Write(lenBuf[:])
	return buf.Bytes()
}

func TestValidateImage(t *testing.T) {
	validJPG := makeJPEG(t, 128, 128) // > 512 bytes so stitch is exercised
	if len(validJPG) <= 512 {
		t.Fatalf("expected test JPEG > 512 bytes, got %d", len(validJPG))
	}

	var validPNG bytes.Buffer
	if err := png.Encode(&validPNG, image.NewRGBA(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}

	oversize := append(append([]byte(nil), validJPG...), bytes.Repeat([]byte{0}, MaxFileBytes)...)

	cases := []struct {
		name    string
		data    []byte
		wantErr error
	}{
		{"valid jpeg", validJPG, nil},
		{"valid png", validPNG.Bytes(), nil},
		{"script as jpg", []byte("#!/bin/sh\nrm -rf /\n"), ErrDisallowedType},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), ErrDisallowedType},
		{"decompression bomb", makePNGBomb(20000, 20000), ErrBadDimensions},
		{"oversize >5MB", oversize, ErrTooLarge},
		{"empty", nil, ErrBadMultipart},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := ValidateImage(bytes.NewReader(tc.data))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got err=%v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			got, err := io.ReadAll(res.Reader)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, tc.data) {
				t.Fatalf("stored bytes len=%d, want %d (first 512 bytes must not be lost)", len(got), len(tc.data))
			}
			if !strings.HasSuffix(res.Key, ".jpg") && !strings.HasSuffix(res.Key, ".png") {
				t.Errorf("unexpected key %q", res.Key)
			}
		})
	}
}
