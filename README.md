# DSH Mobile — iPhone 本机运行 DSH（含 GUI）

目标：一个可以 TrollStore 直接安装的 `ipa`，点开图标就是一个 App，里面跑着 DSH 内核，能直接用越狱命令操控手机本身。不连电脑、不需要 SSH。

## 架构

```
DshMobile.app
├── DshMobile      Swift 壳（UIWindow + WKWebView）
├── libdsh.a       编译期静态链接进 DshMobile（Go 内核）
├── Info.plist     手写
└── AppIcon*.png   Python 生成
```

启动链：App 启动 → 调 `StartDSH(8765)`（Go 导出函数）→ Go 在 `127.0.0.1:8765` 起 HTTP → Swift 轮询 `/ping` 通了就用 WKWebView 加载界面。

Go 内核用 `-buildmode=c-archive` 编成静态库，**不是子进程**，所以不受 iOS 的 `fork/exec` 限制。

## 为什么需要 GitHub Actions

`ipa` 里的 `.app` 必须有 ObjC/Swift 编译出的 Mach-O，这一步只能在 macOS 上做（Windows 上没有 iOS SDK 与 clang 目标）。所以走 GitHub 的 `macos-14` runner 免费编译，产出未签名 ipa，TrollStore 自己伪签名安装。

## 上传步骤（一次性）

### 方式 A：命令行（推荐）

```powershell
cd C:\Users\Administrator\Desktop\dsh-ios-app
git init -b main
git add .
git commit -m "dsh mobile ios"
# 先在 GitHub 网页建一个空仓库 dsh-mobile（不要勾选 README）
git remote add origin https://github.com/<你的用户名>/dsh-mobile.git
git push -u origin main
```

### 方式 B：网页拖拽

1. GitHub → New repository → 名字 `dsh-mobile` → Create
2. 打开仓库 → `uploading an existing file`
3. 把 `dsh-ios-app` 里的 `app/`、`assets/`、`server/`、`.github/` 整个拖进去
4. Commit

## 拿 ipa

push 之后：仓库 → **Actions** → 左边 `build-ipa` → 最新一次运行 → 底部 **Artifacts** → 下载 `DshMobile-ipa` → 解压得到 `DshMobile.ipa`。

首次运行约 3~6 分钟（要装 Go、编 Swift）。

## 安装

- TrollStore：直接把 `DshMobile.ipa` 拖进 TrollStore 安装（不需要证书）。
- 或 Sileo + AppSync：`ipainstaller DshMobile.ipa`

## 第一版能做什么

- App 内是深色的 DSH 终端界面
- `/api/status` 会列出 `simulatetouch` / `screencapture` / `uiopen` / `activator` / `pbcopy` 是否可用
- 输入框可以执行任意 shell 命令（走 `/var/jb/usr/bin/sh`，rootless 越狱路径已放进 PATH）
- 因为带了 `platform-application` + `no-sandbox` entitlement，理论上能直接调用越狱 CLI

## 已知风险

| 点 | 说明 | 兜底 |
|---|---|---|
| entitlement 是否生效 | TrollStore 伪签名会重写 entitlements，`platform-application` 可能丢失 | 用 TrollStore 的 "Enable JIT / entitlements" 选项，或改成 ldid 手动签名后安装 |
| Go 静态库在 iOS 上的线程/网络 | gomobile 走的就是这条路，通常没问题 | 若崩溃，改成 `-buildmode=c-shared` 或子进程模式 |
| 沙盒能否执行 `/var/jb/usr/bin/*` | platform-application 通常放行 | 若被拒，把工具拷进 app bundle 并 `chmod +x` 后执行 |
| 后台保活 | 已声明 `UIBackgroundModes: audio`，但还没播静音音频 | 需要长时间后台时再加 AVAudioPlayer 静音循环 |

## 下一步

1. 把 `dsh-go` 的 agent 接进 `server/main.go`（`pkg/llm/provider_deepseek` + `pkg/tools`），让输入框变成自然语言对话，而不是裸 shell
2. 加 skill 层：把「截图→看图→点击」封装成工具给模型用
3. 加后台保活与状态恢复

## 目录

```
app/main.swift         SwiftUI 壳（UIWindow + WKWebView + 端口轮询）
app/Info.plist         bundle 配置（ATS 放开、audio 后台、图标）
server/main.go         Go 内核：HTTP + shell 执行 + 状态接口 + 内嵌前端
server/go.mod
assets/make_icons.py   图标生成
.github/workflows/build.yml   CI：编 Go 静态库 → 编 Swift → 组 bundle → ldid → ipa
```
