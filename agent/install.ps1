<#
Installs the deckmon agent on Windows 10 (1809 or newer) and Windows 11, 64-bit.

  .\install.ps1                          start with your sign-in: stats, music and phone speaker
  .\install.ps1 -Server                  start with the computer, stats only (run as administrator)
  .\install.ps1 -AgentArgs '-name Desk'  pass flags to the agent
  .\install.ps1 -Uninstall               remove it
#>
param(
  [switch]$Server,
  [switch]$Uninstall,
  [string]$AgentArgs = ''
)

& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  $name = 'deckmon-agent'
  $userDir = Join-Path $env:LOCALAPPDATA 'deckmon'
  $userExe = Join-Path $userDir 'deckmon-agent.exe'
  $serverDir = Join-Path $env:ProgramFiles 'deckmon'
  $serverExe = Join-Path $serverDir 'deckmon-agent.exe'
  $me = [Security.Principal.WindowsIdentity]::GetCurrent()
  $admin = ([Security.Principal.WindowsPrincipal]$me).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)

  function Quote([string]$s) { "'" + $s.Replace("'", "''") + "'" }

  function Invoke-Admin([string]$code) {
    $code = "`$ErrorActionPreference = 'Stop'`n`$ProgressPreference = 'SilentlyContinue'`n" + $code
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($code))
    $ps = Join-Path $PSHOME 'powershell.exe'
    if (-not (Test-Path $ps)) { $ps = "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" }
    $start = @{ FilePath = $ps; ArgumentList = "-NoProfile -ExecutionPolicy Bypass -EncodedCommand $encoded"; WindowStyle = 'Hidden'; Wait = $true; PassThru = $true }
    if (-not $admin) { $start.Verb = 'RunAs' }
    try { $p = Start-Process @start } catch { throw 'Administrator approval is needed once, for the firewall rule and the startup task. Nothing was started.' }
    if ($p.ExitCode -ne 0) { throw "The administrator step failed (exit code $($p.ExitCode))." }
  }

  function Stop-Agent([string]$exe) {
    if (Test-Path $exe) { Start-Process $exe -ArgumentList '-stop' -Wait }
    Get-Process $name -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe } | Stop-Process -Force
    Start-Sleep -Milliseconds 300
  }

  function Build-Agent([string]$work) {
    $arch = if ("$env:PROCESSOR_ARCHITEW6432$env:PROCESSOR_ARCHITECTURE" -match 'ARM64') { 'arm64' } else { 'amd64' }
    if ($PSScriptRoot) {
      $ready = Join-Path $PSScriptRoot "deckmon-agent-$arch.exe"
      if (Test-Path $ready) { return $ready }
    }

    if ($PSScriptRoot -and (Test-Path (Join-Path $PSScriptRoot 'go.mod'))) {
      $source = $PSScriptRoot
    } else {
      Write-Host 'Downloading the deckmon source...'
      $zip = Join-Path $work 'source.zip'
      Invoke-WebRequest 'https://github.com/DevMatei/deckmon/archive/refs/heads/main.zip' -OutFile $zip -UseBasicParsing
      Expand-Archive $zip $work
      $source = Join-Path $work 'deckmon-main\agent'
    }

    $go = (Get-Command go.exe -ErrorAction SilentlyContinue | Select-Object -First 1).Source
    if (-not $go) {
      Write-Host 'Downloading Go from go.dev to build the agent (removed again afterwards)...'
      $file = (Invoke-RestMethod 'https://go.dev/dl/?mode=json')[0].files |
        Where-Object { $_.os -eq 'windows' -and $_.arch -eq $arch -and $_.kind -eq 'archive' }
      $zip = Join-Path $work 'go.zip'
      Invoke-WebRequest "https://go.dev/dl/$($file.filename)" -OutFile $zip -UseBasicParsing
      if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $file.sha256) { throw 'The Go download is damaged. Try again.' }
      & "$env:SystemRoot\System32\tar.exe" -xf $zip -C $work
      if ($LASTEXITCODE -ne 0) { throw 'Could not unpack Go.' }
      $go = Join-Path $work 'go\bin\go.exe'
    }

    Write-Host 'Building...'
    $out = Join-Path $work 'deckmon-agent.exe'
    $set = @{ CGO_ENABLED = '0'; GOOS = 'windows'; GOARCH = $arch; GOTOOLCHAIN = 'local'; GOCACHE = (Join-Path $work 'cache') }
    $old = @{}
    foreach ($k in $set.Keys) {
      $old[$k] = [Environment]::GetEnvironmentVariable($k)
      [Environment]::SetEnvironmentVariable($k, $set[$k])
    }
    Push-Location $source
    try {
      & $go build -trimpath -ldflags '-s -w -H windowsgui' -o $out . | Out-Host
      if ($LASTEXITCODE -ne 0) { throw 'The build failed.' }
    } finally {
      Pop-Location
      foreach ($k in $old.Keys) { [Environment]::SetEnvironmentVariable($k, $old[$k]) }
    }
    return $out
  }

  if ($Uninstall) {
    $service = Get-Service $name -ErrorAction SilentlyContinue
    if ($service -and -not $admin) { throw 'The server version is installed. Run this as administrator to remove it.' }
    Invoke-Admin @"
Get-ScheduledTask $name -ErrorAction SilentlyContinue | Unregister-ScheduledTask -Confirm:`$false
Get-NetFirewallRule -Name $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule
"@
    Stop-Agent $userExe
    if ($service) {
      Stop-Service $name -Force
      & sc.exe delete $name | Out-Null
      Remove-Item $serverDir -Recurse -Force -ErrorAction SilentlyContinue
    }
    Remove-Item $userDir -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host 'deckmon-agent is removed.'
    return
  }

  if (-not [Environment]::Is64BitOperatingSystem -or [Environment]::OSVersion.Version.Build -lt 17763) {
    throw 'deckmon needs 64-bit Windows 10 version 1809 or newer.'
  }
  if ($Server -and -not $admin) { throw 'Run this as administrator to install the server version.' }
  if ($Server -and (Get-ScheduledTask $name -ErrorAction SilentlyContinue)) { throw 'The normal version is installed. Remove it first with -Uninstall.' }
  if (-not $Server -and (Get-Service $name -ErrorAction SilentlyContinue)) { throw 'The server version is installed. Remove it first with -Uninstall.' }

  $firewall = @"
Get-NetFirewallRule -Name $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule
New-NetFirewallRule -Name $name -DisplayName 'deckmon agent' -Direction Inbound -Action Allow -Protocol TCP -Profile Private,Domain -Program EXE | Out-Null
"@

  $work = Join-Path ([IO.Path]::GetTempPath()) ('deckmon-' + [Guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory $work | Out-Null
  try {
    $built = Build-Agent $work
    if ($Server) {
      if (Get-Service $name -ErrorAction SilentlyContinue) {
        Stop-Service $name -Force
        & sc.exe delete $name | Out-Null
        Start-Sleep 1
      }
      New-Item -ItemType Directory -Force $serverDir | Out-Null
      Copy-Item $built $serverExe -Force
      Invoke-Admin ($firewall.Replace('EXE', (Quote $serverExe)))
      New-Service $name -BinaryPathName ("`"$serverExe`" -service $AgentArgs".Trim()) -DisplayName 'deckmon agent' -StartupType Automatic | Out-Null
      & sc.exe config $name obj= 'NT AUTHORITY\LocalService' | Out-Null
      if ($LASTEXITCODE -ne 0) { throw 'Could not set the service account.' }
      & sc.exe failure $name reset= 86400 actions= restart/3000 | Out-Null
      & sc.exe failureflag $name 1 | Out-Null
      Start-Service $name
    } else {
      Stop-Agent $userExe
      New-Item -ItemType Directory -Force $userDir | Out-Null
      Copy-Item $built $userExe -Force
      # The repeat only matters if the agent has crashed: while it runs, Windows skips it.
      Invoke-Admin ($firewall.Replace('EXE', (Quote $userExe)) + "`n" + @"
`$action = @{ Execute = $(Quote "`"$userExe`"") }
if ($(Quote $AgentArgs)) { `$action.Argument = $(Quote $AgentArgs) }
`$trigger = New-ScheduledTaskTrigger -AtLogOn -User $(Quote $me.Name)
`$trigger.Repetition = (New-ScheduledTaskTrigger -Once -At (Get-Date) -RepetitionInterval (New-TimeSpan -Minutes 5)).Repetition
`$who = New-ScheduledTaskPrincipal -UserId $(Quote $me.Name) -LogonType Interactive -RunLevel Limited
`$how = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew
Register-ScheduledTask $name -Action (New-ScheduledTaskAction @action) -Trigger `$trigger -Principal `$who -Settings `$how -Force | Out-Null
Start-ScheduledTask $name
"@)
    }
  } finally {
    Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
  }

  Start-Sleep 2
  if (-not (Get-Process $name -ErrorAction SilentlyContinue)) { throw "deckmon-agent did not start. Look in $userDir\agent.log." }
  Write-Host 'deckmon-agent is running and will start by itself from now on.'
  if (Get-NetConnectionProfile -ErrorAction SilentlyContinue | Where-Object NetworkCategory -eq 'Public') {
    Write-Host 'Your network is set to Public, so Windows blocks the phone. If you trust this network, set it to Private in Settings > Network.' -ForegroundColor Yellow
  }
}
