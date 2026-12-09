#!/usr/bin/env bash
# 把本仓库发布为 GitHub public 仓库。
#
# 用法：
#   GH_TOKEN=ghp_xxx bash scripts/publish.sh
#   GH_TOKEN=ghp_xxx REPO_NAME=my-newapi-tool bash scripts/publish.sh
#
# GH_TOKEN 需要 repo 权限（classic）或 Contents+Administration 读写（fine-grained）。
set -euo pipefail

REPO_NAME="${REPO_NAME:-newapi-tool-enhanced}"
VISIBILITY="${VISIBILITY:-public}"
DESCRIPTION="${DESCRIPTION:-NewAPI-Tool 二开版：适配 new-api v1.0.0-rc.52，新增订阅/缓存/追踪与风控闭环}"
BRANCH="${BRANCH:-main}"

: "${GH_TOKEN:?请设置 GH_TOKEN，例如 GH_TOKEN=ghp_xxx bash scripts/publish.sh}"

api() {
  curl -sS -H "Authorization: Bearer ${GH_TOKEN}" \
       -H "Accept: application/vnd.github+json" \
       -H "X-GitHub-Api-Version: 2022-11-28" "$@"
}

OWNER=$(api https://api.github.com/user | python3 -c 'import sys,json;d=json.load(sys.stdin);print(d.get("login",""))')
if [ -z "${OWNER}" ]; then
  echo "无法读取 GitHub 用户，请检查 GH_TOKEN 是否有效" >&2
  exit 1
fi
echo "账号: ${OWNER}"

PRIVATE=false
[ "${VISIBILITY}" = "private" ] && PRIVATE=true

CREATE_BODY=$(python3 - "$REPO_NAME" "$DESCRIPTION" "$PRIVATE" <<'PY'
import json, sys
name, desc, private = sys.argv[1], sys.argv[2], sys.argv[3] == "true"
print(json.dumps({"name": name, "description": desc, "private": private,
                  "has_issues": True, "has_wiki": False, "auto_init": False}))
PY
)

HTTP=$(curl -sS -o /tmp/gh_create_repo.json -w '%{http_code}' \
  -X POST -H "Authorization: Bearer ${GH_TOKEN}" \
  -H "Accept: application/vnd.github+json" \
  -H "X-GitHub-Api-Version: 2022-11-28" \
  https://api.github.com/user/repos -d "${CREATE_BODY}")

case "${HTTP}" in
  201) echo "已创建仓库 ${OWNER}/${REPO_NAME}（${VISIBILITY}）" ;;
  422) echo "仓库 ${OWNER}/${REPO_NAME} 已存在，直接推送" ;;
  *)   echo "创建仓库失败 HTTP ${HTTP}:"; cat /tmp/gh_create_repo.json; exit 1 ;;
esac

cd "$(dirname "$0")/.."

# 把 README 里的占位账号替换成实际账号（仅首次）
if grep -q "YOUR_GH_USER" README.md 2>/dev/null; then
  python3 - "$OWNER" <<'PY'
import sys
owner = sys.argv[1]
p = "README.md"
s = open(p, encoding="utf-8").read()
if "YOUR_GH_USER" in s:
    open(p, "w", encoding="utf-8").write(s.replace("YOUR_GH_USER", owner))
    print("README 占位符已替换为 " + owner)
PY
  git add README.md
  git -c user.name="${GIT_AUTHOR_NAME:-newapi-tool-enhanced}" \
      -c user.email="${GIT_AUTHOR_EMAIL:-noreply@users.noreply.github.com}" \
      commit -m "docs: 替换 README 中的仓库占位账号" || true
fi

# 用一次性 URL 推送，避免 token 写进 .git/config
PUSH_URL="https://x-access-token:${GH_TOKEN}@github.com/${OWNER}/${REPO_NAME}.git"
echo "推送 ${BRANCH} ..."
git push "${PUSH_URL}" "HEAD:${BRANCH}"
git push "${PUSH_URL}" --tags 2>/dev/null || true

echo
echo "完成: https://github.com/${OWNER}/${REPO_NAME}"
