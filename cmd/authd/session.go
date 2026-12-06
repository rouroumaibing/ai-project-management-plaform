package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/auth"
)

const (
	maxLoginFailures = 5
	loginLockout     = 15 * time.Minute
)

type loginRequest struct {
	UserID   string `json:"user_id"`
	Password string `json:"password"`
}

// 孵化期单机限流：按「IP + 账号」计数。生产多副本应换成分布式存储（DDR-006）。
var loginGuard = struct {
	sync.Mutex
	failures map[string]int
	until    map[string]time.Time
}{failures: map[string]int{}, until: map[string]time.Time{}}

func loginKey(r *http.Request, user string) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host + "|" + strings.ToLower(strings.TrimSpace(user))
}

func guardLocked(key string) bool {
	loginGuard.Lock()
	defer loginGuard.Unlock()
	return time.Now().Before(loginGuard.until[key])
}

func guardFail(key string) {
	loginGuard.Lock()
	defer loginGuard.Unlock()
	loginGuard.failures[key]++
	if loginGuard.failures[key] >= maxLoginFailures {
		loginGuard.until[key] = time.Now().Add(loginLockout)
	}
}

func guardReset(key string) {
	loginGuard.Lock()
	defer loginGuard.Unlock()
	delete(loginGuard.failures, key)
	delete(loginGuard.until, key)
}

// registerSessionRoutes 注册账号密码登录/退出/会话校验。
// 身份服务独占 auth_users 写权限；网关与前端都不直接查凭证表。
func registerSessionRoutes(mux *http.ServeMux, pool *pgxpool.Pool) {
	mux.HandleFunc("/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req loginRequest
		dec := json.NewDecoder(io.LimitReader(r.Body, 4096))
		if err := dec.Decode(&req); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		user := strings.TrimSpace(req.UserID)
		key := loginKey(r, user)
		if user == "" || guardLocked(key) {
			http.Error(w, "invalid credentials", http.StatusUnauthorized)
			return
		}
		var hash []byte
		err := pool.QueryRow(r.Context(),
			`select password_hash from auth_users where user_id = $1 and active`, user).Scan(&hash)
		if err != nil || !auth.VerifyPassword(hash, req.Password) {
			guardFail(key)
			http.Error(w, "invalid credentials", http.StatusUnauthorized)
			return
		}
		token, _, err := auth.CreateSession(r.Context(), pool, user)
		if err != nil {
			http.Error(w, "session unavailable", http.StatusInternalServerError)
			return
		}
		guardReset(key)
		auth.SetSessionCookie(w, token)
		w.Header().Set("Content-Type", "application/json")
		id, err := identityByUser(r.Context(), pool, user)
		if err != nil {
			http.Error(w, "identity unavailable", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(id)
	})

	mux.HandleFunc("/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		_ = auth.DeleteSession(r.Context(), pool, auth.SessionFromRequest(r))
		auth.ClearSessionCookie(w)
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/auth/session", func(w http.ResponseWriter, r *http.Request) {
		id, err := auth.AuthenticateSession(r.Context(), pool, auth.SessionFromRequest(r))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(id)
	})
}

func identityByUser(ctx context.Context, pool *pgxpool.Pool, user string) (auth.Identity, error) {
	id := auth.Identity{User: user}
	var projects, groups []byte
	err := pool.QueryRow(ctx, `
		select role, projects, groups from auth_users where user_id = $1 and active`, user).
		Scan(&id.Role, &projects, &groups)
	if err != nil {
		return auth.Identity{}, err
	}
	if err := json.Unmarshal(projects, &id.Projects); err != nil {
		return auth.Identity{}, err
	}
	if err := json.Unmarshal(groups, &id.Groups); err != nil {
		return auth.Identity{}, err
	}
	return id, nil
}
