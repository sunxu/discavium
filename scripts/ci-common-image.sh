#!/usr/bin/env bash
# 公共镜像预检：实际受测树、版本、可写路径及隔离缓存。
set -euxo pipefail
# GitHub-hosted Runner 自动挂载 Docker socket；项目不添加、不使用该挂载。
# 使用无附加组的 Runner UID，并拒绝 root 或可写 Docker socket。
id
test "$(id -u)" = 1001
test ! -w /var/run/docker.sock
if test -e /var/run/docker.sock; then stat -c "CI_DOCKER_SOCKET uid=%u gid=%g mode=%a" /var/run/docker.sock; fi
stat -c "CI_WORKSPACE_OWNER uid=%u gid=%g mode=%a" "$GITHUB_WORKSPACE" "$RUNNER_TEMP" "$HOME"
# checkout 在临时 HOME 写入安全目录；后续容器步骤使用实际 HOME。
workspace="$(realpath "$GITHUB_WORKSPACE")"
test "$(pwd -P)" = "$workspace"
git config --global --add safe.directory "$workspace"
test "$(git rev-parse HEAD)" = "$CI_TESTED_SHA"
test "$GITHUB_SHA" = "$CI_TESTED_SHA"
test "$(git rev-parse HEAD^{tree})" = "$CI_TESTED_TREE"
test -z "$(git status --porcelain --untracked-files=all)"
test "$(go env GOOS)/$(go env GOARCH)/$(go env CGO_ENABLED)/$(go env GOVERSION)/$(go env GOTOOLCHAIN)" = linux/amd64/0/go1.26.11/local
test "$(node --version)" = v22.23.5
test "$(flac --version)" = 'flac 1.4.3'
test "$(node -p "require('playwright/package.json').version")" = 1.58.2
node -e 'const fs=require("node:fs"),b=require("/opt/discavium-browser/node_modules/playwright-core/browsers.json"); for(const name of ["chromium","chromium-headless-shell"]){if(b.browsers.find(x=>x.name===name)?.revision!=="1208"||!fs.existsSync(process.env.PLAYWRIGHT_BROWSERS_PATH+"/"+name.replaceAll("-","_")+"-1208")) process.exit(1)}'
test -d "$PLAYWRIGHT_BROWSERS_PATH/ffmpeg-1011"
[[ "$1" =~ ^sha256:[0-9a-f]{64}$ ]]
git --version
zstd --version
python3 --version
test -w "$GITHUB_WORKSPACE"
test -w "$RUNNER_TEMP"
test -w "$HOME"
sha256sum go.mod go.sum web/package-lock.json
echo "CI_COMMON_IMAGE_PLAN job=$GITHUB_JOB checkout=$CI_TESTED_SHA tree=$CI_TESTED_TREE run=$GITHUB_RUN_ID attempt=$GITHUB_RUN_ATTEMPT image=$1"
for dir in go-mod go-build npm-cache; do mkdir -p "$RUNNER_TEMP/discavium-$dir"; done
echo "GOMODCACHE=$RUNNER_TEMP/discavium-go-mod" >> "$GITHUB_ENV"
echo "GOCACHE=$RUNNER_TEMP/discavium-go-build" >> "$GITHUB_ENV"
echo "npm_config_cache=$RUNNER_TEMP/discavium-npm-cache" >> "$GITHUB_ENV"
echo "gomod=$RUNNER_TEMP/discavium-go-mod" >> "$GITHUB_OUTPUT"
echo "gocache=$RUNNER_TEMP/discavium-go-build" >> "$GITHUB_OUTPUT"
echo "npm=$RUNNER_TEMP/discavium-npm-cache" >> "$GITHUB_OUTPUT"
