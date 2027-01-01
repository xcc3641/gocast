<h1 align="center">
  <a href="https://gocast.yichenlab.com/zh/"><img src="icon/icon.png" alt="Gocast 应用图标" width="128" height="128"></a><br>
  Gocast
</h1>

<p align="center">
  按一下，应用和终端都到。
</p>

<p align="center">
  <a href="https://gocast.yichenlab.com/zh/"><strong>网站</strong></a> ·
  <a href="#安装"><strong>安装</strong></a> ·
  <a href="https://gocast.yichenlab.com/zh/changelog/"><strong>更新日志</strong></a> ·
  <a href="https://gocast.yichenlab.com/zh/support/"><strong>支持</strong></a>
</p>

<p align="center">
  <a href="https://github.com/xcc3641/gocast/releases/latest"><img alt="最新版本" src="https://img.shields.io/github/v/release/xcc3641/gocast?style=flat-square&label=release"></a>
  <a href="https://github.com/xcc3641/gocast/actions/workflows/ci.yml"><img alt="构建状态" src="https://img.shields.io/github/actions/workflow/status/xcc3641/gocast/ci.yml?branch=main&style=flat-square&label=build"></a>
  <img alt="macOS 13 或更高版本，Apple 芯片" src="https://img.shields.io/badge/macOS-13%2B%20%C2%B7%20Apple%20silicon-black?style=flat-square&logo=apple">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white">
  <a href="LICENSE"><img alt="许可证：Apache 2.0" src="https://img.shields.io/badge/license-Apache%202.0-blue?style=flat-square"></a>
</p>

<p align="center">
  <a href="README.md">English</a> · 简体中文
</p>

<p align="center">
  <img src="docs/images/search-panel-zh-Hans.png" alt="Gocast 的搜索面板，列出最常用的应用和预设" width="720">
</p>

Gocast 是一个 Mac 上的原生小启动器。按 ⌘Space 打开任何应用，按 ⌃\` 让终端从屏幕上方落下来，按 ⌃⌘V 找回拷贝过的东西。锁屏、调音量、把窗口摆到左半屏、随手记一篇笔记，也在同一个搜索框里。任意应用、预设或操作都能设一个快捷键；打算式、单位或汇率，答案直接就在。

没有账号，不收集数据，免费开源。

[看看它能做的全部 →](https://gocast.yichenlab.com/zh/)

## 安装

**一行装好。** 在终端里贴这行，它下载最新版、核对是官方发布的、放进“应用程序”（或 `~/Applications`），然后打开 Gocast。不用管理员密码，系统也不会问你要不要打开。可以先看看[安装脚本](install.sh)。

```sh
curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh
```

卸载：

```sh
curl -fsSL https://github.com/xcc3641/gocast/releases/latest/download/install.sh | sh -s -- --uninstall
```

预设、设置和剪贴板历史会留着。

**Homebrew。** 用 Homebrew 的话：

```sh
brew install xcc3641/tap/gocast
```

装好以后 Gocast 照样自己更新。卸载用 `brew uninstall gocast`，会先退出 Gocast、结束悬浮终端；加上 `--zap` 连预设、设置和历史一起删。iCloud 云盘里的内容不会删。

**磁盘映像。** 想自己拖：到 [Releases](https://github.com/xcc3641/gocast/releases/latest) 下载最新的 `.dmg`，打开后把 Gocast 拖进“应用程序”文件夹。安装包经过 Apple 公证，双击就能打开。

需要 macOS 13 或更高版本，Apple 芯片。系统默认把 ⌘Space 给了聚焦搜索，所以在你关掉聚焦的快捷键之前，Gocast 先用 ⌥⇧Space；[怎么关](https://gocast.yichenlab.com/zh/support/)。

## 命令行

不离开终端也能记笔记、找笔记、开关保持唤醒：

```sh
gocast note "买牛奶"
git diff | gocast note
gocast note search 发票 --json
gocast awake 2h
```

先到设置 › 通用里找到「终端命令 gocast」：右边有「安装」就点一下，写着「已安装」或「已随 Homebrew 安装」就可以直接用。`gocast help` 列出所有命令。它不能删除或覆盖笔记，也读不到剪贴板历史。

## 你的数据

Gocast 只在检查更新（有新版本时会下载）和每天取一次汇率时联网，两样都能关。预设、设置、笔记、剪贴板历史，还有你从搜索里打开过什么、用哪个词打开的（用来把常用的排前面，搜索词只留 17 天），都在 `~/Library/Application Support/com.hugo.gocast/`，默认都不上传。打开 iCloud 同步（试用）后，你选的内容也会放进你自己的 iCloud 云盘：笔记，或者快捷键、设置和终端预设。剪贴板历史、打开记录和环境变量的值不会同步。[隐私政策 →](https://gocast.yichenlab.com/zh/privacy/)

## 参与

发现问题、有想法，欢迎提到 [Issues](https://github.com/xcc3641/gocast/issues)。想从源码构建或提交改动，先看 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 致谢

Gocast 用 [MyGo](https://github.com/egoist/mygo) 写成。终端用的是 [Ghostty](https://ghostty.org) 的 libghostty-vt，拼音搜索用的是 [go-pinyin](https://github.com/mozillazg/go-pinyin)，汇率来自 [Frankfurter](https://frankfurter.dev)。受 Raycast 和 Ghostty 快捷终端的启发，与两者都没有关联。

## 许可证

[Apache License 2.0](LICENSE)。附带的第三方软件见 [NOTICE](NOTICE) 和 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
