// Package deploy 收敛生产形态配置：本地默认可跑，生产配置缺失 fail-fast。
// 不伪造任何生产凭据；只校验配置形状。设计偏差见 DDR-006。
package deploy

import (
	"fmt"
	"strings"
)

// Config 是部署形态（锚定后端 / IdP / 网关 / Python 运行时）。
type Config struct {
	Profile        string `json:"profile"`
	AnchorBackend  string `json:"anchor_backend"`
	AnchorDir      string `json:"anchor_dir,omitempty"`
	S3Bucket       string `json:"s3_bucket,omitempty"`
	S3Region       string `json:"s3_region,omitempty"`
	ObjectLock     bool   `json:"object_lock"`
	IDPIssuer      string `json:"idp_issuer,omitempty"`
	IDPAudience    string `json:"idp_audience,omitempty"`
	GatewayOrigins string `json:"gateway_origins,omitempty"`
	CookieSecure   bool   `json:"cookie_secure"`
	PythonRuntime  string `json:"python_runtime"`
}

// Load 校验配置；任何未知 profile/backend 或生产必填缺失都直接失败，不静默降级。
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Profile:        envOr(getenv, "AIPM_PROFILE", "local"),
		AnchorBackend:  envOr(getenv, "AIPM_ANCHOR_BACKEND", "local"),
		AnchorDir:      envOr(getenv, "AIPM_ANCHOR_DIR", "anchors"),
		S3Bucket:       getenv("AIPM_ANCHOR_S3_BUCKET"),
		S3Region:       getenv("AIPM_ANCHOR_S3_REGION"),
		ObjectLock:     getenv("AIPM_ANCHOR_OBJECT_LOCK") == "true",
		IDPIssuer:      getenv("AIPM_IDP_ISSUER"),
		IDPAudience:    getenv("AIPM_IDP_AUDIENCE"),
		GatewayOrigins: getenv("AIPM_CORS_ORIGINS"),
		CookieSecure:   getenv("AIPM_COOKIE_SECURE") == "true",
		PythonRuntime:  envOr(getenv, "AIPM_PYTHON", "python3"),
	}
	if c.Profile != "local" && c.Profile != "production" {
		return c, fmt.Errorf("unknown AIPM_PROFILE %q (local|production)", c.Profile)
	}
	switch c.AnchorBackend {
	case "local":
		if strings.TrimSpace(c.AnchorDir) == "" {
			return c, fmt.Errorf("AIPM_ANCHOR_DIR required for local backend")
		}
	case "s3":
		if strings.TrimSpace(c.S3Bucket) == "" || strings.TrimSpace(c.S3Region) == "" {
			return c, fmt.Errorf("s3 backend requires AIPM_ANCHOR_S3_BUCKET and AIPM_ANCHOR_S3_REGION")
		}
		if !c.ObjectLock {
			return c, fmt.Errorf("s3 backend requires AIPM_ANCHOR_OBJECT_LOCK=true (WORM 纵深)")
		}
	default:
		return c, fmt.Errorf("unknown AIPM_ANCHOR_BACKEND %q (local|s3)", c.AnchorBackend)
	}
	if c.Profile == "production" {
		if strings.TrimSpace(c.IDPIssuer) == "" || strings.TrimSpace(c.IDPAudience) == "" {
			return c, fmt.Errorf("production requires AIPM_IDP_ISSUER and AIPM_IDP_AUDIENCE")
		}
		if strings.TrimSpace(c.GatewayOrigins) == "" {
			return c, fmt.Errorf("production requires AIPM_CORS_ORIGINS (前端独立部署 origin)")
		}
		if !c.CookieSecure {
			return c, fmt.Errorf("production requires AIPM_COOKIE_SECURE=true (会话 Cookie 必须 Secure)")
		}
	}
	return c, nil
}

func envOr(getenv func(string) string, key, fallback string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return fallback
}
