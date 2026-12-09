# Install weave from its GitHub release, checksum-verified.
#
#   irm https://raw.githubusercontent.com/michalbasisty/weave/main/install.ps1 | iex
#
# $env:WEAVE_VERSION = "0.11.0"  installs that release instead of the latest.
# $env:WEAVE_INSTALL_DIR = "…"   installs there instead of %LOCALAPPDATA%\weave\bin.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$repo = 'michalbasisty/weave'
$gh = if ($env:WEAVE_GITHUB_URL) { $env:WEAVE_GITHUB_URL } else { 'https://github.com' }
$base = "$gh/$repo/releases"
$dir = if ($env:WEAVE_INSTALL_DIR) { $env:WEAVE_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'weave\bin' }

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
  'AMD64' { 'amd64' }
  'ARM64' { 'arm64' }
  default { throw "weave install: no release binary for $($env:PROCESSOR_ARCHITECTURE); install Go 1.25+ and run: go install github.com/$repo/cmd/weave@latest" }
}
$url = if ($env:WEAVE_VERSION) { "$base/download/v$($env:WEAVE_VERSION.TrimStart('v'))" } else { "$base/latest/download" }
$name = "weave-windows-$arch.exe"

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("weave-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  Write-Host "downloading $name from $url"
  Invoke-WebRequest -UseBasicParsing -Uri "$url/$name" -OutFile (Join-Path $tmp 'weave.exe')
  Invoke-WebRequest -UseBasicParsing -Uri "$url/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')

  $want = $null
  foreach ($line in Get-Content (Join-Path $tmp 'checksums.txt')) {
    $parts = $line -split '\s+', 2
    if ($parts.Count -eq 2 -and $parts[1].TrimStart('*') -eq $name) { $want = $parts[0].ToLower() }
  }
  if (-not $want) { throw "weave install: checksums.txt has no entry for $name" }
  $got = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp 'weave.exe')).Hash.ToLower()
  if ($want -ne $got) { throw "weave install: checksum mismatch for $name (want $want, got $got); nothing installed" }

  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $dest = Join-Path $dir 'weave.exe'
  Move-Item -Force (Join-Path $tmp 'weave.exe') $dest
  Write-Host "installed $(& $dest version) to $dest"
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not (($userPath -split ';') -contains $dir)) {
  [Environment]::SetEnvironmentVariable('Path', ($(if ($userPath) { "$userPath;" } else { '' }) + $dir), 'User')
  $env:Path = "$env:Path;$dir"
  Write-Host "added $dir to your user PATH (open a new terminal to pick it up)"
}
Write-Host 'try it:  weave demo --live'
