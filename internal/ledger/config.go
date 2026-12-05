package ledger

import (
	"fmt"
	"strings"
)

// Config 是账本的连接配置（12-factor：全部经环境变量注入，代码内零 DSN 字面量）。
// AdminDSN 用于迁移与篡改测试（需禁用触发器的高权限）；AppDSN 为应用角色连接
// （WORM 权限层验证用）。本地缺省值由 Makefile 提供（infra 层），生产凭据由部署方注入。
type Config struct {
	AdminDSN string
	AppDSN   string
}

// LoadConfig 从 env 函数读取配置；缺项时一次性列出全部缺失变量（与信封校验同一反馈风格：
// 一次反馈而不是逐个试错）。env 可注入以便单测与宿主环境适配（os.Getenv / viper / flag 等）。
func LoadConfig(env func(string) string) (Config, error) {
	cfg := Config{
		AdminDSN: env("LEDGER_DSN"),
		AppDSN:   env("LEDGER_APP_DSN"),
	}
	var missing []string
	for _, v := range []struct{ name, val string }{
		{"LEDGER_DSN", cfg.AdminDSN},
		{"LEDGER_APP_DSN", cfg.AppDSN},
	} {
		if strings.TrimSpace(v.val) == "" {
			missing = append(missing, v.name)
		}
	}
	if len(missing) > 0 {
		return Config{}, fmt.Errorf(
			"database config missing env: %s (local dev: `make test`; production: inject both vars)",
			strings.Join(missing, ", "))
	}
	return cfg, nil
}
