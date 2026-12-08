#!/usr/bin/env bash
# 只执行 CI 唯一实际分类器，不维护第二套路径规则。
set -euo pipefail
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
awk '
  /id: classify$/ { seen=1 }
  seen && /^        run: \|$/ { body=1; next }
  body && /^      - name:/ { exit }
  body { sub(/^          /,""); print }
' .github/workflows/ci.yml > "$work/classify.sh"
test -s "$work/classify.sh"
cd "$work"
git init -q -b main
git config user.name "CI fixture"
git config user.email "ci@example.invalid"
mkdir -p web/src web/tests internal/musicbrainz internal/archive .github/workflows scripts docs cmd/discavium
for p in web/src/index.css web/src/ui.tsx web/tests/business.cjs web/package-lock.json web/vite.config.ts AGENTS.md internal/musicbrainz/client_test.go internal/musicbrainz/service_test.go internal/archive/001.sql internal/archive/store.go internal/musicbrainz/service.go .github/workflows/ci.yml scripts/package-candidate.cjs cmd/discavium/web_ui.go go.sum docs/STATUS.md; do echo original > "$p"; done
git add web internal .github scripts cmd go.sum docs AGENTS.md
git commit -qm initial
base="$(git rev-parse HEAD)"
count=0
check() {
  local label="$1" event="$2" head="$3" full="$4" native="$5" reason="$6" before="${7:-$base}" out
  : > "$work/outputs"
  out="$(EVENT="$event" PR_BASE="$before" PR_HEAD="$head" PR_SOURCE="${PR_SOURCE_OVERRIDE:-feat/example}" TESTED_SHA="$head" PUSH_BEFORE="$before" PUSH_AFTER="$head" GITHUB_OUTPUT="$work/outputs" bash "$work/classify.sh")"
  grep -Fx "full=$full" "$work/outputs"
  grep -Fx "full_native=$native" "$work/outputs"
  grep -Fx "CI_SCOPE full=$full full_native=$native reason=$reason" <<< "$out"
  count=$((count+1))
  echo "CI_SCOPE_CASE_PASS case=$label"
}
change() {
  git checkout -q --detach "$base"
  for p in "$@"; do mkdir -p "$(dirname "$p")"; echo changed >> "$p"; git add "$p"; done
  git commit -qm change
  git rev-parse HEAD
}
head="$(change web/src/index.css)"
check ordinary_pr pull_request "$head" true false web-only
check ordinary_push push "$head" true false web-only
head="$(change internal/musicbrainz/service_test.go)"
check isolated_tests pull_request "$head" true true backend-or-native
head="$(change internal/archive/store.go)"
check database pull_request "$head" true true backend-or-native
head="$(change internal/musicbrainz/service.go)"
check external_service pull_request "$head" true true backend-or-native
head="$(change go.sum)"
check dependency pull_request "$head" true true platform-build-sensitive
head="$(change .github/workflows/ci.yml)"
check workflow pull_request "$head" true true platform-build-sensitive
head="$(change cmd/discavium/web_ui.go)"
check embedded pull_request "$head" true true backend-or-native
head="$(change scripts/package-candidate.cjs)"
check package pull_request "$head" true true platform-build-sensitive
head="$(change web/src/ui.tsx internal/archive/001.sql)"
check mixed pull_request "$head" true true backend-or-native
head="$(change web/src/new.tsx)"
check new_path pull_request "$head" true false web-only
git checkout -q --detach "$base"
git mv web/src/ui.tsx web/src/renamed.tsx
git commit -qm rename
check rename pull_request "$(git rev-parse HEAD)" true false web-only
head="$(change docs/STATUS.md)"
check docs pull_request "$head" false false documentation-only
git checkout -q --detach "$base"
git rm -q docs/STATUS.md
git commit -qm delete-doc
check deleted_doc pull_request "$(git rev-parse HEAD)" false false documentation-only
check manual workflow_dispatch "$head" true true manual-candidate
check missing_sha pull_request "$head" true true missing-pr-sha invalid
# 显式无效 SHA：check 的默认参数回退对空串，改为非空坏 SHA。
check invalid_push push "$head" true true invalid-sha invalid
check empty_diff push "$base" true true stage-or-batch-push
check unknown_event unknown "$head" true true unknown-event
# 已存在但未审阅路径的修改（不是仅新建文件触发）。
git checkout -q --detach "$base"
echo original > unknown.txt
git add unknown.txt
git commit -qm unknown-baseline
unknown_base="$(git rev-parse HEAD)"
echo changed >> unknown.txt
git commit -qam change
check unknown_existing push "$(git rev-parse HEAD)" true true unknown-path "$unknown_base"
head="$(change web/tests/business.cjs)"
check browser_tests pull_request "$head" true false web-only
head="$(change web/src/ui.tsx docs/STATUS.md)"
check web_docs pull_request "$head" true false web-only
head="$(change web/src/ui.tsx web/package-lock.json)"
check web_lock pull_request "$head" true true platform-build-sensitive
head="$(change web/vite.config.ts)"
check config pull_request "$head" true true platform-build-sensitive
head="$(change AGENTS.md)"
check agents pull_request "$head" true true platform-build-sensitive
head="$(change web/src/unknown.sql)"
check unknown_web_type pull_request "$head" true true unknown-path
head="$(change web/public/logo.svg)"
check resource pull_request "$head" true false web-only
head="$(change web/src/ui.tsx)"
PR_SOURCE_OVERRIDE=integration/stage check stage_pr pull_request "$head" true true stage-checkpoint
git checkout -q --detach "$base"
git rm -q web/src/ui.tsx
git commit -qm delete-web
check delete_web pull_request "$(git rev-parse HEAD)" true false web-only
git checkout -q --detach "$base"
chmod +x web/src/ui.tsx
git add web/src/ui.tsx
git commit -qm mode
check changed_mode pull_request "$(git rev-parse HEAD)" true true file-mode
git checkout -q --detach "$base"
ln -s ui.tsx web/src/link.tsx
git add web/src/link.tsx
git commit -qm symlink
check symlink pull_request "$(git rev-parse HEAD)" true true file-mode
git checkout -q --detach "$base"
echo changed >> web/src/ui.tsx
git add web/src/ui.tsx
git commit -qm stage-1
echo more >> web/src/ui.tsx
git commit -qam stage-2
check batch_push push "$(git rev-parse HEAD)" true true stage-or-batch-push
echo "CI_SCOPE_CLASSIFIER_PASS cases=$count"
