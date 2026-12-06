// aipmctl 是只读取证 CLI：与浏览器共用网关契约（Bearer + /api/*），输出与 curl 同参一致。
// 无 token 直接非零退出；不提供任何写命令，避免绕过审批与执行门。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const defaultGateway = "http://127.0.0.1:8086"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "aipmctl:", err)
		os.Exit(1)
	}
}

// run 可测试的入口：env 与输出流均注入，便于断言无凭证失败与同参一致。
func run(args []string, getenv func(string) string, out io.Writer) error {
	fs := flag.NewFlagSet("aipmctl", flag.ContinueOnError)
	gateway := fs.String("gateway", getenv("AIPM_GATEWAY"), "dashboardd 网关地址")
	token := fs.String("token", getenv("AIPM_TOKEN"), "平台签发的 Bearer token（禁止共享）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*token) == "" {
		return fmt.Errorf("token required: set AIPM_TOKEN or -token")
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("command required: metric|entities|signals|entity|specs")
	}
	base := strings.TrimSpace(*gateway)
	if base == "" {
		base = defaultGateway
	}

	q := url.Values{}
	var path string
	switch fs.Arg(0) {
	case "metric":
		if fs.NArg() < 3 {
			return fmt.Errorf("usage: aipmctl metric <name> <project>")
		}
		path = "/api/metric"
		q.Set("name", fs.Arg(1))
		q.Set("project", fs.Arg(2))
	case "entities":
		if fs.NArg() < 2 {
			return fmt.Errorf("usage: aipmctl entities <project> [type]")
		}
		path = "/api/entities"
		q.Set("project", fs.Arg(1))
		if fs.NArg() >= 3 {
			q.Set("type", fs.Arg(2))
		}
	case "signals":
		if fs.NArg() < 2 {
			return fmt.Errorf("usage: aipmctl signals <project>")
		}
		path = "/api/signals"
		q.Set("project", fs.Arg(1))
	case "entity":
		if fs.NArg() < 3 {
			return fmt.Errorf("usage: aipmctl entity <id> <project>")
		}
		path = "/api/entity"
		q.Set("id", fs.Arg(1))
		q.Set("project", fs.Arg(2))
	case "specs":
		path = "/api/specs"
	default:
		return fmt.Errorf("unknown command %q", fs.Arg(0))
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(*token))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	_, err = fmt.Fprintln(out, strings.TrimSpace(string(body)))
	return err
}
