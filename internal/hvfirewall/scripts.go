package hvfirewall

// The scripts are fixed: values reach them only as one JSON object on standard
// input. They are passed with -Command, so standard input arrives as $input.
// Output is one line of ASCII JSON, whatever the console encoding is.
//
// Modules are loaded only from Windows' own directory. An elevated PowerShell
// must not find one in a directory the user can write to.

const scriptStart = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$env:PSModulePath = $PSHOME + '\Modules'
$wsl = '` + WSLCreator + `'
function Send($value) {
  $text = ConvertTo-Json -InputObject $value -Compress -Depth 5
  [Console]::Out.Write([regex]::Replace($text, '[^\x20-\x7e]', { param($m) '\u{0:x4}' -f [int][char]$m.Value }))
}
$json = @($input) -join ''
try {
  Import-Module ($PSHOME + '\Modules\NetSecurity\NetSecurity.psd1')
  if (-not (Get-Command New-NetFirewallHyperVRule -ErrorAction SilentlyContinue)) {
    Send @{ unsupported = $true }
    exit 0
  }
`
const scriptEnd = `
} catch {
  Send @{ error = [string]$_ }
}
`

// Lists are rebuilt with @(...) where they are used: PowerShell 5.1 writes an
// array returned as one object as {"value":...,"Count":...}.
const readScript = scriptStart + `
  function Texts($values) { $values | Where-Object { $null -ne $_ } | ForEach-Object { [string]$_ } }
  function Rules($store) {
    Get-NetFirewallHyperVRule -PolicyStore $store | ForEach-Object {
      @{
        name = [string]$_.Name; display = [string]$_.DisplayName; direction = [string]$_.Direction
        action = [string]$_.Action; enabled = [string]$_.Enabled; creator = [string]$_.VMCreatorId
        protocol = [string]$_.Protocol; profiles = [string]$_.Profiles; priority = [string]$_.RulePriority
        source = [string]$_.PolicyStoreSourceType
        localPorts = @(Texts $_.LocalPorts); remotePorts = @(Texts $_.RemotePorts)
        localAddresses = @(Texts $_.LocalAddresses); remoteAddresses = @(Texts $_.RemoteAddresses)
      }
    }
  }
  $settings = @(Get-NetFirewallHyperVVMSetting -PolicyStore ActiveStore | ForEach-Object {
    @{ name = [string]$_.Name; enabled = [string]$_.Enabled; inbound = [string]$_.DefaultInboundAction }
  })
  $profiles = @()
  if (Get-Command Get-NetFirewallHyperVProfile -ErrorAction SilentlyContinue) {
    $profiles = @(Get-NetFirewallHyperVProfile -PolicyStore ActiveStore | ForEach-Object {
      @{ name = [string]$_.Name; profile = [string]$_.Profile; enabled = [string]$_.Enabled
         inbound = [string]$_.DefaultInboundAction; localRules = [string]$_.AllowLocalFirewallRules }
    })
  }
  $programs = @()
  $programError = ''
  try {
    $programs = @(Get-NetFirewallRule -DisplayName wslpp | Where-Object { [string]$_.Direction -eq 'Inbound' } | ForEach-Object {
      @{ program = [string]($_ | Get-NetFirewallApplicationFilter).Program; enabled = [string]$_.Enabled; action = [string]$_.Action }
    })
  } catch {
    if ([string]$_.CategoryInfo.Category -ne 'ObjectNotFound') { $programError = [string]$_ }
  }
  Send @{
    settings = $settings; profiles = $profiles; rules = @(Rules ActiveStore); saved = @(Rules PersistentStore)
    programs = $programs; programError = $programError
  }` + scriptEnd

// findOwn is the last check before a change: it runs in the elevated process,
// against the rules as they are at that moment.
const findOwn = `
  $data = $json | ConvertFrom-Json
  function Find-Own($name) {
    if ($name -isnot [string] -or $name -cnotmatch '^wslpp-(tcp|udp)-[1-9][0-9]{0,4}\z') { throw 'invalid rule name' }
    $found = @(Get-NetFirewallHyperVRule -PolicyStore PersistentStore | Where-Object { [string]$_.Name -eq $name })
    if ($found.Count -eq 0) { return }
    if ($found.Count -ne 1 -or [string]$found[0].Name -cne $name -or [string]$found[0].VMCreatorId -ne $wsl -or [string]$found[0].Direction -ne 'Inbound') {
      throw ('the rule ' + $name + ' was not added by wslpp')
    }
    $found[0]
  }
`

const checkValues = `
  if ($data.protocol -cnotmatch '^(TCP|UDP)\z') { throw 'invalid protocol' }
  $port = [int]$data.port
  if ($port -lt 1 -or $port -gt 65535) { throw 'invalid port' }
  if ($data.name -cne ('wslpp-' + $data.protocol.ToLowerInvariant() + '-' + $port)) { throw 'invalid rule name' }
  $sources = @($data.sources)
  if ($sources.Count -eq 0) { throw 'no sources' }
  foreach ($source in $sources) {
    if ($source -isnot [string] -or $source -cnotmatch '^(Any|[0-9a-f.:]+(/[0-9]{1,3})?)\z') { throw 'invalid source' }
  }
`

const createScript = scriptStart + findOwn + checkValues + `
  if (Find-Own $data.name) { throw 'the rule already exists' }
  [void](New-NetFirewallHyperVRule -Name $data.name -DisplayName ('wslpp: WSL ' + $data.protocol + ' ' + $port) -Direction Inbound -Action Allow -VMCreatorId $wsl -Protocol $data.protocol -LocalPorts ([string]$port) -RemoteAddresses $sources)
  Send @{}` + scriptEnd

const updateScript = scriptStart + findOwn + checkValues + `
  if (-not (Find-Own $data.name)) { throw 'the rule no longer exists' }
  Set-NetFirewallHyperVRule -Name $data.name -RemoteAddresses $sources
  Send @{}` + scriptEnd

// Remove-NetFirewallHyperVRule deletes every rule when it gets no name, so a
// name is required here as well as in Go.
const removeScript = scriptStart + findOwn + `
  $names = @($data.names)
  if ($names.Count -eq 0) { throw 'no rule names' }
  $own = @(foreach ($name in $names) { Find-Own $name }) # refuse all before removing any
  foreach ($rule in $own) { Remove-NetFirewallHyperVRule -Name ([string]$rule.Name) }
  Send @{}` + scriptEnd
