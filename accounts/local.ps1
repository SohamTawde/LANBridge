[CmdletBinding()]
param([switch]$Stop)
$ErrorActionPreference='Stop'
$Name='LANBRIDGE'
$Port=27843
$state=Join-Path $env:LOCALAPPDATA "$Name-Local"
$mongo=Get-ChildItem 'C:\Program Files\MongoDB\Server\*\bin\mongod.exe' | Sort-Object FullName -Descending | Select-Object -First 1
if(!$mongo){throw 'MongoDB Server is required.'}
$exe=Join-Path $state 'accounts.exe'
$pidPath=Join-Path $state 'processes.json'
if(Test-Path $pidPath){
 $ids=Get-Content $pidPath -Raw | ConvertFrom-Json
 foreach($key in 'site','mongo'){
  if(!$ids.$key){continue}
  $proc=Get-CimInstance Win32_Process -Filter "ProcessId=$($ids.$key)"
  if(!$proc){continue}
  if(!(($key -eq 'site' -and $proc.ExecutablePath -eq $exe) -or ($key -eq 'mongo' -and $proc.Name -eq 'mongod.exe' -and $proc.CommandLine.Contains($state)))){continue}
  if(!$Stop){throw "Already running. Stop with .\local.ps1 -Stop before rebuilding."}
  if($key -eq 'site'){Stop-Process -Id $proc.ProcessId}
  else{& $exe local-stop}
  Wait-Process -Id $proc.ProcessId -Timeout 20 -ErrorAction SilentlyContinue
  if(Get-Process -Id $proc.ProcessId -ErrorAction SilentlyContinue){throw "Could not stop $key"}
 }
}
if($Stop){return}
if((Test-Path $state) -and !(Test-Path "$state\issuer.crt") -and (Get-ChildItem -Force $state)){throw 'Existing directory is not initialized for this service.'}
if(!(Test-Path $state)){
 New-Item -ItemType Directory -Path $state |Out-Null
}
if((Get-Item $state).Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Expected a private directory'}
$sid=[System.Security.Principal.WindowsIdentity]::GetCurrent().User
$acl=New-Object System.Security.AccessControl.DirectorySecurity
$acl.SetAccessRuleProtection($true,$false)
$acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($sid,'FullControl','ContainerInherit,ObjectInherit','None','Allow'))
[System.IO.FileSystemAclExtensions]::SetAccessControl([IO.DirectoryInfo]$state,$acl)
Push-Location $PSScriptRoot
try{
 New-Item -ItemType Directory -Path "$state\db" -Force|Out-Null
 go build -o "$exe" .
 if($LASTEXITCODE){throw 'Build failed'}
 & $exe local-init
 if($LASTEXITCODE){throw 'Setup failed'}
 $argsMongo="--dbpath `"$state\db`" --port $Port --bind_ip 127.0.0.1 --auth --tlsMode requireTLS --tlsCertificateKeyFile `"$state\database.pem`" --tlsCAFile `"$state\issuer.crt`" --tlsAllowConnectionsWithoutCertificates --wiredTigerCacheSizeGB 0.25 --logpath `"$state\mongo.log`" --logappend"
 $dbProc=Start-Process -WindowStyle Hidden -FilePath $mongo.FullName -ArgumentList $argsMongo -PassThru
 @{mongo=$dbProc.Id}|ConvertTo-Json|Set-Content $pidPath
 for($i=0;$i -lt 60;$i++){
  if($dbProc.HasExited){throw "Database failed. See $state\mongo.log"}
  $client=New-Object Net.Sockets.TcpClient
  try{$client.Connect('127.0.0.1',$Port);break}catch{Start-Sleep -Milliseconds 350}finally{$client.Dispose()}
 }
 $app=Start-Process -WindowStyle Hidden -FilePath $exe -ArgumentList 'local-serve' -WorkingDirectory $PSScriptRoot -RedirectStandardError "$state\api.log" -RedirectStandardOutput "$state\url.txt" -PassThru
 @{mongo=$dbProc.Id;site=$app.Id}|ConvertTo-Json|Set-Content $pidPath
 for($i=0;$i -lt 60;$i++){
  Start-Sleep -Milliseconds 400
  if($app.HasExited){throw "Account service failed. See $state\api.log"}
  if((Get-Item "$state\url.txt").Length -gt 0){Get-Content "$state\url.txt";return}
 }
 throw "Startup timed out. Check $state\api.log"
}finally{Pop-Location}
