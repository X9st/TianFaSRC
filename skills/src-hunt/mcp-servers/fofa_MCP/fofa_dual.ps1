# FOFA 三账号 helper（主号 → backup → backup2，限流切下一个）
# 凭据只从环境变量读取；禁止把 email/key 写进本文件或对话。
# 例：
#   $env:FOFA_EMAIL="..."; $env:FOFA_KEY="..."
#   $env:FOFA_EMAIL_BACKUP="..."; $env:FOFA_KEY_BACKUP="..."
#   $env:FOFA_EMAIL_BACKUP2="..."; $env:FOFA_KEY_BACKUP2="..."
#   Invoke-FofaSearch -Query 'domain="example.com"' -Size 100 -Page 1

$script:FOFA_EXHAUSTED = @()

function Get-FofaAccountSpec {
  param([string]$Account)
  switch ($Account) {
    'primary' { return @{ Email = $env:FOFA_EMAIL; Key = $env:FOFA_KEY } }
    'backup'  { return @{ Email = $env:FOFA_EMAIL_BACKUP; Key = $env:FOFA_KEY_BACKUP } }
    'backup2' { return @{ Email = $env:FOFA_EMAIL_BACKUP2; Key = $env:FOFA_KEY_BACKUP2 } }
  }
  return $null
}

function Invoke-FofaSearch {
  param(
    [Parameter(Mandatory = $true)][string]$Query,
    [int]$Size = 100,
    [int]$Page = 1,
    [string]$Fields = 'host,ip,port,title,server'
  )

  $q64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($Query))
  $all = @('primary', 'backup', 'backup2')
  $tryOrder = @($all | Where-Object { $script:FOFA_EXHAUSTED -notcontains $_ }) + @($all | Where-Object { $script:FOFA_EXHAUSTED -contains $_ })

  foreach ($acc in $tryOrder) {
    $spec = Get-FofaAccountSpec -Account $acc
    if (-not $spec -or -not $spec.Key) { continue }

    $emailPart = if ($spec.Email) {
      'email=' + [Uri]::EscapeDataString($spec.Email) + '&'
    } else { '' }
    $keyPart = 'key=' + [Uri]::EscapeDataString($spec.Key)
    $uri = "https://fofa.info/api/v1/search/all?${emailPart}${keyPart}&qbase64=$q64&size=$Size&page=$Page&fields=$Fields"

    try {
      $r = Invoke-WebRequest -Uri $uri -UseBasicParsing -TimeoutSec 30
      $j = $r.Content | ConvertFrom-Json

      if ($j.error -eq $true) {
        $em = [string]$j.errmsg
        $msg = [string]$j.message
        if ($em -match '820041|频繁|上限|F点' -or $msg -match '820041|频繁|上限|F点' -or $r.StatusCode -eq 429 -or $r.StatusCode -eq 403) {
          if ($script:FOFA_EXHAUSTED -notcontains $acc) { $script:FOFA_EXHAUSTED += $acc }
          continue
        }
        # 鉴权类错误：换下一个号再试
        if ($em -match '401|403|\[-1\]|\[-3\]|不正确|无效|unauthorized' -or $msg -match '401|403|\[-1\]|\[-3\]|不正确|无效|unauthorized') {
          continue
        }
        throw "FOFA error ($acc): $em $msg"
      }

      return [pscustomobject]@{ account = $acc; data = $j; query = $Query; page = $Page; fields = $Fields }
    }
    catch {
      $m = $_.Exception.Message
      if ($m -match '429|Too Many|403') {
        if ($script:FOFA_EXHAUSTED -notcontains $acc) { $script:FOFA_EXHAUSTED += $acc }
        continue
      }
      if ($acc -eq 'backup2') { throw }
    }
  }

  throw 'FOFA all accounts failed/rate-limited (set FOFA_* environment variables)'
}
