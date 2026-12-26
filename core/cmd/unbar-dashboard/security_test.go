package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSecurityHeadersAndGeneric404(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(serveEmbeddedAsset))
	for _, path := range []string{"/assets/", "/assets/fonts/", "/icons/", "/assets/nope.png", "/assets/../dashboard.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound || rec.Body.String() != "404\n" {
			t.Fatalf("%s: got %d %q", path, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("X-Robots-Tag") == "" || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Fatalf("%s: missing security headers", path)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/icons/icon-192.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("icon: got %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}
