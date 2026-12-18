# Starts Formlabs' PreFormServer at every sign-in of the current user, so the
# Formlabs driver finds it after a restart (drivers/formlabs/README.md).
#
#   ./deploy/windows/preformserver-autostart.ps1 -Folder C:\PreFormServer
#   ./deploy/windows/preformserver-autostart.ps1 -Remove
#
# It registers a scheduled task for the current user and needs no
# administrator. The task starts PreFormServer hidden, starts it again up to
# three times when it stops on an error, and sets
# DISABLE_PREFORMSERVER_TELEMETRY unless -KeepTelemetry is given.
param(
    [string] $Folder = 'C:\PreFormServer',
    [int] $Port = 44388,
    [switch] $KeepTelemetry,
    [switch] $Remove
)

$ErrorActionPreference = 'Stop'
$name = 'PreFormServer for Prusa Connect'

if ($Remove) {
    Unregister-ScheduledTask -TaskName $name -Confirm:$false -ErrorAction SilentlyContinue
    Write-Host "Removed the task '$name'."

    return
}

$exe = Join-Path $Folder 'PreFormServer.exe'
if (-not (Test-Path $exe)) { throw "$exe does not exist. Pass -Folder with the folder that holds PreFormServer.exe" }

$telemetry = if ($KeepTelemetry) { '' } else { '$env:DISABLE_PREFORMSERVER_TELEMETRY = ''1''; ' }
$command = "$telemetry& '$exe' --port $Port"

$action = New-ScheduledTaskAction -Execute 'powershell.exe' -WorkingDirectory $Folder `
    -Argument "-NoProfile -WindowStyle Hidden -Command `"$command`""
$trigger = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) `
    -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable

Register-ScheduledTask -TaskName $name -Action $action -Trigger $trigger -Settings $settings `
    -Description 'Formlabs PreFormServer, which the Prusa Connect Formlabs driver reads.' -Force | Out-Null

Write-Host "Registered '$name'. It starts at your next sign-in; to start it now:"
Write-Host "  Start-ScheduledTask -TaskName '$name'"
