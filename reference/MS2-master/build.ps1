# MS2 Unified Build Script
# usage: ./build.ps1

$BinDir = "bin"

# Create bin directory if it doesn't exist
if (!(Test-Path -Path $BinDir)) {
    New-Item -ItemType Directory -Path $BinDir | Out-Null
    Write-Host "Created $BinDir directory." -ForegroundColor Gray
}

# Array of services to build
$Services = @(
    @{ Name = "f1";  Path = "./cmd/f1/main.go" }
)

$BuildErrors = 0

Write-Host "Starting MS2 Build..." -ForegroundColor Cyan

foreach ($svc in $Services) {
    $Output = "$BinDir\$($svc.Name).exe"
    Write-Host "Building $($svc.Name)..." -NoNewline
    
    go build -o $Output $svc.Path
    
    if ($LASTEXITCODE -eq 0) {
        Write-Host " [OK]" -ForegroundColor Green
    } else {
        Write-Host " [FAILED]" -ForegroundColor Red
        $BuildErrors++
    }
}

if ($BuildErrors -eq 0) {
    Write-Host "`nAll builds successful! Binaries are in '$BinDir/'" -ForegroundColor Green
} else {
    Write-Host "`nBuild failed with $BuildErrors errors." -ForegroundColor Red
    exit 1
}
