#!/usr/bin/env bash
set -euxo pipefail
test "$(go env GOOS GOARCH CGO_ENABLED GOVERSION GOTOOLCHAIN | paste -sd/ -)" = linux/amd64/0/go1.26.11/local
test "$(node --version)" = v22.23.5
test "$(flac --version)" = 'flac 1.4.3'
git --version
zstd --version
python3 --version
test "$(node -p "require('playwright/package.json').version")" = 1.58.2
node -e 'const b=require("/opt/discavium-browser/node_modules/playwright-core/browsers.json"); for (const name of ["chromium","chromium-headless-shell"]) {if(b.browsers.find(x=>x.name===name)?.revision!=="1208") process.exit(1)}'
# 使用非 root 用户的实际 Job smoke 将在 clean pull 中执行。
node <<'JS'
const {chromium}=require('playwright');
(async()=>{for(const channel of [undefined,'chromium']){const b=await chromium.launch({channel,headless:true}); try{const p=await b.newPage(); await p.setContent('<title>discavium-ci</title>'); if(await p.title()!=='discavium-ci') throw Error('Chromium smoke failed');}finally{await b.close()}}})().catch(e=>{console.error(e);process.exit(1)});
JS
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
python3 - "$tmp/source.wav" <<'PY'
import sys,wave,struct
with wave.open(sys.argv[1],"wb") as w:
    w.setparams((1,2,44100,0,"NONE","not compressed"))
    w.writeframes(struct.pack("<588h",*range(588)))
PY
flac --silent -o "$tmp/source.flac" "$tmp/source.wav"
flac --silent -d -o "$tmp/decoded.wav" "$tmp/source.flac"
python3 - "$tmp/source.wav" "$tmp/decoded.wav" <<'PY'
import sys,wave
with wave.open(sys.argv[1],"rb") as a,wave.open(sys.argv[2],"rb") as b:
    assert a.getparams() == b.getparams()
    assert a.readframes(588) == b.readframes(588)
PY
echo CI_IMAGE_SMOKE_PASS
