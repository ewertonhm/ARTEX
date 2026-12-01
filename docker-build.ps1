# Build local da imagem ARTEX endurecida (sem autumn27/artex).
# Pipeline: frontend → server/webui/dist → binário Linux → Node tarball (sha256) → docker build
#
# Uso:
#   .\docker-build.ps1
#   .\docker-build.ps1 -Tag v0.3.3
#   .\docker-build.ps1 -SkipNpmCi

param(
  [string]$Tag = $(if ($env:ARTEX_TAG) { $env:ARTEX_TAG } else { "latest" }),
  [string]$Arch = "amd64",
  [switch]$SkipNpmCi
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

$NodeVersion = "22.22.0"
# https://nodejs.org/dist/v22.22.0/SHASUMS256.txt
$NodeHashes = @{
  "amd64" = @{ Arch = "x64";   Sha256 = "9aa8e9d2298ab68c600bd6fb86a6c13bce11a4eca1ba9b39d79fa021755d7c37" }
  "arm64" = @{ Arch = "arm64"; Sha256 = "1bf1eb9ee63ffc4e5d324c0b9b62cf4a289f44332dfef9607cea1a0d9596ba6f" }
}

function Info($msg) { Write-Host "[*] $msg" -ForegroundColor Cyan }
function Ok($msg) { Write-Host "[+] $msg" -ForegroundColor Green }
function Die($msg) { Write-Host "[x] $msg" -ForegroundColor Red; exit 1 }

foreach ($cmd in @("node", "npm", "go", "docker")) {
  if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
    Die "Comando nao encontrado: $cmd"
  }
}

if (-not $NodeHashes.ContainsKey($Arch)) {
  Die "Arch nao suportada: $Arch (use amd64 ou arm64)"
}
$nodeMeta = $NodeHashes[$Arch]
$nodeDistName = "node-v$NodeVersion-linux-$($nodeMeta.Arch).tar.xz"
$nodeVendorDir = "docker\deps\node"
$nodeTar = Join-Path $nodeVendorDir $nodeDistName
$nodeUrl = "https://nodejs.org/dist/v$NodeVersion/$nodeDistName"

Info "Go: $(go version)"
Info "Node: $(node -v) / npm $(npm -v)"

Info "Construindo frontend estatico (web/)..."
Push-Location web
try {
  if (-not $SkipNpmCi) {
    npm ci
  }
  # No Windows, "NEXT_EXPORT=1 next build" do package.json nao funciona (sintaxe Unix).
  $env:NEXT_EXPORT = "1"
  npx next build
  if ($LASTEXITCODE -ne 0) { Die "next build (static) falhou" }
} finally {
  Pop-Location
}

if (-not (Test-Path "web\out")) {
  Die "web/out nao foi gerado — falhou o build:static"
}

Info "Copiando web/out → server/webui/dist (necessario para -tags embedui)..."
if (Test-Path "server\webui\dist") {
  Remove-Item -Recurse -Force "server\webui\dist"
}
New-Item -ItemType Directory -Force -Path "server\webui" | Out-Null
Copy-Item -Recurse "web\out" "server\webui\dist"

$outDir = "dist\$Arch"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null
$outBin = Join-Path $outDir "artex"

Info "Compilando binario Linux/$Arch com UI embutida → $outBin"
$env:CGO_ENABLED = "0"
$env:GOOS = "linux"
$env:GOARCH = $Arch
go build -tags embedui -trimpath -ldflags "-s -w -buildid=" -o $outBin ./cmd/artex
if ($LASTEXITCODE -ne 0) { Die "go build falhou" }
Ok "Binario: $outBin"

New-Item -ItemType Directory -Force -Path $nodeVendorDir | Out-Null
$needDownload = $true
if (Test-Path $nodeTar) {
  $hash = (Get-FileHash -Algorithm SHA256 -Path $nodeTar).Hash.ToLowerInvariant()
  if ($hash -eq $nodeMeta.Sha256) {
    Ok "Node tarball ja verificado: $nodeTar"
    $needDownload = $false
  } else {
    Info "Hash divergente — baixando de novo"
    Remove-Item -Force $nodeTar
  }
}
if ($needDownload) {
  Info "Baixando Node oficial: $nodeUrl"
  Invoke-WebRequest -Uri $nodeUrl -OutFile $nodeTar
  $hash = (Get-FileHash -Algorithm SHA256 -Path $nodeTar).Hash.ToLowerInvariant()
  if ($hash -ne $nodeMeta.Sha256) {
    Die "Checksum Node falhou (obtido=$hash esperado=$($nodeMeta.Sha256))"
  }
  Ok "Checksum Node OK"
}

$image = "artex:$Tag"
Info "docker build --platform linux/$Arch -t $image ."
docker build --platform "linux/$Arch" -t $image .
if ($LASTEXITCODE -ne 0) { Die "docker build falhou" }

Ok "Imagem pronta: $image"
Info "Subir: docker compose up -d"
Info "Ou:    docker compose up -d --force-recreate artex"
