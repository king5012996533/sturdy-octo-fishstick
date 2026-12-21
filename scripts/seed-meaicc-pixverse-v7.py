#!/usr/bin/env python3
"""上架 Meaicc 的 PixVerse V7（单模型，720p，按条计价）。

用法（默认预览，不加 --apply 不写任何东西）：

    KINO_ADMIN_COOKIE='<管理员会话 Cookie>' \\
        python3 scripts/seed-meaicc-pixverse-v7.py

    KINO_ADMIN_COOKIE='...' KINO_BASE_URL=https://kinotv.xingtudesign.com/api \\
        python3 scripts/seed-meaicc-pixverse-v7.py --apply

## 按条计价

上游按次结算 ¥4.90/条，与时长无关；售价定为 2000 分/条（¥20.00），单位 REQUEST，
计费时用量恒为 1。另留一条空档价目 2000 分兜底（缺省分辨率按 720p 计价）。

## 能力口径

上游价目：720p，3–60 秒，最多 30 张参考图、5 段参考音频、5 段参考视频。2026-12-21
已实测 60 秒 720p 出片（1280x720、24fps、H.264 + AAC，60.04 秒）。时长开放到
3–60 秒逐秒可选、默认 60 秒；按条计费下不同时长同价。插件当前不映射 generateAudio，
因此沿用 Meaicc 其他模型的设置：音频随成片输出，但不提供前端开关。
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import urllib.error
import urllib.parse
import urllib.request
from decimal import Decimal

CHANNEL_NAME = "Meaicc · 主账号"
CHANNEL_BASE_URL = "https://api.meaicc.com"

CAPABILITY = "VIDEO"
UNIT = "REQUEST"
PROTOCOL = "meaicc-video"
VENDOR_CODE = "meaicc-video"

MODEL_KEY = "pixverse-v7"
UPSTREAM_MODEL = "cc-pixverse-v7"
DISPLAY_NAME = "PixVerse V7"

PROMPT_MAX_CHARS = 8000
MAX_IMAGE_BYTES = 30 * 1024 * 1024
MAX_VIDEO_BYTES = 200 * 1024 * 1024
MAX_AUDIO_BYTES = 15 * 1024 * 1024
RATIOS = ["16:9", "9:16", "1:1"]
DEFAULT_RATIO = "16:9"
DURATION_MIN = 3
DURATION_MAX = 60
DURATION_DEFAULT = 60
MAX_IMAGES = 30
MAX_VIDEOS = 5
MAX_AUDIOS = 5

# 成本与售价：分/条（1 分 = 1 积分；2000 积分 = ¥20.00）。
UPSTREAM_FEN_PER_ITEM = 490
SELL_FEN_PER_ITEM = 2000

PRICE_TIERS: list[dict] = [
    {"tier": "720P", "label": "720p"},
    # 空档兜底：没有带分辨率的历史调用或内部报价按 720p 档结算。
    {"tier": "", "label": "未指定分辨率（按 720p 档）"},
]


def capability_config() -> dict:
    return {
        "version": 1,
        "video": {
            "references": {
                "promptMaxChars": PROMPT_MAX_CHARS,
                "minImages": 0,
                "maxImages": MAX_IMAGES,
                "maxImageBytes": MAX_IMAGE_BYTES,
                "maxVideos": MAX_VIDEOS,
                "maxVideoBytes": MAX_VIDEO_BYTES,
                "maxVideoDurationSeconds": DURATION_MAX,
                "maxAudios": MAX_AUDIOS,
                "maxAudioBytes": MAX_AUDIO_BYTES,
                "maxAudioDurationSeconds": 30,
            },
            "duration": {
                "selection": "range",
                "min": DURATION_MIN,
                "max": DURATION_MAX,
                "step": 1,
                "default": DURATION_DEFAULT,
            },
            "ratios": RATIOS,
            "defaultRatio": DEFAULT_RATIO,
            "resolutions": ["720p"],
            "defaultResolution": "720p",
            "generateAudio": {"supported": False, "default": False},
            "watermark": {"supported": False, "default": False},
            "operations": ["text_to_video", "image_to_video", "reference_to_video"],
            "defaultOperation": "text_to_video",
        },
    }


def model_payload() -> dict:
    return {
        "modelKey": MODEL_KEY,
        "providerModelKey": UPSTREAM_MODEL,
        "displayName": DISPLAY_NAME,
        "capability": CAPABILITY.lower(),
        "protocol": PROTOCOL,
        "enabled": True,
        "capabilityConfig": capability_config(),
    }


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


def margin_percent(sell_fen: int) -> str:
    margin = 1 - Decimal(UPSTREAM_FEN_PER_ITEM) / Decimal(sell_fen)
    return f"{margin * 100:.0f}%"


def note_for(label: str) -> str:
    return (
        f"上游 Meaicc {UPSTREAM_MODEL} 按条结算 ¥{UPSTREAM_FEN_PER_ITEM / 100:.2f}/条（与分辨率、时长无关）；"
        f"{label}一条 {SELL_FEN_PER_ITEM} 分（¥{SELL_FEN_PER_ITEM / 100:.2f}），毛利 {margin_percent(SELL_FEN_PER_ITEM)}"
    )


def print_economics() -> None:
    print(f"渠道「{CHANNEL_NAME}」{CHANNEL_BASE_URL}（协议 {PROTOCOL}）")
    print(
        f"  模型 {DISPLAY_NAME}（{MODEL_KEY} → 上游 {UPSTREAM_MODEL}）· "
        f"{DURATION_MIN}–{DURATION_MAX} 秒逐秒可选（默认 {DURATION_DEFAULT} 秒）· 720p · 画幅 {', '.join(RATIOS)}"
    )
    print(f"  参考素材：最多 {MAX_IMAGES} 图 / {MAX_VIDEOS} 视频 / {MAX_AUDIOS} 音频")
    print(
        f"  按条计价：{SELL_FEN_PER_ITEM} 分/条（¥{SELL_FEN_PER_ITEM / 100:.2f}/条）· "
        f"上游 {UPSTREAM_FEN_PER_ITEM} 分/条（¥{UPSTREAM_FEN_PER_ITEM / 100:.2f}/条）· 毛利 {margin_percent(SELL_FEN_PER_ITEM)}"
    )


def model_drift_reason(existing: dict, payload: dict) -> str:
    reasons = []
    for field, label in (
        ("providerModelKey", "上游标识"),
        ("displayName", "显示名"),
        ("capability", "能力"),
        ("protocol", "协议"),
    ):
        if str(existing.get(field) or "") != str(payload[field]):
            reasons.append(f"{label} {existing.get(field)!r} → {payload[field]!r}")
    if bool(existing.get("enabled")) != bool(payload["enabled"]):
        reasons.append("启用状态变化")
    if existing.get("capabilityConfig") != payload["capabilityConfig"]:
        reasons.append("能力配置有变化")
    return "，".join(reasons)


def price_drift_reason(existing: dict) -> str:
    changes = []
    if existing.get("unit") != UNIT:
        changes.append(f"单位 {existing.get('unit')} → {UNIT}")
    if existing.get("sellUnitPrice") != SELL_FEN_PER_ITEM:
        changes.append(f"售价 {existing.get('sellUnitPrice')} → {SELL_FEN_PER_ITEM} 分/条")
    if existing.get("enabled") is not True:
        changes.append("停用 → 启用")
    return "，".join(changes)


def find_channel(base_url: str, cookie: str) -> dict | None:
    page = request("GET", base_url, "/admin/channels?pageSize=200", cookie)
    for channel in page.get("channels") or []:
        if str(channel.get("name") or "").strip() == CHANNEL_NAME:
            return channel
    return None


def main() -> int:
    parser = argparse.ArgumentParser(description="上架 Meaicc PixVerse V7（按条计价，默认只预览）")
    parser.add_argument("--apply", action="store_true", help="真正写入；不加则只打印将要做的变更")
    parser.add_argument("--base-url", default=os.environ.get("KINO_BASE_URL", "http://127.0.0.1:8080/api"))
    parser.add_argument("--cookie", default=os.environ.get("KINO_ADMIN_COOKIE", ""))
    args = parser.parse_args()

    cookie = args.cookie.strip()
    if not cookie:
        print("缺少管理员会话：请设置 KINO_ADMIN_COOKIE（浏览器里任意 /api/admin/* 请求的 Cookie 头）", file=sys.stderr)
        return 2

    print_economics()
    print()

    channel = find_channel(args.base_url, cookie)
    if channel is None:
        print(f"找不到渠道「{CHANNEL_NAME}」，请先创建 Meaicc 渠道。", file=sys.stderr)
        return 2
    channel_id = str(channel.get("id") or "")
    if not channel_id:
        print("渠道 ID 缺失，无法继续。", file=sys.stderr)
        return 1

    rows = request("GET", args.base_url, f"/admin/channels/{urllib.parse.quote(channel_id)}/models", cookie).get("models") or []
    existing_model = next((row for row in rows if str(row.get("modelKey") or "") == MODEL_KEY), None)
    prices = request("GET", args.base_url, "/admin/billing/model-prices", cookie).get("prices") or []
    price_index = {
        (row.get("modelKey"), row.get("capability"), row.get("priceTier") or ""): row
        for row in prices
    }

    payload = model_payload()
    plan: list[str] = []
    if existing_model is None:
        plan.append(f"上架渠道模型 {DISPLAY_NAME}（{MODEL_KEY} → {UPSTREAM_MODEL}）")
    elif reason := model_drift_reason(existing_model, payload):
        plan.append(f"更新渠道模型 {DISPLAY_NAME}（{reason}）")

    for item in PRICE_TIERS:
        existing = price_index.get((price_key(channel_id), CAPABILITY, item["tier"]))
        if existing is None:
            plan.append(f"新增价目 {MODEL_KEY} [{item['label']}]：{SELL_FEN_PER_ITEM} 分/条（{UNIT}）")
        elif reason := price_drift_reason(existing):
            plan.append(f"更新价目 {MODEL_KEY} [{item['label']}]：{reason}")

    if not plan:
        print("渠道模型与价目已经是目标状态，无需变更。")
        return 0

    for line in plan:
        print(" ·", line)

    if not args.apply:
        print(f"\n预览结束：{len(plan)} 项待写入。加 --apply 才会真正写库。")
        return 0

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

    for item in PRICE_TIERS:
        body = {
            "modelKey": price_key(channel_id),
            "capability": CAPABILITY,
            "priceTier": item["tier"],
            "unit": UNIT,
            "vendorCode": VENDOR_CODE,
            "upstreamUnitPrice": None,
            "sellUnitPrice": SELL_FEN_PER_ITEM,
            "multiplier": None,
            "enabled": True,
            "note": note_for(item["label"]),
        }
        existing = price_index.get((body["modelKey"], CAPABILITY, item["tier"]))
        if existing is None:
            request("POST", args.base_url, "/admin/billing/model-prices", cookie, body)
        else:
            request("PUT", args.base_url, "/admin/billing/model-prices/" + urllib.parse.quote(str(existing.get("id"))), cookie, body)

    print(f"\n已写入。渠道 ID：{channel_id}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
