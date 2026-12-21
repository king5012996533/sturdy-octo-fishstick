#!/usr/bin/env python3
"""上架 Meaicc 的 HappyWan（一个对外模型，480p / 720p / 1080p 三档按秒计价）。

用法（默认预览，不加 --apply 不写任何东西）：

    KINO_ADMIN_COOKIE='<浏览器里的会话 Cookie>' \\
        python3 scripts/seed-meaicc-happywan.py

    KINO_ADMIN_COOKIE='...' MEAICC_API_KEY='sk-...' \\
    KINO_BASE_URL=https://kinotv.xingtudesign.com/api \\
        python3 scripts/seed-meaicc-happywan.py --apply

密钥只从环境变量读，不落库到脚本、不写进仓库。

## 为什么一个模型三个上游标识

上游把 480p、720p、1080p 拆成三个模型（happywan-480 / happywan-720 /
happywan-1080），但用户只认「happywan」这一条货。前台挂一条渠道模型，用
channel_model_variants 把用户选的清晰度路由到对应上游标识。

## 按秒计价

上游按秒结算（480p ¥0.13/秒、720p ¥0.20/秒、1080p ¥0.43/秒），售价定为
480p ¥0.35/秒（35 分）、720p ¥0.58/秒（58 分）、1080p ¥0.90/秒（90 分），
单位 SECOND，计费时按用户选的秒数相乘。另留一条空档价目 35 分兜底（缺省分辨率按
480p 计价）。

## 能力口径

三档均已在 2026-12-21 实测出片：480p 854x480、720p 1280x720、1080p 1920x1080。
能力上支持 4–45 秒、最多 50 张参考图、最多 10 段参考音频，不支持参考视频，因此
capabilityConfig 里把 maxVideos 压到 0，避免前台允许选择必然被上游拒绝的参考视频。
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

CHANNEL_NAME = "Meaicc · 主账号"
CHANNEL_BASE_URL = "https://api.meaicc.com"
CONCURRENCY_LIMIT = 4

CAPABILITY = "VIDEO"
UNIT = "SECOND"
PROTOCOL = "meaicc-video"
VENDOR_CODE = "meaicc-video"

PROMPT_MAX_CHARS = 8000
MAX_IMAGE_BYTES = 30 * 1024 * 1024
MAX_AUDIO_BYTES = 15 * 1024 * 1024
RATIOS = ["16:9", "9:16", "1:1"]
DEFAULT_RATIO = "16:9"

MODEL_KEY = "happywan"
DISPLAY_NAME = "happywan"

# 上游成本：分/秒（480p 13 分/秒，720p 20 分/秒，1080p 43 分/秒）。
UPSTREAM_FEN_PER_SECOND = {"480p": 13, "720p": 20, "1080p": 43}

VARIANTS = [
    {
        "selector": {"vquality": "480p"},
        "resolution": "480p",
        "providerModelKey": "happywan-480",
        "enabled": True,
    },
    {
        "selector": {"vquality": "720p"},
        "resolution": "720p",
        "providerModelKey": "happywan-720",
        "enabled": True,
    },
    {
        "selector": {"vquality": "1080p"},
        "resolution": "1080p",
        "providerModelKey": "happywan-1080",
        "enabled": True,
    },
]

TIERS = [
    ("480P", 35, "480p"),
    ("720P", 58, "720p"),
    ("1080P", 90, "1080p"),
    ("", 35, "未指定分辨率（按 480p 档）"),
]


def enabled_variants() -> list[dict]:
    return [variant for variant in VARIANTS if variant["enabled"]]


def enabled_resolutions() -> list[str]:
    return [variant["resolution"] for variant in enabled_variants()]


def tier_enabled(tier: str) -> bool:
    if tier == "":
        return bool(enabled_variants())
    return any(variant["resolution"] == tier.lower() for variant in enabled_variants())


def capability_config() -> dict:
    return {
        "version": 1,
        "video": {
            "references": {
                "promptMaxChars": PROMPT_MAX_CHARS,
                "minImages": 0,
                "maxImages": 50,
                "maxImageBytes": MAX_IMAGE_BYTES,
                "maxVideos": 0,
                "maxVideoBytes": 0,
                "maxVideoDurationSeconds": 0,
                "maxAudios": 10,
                "maxAudioBytes": MAX_AUDIO_BYTES,
                "maxAudioDurationSeconds": 30,
            },
            "duration": {"selection": "range", "min": 4, "max": 45, "step": 1, "default": 5},
            "ratios": RATIOS,
            "defaultRatio": DEFAULT_RATIO,
            "resolutions": enabled_resolutions(),
            "defaultResolution": enabled_resolutions()[0],
            "generateAudio": {"supported": False, "default": False},
            "watermark": {"supported": False, "default": False},
            "operations": ["text_to_video", "image_to_video", "reference_to_video"],
            "defaultOperation": "text_to_video",
        },
    }


def model_payload() -> dict:
    variants = enabled_variants()
    return {
        "modelKey": MODEL_KEY,
        "providerModelKey": variants[0]["providerModelKey"],
        "displayName": DISPLAY_NAME,
        "capability": CAPABILITY.lower(),
        "protocol": PROTOCOL,
        "enabled": True,
        "capabilityConfig": capability_config(),
        "variants": [
            {
                "selector": dict(variant["selector"]),
                "resolution": variant["resolution"],
                "providerModelKey": variant["providerModelKey"],
                "enabled": True,
            }
            for variant in variants
        ],
    }


def variant_drift_reason(existing_variants: list[dict] | None, payload_variants: list[dict]) -> str:
    existing = {
        (str(item.get("resolution") or ""), str(item.get("providerModelKey") or ""), bool(item.get("enabled")))
        for item in (existing_variants or [])
    }
    target = {
        (str(item.get("resolution") or ""), str(item.get("providerModelKey") or ""), bool(item.get("enabled")))
        for item in payload_variants
    }
    if existing == target:
        return ""
    return "变体规格或启用状态有变化"


class ApiError(RuntimeError):
    pass


def request(method: str, base_url: str, path: str, cookie: str, payload: dict | None = None) -> dict:
    body = None if payload is None else json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(base_url.rstrip("/") + path, data=body, method=method)
    req.add_header("Cookie", cookie)
    req.add_header("Accept", "application/json")
    if body is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=30) as response:
            envelope = json.loads(response.read().decode("utf-8"))
    except urllib.error.HTTPError as error:
        detail = error.read().decode("utf-8", errors="replace")[:300]
        raise ApiError(f"{method} {path} → HTTP {error.code}: {detail}") from error
    except urllib.error.URLError as error:
        raise ApiError(f"{method} {path} → 无法连接：{error.reason}") from error
    if envelope.get("code") != 0:
        raise ApiError(f"{method} {path} → {envelope.get('msg') or envelope}")
    return envelope.get("data") or {}


def price_key(channel_id: str) -> str:
    return f"{channel_id}::{MODEL_KEY}"


def margin_percent(resolution: str, sell_fen: int) -> str:
    cost = UPSTREAM_FEN_PER_SECOND[resolution]
    return f"{(1 - cost / sell_fen) * 100:.0f}%"


def note_for(resolution: str, sell_fen: int) -> str:
    cost = UPSTREAM_FEN_PER_SECOND[resolution]
    return (
        f"上游 Meaicc 按秒结算 ¥{cost / 100:.2f}/秒（{resolution}）；"
        f"售价 ¥{sell_fen / 100:.2f}/秒，毛利 {margin_percent(resolution, sell_fen)}"
    )


def print_economics() -> None:
    print(f"渠道「{CHANNEL_NAME}」{CHANNEL_BASE_URL}（协议 {PROTOCOL}）")
    print(f"  模型 {DISPLAY_NAME}（{MODEL_KEY}）· 一个模型三档分辨率：")
    for variant in VARIANTS:
        tier_price = next(fen for tier, fen, label in TIERS if label == variant["resolution"])
        cost = UPSTREAM_FEN_PER_SECOND[variant["resolution"]]
        print(
            f"    {variant['resolution']} → 上游 {variant['providerModelKey']} · 上架 · "
            f"售价 {tier_price} 分/秒 · 成本 {cost} 分/秒 · 毛利 {margin_percent(variant['resolution'], tier_price)}"
        )
    print("  兜底价目（空档）：35 分/秒（按 480p 档）")


def model_drift_reason(existing: dict, payload: dict) -> str:
    reasons = []
    if bool(existing.get("enabled")) != bool(payload["enabled"]):
        reasons.append("启用状态变化")
    for field, label in (
        ("providerModelKey", "上游标识"),
        ("displayName", "显示名"),
        ("capability", "能力"),
        ("protocol", "协议"),
    ):
        if str(existing.get(field) or "") != str(payload[field]):
            reasons.append(f"{label} {existing.get(field)!r} → {payload[field]!r}")
    if existing.get("capabilityConfig") != payload["capabilityConfig"]:
        reasons.append("能力配置有变化")
    variant_reason = variant_drift_reason(existing.get("variants"), payload.get("variants") or [])
    if variant_reason:
        reasons.append(variant_reason)
    return "，".join(reasons)


def price_drift_reason(existing: dict, fen: int, enabled: bool) -> str:
    changes = []
    if existing.get("unit") != UNIT:
        changes.append(f"单位 {existing.get('unit')} → {UNIT}")
    if existing.get("sellUnitPrice") != fen:
        changes.append(f"售价 {existing.get('sellUnitPrice')} → {fen} 分/秒")
    if bool(existing.get("enabled")) != enabled:
        changes.append("启用" if enabled else "停用")
    return "，".join(changes)


def find_channel(base_url: str, cookie: str) -> dict | None:
    page = request("GET", base_url, "/admin/channels?pageSize=200", cookie)
    for channel in page.get("channels") or []:
        if str(channel.get("name") or "").strip() == CHANNEL_NAME:
            return channel
    return None


def main() -> int:
    parser = argparse.ArgumentParser(description="上架 Meaicc HappyWan（默认只预览）")
    parser.add_argument("--apply", action="store_true", help="真正写入；不加则只打印将要做的变更")
    parser.add_argument("--base-url", default=os.environ.get("KINO_BASE_URL", "http://127.0.0.1:8080/api"))
    parser.add_argument("--cookie", default=os.environ.get("KINO_ADMIN_COOKIE", ""))
    parser.add_argument("--api-key", default=os.environ.get("MEAICC_API_KEY", ""))
    args = parser.parse_args()

    cookie = args.cookie.strip()
    if not cookie:
        print("缺少管理员会话：请设置 KINO_ADMIN_COOKIE（浏览器里任意 /api/admin/* 请求的 Cookie 头）", file=sys.stderr)
        return 2

    api_key = args.api_key.strip()
    print_economics()
    print()

    channel = find_channel(args.base_url, cookie)
    channel_id = str(channel.get("id") or "") if channel else ""

    if channel is None:
        if args.apply and not api_key:
            print("渠道不存在且缺少 MEAICC_API_KEY，无法创建渠道。", file=sys.stderr)
            return 2
        existing_model = None
        price_index = {}
    else:
        rows = request("GET", args.base_url, f"/admin/channels/{urllib.parse.quote(channel_id)}/models", cookie).get("models") or []
        existing_by_key = {str(row.get("modelKey") or ""): row for row in rows}
        existing_model = existing_by_key.get(MODEL_KEY)
        prices = request("GET", args.base_url, "/admin/billing/model-prices", cookie).get("prices") or []
        price_index = {
            (row.get("modelKey"), row.get("capability"), row.get("priceTier") or ""): row
            for row in prices
        }

    payload = model_payload()
    plan: list[str] = []
    channel_spec_changed = channel is not None and (
        str(channel.get("baseUrl") or "").rstrip("/") != CHANNEL_BASE_URL
        or int(channel.get("concurrencyLimit") or 0) != CONCURRENCY_LIMIT
    )
    if channel is None:
        plan.append(f"创建渠道「{CHANNEL_NAME}」（{CHANNEL_BASE_URL} / 并发 {CONCURRENCY_LIMIT}）")
    elif channel_spec_changed:
        plan.append(f"更新渠道「{CHANNEL_NAME}」的 Base URL 或并发")
    if channel is not None and api_key:
        plan.append(f"更新渠道「{CHANNEL_NAME}」的上游 API Key")

    if existing_model is None:
        plan.append(f"上架渠道模型 {DISPLAY_NAME}（{MODEL_KEY} → {PROTOCOL}）")
    elif reason := model_drift_reason(existing_model, payload):
        plan.append(f"更新渠道模型 {DISPLAY_NAME}（{reason}）")

    for tier, fen, label in TIERS:
        existing = price_index.get((price_key(channel_id) if channel_id else f"<channel>::{MODEL_KEY}", CAPABILITY, tier))
        state = "" if tier_enabled(tier) else "（停用）"
        if existing is None:
            plan.append(f"新增价目 {MODEL_KEY} [{label}]：{fen} 分/秒{state}")
        elif reason := price_drift_reason(existing, fen, tier_enabled(tier)):
            plan.append(f"更新价目 {MODEL_KEY} [{label}]：{reason}")

    if not plan:
        print("渠道、模型与价目已经是目标状态，无需变更。")
        return 0

    for line in plan:
        print(" ·", line)

    if not args.apply:
        print(f"\n预览结束：{len(plan)} 项待写入。加 --apply 才会真正写库。")
        return 0

    if channel is None:
        channel = request(
            "POST",
            args.base_url,
            "/admin/channels",
            cookie,
            {
                "name": CHANNEL_NAME,
                "baseUrl": CHANNEL_BASE_URL,
                "apiKey": api_key,
                "models": [],
                "concurrencyLimit": CONCURRENCY_LIMIT,
            },
        )
        channel_id = str(channel.get("id") or "")
    elif channel_spec_changed or api_key:
        update_body = {
            "name": CHANNEL_NAME,
            "baseUrl": CHANNEL_BASE_URL,
            "concurrencyLimit": CONCURRENCY_LIMIT,
        }
        if api_key:
            update_body["apiKey"] = api_key
        request("PUT", args.base_url, f"/admin/channels/{urllib.parse.quote(channel_id)}", cookie, update_body)
        channel_id = str(channel.get("id") or channel_id)

    if not channel_id:
        print("渠道 ID 缺失，无法继续。", file=sys.stderr)
        return 1

    if existing_model is None:
        request("POST", args.base_url, f"/admin/channels/{urllib.parse.quote(channel_id)}/models", cookie, payload)
    elif model_drift_reason(existing_model, payload):
        request(
            "PUT",
            args.base_url,
            f"/admin/channels/{urllib.parse.quote(channel_id)}/models/{urllib.parse.quote(str(existing_model.get('id') or MODEL_KEY))}",
            cookie,
            payload,
        )

    for tier, fen, _label in TIERS:
        resolution = "480p" if tier in ("", "480P") else tier.lower()
        body = {
            "modelKey": price_key(channel_id),
            "capability": CAPABILITY,
            "priceTier": tier,
            "unit": UNIT,
            "vendorCode": VENDOR_CODE,
            "upstreamUnitPrice": None,
            "sellUnitPrice": fen,
            "multiplier": None,
            "enabled": tier_enabled(tier),
            "note": note_for(resolution, fen),
        }
        existing = price_index.get((body["modelKey"], CAPABILITY, tier))
        if existing is None:
            request("POST", args.base_url, "/admin/billing/model-prices", cookie, body)
        else:
            request("PUT", args.base_url, "/admin/billing/model-prices/" + urllib.parse.quote(str(existing.get("id"))), cookie, body)

    print(f"\n已写入。渠道 ID：{channel_id}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
