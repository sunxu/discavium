#!/usr/bin/env bash
set -euo pipefail

# 优先复用 Runner 自带软件包索引；仅在安装失败时刷新一次。
package="${1:-}"
case "$package" in
  flac|fuse3|ffmpeg) ;;
  *) echo "不支持的 Linux 验收工具：$package" >&2; exit 2 ;;
esac

ready() {
  case "$package" in
    flac) command -v flac >/dev/null 2>&1 ;;
    ffmpeg) command -v ffmpeg >/dev/null 2>&1 ;;
    fuse3) [ "$(dpkg-query -W -f='${Status}' fuse3 2>/dev/null)" = 'install ok installed' ] && command -v fusermount3 >/dev/null 2>&1 ;;
  esac
}

start=$SECONDS
mode=preinstalled
if ! ready; then
  mode=direct
  if ! sudo apt-get install -y "$package"; then
    mode=refreshed
    echo "直接安装 $package 失败，刷新索引后重试一次。"
    sudo apt-get update
    sudo apt-get install -y "$package"
  fi
fi
# 不以安装命令返回成功替代工具实际可用性检查。
ready
case "$package" in
  flac) command -v flac; flac --version ;;
  ffmpeg) command -v ffmpeg; ffmpeg -version ;;
  fuse3) command -v fusermount3; fusermount3 --version ;;
esac
echo "CI_LINUX_TOOL_PASS package=$package mode=$mode elapsed_seconds=$((SECONDS-start))"
