<#
.SYNOPSIS
Brings new commits from the original OpenSky repository (upstream) into your fork.

.DESCRIPTION
1. Fetches upstream (icodehq/opensky) and your fork (origin).
2. Lists the upstream commits your branch does not have yet and checks,
   without touching your files, whether merging them would conflict.
3. Merges them into your local branch and pushes the branch to origin.
4. If the merged commits changed files under desktop/, starts Claude Code
   (the `claude` command) in the repository with the request
   "traduci in flutter le ultime modifiche nella cartella desktop".

It changes nothing and stops if the merge would conflict, if the working tree
has uncommitted changes, if another branch is checked out, or if your local
branch is behind origin.

Exit codes: 0 = up to date or synced, 1 = error, 2 = needs a manual merge.

.PARAMETER CheckOnly
Only report what is new upstream and whether it would conflict.

.PARAMETER NoPush
Merge locally but do not push to origin.

.PARAMETER NoClaude
Do not start Claude Code after the merge.

.PARAMETER ClaudePrompt
Request sent to Claude Code when desktop/ changed. The upstream commit range
is appended to it.

.PARAMETER Branch
Branch to sync, in both repositories. Default: master.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\sync-upstream.ps1 -CheckOnly

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\sync-upstream.ps1
#>
[CmdletBinding()]
param(
    [switch]$CheckOnly,
    [switch]$NoPush,
    [switch]$NoClaude,
    [string]$ClaudePrompt = 'traduci in flutter le ultime modifiche nella cartella desktop',
    [string]$Branch = 'master',
    [string]$UpstreamUrl = 'https://github.com/icodehq/opensky.git'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Invoke-Git {
    & git @args
    if ($LASTEXITCODE -ne 0) {
        throw "git $($args -join ' ') failed (exit code $LASTEXITCODE)"
    }
}

function Get-GitOutput {
    $output = & git @args
    if ($LASTEXITCODE -ne 0) {
        throw "git $($args -join ' ') failed (exit code $LASTEXITCODE)"
    }
    return $output
}

function Write-Step([string]$Message) {
    Write-Host "==> $Message" -ForegroundColor Cyan
}

$repoRoot = Get-GitOutput -C $PSScriptRoot rev-parse --show-toplevel
Push-Location $repoRoot
try {
    $upstreamRef = "upstream/$Branch"
    $originRef = "origin/$Branch"

    # 1. Remotes and fetch
    $remotes = @(Get-GitOutput remote)
    if ($remotes -notcontains 'upstream') {
        Write-Step "Adding remote 'upstream' -> $UpstreamUrl"
        Invoke-Git remote add upstream $UpstreamUrl
    } else {
        $currentUrl = Get-GitOutput remote get-url upstream
        if ($currentUrl -ne $UpstreamUrl) {
            Write-Warning "Remote 'upstream' points to $currentUrl, not $UpstreamUrl."
        }
    }

    Write-Step 'Fetching upstream and origin'
    Invoke-Git fetch --prune --quiet upstream
    Invoke-Git fetch --prune --quiet origin

    & git rev-parse --verify --quiet "$upstreamRef" | Out-Null
    if ($LASTEXITCODE -ne 0) {
        throw "Branch '$Branch' does not exist upstream."
    }

    # 2. What is new upstream
    $newCount = [int](Get-GitOutput rev-list --count "$Branch..$upstreamRef")
    if ($newCount -eq 0) {
        Write-Host "Up to date: '$Branch' already has every commit from $upstreamRef." -ForegroundColor Green
        exit 0
    }

    Write-Step "$newCount new commit(s) on $upstreamRef"
    Get-GitOutput log --oneline --no-decorate "$Branch..$upstreamRef" | ForEach-Object { Write-Host "    $_" }

    # Dry-run merge: computes the result in memory, leaves the working tree alone.
    $mergeTree = @(& git merge-tree --write-tree --name-only --no-messages $Branch $upstreamRef)
    $mergeCode = $LASTEXITCODE
    if ($mergeCode -gt 1) {
        throw "git merge-tree failed (exit code $mergeCode)"
    }
    $conflicts = @($mergeTree | Select-Object -Skip 1 | Where-Object { $_ })

    if ($conflicts.Count -gt 0) {
        Write-Host ''
        Write-Host "Merging would conflict in $($conflicts.Count) file(s):" -ForegroundColor Yellow
        $conflicts | ForEach-Object { Write-Host "    $_" }
        Write-Host ''
        Write-Host 'Nothing was changed. To merge by hand:'
        Write-Host "    git checkout $Branch"
        Write-Host "    git merge $upstreamRef"
        Write-Host '    (fix the conflicts, then) git add <files>; git commit'
        Write-Host "    git push origin $Branch"
        exit 2
    }

    Write-Host '    No conflicts expected.' -ForegroundColor Green
    if ($CheckOnly) {
        Write-Host 'Check only: nothing was merged. Run without -CheckOnly to sync.'
        exit 0
    }

    # 3. Preconditions for a real merge
    $currentBranch = Get-GitOutput rev-parse --abbrev-ref HEAD
    if ($currentBranch -ne $Branch) {
        Write-Host "You are on '$currentBranch'. Run 'git checkout $Branch' first." -ForegroundColor Yellow
        exit 2
    }

    $dirty = @(Get-GitOutput status --porcelain)
    if ($dirty.Count -gt 0) {
        Write-Host 'The working tree has uncommitted changes. Commit or stash them first:' -ForegroundColor Yellow
        $dirty | ForEach-Object { Write-Host "    $_" }
        exit 2
    }

    & git rev-parse --verify --quiet "$originRef" | Out-Null
    if ($LASTEXITCODE -eq 0) {
        $behindOrigin = [int](Get-GitOutput rev-list --count "$Branch..$originRef")
        if ($behindOrigin -gt 0) {
            Write-Host "Local '$Branch' is $behindOrigin commit(s) behind $originRef. Run 'git pull' first." -ForegroundColor Yellow
            exit 2
        }
    }

    # 4. Merge and push
    $headBefore = Get-GitOutput rev-parse HEAD
    $upstreamHead = Get-GitOutput rev-parse $upstreamRef
    $desktopChanges = @(Get-GitOutput diff --name-only "$Branch...$upstreamRef" -- desktop)

    Write-Step "Merging $upstreamRef into $Branch"
    & git merge --no-edit $upstreamRef
    if ($LASTEXITCODE -ne 0) {
        & git merge --abort
        Write-Host 'The merge failed and was aborted; nothing was changed.' -ForegroundColor Red
        exit 2
    }

    if ($NoPush) {
        Write-Host "Merged locally. Push when ready: git push origin $Branch" -ForegroundColor Green
    } else {
        Write-Step "Pushing $Branch to origin"
        Invoke-Git push origin $Branch
        Write-Host "Done: your fork's '$Branch' now includes $newCount upstream commit(s)." -ForegroundColor Green
    }

    # 5. Ask Claude Code to port the desktop/ changes to Flutter
    if ($NoClaude) {
        exit 0
    }
    if ($desktopChanges.Count -eq 0) {
        Write-Host 'No changes under desktop/: nothing to port to Flutter.'
        exit 0
    }
    if (-not (Get-Command claude -ErrorAction SilentlyContinue)) {
        Write-Host "The 'claude' command was not found. Ask Claude Code by hand:" -ForegroundColor Yellow
        Write-Host "    claude `"$ClaudePrompt`""
        exit 0
    }

    $prompt = "$ClaudePrompt (upstream commits $($headBefore.Substring(0, 7))..$($upstreamHead.Substring(0, 7)), $($desktopChanges.Count) file(s) changed under desktop/)"
    Write-Step "$($desktopChanges.Count) file(s) changed under desktop/: starting Claude Code"
    Write-Host "    $prompt"
    & claude $prompt
    exit 0
}
catch {
    Write-Host "Error: $($_.Exception.Message)" -ForegroundColor Red
    exit 1
}
finally {
    Pop-Location
}
