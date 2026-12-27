$ErrorActionPreference = 'Stop'
$root = 'C:\Users\saiku\Downloads\pipelock-main'
$orgExe = Join-Path $root 'orgguard-api.exe'
$agentDir = Join-Path $root 'agent-server'
$agentExe = Join-Path $agentDir 'agent-server.exe'

# Ensure employee token binding is configured for the OrgGuard API process.
# PowerShell $env: variables set here are inherited by child processes started via Start-Process.
# Set ORGGUARD_EMPLOYEE_TOKENS before running this script:
#   [System.Environment]::SetEnvironmentVariable("ORGGUARD_EMPLOYEE_TOKENS", "emp-dev-1:tk-dev1,...", [System.EnvironmentVariableTarget]::Process)
if ([string]::IsNullOrWhiteSpace($env:ORGGUARD_EMPLOYEE_TOKENS)) {
    throw 'ORGGUARD_EMPLOYEE_TOKENS is required. Set it before running this script (employee_id:token,...).'
}
if ([string]::IsNullOrWhiteSpace($env:ORGGUARD_SERVICE_TOKEN)) {
    $env:ORGGUARD_SERVICE_TOKEN = 'svc-orgguard-watcher'
}
$probePair = ($env:ORGGUARD_EMPLOYEE_TOKENS -split ',')[0]
$probeParts = $probePair -split ':', 2
if ($probeParts.Count -ne 2) {
    throw 'ORGGUARD_EMPLOYEE_TOKENS must use employee_id:token,... format.'
}
$probeToken = $probeParts[1].Trim()
$probeEmployee = $probeParts[0].Trim()

function Test-Port([int]$port) {
    try { return (Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction Stop).Count -gt 0 } catch { return $false }
}
function Wait-Health([string]$url, [int]$seconds = 15, [hashtable]$headers = @{}) {
    for ($i = 0; $i -lt $seconds; $i++) {
        try { $null = Invoke-RestMethod -Uri $url -Headers $headers -TimeoutSec 2; return $true } catch { Start-Sleep -Milliseconds 500 }
    }
    return $false
}
function Test-BoundSession {
    try {
        $s = Invoke-RestMethod -Uri 'http://127.0.0.1:8889/api/v1/orgguard/session' -Headers @{ Authorization = "Bearer $probeToken" } -TimeoutSec 3
        return ($s.bound -eq $true -and $s.employee_id -eq $probeEmployee)
    } catch { return $false }
}

if (Test-Port 8889) {
    if (-not (Test-BoundSession)) {
        Get-Process -Name 'orgguard-api' -ErrorAction SilentlyContinue | Stop-Process -Force
        Start-Sleep -Milliseconds 700
    }
}
if (-not (Test-Port 8889)) {
    Start-Process -FilePath $orgExe -ArgumentList '-listen 127.0.0.1:8889 -token test-token -db-path data\orgguard.db -business-db data\orgguard_business.db -workspace agent-workspace -seed demo' -WorkingDirectory $root
}
if (-not (Wait-Health 'http://127.0.0.1:8889/api/v1/orgguard/health' 20 @{ Authorization = 'Bearer test-token' })) {
    throw 'OrgGuard API on 127.0.0.1:8889 failed to start.'
}
if (-not (Test-BoundSession)) {
    throw 'OrgGuard API started but employee token binding did not resolve. Check ORGGUARD_EMPLOYEE_TOKENS.'
}

if (-not (Test-Port 8081)) {
    Start-Process -FilePath $agentExe -WorkingDirectory $agentDir
}
if (-not (Wait-Health 'http://127.0.0.1:8081/health' 20)) {
    throw 'AI Agent server on 127.0.0.1:8081 failed to start.'
}

Write-Host 'OrgGuard API :8889  - OK (bound employee tokens verified)'
Write-Host 'AI Agent     :8081  - OK'
Write-Host 'Dashboard http://localhost:3000 opens automatically. AI Agent http://localhost:3002 requires Employee ID + your operator-provisioned Access Token.'
