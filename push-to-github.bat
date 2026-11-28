@echo off
chcp 65001 >nul
title DSH Mobile - push to GitHub
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0push-to-github.ps1"
