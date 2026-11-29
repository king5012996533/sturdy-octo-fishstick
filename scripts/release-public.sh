#!/usr/bin/env bash
# 把私有仓的干净副本单向同步到公开仓。
#
#   ./scripts/release-public.sh ~/Codex/kinotv-public --message "sync 2026-11-29"
#   ./scripts/release-public.sh ~/Codex/kinotv-public --push
#
# 公开仓只接收导出结果：私有仓的历史、内部文档、构建产物、密钥都不会进去。
# 导出先落到临时目录并过一遍审计，审计不通过就直接中止，不会污染公开仓。
set -Eeuo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SOURCE_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
MESSAGE=""
PUSH=0
DRY_RUN=0
DEST=""

usage() {
    cat <<'USAGE'
用法: release-public.sh <公开仓目录> [选项]

  --message MSG   提交信息，默认按时间生成
  --push          提交后推送到公开仓的 origin
  --dry-run       只导出和审计，不同步、不提交
USAGE
}

while [ $# -gt 0 ]; do
    case "$1" in
        --message) MESSAGE="$2"; shift 2 ;;
        --push) PUSH=1; shift ;;
        --dry-run) DRY_RUN=1; shift ;;
        -h|--help) usage; exit 0 ;;
        -*) printf '未知参数：%s\n' "$1" >&2; usage >&2; exit 2 ;;
        *) DEST="$1"; shift ;;
    esac
done

[ -n "$DEST" ] || { usage >&2; exit 2; }
[ -d "$DEST/.git" ] || { printf '目标不是 git 仓库：%s\n' "$DEST" >&2; exit 2; }
DEST_REAL="$(cd "$DEST" && pwd -P)"
case "$DEST_REAL/" in
    "$SOURCE_DIR"/*) printf '公开仓不能放在私有仓里面：%s\n' "$DEST_REAL" >&2; exit 2 ;;
esac
if [ "$DEST_REAL" = "$SOURCE_DIR" ]; then
    printf '目标不能是私有仓本身：%s\n' "$DEST_REAL" >&2
    exit 2
fi

STAGE="$(mktemp -d "${TMPDIR:-/tmp}/beeftv-public-stage.XXXXXX")"
trap 'rm -rf "$STAGE"' EXIT

printf '[1/4] 导出到临时目录\n'
"$SCRIPT_DIR/public-release-export.sh" "$SOURCE_DIR" "$STAGE/export"

printf '[2/4] 审计导出结果\n'
"$SCRIPT_DIR/public-release-audit.sh" "$STAGE/export"

if [ "$DRY_RUN" = 1 ]; then
    printf 'dry-run：导出与审计通过，未同步到 %s\n' "$DEST_REAL"
    exit 0
fi

printf '[3/4] 同步到公开仓（保留 .git）\n'
rsync -a --delete --exclude='.git/' "$STAGE/export/" "$DEST_REAL/"

cd "$DEST_REAL"
git add -A
if git diff --cached --quiet; then
    printf '公开仓没有变化，跳过提交\n'
    exit 0
fi

[ -n "$MESSAGE" ] || MESSAGE="chore(public): sync $(date +%Y-%m-%d\ %H:%M)"
git commit -m "$MESSAGE"

if [ "$PUSH" = 1 ]; then
    printf '[4/4] 推送到 origin\n'
    git push origin HEAD
else
    printf '[4/4] 已提交，未推送（加 --push 自动推送）\n'
fi
