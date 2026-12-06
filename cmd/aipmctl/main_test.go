package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// C1：CLI 与 curl 同参返回一致（同一 URL/同一 Bearer/原样 JSON）。
func TestCLI_MatchesHTTPContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/metric" || r.URL.Query().Get("name") != "risks_open_s0s1" ||
			r.URL.Query().Get("project") != "project-alpha" {
			t.Errorf("unexpected request: %s", r.URL.String())
		}
		_, _ = w.Write([]byte(`{"name":"risks_open_s0s1","project":"project-alpha","count":2}`))
	}))
	defer srv.Close()

	var buf bytes.Buffer
	args := []string{"-gateway", srv.URL, "-token", "tok", "metric", "risks_open_s0s1", "project-alpha"}
	if err := run(args, func(string) string { return "" }, &buf); err != nil {
		t.Fatalf("run: %v", err)
	}
	want := `{"name":"risks_open_s0s1","project":"project-alpha","count":2}`
	if strings.TrimSpace(buf.String()) != want {
		t.Fatalf("CLI output %q, want %q", buf.String(), want)
	}
}

// C2：无凭证非零退出，且不发出任何请求（fail-closed）。
func TestCLI_NoTokenFailsWithoutRequest(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
	}))
	defer srv.Close()
	var buf bytes.Buffer
	err := run([]string{"-gateway", srv.URL, "specs"}, func(string) string { return "" }, &buf)
	if err == nil || !strings.Contains(err.Error(), "token required") {
		t.Fatalf("want token error, got %v", err)
	}
	if called {
		t.Fatal("request must not be sent without a token")
	}
}
