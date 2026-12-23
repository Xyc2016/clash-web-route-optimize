$ErrorActionPreference='Stop'
$name='Clash Web Route Optimize'
$user=[System.Security.Principal.WindowsIdentity]::GetCurrent().Name
$exe=(Resolve-Path "$PSScriptRoot\clash-route-daemon.exe").Path
$arguments='--daemon --service github --service google --service google-all --service cloudflare --service x --service meta --service dxstudio --service fal'
$action=New-ScheduledTaskAction -Execute $exe -Argument $arguments -WorkingDirectory $PSScriptRoot
$trigger=New-ScheduledTaskTrigger -AtLogOn -User $user
$trigger.Delay='PT30S'
$settings=New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -StartWhenAvailable -ExecutionTimeLimit ([TimeSpan]::Zero) -MultipleInstances IgnoreNew -RestartCount 5 -RestartInterval (New-TimeSpan -Minutes 1)
$principal=New-ScheduledTaskPrincipal -UserId $user -LogonType Interactive -RunLevel Limited
Register-ScheduledTask -TaskName $name -Action $action -Trigger $trigger -Settings $settings -Principal $principal
Start-ScheduledTask -TaskName $name
