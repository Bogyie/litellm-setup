@echo off
setlocal
for /f "usebackq delims=" %%v in ("%~dp0VERSION") do set "VERSION=%%v"
set "CPU=%PROCESSOR_ARCHITECTURE%"
if defined PROCESSOR_ARCHITEW6432 set "CPU=%PROCESSOR_ARCHITEW6432%"
if /i "%CPU%"=="AMD64" (set "ARCH=amd64") else if /i "%CPU%"=="ARM64" (set "ARCH=arm64") else (echo Unsupported CPU & exit /b 1)
set "ASSET=litellm-setup-windows-%ARCH%.exe"
set "CACHE=%LOCALAPPDATA%\litellm-setup\%VERSION%"
set "CHECKSUMS=%~dp0SHA256SUMS"
powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; $n=$env:ASSET; $hash=(Get-Content -LiteralPath $env:CHECKSUMS | Where-Object { $_.EndsWith('  '+$n) }) -split ' ' | Select-Object -First 1; if ($hash -notmatch '^[0-9a-f]{64}$') {throw 'Missing checksum'}; $null=New-Item -ItemType Directory -Force -Path $env:CACHE; $out=Join-Path $env:CACHE $n; if ((Test-Path -LiteralPath $out) -and ((Get-FileHash -LiteralPath $out).Hash -eq $hash)) {exit 0}; $tmp=$out+'.'+[guid]::NewGuid()+'.tmp'; try {Invoke-WebRequest -UseBasicParsing ('https://github.com/Bogyie/litellm-setup/releases/download/'+$env:VERSION'/'+$n+'?download=1') -OutFile $tmp; if ((Get-FileHash -LiteralPath $tmp).Hash -ne $hash) {throw 'SHA-256 mismatch'}; Move-Item -Force -LiteralPath $tmp -Destination $out} finally {if(Test-Path -LiteralPath $tmp){Remove-Item -LiteralPath $tmp}}"
if errorlevel 1 exit /b 1
"%CACHE%\%ASSET%" %*
exit /b %errorlevel%
