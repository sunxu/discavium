param([ValidateSet('All','Flac','WinFsp')][string]$Tool = 'All')
$ErrorActionPreference = 'Stop'
# 缓存上游原始发布包，而非已安装驱动或未经校验的解压文件。
$dir = Join-Path $env:RUNNER_TEMP 'discavium-native-tools'
New-Item -ItemType Directory -Force -Path $dir | Out-Null
function Get-VerifiedPackage([string]$Name, [string]$Url, [string]$Hash) {
    $file = Join-Path $dir $Name
    $watch = [Diagnostics.Stopwatch]::StartNew()
    $hit = Test-Path -LiteralPath $file -PathType Leaf
    if (!$hit) {
        Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $file -TimeoutSec 90
    }
    if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $Hash) {
        Remove-Item -LiteralPath $file -Force
        throw "Invalid upstream SHA256: $Name"
    }
    Write-Host "CI_PACKAGE name=$Name cache_hit=$hit elapsed_ms=$($watch.ElapsedMilliseconds) verified=true"
    return $file
}
# SHA256 与原官方发布及 Chocolatey 固定版本包一致。
# https://github.com/winfsp/winfsp/releases/tag/v2.2
# https://github.com/xiph/flac/releases/tag/1.3.4
if ($Tool -ne 'Flac') {
    $msi = Get-VerifiedPackage 'winfsp-2.2.26323.msi' 'https://github.com/winfsp/winfsp/releases/download/v2.2/winfsp-2.2.26323.msi' '36CE01F9EEDBBE6842B7FB4BEDC79D7D4F71983E8ACEB6877B46A07B331C7E19'
    $start = [Diagnostics.Stopwatch]::StartNew()
    # 复用原 Chocolatey MSI 参数，安装后仍执行完整原生实挂。
    $msiLog = Join-Path $env:RUNNER_TEMP 'discavium-winfsp-msi.log'
    $p = Start-Process msiexec.exe -ArgumentList "/i `"$msi`" /qn /norestart INSTALLLEVEL=1000 /L*v `"$msiLog`"" -Wait -PassThru
    Write-Output "CI_PHASE phase=winfsp_install elapsed_ms=$($start.ElapsedMilliseconds) exit=$($p.ExitCode)"
    if ($p.ExitCode -ne 0) {
        if (Test-Path $msiLog) { Get-Content $msiLog -Tail 60 }
        throw "WinFsp MSI failed or requires reboot: $($p.ExitCode)"
    }
}
if ($Tool -ne 'WinFsp') {
    $zip = Get-VerifiedPackage 'flac-1.3.4-win.zip' 'https://downloads.xiph.org/releases/flac/flac-1.3.4-win.zip' '0476F66A58A2B8B411585BD61D0AE0C2A39708C325AB1C0CE92D46044676FFE1'
    $start = [Diagnostics.Stopwatch]::StartNew()
    $extract = Join-Path $env:RUNNER_TEMP 'discavium-flac'
    if (Test-Path $extract) { Remove-Item -LiteralPath $extract -Recurse -Force }
    Expand-Archive -LiteralPath $zip -DestinationPath $extract
    # 原发布包包含 win32/win64；优先唯一 x64 目录，禁止猜选多个版本。
    $candidates = @(Get-ChildItem -LiteralPath $extract -Filter flac.exe -File -Recurse)
    $native = @($candidates | Where-Object { $_.FullName -match '[\\/](win64|x64|amd64)[\\/]' })
    if ($native.Count -eq 1) { $flac = $native[0] }
    elseif ($candidates.Count -eq 1) { $flac = $candidates[0] }
    else { throw "Ambiguous FLAC binary layout: $($candidates.Count)" }
    if (!(Test-Path (Join-Path $flac.DirectoryName 'metaflac.exe'))) { throw 'metaflac.exe missing' }
    & $flac.FullName --version
    if ($LASTEXITCODE -ne 0) { throw "FLAC validation failed: $LASTEXITCODE" }
    $flac.DirectoryName | Out-File -FilePath $env:GITHUB_PATH -Encoding utf8 -Append
    Write-Output "CI_PHASE phase=flac_install elapsed_ms=$($start.ElapsedMilliseconds) exit=0"
}
