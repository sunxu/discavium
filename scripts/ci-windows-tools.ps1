$ErrorActionPreference = 'Stop'
# 保留原生安装与退出码检查；不复用驱动安装状态或绕过实际挂载。
$start = [Diagnostics.Stopwatch]::StartNew()
choco install winfsp --version=2.2.26323 -y --no-progress
$code = $LASTEXITCODE
Write-Output "CI_PHASE phase=winfsp_install elapsed_ms=$($start.ElapsedMilliseconds) exit=$code"
if ($code -ne 0) { exit $code }
$start.Restart()
choco install flac -y --no-progress
$code = $LASTEXITCODE
Write-Output "CI_PHASE phase=flac_install elapsed_ms=$($start.ElapsedMilliseconds) exit=$code"
if ($code -ne 0) { exit $code }
"$env:ChocolateyInstall\bin" | Out-File -FilePath $env:GITHUB_PATH -Encoding utf8 -Append
