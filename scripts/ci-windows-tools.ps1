$ErrorActionPreference = 'Stop'
# 保留原生安装与退出码检查；不复用驱动安装状态或绕过实际挂载。
choco install winfsp --version=2.2.26323 -y --no-progress
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
choco install flac -y --no-progress
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
"$env:ChocolateyInstall\bin" | Out-File -FilePath $env:GITHUB_PATH -Encoding utf8 -Append
