"""aipmp —— AI 原生项目管理平台的 MCP 出口（FastMCP / Python）。

纪律：工具只做 MCP 协议适配；权限裁剪、口径与审计留在 Go 语义层。
本进程仅经 dashboardd 的 /api/* 网关取数，不直连数据库、不构造 X-Caller-*。
"""
from __future__ import annotations

import argparse
import asyncio
import os
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import httpx
from fastmcp import FastMCP

SERVER_NAME = "ai-pm-platform"
SERVER_VERSION = "v0"
WRITE_TOOLS_ENABLED = os.getenv("WRITE_TOOLS_ENABLED", "false").lower() == "true"
DEFAULT_GATEWAY = "http://127.0.0.1:8086"
DEFAULT_ENV = "mcp/aipmp/.env"


def load_env(path: str | Path) -> dict[str, str]:
    """读取极简 KEY=VALUE 凭证文件；注释与空行跳过，不引第三方 dotenv。"""
    out: dict[str, str] = {}
    for raw in Path(path).read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        key, sep, value = line.partition("=")
        if not sep:
            raise ValueError(f"invalid line: {line!r}")
        out[key.strip()] = value.strip().strip('"').strip("'")
    return out


@dataclass
class Platform:
    """平台网关句柄。进程级复用一个 AsyncClient，身份只从凭证交换而来。"""

    gateway: str
    auth_url: str
    token: str
    freshness: str = "unknown"
    identity: dict[str, Any] | None = None
    client: httpx.AsyncClient | None = None

    def _headers(self) -> dict[str, str]:
        # 只送 Bearer；伪造身份头由网关注入，本层不得构造。
        return {"Authorization": f"Bearer {self.token}"}

    async def whoami(self) -> dict[str, Any]:
        if self.client is None:
            raise RuntimeError("client not initialized")
        resp = await self.client.post(
            self.auth_url.rstrip("/") + "/auth/whoami", headers=self._headers()
        )
        resp.raise_for_status()
        data = resp.json()
        if not isinstance(data, dict) or not data.get("user"):
            raise ValueError("invalid identity response")
        return data

    async def get(self, path: str, params: dict[str, str]) -> Any:
        if self.client is None:
            raise RuntimeError("client not initialized")
        resp = await self.client.get(
            self.gateway.rstrip("/") + path, params=params, headers=self._headers()
        )
        resp.raise_for_status()
        return resp.json()

    async def aclose(self) -> None:
        if self.client is not None:
            await self.client.aclose()
            self.client = None


def annotate_rows(rows: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """字段级可信标注：title/自由文本视为不可信；枚举/ID/日期来自归一化字段。"""
    out: list[dict[str, Any]] = []
    for row in rows:
        fields = dict(row.get("ext") or {})
        if "title" in row:
            fields["title"] = row["title"]
        out.append(
            {
                "id": row.get("id", ""),
                "type": row.get("type", ""),
                "status": row.get("status", ""),
                "owner": row.get("owner", ""),
                "fields": fields,
                "untrusted": {"title": True},
            }
        )
    return out


def create_server(platform: Platform) -> FastMCP:
    """按注入的 Platform 构造工具集；测试可注入 MockTransport，生产注入真实网关。"""
    mcp = FastMCP(SERVER_NAME, version=SERVER_VERSION)

    @mcp.tool
    async def aggregate_metric(name: str, project: str) -> dict[str, Any]:
        """按已注册指标聚合计数。"""
        data = await platform.get("/api/metric", {"name": name, "project": project})
        if not isinstance(data, dict):
            raise ValueError("invalid metric response")
        return {
            "metric": data.get("name", name),
            "project": data.get("project", project),
            "count": data.get("count", 0),
            "freshness": platform.freshness,
        }

    @mcp.tool
    async def get_entities(project: str, type: str = "") -> dict[str, Any]:  # noqa: A002
        """按项目/类型查询实体（字段带 untrusted 标注）。"""
        rows = await platform.get("/api/entities", {"project": project, "type": type})
        if not isinstance(rows, list):
            raise ValueError("invalid entities response")
        return {"entities": annotate_rows(rows), "freshness": platform.freshness}

    @mcp.tool
    async def get_signals(project: str) -> dict[str, Any]:
        """列出项目信号（evidence 为结构化投影）。"""
        rows = await platform.get("/api/signals", {"project": project})
        if not isinstance(rows, list):
            raise ValueError("invalid signals response")
        return {"entities": annotate_rows(rows), "freshness": platform.freshness}

    if WRITE_TOOLS_ENABLED:
        @mcp.tool
        async def submit_update(entity_id: str, status: str) -> dict[str, Any]:
            """[DISABLED] 提交状态更新（需 L3 审批，v0 不提供）。"""
            return {"accepted": False, "error": "write tools disabled in v0"}

    return mcp


async def bootstrap(env_path: str) -> Platform:
    env = load_env(env_path)
    token = env.get("AIPM_MCP_TOKEN", "").strip()
    if not token:
        raise SystemExit(f"AIPM_MCP_TOKEN missing in {env_path} — one credential per agent instance")
    gateway = env.get("AIPM_GATEWAY_URL") or DEFAULT_GATEWAY
    auth_url = env.get("AIPM_AUTH_URL") or gateway
    freshness = env.get("AIPM_FRESHNESS") or "unknown"
    client = httpx.AsyncClient(timeout=3.0)
    platform = Platform(
        gateway=gateway, auth_url=auth_url, token=token, freshness=freshness, client=client
    )
    try:
        platform.identity = await platform.whoami()
    except Exception:
        await client.aclose()
        raise
    print(
        f"aipmp: authenticated as {platform.identity['user']} "
        f"({platform.identity.get('role', 'unknown')}), stdio transport starting",
        file=sys.stderr,
    )
    return platform


async def _serve(args: argparse.Namespace) -> None:
    platform = await bootstrap(args.env)
    try:
        mcp = create_server(platform)
        if args.transport == "http":
            await mcp.run_async(transport="http", host=args.host, port=args.port)
        else:
            await mcp.run_async(transport="stdio")
    finally:
        await platform.aclose()


def main() -> None:
    parser = argparse.ArgumentParser(description="aipmp — MCP server for AI project management platform")
    parser.add_argument("--env", default=DEFAULT_ENV, help="实例凭证 .env（不入库）")
    parser.add_argument("--transport", choices=["stdio", "http"], default="stdio")
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=8000)
    asyncio.run(_serve(parser.parse_args()))


if __name__ == "__main__":
    main()
