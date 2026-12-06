package egress

import "testing"

// E1：默认拒绝 —— 没有显式白名单时任何外部主机都不得放行。
func TestEgressDeny_DefaultRejectsAll(t *testing.T) {
	p := New("", "")
	for _, host := range []string{"api.github.com", "example.com", "", "user@evil.example", "https://example.com"} {
		if p.AllowsHost(host) {
			t.Fatalf("default policy must reject %q", host)
		}
	}
	if p.Enabled() {
		t.Fatal("empty allowlist must not be reported as enabled")
	}
}

// E2：精确/子域匹配 + deny 优先。
func TestEgressDeny_AllowlistAndDenyWins(t *testing.T) {
	p := New("example.com, partner.example", "api.example.com")
	if !p.AllowsHost("example.com") || !p.AllowsHost("WWW.Example.COM.") {
		t.Fatal("allowlist should match exact host and subdomain case-insensitively")
	}
	if !p.AllowsHost("mail.partner.example:443") {
		t.Fatal("allowlist should match host:port")
	}
	if p.AllowsHost("api.example.com") {
		t.Fatal("deny must win over allow")
	}
	if p.AllowsHost("evil.com") || p.AllowsHost("notexample.com") {
		t.Fatal("suffix lookalikes must be rejected")
	}
}

// E3：从环境读取 + 邮件共享域校验（个人域必须被拒）。
func TestEgressDeny_FromEnvAndMailDomain(t *testing.T) {
	p := FromEnv(func(k string) string {
		if k == "AIPM_EGRESS_ALLOW" {
			return "corp.example, .partner.example"
		}
		if k == "AIPM_EGRESS_DENY" {
			return "legacy.partner.example"
		}
		return ""
	})
	if !p.AllowsDomain("mail.corp.example") {
		t.Fatal("project-shared subdomain should be allowed")
	}
	for _, d := range []string{"gmail.com", "legacy.partner.example", "corp.example.evil.com"} {
		if p.AllowsDomain(d) {
			t.Fatalf("domain %q must be denied", d)
		}
	}
}
