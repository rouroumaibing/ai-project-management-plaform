package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/ledger"
)

// E-A1..A5：平台认证（design.md C7 纪律 3 / plan.md gate #7）。
// 期望值来源：whoami 必须返回与凭证归属一致的 user/role/projects；错/空凭证一律拒绝。

var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	cfg, err := ledger.LoadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth tests: %v\n", err)
		os.Exit(1)
	}
	ctx := context.Background()
	store, err := ledger.Open(ctx, cfg.AdminDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "auth tests open: %v\n", err)
		os.Exit(1)
	}
	if err := store.Migrate(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "auth tests migrate: %v\n", err)
		store.Close()
		os.Exit(1)
	}
	testPool = store.Pool()
	code := m.Run()
	store.Close()
	os.Exit(code)
}

func TestAuthenticate_EmptyToken(t *testing.T) {
	if _, err := Authenticate(context.Background(), nil, ""); err != ErrUnauthorized {
		t.Fatalf("empty token: want ErrUnauthorized, got %v", err)
	}
}

func TestBearerToken(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if got := BearerToken(req); got != "" {
		t.Fatalf("missing header: got %q", got)
	}
	req.Header.Set("Authorization", "bearer abc-def")
	if got := BearerToken(req); got != "abc-def" {
		t.Fatalf("case-insensitive bearer: got %q", got)
	}
}

func TestAuthenticateRemote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/whoami" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if BearerToken(r) == "good-token" {
			_ = json.NewEncoder(w).Encode(Identity{User: "u-1", Role: "pm", Projects: []string{"p-1"}})
			return
		}
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()
	client := &http.Client{Timeout: time.Second}
	id, err := AuthenticateRemote(context.Background(), client, srv.URL, "good-token")
	if err != nil || id.User != "u-1" || id.Role != "pm" || len(id.Projects) != 1 {
		t.Fatalf("valid token: id=%+v err=%v", id, err)
	}
	for _, tok := range []string{"", "bad-token"} {
		if _, err := AuthenticateRemote(context.Background(), client, srv.URL, tok); err != ErrUnauthorized {
			t.Fatalf("token %q: want ErrUnauthorized, got %v", tok, err)
		}
	}
}

func TestSeedUsersAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	uid := fmt.Sprintf("u-auth-test-%d", time.Now().UnixNano())
	token := "token-" + uid
	path := filepath.Join(t.TempDir(), "users.json")
	data := fmt.Sprintf(`[{"user_id":%q,"role":"pm","projects":["p-x"],"token":%q,"active":true}]`, uid, token)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = testPool.Exec(ctx, "delete from auth_users where user_id = $1", uid) }()
	for i := 0; i < 2; i++ { // 重启 seed 幂等
		if _, err := SeedUsers(ctx, testPool, path); err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}
	id, err := Authenticate(ctx, testPool, token)
	if err != nil || id.User != uid || id.Role != "pm" || len(id.Projects) != 1 || id.Projects[0] != "p-x" {
		t.Fatalf("authenticate: id=%+v err=%v", id, err)
	}
	var hash []byte
	if err := testPool.QueryRow(ctx, "select token_hash from auth_users where user_id=$1", uid).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if len(hash) != 32 || bytes.Contains(hash, []byte(token)) {
		t.Fatalf("token must be stored as sha256 only: %x", hash)
	}
	if _, err := testPool.Exec(ctx, "update auth_users set active=false where user_id=$1", uid); err != nil {
		t.Fatal(err)
	}
	if _, err := Authenticate(ctx, testPool, token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("disabled user: want ErrUnauthorized, got %v", err)
	}
}
