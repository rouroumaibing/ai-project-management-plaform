package deploy

import "testing"

func envOf(pairs map[string]string) func(string) string {
	return func(k string) string { return pairs[k] }
}

// D1：本地形态默认通过（不要求生产凭据）。
func TestDeployConfig_LocalDefaultsPass(t *testing.T) {
	c, err := Load(envOf(map[string]string{}))
	if err != nil {
		t.Fatalf("local defaults: %v", err)
	}
	if c.Profile != "local" || c.AnchorBackend != "local" || c.ObjectLock {
		t.Fatalf("unexpected local config: %+v", c)
	}
}

// D2：s3 后端缺 bucket/region/object-lock 任一都 fail-fast。
func TestDeployConfig_S3RequiresExplicitObjectLock(t *testing.T) {
	base := map[string]string{"AIPM_ANCHOR_BACKEND": "s3"}
	if _, err := Load(envOf(base)); err == nil {
		t.Fatal("s3 without bucket/region must fail")
	}
	base["AIPM_ANCHOR_S3_BUCKET"] = "aipm-anchors"
	base["AIPM_ANCHOR_S3_REGION"] = "cn-north-1"
	if _, err := Load(envOf(base)); err == nil {
		t.Fatal("s3 without object lock must fail")
	}
	base["AIPM_ANCHOR_OBJECT_LOCK"] = "true"
	if _, err := Load(envOf(base)); err != nil {
		t.Fatalf("fully configured s3: %v", err)
	}
}

// D3：生产形态缺 IdP / 前端 origin 直接失败，不静默回落到 dev token。
func TestDeployConfig_ProductionRequiresIdPAndOrigins(t *testing.T) {
	base := map[string]string{"AIPM_PROFILE": "production"}
	if _, err := Load(envOf(base)); err == nil {
		t.Fatal("production without IdP must fail")
	}
	base["AIPM_IDP_ISSUER"] = "https://idp.example.com"
	base["AIPM_IDP_AUDIENCE"] = "aipm"
	if _, err := Load(envOf(base)); err == nil {
		t.Fatal("production without gateway origins must fail")
	}
	base["AIPM_CORS_ORIGINS"] = "https://pm.example.com"
	if _, err := Load(envOf(base)); err == nil {
		t.Fatal("production without secure cookie must fail")
	}
	base["AIPM_COOKIE_SECURE"] = "true"
	if c, err := Load(envOf(base)); err != nil || c.Profile != "production" || !c.CookieSecure {
		t.Fatalf("configured production: %+v, %v", c, err)
	}
}
