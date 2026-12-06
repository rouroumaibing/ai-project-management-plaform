package connector

import (
	"fmt"
	"strings"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/egress"
)

// NewMailSourceWithPolicy 在项目共享域校验之上叠加出口白名单（双层默认拒绝）。
func NewMailSourceWithPolicy(path string, domains []string, p *egress.Policy) (*MailSource, error) {
	m, err := NewMailSource(path, domains)
	if err != nil {
		return nil, err
	}
	if p == nil {
		p = egress.New("", "")
	}
	for d := range m.allowed {
		if !p.AllowsDomain(d) {
			return nil, fmt.Errorf("egress deny: domain %q not in AIPM_EGRESS_ALLOW", d)
		}
	}
	return m, nil
}

// NewMailSourceFromEnv 组合三重开关：metadata 开关由调用方判断，域清单 + 出口白名单在此校验。
func NewMailSourceFromEnv(getenv func(string) string) (*MailSource, error) {
	var domains []string
	for _, d := range strings.Split(getenv("AIPM_MAIL_ALLOWED_DOMAINS"), ",") {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			domains = append(domains, d)
		}
	}
	return NewMailSourceWithPolicy(getenv("AIPM_MAIL_HEADERS_FILE"), domains, egress.FromEnv(getenv))
}
