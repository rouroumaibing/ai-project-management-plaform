package spec

import (
	"encoding/json"
	"net/http"
)

// WriteRegistry 输出已注册 Spec 元数据（只读，不含 Spec 正文）。
// 放在 spec 包内是为了让网关无需引入第二套 JSON 结构，口径保持单点。
func WriteRegistry(w http.ResponseWriter, r *Registry) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"names":   r.SpecNames(),
		"default": r.DefaultName(),
	})
}
