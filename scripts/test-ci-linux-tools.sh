#!/usr/bin/env bash
set -euo pipefail

# 使用隔离 PATH 验证分支行为，不调用真实 APT 或访问网络。
script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/ci-linux-tools.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
bin="$tmp/bin"
mkdir "$bin"
cat > "$bin/sudo" <<'MOCK'
#!/bin/bash
set -eu
printf '%s\n' "$*" >> "$MOCK_LOG"
if [[ "$*" = 'apt-get update' ]]; then
  [[ "$MOCK_MODE" != update-failure ]] || exit 1
  : > "$MOCK_UPDATED"
  exit 0
fi
[[ "$*" = "apt-get install -y $MOCK_PACKAGE" ]] || exit 2
case "$MOCK_MODE" in
  fallback|update-failure) [[ -e "$MOCK_UPDATED" ]] || exit 1 ;;
  install-failure) exit 1 ;;
  missing-tool) exit 0 ;;
esac
: > "$MOCK_INSTALLED"
printf '#!/bin/bash\necho mock-tool-version\n' > "$MOCK_BIN/$MOCK_COMMAND"
/bin/chmod +x "$MOCK_BIN/$MOCK_COMMAND"
MOCK
cat > "$bin/dpkg-query" <<'MOCK'
#!/bin/bash
[[ -e "$MOCK_INSTALLED" ]] || exit 1
printf 'install ok installed'
MOCK
chmod +x "$bin/sudo" "$bin/dpkg-query"

check_case() {
  local package="$1" mode="$2" expected="$3" expected_calls="$4" command_name=flac rc=0 output
  [[ "$package" != fuse3 ]] || command_name=fusermount3
  rm -f "$bin/flac" "$bin/fusermount3" "$tmp/installed" "$tmp/updated"
  : > "$tmp/log"
  if [[ "$mode" = preinstalled ]]; then
    : > "$tmp/installed"
    printf '#!/bin/bash\necho mock-tool-version\n' > "$bin/$command_name"
    chmod +x "$bin/$command_name"
  fi
  output=$(PATH="$bin" MOCK_BIN="$bin" MOCK_LOG="$tmp/log" MOCK_PACKAGE="$package" MOCK_COMMAND="$command_name" MOCK_MODE="$mode" MOCK_INSTALLED="$tmp/installed" MOCK_UPDATED="$tmp/updated" "$BASH" "$script" "$package" 2>&1) || rc=$?
  if [[ "$(cat "$tmp/log")" != "$expected_calls" ]]; then
    printf 'APT 调用顺序不符：%s %s\n%s\n' "$package" "$mode" "$(cat "$tmp/log")" >&2
    exit 1
  fi
  if [[ "$expected" = fail ]]; then
    [[ "$rc" -ne 0 && "$output" != *CI_LINUX_TOOL_PASS* ]]
  else
    [[ "$rc" -eq 0 && "$output" = *"CI_LINUX_TOOL_PASS package=$package mode=$expected "* ]]
  fi
  echo "CI_LINUX_TOOL_TEST_PASS package=$package scenario=$mode"
}

for package in flac fuse3; do
  install="apt-get install -y $package"
  check_case "$package" preinstalled preinstalled ''
  check_case "$package" direct direct "$install"
  check_case "$package" fallback refreshed "$install"$'\napt-get update\n'"$install"
  check_case "$package" update-failure fail "$install"$'\napt-get update'
  check_case "$package" install-failure fail "$install"$'\napt-get update\n'"$install"
  check_case "$package" missing-tool fail "$install"
done
