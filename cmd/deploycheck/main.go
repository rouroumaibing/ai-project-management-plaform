// deploycheck 在 CI/启动时校验部署形态配置；缺配置直接非零退出，不静默降级到本地形态。
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/rouroumaibing/ai-project-management-plaform/internal/deploy"
)

func main() {
	c, err := deploy.Load(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "deploy config:", err)
		os.Exit(1)
	}
	_ = json.NewEncoder(os.Stdout).Encode(c)
}
