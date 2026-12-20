package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

var errInvalidID = errors.New("invalid path")

type envelope map[string]any

// writeJSON sends a JSON response with the correct headers and status
func writeJSON(w http.ResponseWriter, status int, data any) {
	b, err := json.Marshal(data)
	if err != nil {
		http.Error(w, "encoding failure", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(b)
}

// writeCachedJSON (NEW) is writeJSON for GET endpoints that may be cached.
// It tags the body with an ETag (a hash of the bytes) and answers
// 304 Not Modified, with no body, when the client already has that exact version.
func writeCachedJSON(w http.ResponseWriter, r *http.Request, data any, cacheControl string) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}

	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`

	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("ETag", etag)

	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified) // 304, no body
		return nil
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(b)
	return nil
}

// etagMatches reports whether an If-None-Match header (which may hold several
// comma-separated tags, or "*") contains our tag.
func etagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}

// writeError sends the standard error object: {"error":{"message":"..."}}
// The 422 response adds a "fields" key to this SAME object (see failedValidation).
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, envelope{"error": map[string]any{"message": msg}})
}

// readJSON decodes a request body with the Day 54 safeguards:
// 1 MB cap and no unknown fields.
func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1_048_576)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
func readID(r *http.Request) (string, error) {
	id := r.PathValue("id")

	if id == "" || len(id) > 32 {
		return "", errInvalidID
	}
	for _, c := range id {
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '-' {
			return "", errInvalidID
		}
	}
	return id, nil
}

func readString(qs url.Values, key, def string) string {
	if v := qs.Get(key); v != "" {
		return v
	}
	return def
}

func readInt(qs url.Values, key string, defaultValue int) (int, error) {
	v := qs.Get(key)
	if v == "" {
		return defaultValue, nil
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return 0, err
	}
	return i, nil
}

func readBool(qs url.Values, key string) (value, ok bool) {
	v := qs.Get(key)
	if v == "" {
		return false, false
	}
	b, err := strconv.ParseBool(v)
	return b, err == nil
}

func readSort(qs url.Values, allowed []string, def string) (string, bool) {
	v := readString(qs, "sort", def)
	return v, slices.Contains(allowed, v)
}

func readPage(qs url.Values) (page, limit int, msg string) {
	page, err := readInt(qs, "page", 1)
	if err != nil || page < 1 {
		return 0, 0, "page must be a positive number"
	}

	limit, err = readInt(qs, "limit", 20)
	if err != nil || limit < 1 {
		return 0, 0, "limit must be a positive number"
	}
	return page, min(limit, 100), ""
}

func pageMeta(page, limit, total int) envelope {
	return envelope{
		"page":  page,
		"limit": limit,
		"total": total,
		"pages": (total + limit - 1) / limit,
	}
}
