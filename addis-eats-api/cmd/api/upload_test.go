package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"https/github.com/Seud-Behru/addis-eats-bacend/internal/menu"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/storage"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/upload"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeBombPNG(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], w)
	binary.BigEndian.PutUint32(ihdr[4:8], h)
	ihdr[8] = 8
	ihdr[9] = 2
	var lb [4]byte
	binary.BigEndian.PutUint32(lb[:], 13)
	buf.Write(lb[:])
	buf.WriteString("IHDR")
	buf.Write(ihdr)
	crc := crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...))
	binary.BigEndian.PutUint32(lb[:], crc)
	buf.Write(lb[:])
	return buf.Bytes()
}

func doUploadReq(t *testing.T, h http.Handler, path, tok, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	req := httptest.NewRequest("POST", path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestDishImageUploadAndDownload(t *testing.T) {
	app, _ := newFullTestApp(t)
	uploadDir := t.TempDir()
	store, err := storage.NewLocalStore(uploadDir)
	if err != nil {
		t.Fatal(err)
	}
	app.uploads = store
	h := app.routes()

	kategnaTok := tokenFor(t, app, "u-kategna", user.RoleRestaurant)
	otherRestTok := tokenFor(t, app, "u-other-rest", user.RoleRestaurant)
	custTok := tokenFor(t, app, "u-almaz", user.RoleCustomer)

	validJPG := makeTestJPEG(t, 128, 128)
	validPNG := makeTestPNG(t, 32, 32)

	// Auth & ownership checks
	if rr := doUploadReq(t, h, "/v1/dishes/d1/image", "", "photo.jpg", validJPG); rr.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", rr.Code)
	}
	if rr := doUploadReq(t, h, "/v1/dishes/d1/image", custTok, "photo.jpg", validJPG); rr.Code != http.StatusForbidden {
		t.Errorf("customer = %d, want 403", rr.Code)
	}
	missingRR := doUploadReq(t, h, "/v1/dishes/d999/image", kategnaTok, "photo.jpg", validJPG)
	otherRR := doUploadReq(t, h, "/v1/dishes/d1/image", otherRestTok, "photo.jpg", validJPG)
	if missingRR.Code != http.StatusNotFound || otherRR.Code != http.StatusNotFound || missingRR.Body.String() != otherRR.Body.String() {
		t.Errorf("other restaurant must get 404 identical to missing: other=%d(%s) missing=%d(%s)",
			otherRR.Code, otherRR.Body.String(), missingRR.Code, missingRR.Body.String())
	}

	// GET before any upload -> 404
	if rr := doReq(t, h, "GET", "/v1/dishes/d1/image", "", ""); rr.Code != http.StatusNotFound {
		t.Errorf("GET before upload = %d, want 404", rr.Code)
	}

	// Upload PNG, then replace with JPEG -> exactly one file remains in uploadDir
	if rr := doUploadReq(t, h, "/v1/dishes/d1/image", kategnaTok, "first.png", validPNG); rr.Code != http.StatusOK {
		t.Fatalf("first upload = %d (%s), want 200", rr.Code, rr.Body.String())
	}
	rr := doUploadReq(t, h, "/v1/dishes/d1/image", kategnaTok, "second.jpg", validJPG)
	if rr.Code != http.StatusOK {
		t.Fatalf("replace upload = %d (%s), want 200", rr.Code, rr.Body.String())
	}
	var resp struct {
		Data menu.Dish `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.ImageURL != "/v1/dishes/d1/image" {
		t.Errorf("ImageURL = %q, want /v1/dishes/d1/image", resp.Data.ImageURL)
	}

	entries, err := os.ReadDir(uploadDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 file in uploadDir after replace, got %d", len(entries))
	}
	if filepath.Ext(entries[0].Name()) != ".jpg" {
		t.Errorf("expected .jpg file, got %s", entries[0].Name())
	}

	// Download and verify headers + exact magic bytes & full content
	dl := doReq(t, h, "GET", "/v1/dishes/d1/image", "", "")
	if dl.Code != http.StatusOK {
		t.Fatalf("GET image = %d, want 200", dl.Code)
	}
	if dl.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", dl.Header().Get("Content-Type"))
	}
	if dl.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", dl.Header().Get("X-Content-Type-Options"))
	}
	if !bytes.Equal(dl.Body.Bytes(), validJPG) {
		t.Errorf("downloaded bytes (%d) != uploaded bytes (%d)", dl.Body.Len(), len(validJPG))
	}
	if !bytes.HasPrefix(dl.Body.Bytes(), []byte{0xff, 0xd8, 0xff}) {
		t.Error("downloaded file does not start with JPEG magic bytes")
	}

	// LocalStore must reject traversal and null-byte keys
	if err := store.Save("../escape.jpg", bytes.NewReader(validJPG)); err == nil {
		t.Error("LocalStore.Save must reject traversal key")
	}
	if err := store.Save("bad\x00.jpg", bytes.NewReader(validJPG)); err == nil {
		t.Error("LocalStore.Save must reject null-byte key")
	}
}

func TestEightEvilUploadsChecklist(t *testing.T) {
	app, _ := newFullTestApp(t)
	uploadDir := t.TempDir()
	store, err := storage.NewLocalStore(uploadDir)
	if err != nil {
		t.Fatal(err)
	}
	app.uploads = store
	h := app.routes()
	kategnaTok := tokenFor(t, app, "u-kategna", user.RoleRestaurant)

	validJPG := makeTestJPEG(t, 128, 128)
	tooBig := bytes.Repeat([]byte("a"), upload.MaxMultipartBytes+1024)

	cases := []struct {
		name     string
		filename string
		data     []byte
		wantCode int
	}{
		{"1. script named .jpg", "script.jpg", []byte("#!/bin/sh\nid\n"), http.StatusUnsupportedMediaType},
		{"2. traversal filename", "../../etc/passwd.sh", []byte("root:x:0:0"), http.StatusUnsupportedMediaType},
		{"3. SVG", "vector.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), http.StatusUnsupportedMediaType},
		{"4. decompression bomb", "bomb.png", makeBombPNG(20000, 20000), http.StatusUnprocessableEntity},
		{"5. oversize image", "huge.jpg", tooBig, http.StatusRequestEntityTooLarge},
		{"6. null byte in name", "evil\x00.jpg", []byte("not-an-image"), http.StatusUnsupportedMediaType},
		{"7. 400-char filename", strings.Repeat("a", 400) + ".txt", []byte("plain text"), http.StatusUnsupportedMediaType},
		{"8. valid photograph", "dish.jpg", validJPG, http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := doUploadReq(t, h, "/v1/dishes/d1/image", kategnaTok, tc.filename, tc.data)
			if rr.Code != tc.wantCode {
				t.Errorf("got %d (%s), want %d", rr.Code, rr.Body.String(), tc.wantCode)
			}
		})
	}
}
