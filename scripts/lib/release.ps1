
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$ScriptName = if ($MyInvocation.PSCommandPath) { Split-Path -Leaf $MyInvocation.PSCommandPath } else { 'release.ps1' }

function Fail([string]$Message) {
	[Console]::Error.WriteLine("${ScriptName}: $Message")
	exit 1
}
function Info([string]$Message) { Write-Host "==> $Message" }
function Warn([string]$Message) { [Console]::Error.WriteLine("warning: $Message") }

$RootDir = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$CallerDir = (Get-Location -PSProvider FileSystem).ProviderPath
$ConfigPath = Join-Path $RootDir 'mygo.json'

# A build that changes mygo.json for its run keeps a copy of the committed
# one, and of what it wrote, to put the committed one back as it ends, and
# a lock, so that one build of the checkout at a time changes it. They are
# in the checkout's git folder, which cleaning build\ leaves alone (outside
# a git checkout, in build\).
function Get-ConfigDir {
	try {
		$dir = & git -C $RootDir rev-parse --absolute-git-dir 2>$null
		if ($LASTEXITCODE -eq 0 -and $dir) { return Join-Path ([IO.Path]::GetFullPath("$dir".Trim())) 'leaflet-build' }
	} catch { }
	Join-Path $RootDir 'build'
}
$ConfigDir = Get-ConfigDir
$ConfigLock = Join-Path $ConfigDir 'mygo.json.lock'
$ConfigKept = Join-Path $ConfigDir 'mygo.json.committed'
$ConfigWritten = Join-Path $ConfigDir 'mygo.json.written'
$ConfigRecover = Join-Path $ConfigDir 'mygo.json.recover'
$ConfigHeld = $false

function Need([string[]]$Tools) {
	foreach ($tool in $Tools) {
		if (-not (Get-Command $tool -ErrorAction SilentlyContinue)) { Fail "needs $tool" }
	}
}

function Check-Version([string]$Version) {
	if ($Version -notmatch '^\d+\.\d+\.\d+$') { Fail "the version must look like 1.2.3, not $Version" }
}

function Read-Config([string]$Path, [string]$Key) {
	$value = Get-Content -Raw $Path | ConvertFrom-Json
	foreach ($part in $Key.Split('.')) { $value = $value.$part }
	$value
}

function Get-ConfigValue([string]$Key) {
	if (-not $script:ConfigHeld -and (Test-Path -PathType Leaf $ConfigKept)) {
		try { return Read-Config $ConfigKept $Key } catch { }
	}
	Read-Config $ConfigPath $Key
}

function New-Exclusive([string]$Path, [string]$Text) {
	try {
		$stream = [IO.File]::Open($Path, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::Read)
	} catch [IO.IOException] {
		return $false
	}
	try {
		$bytes = [Text.Encoding]::ASCII.GetBytes($Text)
		$stream.Write($bytes, 0, $bytes.Length)
	} finally {
		$stream.Dispose()
	}
	$true
}

function Read-Holder([string]$Path) {
	try { "$(Get-Content -Raw -ErrorAction Stop $Path)".Trim() } catch { '' }
}

function Hold-Config {
	New-Item -ItemType Directory -Force $ConfigDir | Out-Null
	$said = $false
	while (-not (New-Exclusive $ConfigLock "$PID`n")) {
		$holder = Read-Holder $ConfigLock
		$gone = $holder -match '^\d+$' -and -not (Get-Process -Id ([int]$holder) -ErrorAction SilentlyContinue)
		if ($gone -and (Repair-Config $holder)) { continue }
		if (-not $said) {
			Info "waiting for another build of this checkout (process $holder), which has mygo.json changed; $ConfigLock names it"
			$said = $true
		}
		Start-Sleep -Seconds 1
	}
	$script:ConfigHeld = $true
	Copy-Item $ConfigPath "$ConfigKept.$PID"
	Move-Item -Force "$ConfigKept.$PID" $ConfigKept
	Copy-Item $ConfigKept $ConfigWritten
}

function Repair-Config([string]$Holder) {
	if (-not (New-Exclusive $ConfigRecover '')) { return $false }
	try {
		if ((Read-Holder $ConfigLock) -eq $Holder) {
			Restore-Committed 'a build that ended early left mygo.json changed; putting the committed one back'
			Remove-Item -Force $ConfigLock
		}
	} finally {
		Remove-Item -Force -ErrorAction SilentlyContinue $ConfigRecover
	}
	$true
}

function Test-SameFile([string]$A, [string]$B) {
	(Test-Path -PathType Leaf $A) -and (Test-Path -PathType Leaf $B) -and
		((Get-FileHash -LiteralPath $A).Hash -eq (Get-FileHash -LiteralPath $B).Hash)
}

# Puts the committed mygo.json that Hold-Config kept back, over what
# Set-Config wrote, saying $Message if it is given and they differ. A
# mygo.json changed since, by hand or by another session, stays as it is,
# with the committed one beside it to compare it with.
function Restore-Committed([string]$Message) {
	if (-not (Test-Path -PathType Leaf $ConfigKept)) {
		if (Test-Path -PathType Leaf $ConfigWritten) {
			Warn "the copy of the committed mygo.json kept to put back, $ConfigKept, is gone, so mygo.json may still have the build's changes; git diff mygo.json shows them"
		}
	} elseif (-not (Test-Path -PathType Leaf $ConfigPath) -or (Test-SameFile $ConfigPath $ConfigKept) -or (Test-SameFile $ConfigPath $ConfigWritten)) {
		if ($Message -and -not (Test-SameFile $ConfigPath $ConfigKept)) { Warn $Message }
		Move-Item -Force $ConfigKept $ConfigPath
	} else {
		Move-Item -Force $ConfigKept "$ConfigPath.committed"
		Warn 'mygo.json changed while a build had it changed, so it stays as it is; the committed one is beside it, mygo.json.committed, to compare it with'
	}
	Remove-Item -Force -ErrorAction SilentlyContinue $ConfigWritten
}

function Set-Config([string[]]$Pairs) {
	if (-not $script:ConfigHeld) { Hold-Config }
	$config = Get-Content -Raw $ConfigPath | ConvertFrom-Json
	foreach ($pair in $Pairs) {
		$remove = $pair.StartsWith('-')
		$keys, $value = $pair.TrimStart('-').Split('=', 2)
		$keys = $keys.Split('.')
		$node = $config
		foreach ($key in $keys | Select-Object -SkipLast 1) {
			if (-not $node.PSObject.Properties[$key]) {
				$node | Add-Member -NotePropertyName $key -NotePropertyValue ([pscustomobject]@{})
			}
			$node = $node.$key
		}
		$last = $keys[-1]
		if ($remove) {
			$node.PSObject.Properties.Remove($last)
		} elseif ($node.PSObject.Properties[$last]) {
			$node.$last = $value
		} else {
			$node | Add-Member -NotePropertyName $last -NotePropertyValue $value
		}
	}
	$json = ($config | ConvertTo-Json -Depth 32) + "`n"
	# Recorded first, so that mygo.json never holds it unrecorded.
	foreach ($file in $ConfigWritten, $ConfigPath) {
		[IO.File]::WriteAllText($file, $json, [Text.UTF8Encoding]::new($false))
	}
}

function Restore-Config {
	if ($script:ConfigHeld) {
		Restore-Committed
		Remove-Item -Force -ErrorAction SilentlyContinue $ConfigLock
		$script:ConfigHeld = $false
	}
}

function Get-FullPath([string]$Path) { [IO.Path]::GetFullPath($Path, $CallerDir) }

function Get-GoArch([string]$Arch) {
	switch ($Arch) {
		'arm64' { 'arm64' }
		{ $_ -in 'x64', 'amd64' } { 'amd64' }
		default { Fail "unknown -Arch ${Arch}: arm64 or x64" }
	}
}

function Build-Cli([string]$Name, [string]$Version, [string]$GoArch) {
	$bin = Join-Path $RootDir "resources\windows-$GoArch\bin"
	$cmd = ($Name.Trim().ToLowerInvariant() -split '\s+') -join '-'
	if (Test-Path $bin) { Remove-Item -Recurse -Force $bin }
	Info "building $cmd.exe for windows/$GoArch"
	$saved = @{ GOOS = $env:GOOS; GOARCH = $env:GOARCH; CGO_ENABLED = $env:CGO_ENABLED }
	$env:GOOS, $env:GOARCH, $env:CGO_ENABLED = 'windows', $GoArch, '0'
	try {
		& go build -trimpath -ldflags "-s -w -X 'main.appName=$Name' -X 'main.version=$Version' $env:MYGO_LDFLAGS" -o (Join-Path $bin "$cmd.exe") ./cmd/leaflet
		if ($LASTEXITCODE -ne 0) { Fail "building $cmd.exe failed" }
	} finally {
		foreach ($key in $saved.Keys) { [Environment]::SetEnvironmentVariable($key, $saved[$key]) }
	}
}

function Get-HostArch {
	switch ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture) {
		'Arm64' { 'arm64' }
		'X64' { 'x64' }
		default { Fail "unsupported architecture: $_" }
	}
}

function Get-WindowsCertificate {
	$cert = $env:LEAFLET_WINDOWS_CERTIFICATE
	if (-not $cert) { return }
	$cert = Get-FullPath $cert
	if (-not (Test-Path -PathType Leaf $cert)) { Fail "no Windows certificate at $cert (LEAFLET_WINDOWS_CERTIFICATE)" }
	if (-not (Get-Command Set-AuthenticodeSignature -ErrorAction SilentlyContinue)) {
		Fail 'signing Windows builds needs Set-AuthenticodeSignature, which PowerShell has on Windows'
	}
	if (-not $env:MYGO_WINDOWS_CERTIFICATE_PASSWORD) {
		Warn 'MYGO_WINDOWS_CERTIFICATE_PASSWORD is not set; the certificate must have no password'
	}
	$cert
}

# The NSIS installed where MyGo looks for one, or nothing: without one,
# MyGo downloads its own, a version that signs the uninstaller.
function Find-Makensis {
	$found = Get-Command makensis -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
	if ($found) { return $found.Source }
	foreach ($dir in ${env:ProgramFiles(x86)}, $env:ProgramFiles) {
		if ($dir -and (Test-Path -PathType Leaf (Join-Path $dir 'NSIS\makensis.exe'))) { return Join-Path $dir 'NSIS\makensis.exe' }
	}
}

# MyGo signs the installer's uninstaller through NSIS 3.08 or later, and
# with an older one leaves it unsigned, which no check of the build's
# programs sees: it is inside the installer.
function Test-Nsis {
	$tool = Find-Makensis
	if (-not $tool) { return }
	$version = "$(& $tool -VERSION)".Trim()
	$signs = $version -match '^v?(\d+)\.(\d+)' -and ([int]$Matches[1] -gt 3 -or ([int]$Matches[1] -eq 3 -and [int]$Matches[2] -ge 8))
	if (-not $signs) {
		Fail "a signed Windows build needs NSIS 3.08 or later, which signs the uninstaller, not $version at $tool; update it, or uninstall it for the one MyGo downloads"
	}
}

function Test-Signed([string[]]$Paths) {
	foreach ($program in $Paths) {
		if (-not (Get-AuthenticodeSignature -LiteralPath $program).SignerCertificate) {
			Fail "$program is not signed, though a Windows certificate was given"
		}
	}
}

function Get-UpdateKeyFile {
	if ($env:MYGO_UPDATER_PRIVATE_KEY) { return }
	$file = $env:LEAFLET_UPDATE_KEY
	if (-not $file) { $file = Join-Path $env:APPDATA 'mygo\update-keys\Leaflet\mygo-update.key' }
	$file = Get-FullPath $file
	if (-not (Test-Path -PathType Leaf $file)) {
		Fail "no update signing key at $file; set LEAFLET_UPDATE_KEY or MYGO_UPDATER_PRIVATE_KEY"
	}
	$file
}

function Test-Gh {
	Need gh
	& gh auth status *> $null
	if ($LASTEXITCODE -ne 0 -and -not ($env:GH_TOKEN -or $env:GITHUB_TOKEN)) {
		Fail 'uploads need gh auth login, or GH_TOKEN'
	}
}

# Asks gh for the release v$Version, with $Options, into $script:Release. No
# such release is $false; any other failure fails, as none of the guards that
# ask may pass for want of an answer.
function Find-Release([string]$Version, [string[]]$Options) {
	$repo = Get-ConfigValue updates.github
	$err = [IO.Path]::GetTempFileName()
	try {
		$script:Release = & gh release view "v$Version" --repo $repo @Options 2>$err
		$status = $LASTEXITCODE
		$why = "$(Get-Content -Raw $err)".Trim()
	} finally {
		Remove-Item -Force $err
	}
	if ($status -eq 0) { return $true }
	if ($why -match 'release not found') { return $false }
	if (-not $why) { $why = 'gh release view failed' }
	Fail "could not ask GitHub for the release v$Version of ${repo}: $why"
}

function Test-Draft([string]$Version) {
	$repo = Get-ConfigValue updates.github
	if ((Find-Release $Version @('--json', 'isDraft', '--jq', '.isDraft')) -and "$script:Release".Trim() -ne 'true') {
		Fail "the release v$Version of $repo is already published; a new build needs a new version"
	}
}

function Test-DraftCommit([string]$Version, [string]$Commit) {
	$repo = Get-ConfigValue updates.github
	if ((Find-Release $Version @('--json', 'targetCommitish', '--jq', '.targetCommitish')) -and "$script:Release".Trim() -ne $Commit) {
		Fail "the draft release v$Version of $repo holds a build of $("$script:Release".Trim()), not of $Commit; delete the draft and run again"
	}
}

# Fails unless the checkout is still the commit $Commit with no file changed
# or added: one that git does not ignore may have gone into the build, and
# the tag would not have it.
function Test-Unchanged([string]$Commit) {
	$head = & git rev-parse HEAD
	$changed = & git status --porcelain --untracked-files=normal
	if ($LASTEXITCODE -ne 0 -or "$head".Trim() -ne $Commit -or $changed) {
		Fail "the checkout changed while $Commit was built, so the build is not of the commit its draft release would record; nothing was uploaded"
	}
}

function Test-Pushed([string]$Commit) {
	$repo = Get-ConfigValue updates.github
	& gh api "repos/$repo/commits/$Commit" --silent *> $null
	if ($LASTEXITCODE -ne 0) {
		Fail "$repo does not have the commit $Commit, which its draft release would record; push it first"
	}
}

function Invoke-Mygo([string[]]$Arguments) {
	& go tool mygo @Arguments
	if ($LASTEXITCODE -ne 0) { Fail "go tool mygo $($Arguments[0]) failed" }
}

function Invoke-Gh {
	& gh @args
	if ($LASTEXITCODE -ne 0) { Fail "gh $($args[0]) $($args[1]) failed" }
}

function Get-ChangelogNotes([string]$Path, [string]$Version) {
	if (-not (Test-Path -PathType Leaf $Path)) { return '' }
	$section = @()
	$inside = $false
	foreach ($line in [IO.File]::ReadAllLines($Path)) {
		if ($line.StartsWith('## ')) {
			if ($inside) { break }
			$fields = @(-split $line.Substring(3))
			$heading = if ($fields.Count) { $fields[0] } else { '' }
			if ($heading.StartsWith('[')) { $heading = $heading.Substring(1).Split(']', 2)[0] }
			$inside = ($heading -creplace '^v', '') -eq $Version
			continue
		}
		if ($inside) { $section += $line }
	}
	($section -join "`n").Trim()
}

function Read-Checksums([string]$Path) {
	$sums = @{}
	foreach ($line in [IO.File]::ReadAllLines($Path)) {
		if ($line -match '^([0-9a-f]{64}) [ *](.+)$') { $sums[$Matches[2]] = $Matches[1] }
	}
	$sums
}

function Merge-Checksums([string]$Path, [string]$Earlier) {
	$sums = Read-Checksums $Path
	$before = Read-Checksums $Earlier
	foreach ($name in $before.Keys) {
		if (-not $sums.ContainsKey($name)) { $sums[$name] = $before[$name] }
	}
	$names = [string[]]$sums.Keys
	[Array]::Sort($names, [StringComparer]::Ordinal)
	$text = ($names | ForEach-Object { "$($sums[$_])  $_`n" }) -join ''
	[IO.File]::WriteAllText($Path, $text, [Text.UTF8Encoding]::new($false))
}

function Send-Release([string]$Version, [string]$Out, [string]$Notes, [string]$Commit, [string[]]$Dirs) {
	$repo = Get-ConfigValue updates.github
	$tag = "v$Version"
	$sumsFile = Join-Path $Out 'SHA256SUMS'
	if (-not (Test-Path -PathType Leaf $sumsFile)) {
		Fail "no SHA256SUMS in $Out, which lists what the build made to upload"
	}
	$files = @()
	$sumsMap = Read-Checksums $sumsFile
	foreach ($name in $sumsMap.Keys) {
		$found = $null
		foreach ($dir in $Dirs) {
			$candidate = Join-Path $Out "$dir\$name"
			if (Test-Path -PathType Leaf $candidate) {
				$found = $candidate
				break
			}
		}
		if (-not $found) { Fail "SHA256SUMS lists $name, which is in none of the build's folders ($($Dirs -join ', '))" }
		$actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $found).Hash.ToLowerInvariant()
		if ($actual -ne $sumsMap[$name].ToLowerInvariant()) {
			Fail "SHA256SUMS mismatch for ${name}: got $actual, want $($sumsMap[$name])"
		}
		$files += $found
	}
	$manifests = @()
	foreach ($dir in $Dirs) {
		$manifests += @(Get-ChildItem -LiteralPath (Join-Path $Out $dir) -Filter 'update-*.json' -File | ForEach-Object FullName)
	}
	if ($files.Count + $manifests.Count -eq 0) { Fail "nothing to upload in $Out" }
	Test-Draft $Version
	Test-DraftCommit $Version $Commit
	if (Find-Release $Version @('--json', 'assets', '--jq', '.assets[].name')) {
		$assets = @($script:Release)
		if ($assets -contains 'SHA256SUMS') {
			$earlier = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
			New-Item -ItemType Directory $earlier | Out-Null
			try {
				Invoke-Gh release download $tag --repo $repo --pattern SHA256SUMS --dir $earlier
				Merge-Checksums $sumsFile (Join-Path $earlier 'SHA256SUMS')
			} finally {
				Remove-Item -Recurse -Force $earlier
			}
		}
		# The manifests of these platforms come off first, and go back on
		# last: gh deletes each file before it uploads its replacement, so a
		# run that stops part way would leave them naming files gone, or not
		# those they were. Without them, the draft offers those platforms no
		# update.
		foreach ($manifest in $manifests) {
			$name = Split-Path -Leaf $manifest
			if ($assets -contains $name) {
				Info "taking $name off $tag of $repo until the files it names are up"
				Invoke-Gh release delete-asset $tag $name --repo $repo --yes | Out-Null
			}
		}
	} else {
		Info "creating the draft release $tag of $repo"
		Invoke-Gh release create $tag --repo $repo --draft --target $Commit --title $tag --notes-file $Notes | Out-Null
	}
	$files += $sumsFile
	Info "uploading $($files.Count) files, then $($manifests.Count) manifests, to $tag of $repo"
	Invoke-Gh release upload $tag --repo $repo --clobber @files
	if ($manifests.Count -gt 0) { Invoke-Gh release upload $tag --repo $repo --clobber @manifests }
}
