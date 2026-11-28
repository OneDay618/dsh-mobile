# -*- coding: utf-8 -*-
import os

PS1 = r"""$ErrorActionPreference = "Stop"
$OutputEncoding = [System.Text.Encoding]::UTF8

Write-Host ""
Write-Host "===============================================" -ForegroundColor Cyan
Write-Host "  DSH Mobile  推送到 GitHub" -ForegroundColor Cyan
Write-Host "===============================================" -ForegroundColor Cyan
Write-Host ""

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$git = (Get-Command git -ErrorAction SilentlyContinue)
if (-not $git) {
    Write-Host "[X] 没找到 git，请先装 Git for Windows: https://git-scm.com/download/win" -ForegroundColor Red
    Read-Host "按回车退出"; exit 1
}
Write-Host "[1/5] git 就绪" -ForegroundColor Green

Write-Host ""
Write-Host "需要你提供三样东西（都会在你的 GitHub 页面上看到）：" -ForegroundColor Cyan
Write-Host "  1) 仓库地址   例: https://github.com/abc/dsh-mobile.git"
Write-Host "  2) 你的用户名 例: abc"
Write-Host "  3) 访问令牌   例: ghp_xxxx（在 https://github.com/settings/tokens 生成，勾 repo 和 workflow）"
Write-Host ""

$repo = (Read-Host "1) 仓库地址").Trim()
if ([string]::IsNullOrWhiteSpace($repo)) { Write-Host "[X] 地址为空" -ForegroundColor Red; Read-Host "回车退出"; exit 1 }
if ($repo -notmatch '\.git$') { $repo = $repo.TrimEnd('/') + '.git' }

$user = (Read-Host "2) 用户名").Trim()
if ([string]::IsNullOrWhiteSpace($user)) { Write-Host "[X] 用户名为空" -ForegroundColor Red; Read-Host "回车退出"; exit 1 }

$secure = Read-Host "3) 访问令牌（粘贴后不显示）" -AsSecureString
$token = [Runtime.InteropServices.Marshal]::PtrToStringAuto(
    [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure))
$token = $token.Trim()
if ([string]::IsNullOrWhiteSpace($token)) { Write-Host "[X] 令牌为空" -ForegroundColor Red; Read-Host "回车退出"; exit 1 }

Write-Host ""
Write-Host "[2/5] 初始化本地仓库..." -ForegroundColor Green
if (-not (Test-Path ".git")) { git init -b main | Out-Null }
git add -A
$st = git status --porcelain
if ($st) {
    git -c user.name="dsh" -c user.email="dsh@local" commit -m "dsh mobile ios" | Out-Null
    Write-Host "      已提交" -ForegroundColor Green
} else {
    Write-Host "      无新改动" -ForegroundColor DarkGray
}

Write-Host "[3/5] 配置远程..." -ForegroundColor Green
$remotes = git remote 2>$null
if ($remotes -contains "origin") { git remote set-url origin $repo } else { git remote add origin $repo }
Write-Host "      $repo" -ForegroundColor DarkGray

$authRepo = $repo -replace '^https://', "https://$($user):$($token)@"

Write-Host "[4/5] 推送中（约 10 秒）..." -ForegroundColor Green
git push $authRepo main:main --force
$code = $LASTEXITCODE

git remote set-url origin $repo 2>$null

if ($code -ne 0) {
    Write-Host ""
    Write-Host "[X] 推送失败。检查：" -ForegroundColor Red
    Write-Host "  - 令牌是否勾了 repo 和 workflow 两个权限"
    Write-Host "  - 仓库地址是否以 .git 结尾、用户名是否正确"
    Write-Host "  - 仓库是否已存在同名占用"
    Read-Host "回车退出"; exit 1
}

Write-Host ""
Write-Host "[5/5] 推送成功！" -ForegroundColor Green
Write-Host ""
Write-Host "接下来（全程在网页上）：" -ForegroundColor Cyan
Write-Host "  1. 打开你的仓库页面"
Write-Host "  2. 点顶部标签行的 Actions（在 Code / Issues / Pull requests 右边）"
Write-Host "  3. 左侧点 build-ipa，右侧点最近一次运行（黄点=跑着，绿勾=好了）"
Write-Host "  4. 等 3~6 分钟，页面最下面 Artifacts 区域点 DshMobile-ipa 下载"
Write-Host "  5. 解压得到 DshMobile.ipa，拖进 TrollStore 安装"
Write-Host ""
Read-Host "按回车退出"
"""

BAT = r"""@echo off
chcp 65001 >nul
title DSH Mobile - push to GitHub
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0push-to-github.ps1"
"""

base = r"C:\Users\Administrator\Desktop\dsh-ios-app"
with open(os.path.join(base, "push-to-github.ps1"), "wb") as f:
    f.write(b"\xef\xbb\xbf" + PS1.replace("\n", "\r\n").encode("utf-8"))
with open(os.path.join(base, "push-to-github.bat"), "w", encoding="ascii", newline="\r\n") as f:
    f.write(BAT)
print("written")
for n in ("push-to-github.ps1", "push-to-github.bat"):
    p = os.path.join(base, n)
    print(n, os.path.getsize(p), "bytes")
