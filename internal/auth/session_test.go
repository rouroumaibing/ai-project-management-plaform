package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 浏览器会话契约：前端零凭证、Cookie HttpOnly+Strict、退出即失效、口令哈希不入库明文。
func TestSession_LoginLogoutAndCookie(t *testing.T) {
	ctx := context.Background()
	uid := fmt.Sprintf("u-session-test-%d", time.Now().UnixNano())
	pw := "pw-" + uid
	hash, err := HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		insert into auth_users (user_id, role, projects, groups, token_hash, password_hash, active)
		values ($1,'pm','["p-s"]','[]',$2,$3,true)`,
		uid, []byte(strings.Repeat("t", 32)), hash); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = testPool.Exec(ctx, "delete from auth_users where user_id=$1", uid) }()

	if !VerifyPassword(hash, pw) || VerifyPassword(hash, "wrong") {
		t.Fatal("password verification must be exact")
	}
	if !VerifyPassword(hash, pw) || VerifyPassword(nil, pw) {
		t.Fatal("missing hash must fail closed")
	}

	token, expires, err := CreateSession(ctx, testPool, uid)
	if err != nil || expires.Before(time.Now().UTC().Add(7*time.Hour)) {
		t.Fatalf("create session: token=%q expires=%v err=%v", token, expires, err)
	}
	var stored []byte
	if err := testPool.QueryRow(ctx, "select token_hash from auth_sessions where user_id=$1", uid).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), token) {
		t.Fatal("session token must be stored as sha256 only")
	}

	id, err := AuthenticateSession(ctx, testPool, token)
	if err != nil || id.User != uid || len(id.Projects) != 1 || id.Projects[0] != "p-s" {
		t.Fatalf("authenticate session: id=%+v err=%v", id, err)
	}

	rec := httptest.NewRecorder()
	SetSessionCookie(rec, token)
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" {
		t.Fatalf("cookie must be HttpOnly+Strict+Path=/, got %+v", cookie)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	if got := SessionFromRequest(req); got != token {
		t.Fatalf("read cookie: got %q", got)
	}

	if err := DeleteSession(ctx, testPool, token); err != nil {
		t.Fatal(err)
	}
	if _, err := AuthenticateSession(ctx, testPool, token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("deleted session must be unauthorized, got %v", err)
	}
}

func TestSession_ExpiredAndUnknown(t *testing.T) {
	ctx := context.Background()
	uid := fmt.Sprintf("u-expired-%d", time.Now().UnixNano())
	if _, err := testPool.Exec(ctx, `
		insert into auth_users (user_id, role, projects, groups, token_hash, active)
		values ($1,'exec','[]','[]',$2,true)`, uid, []byte(strings.Repeat("e", 32))); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = testPool.Exec(ctx, "delete from auth_users where user_id=$1", uid) }()
	token, _, err := CreateSession(ctx, testPool, uid)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, "update auth_sessions set expires_at = now() - interval '1 minute' where user_id=$1", uid); err != nil {
		t.Fatal(err)
	}
	if _, err := AuthenticateSession(ctx, testPool, token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired session must be unauthorized, got %v", err)
	}
	if _, err := AuthenticateSession(ctx, testPool, "unknown"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("unknown session must be unauthorized, got %v", err)
	}
}
