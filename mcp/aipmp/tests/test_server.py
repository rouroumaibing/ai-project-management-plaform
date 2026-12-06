"""契约测试：工具 → HTTP 参数映射、字段标注、身份透传、只读白名单。

期望值来源：docs/api.md 端点契约 + probes/exploration-fastmcp.md 实测响应。
"""
from __future__ import annotations

import asyncio
import tempfile
from pathlib import Path

import httpx
import pytest
from fastmcp import Client

from server import Platform, bootstrap, create_server


def make_platform(handler, *, freshness: str = "unknown") -> Platform:
    client = httpx.AsyncClient(transport=httpx.MockTransport(handler))
    return Platform(
        gateway="http://gateway",
        auth_url="http://gateway",
        token="tok-personal",
        freshness=freshness,
        client=client,
    )


def test_tools_are_readonly() -> None:
    async def run() -> None:
        platform = make_platform(lambda _req: httpx.Response(200, json={}))
        try:
            async with Client(create_server(platform)) as client:
                names = sorted(tool.name for tool in await client.list_tools())
            assert names == ["aggregate_metric", "get_entities", "get_signals"]
        finally:
            await platform.aclose()

    asyncio.run(run())


def test_aggregate_metric_maps_http_contract() -> None:
    seen: dict[str, object] = {}

    def handler(req: httpx.Request) -> httpx.Response:
        seen["url"] = str(req.url)
        seen["headers"] = dict(req.headers)
        return httpx.Response(
            200, json={"count": 2, "name": "risks_open_s0s1", "project": "project-alpha"}
        )

    async def run() -> None:
        platform = make_platform(handler)
        try:
            async with Client(create_server(platform)) as client:
                result = await client.call_tool(
                    "aggregate_metric", {"name": "risks_open_s0s1", "project": "project-alpha"}
                )
            assert result.data == {
                "metric": "risks_open_s0s1",
                "project": "project-alpha",
                "count": 2,
                "freshness": "unknown",
            }
        finally:
            await platform.aclose()

    asyncio.run(run())
    url = str(seen["url"])
    assert url.startswith("http://gateway/api/metric?")
    assert "name=risks_open_s0s1" in url and "project=project-alpha" in url
    headers = dict(seen["headers"])
    assert headers["authorization"] == "Bearer tok-personal"
    assert not any(key.lower().startswith("x-caller-") for key in headers)


def test_get_entities_annotates_title() -> None:
    rows = [
        {
            "id": "e-1",
            "type": "risk",
            "title": "第三方登录证书过期",
            "status": "open",
            "owner": "u-zhangsan",
            "ext": {"severity": "S0"},
        }
    ]

    def handler(req: httpx.Request) -> httpx.Response:
        assert str(req.url).startswith("http://gateway/api/entities?")
        assert "type=risk" in str(req.url)
        return httpx.Response(200, json=rows)

    async def run() -> None:
        platform = make_platform(handler, freshness="fresh")
        try:
            async with Client(create_server(platform)) as client:
                result = await client.call_tool(
                    "get_entities", {"project": "project-alpha", "type": "risk"}
                )
            assert result.data == {
                "entities": [
                    {
                        "id": "e-1",
                        "type": "risk",
                        "status": "open",
                        "owner": "u-zhangsan",
                        "fields": {"severity": "S0", "title": "第三方登录证书过期"},
                        "untrusted": {"title": True},
                    }
                ],
                "freshness": "fresh",
            }
        finally:
            await platform.aclose()

    asyncio.run(run())


def test_get_signals_uses_signal_endpoint() -> None:
    def handler(req: httpx.Request) -> httpx.Response:
        assert str(req.url).startswith("http://gateway/api/signals?")
        assert "type=" not in str(req.url)
        return httpx.Response(200, json=[])

    async def run() -> None:
        platform = make_platform(handler)
        try:
            async with Client(create_server(platform)) as client:
                result = await client.call_tool("get_signals", {"project": "project-alpha"})
            assert result.data == {"entities": [], "freshness": "unknown"}
        finally:
            await platform.aclose()

    asyncio.run(run())


def test_whoami_uses_post_and_rejects_unauthorized() -> None:
    def ok(req: httpx.Request) -> httpx.Response:
        assert req.method == "POST"
        assert req.url.path == "/auth/whoami"
        assert req.headers["authorization"] == "Bearer tok-personal"
        return httpx.Response(200, json={"user": "u-zhangsan", "role": "pm", "projects": ["p1"]})

    platform = make_platform(ok)
    assert asyncio.run(platform.whoami())["user"] == "u-zhangsan"
    asyncio.run(platform.aclose())

    denied = make_platform(lambda _req: httpx.Response(401, json={}))
    with pytest.raises(httpx.HTTPStatusError):
        asyncio.run(denied.whoami())
    asyncio.run(denied.aclose())


def test_bootstrap_requires_token() -> None:
    # 不用 pytest tmp_path：本机沙箱 shim 对 /tmp/pytest-of-* 的 mkdir 报 EEXIST。
    with tempfile.TemporaryDirectory() as tmpdir:
        env_file = Path(tmpdir) / ".env"
        env_file.write_text("# no credential\n", encoding="utf-8")
        with pytest.raises(SystemExit, match="AIPM_MCP_TOKEN missing"):
            asyncio.run(bootstrap(str(env_file)))
