# Skyloom

<p align="center">
  <strong>一款基于 Go 与 Wails 构建的 Windows 智能动态壁纸桌面工具</strong><br>
  支持日出日落天色演算、实时雨雪天气联动、整点精准时间表与 Windows 原生平滑淡入淡出过渡
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.22+-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go Version" />
  <img src="https://img.shields.io/badge/Wails-v2-DF0000?style=flat-square" alt="Wails v2" />
  <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11-0078D6?style=flat-square&logo=windows&logoColor=white" alt="Platform" />
  <img src="https://img.shields.io/badge/License-MIT-22C55E?style=flat-square" alt="License" />
</p>

---

## 核心特性

- **双模式智能切换**
  - **日出日落 + 天气联动**：基于所在城市经纬度自动计算当日日出与日落时间，动态划分 **黎明、白天、黄昏、夜晚** 四个时段；开启「雨雪优先」后，遇到降雨或降雪天气自动切换对应气象壁纸。
  - **自定义时间表**：支持自由增删任意时间节点，后台通过高精度定时器对齐至目标分钟的 `00` 秒准点触发，零网络阻塞、零延迟切换。
- **Windows 原生平滑过渡**
  - 底层调用 Windows `IDesktopWallpaper` COM 接口（内置 `SystemParametersInfoW` 自动回退），触发 DWM 原生淡入淡出过渡效果，告别生硬闪切。
- **纯净零子进程定位**
  - 内置全国省、地级市及县级市坐标库，支持关键词模糊检索；一键「自动定位」采用纯 Go HTTPS 直连国内归属地节点（绕过系统代理干扰），不拉起 PowerShell 等外部子进程，避免安全软件误报。
- **暗色液态玻璃交互界面**
  - 采用深海曜石蓝（Obsidian Blue）毛玻璃视觉设计，全套定制下拉菜单、数字步进器与 24 小时制双列时间选择器，统一深色交互质感。
- **轻量常驻与静默自启**
  - 关闭主窗口后自动最小化至系统托盘常驻运行，支持 `--silent` 参数开机静默启动，后台资源占用极低。

## 界面预览

[主界面预览](docs/screenshots/preview.png)

## 技术栈

- **后端核心**：Go、`Wails v2`、`golang.org/x/sys/windows`（Win32 API / COM / 注册表自启）
- **系统托盘**：`github.com/energye/systray`（独立 OS 线程消息循环）
- **气象数据**：[Open-Meteo API](https://open-meteo.com/)（免密钥获取实时气温、天气代码与日出日落时刻）
- **前端界面**：原生 HTML5 / CSS3（Backdrop Filter 毛玻璃）/ Vanilla JavaScript

## 快速开始

### 1. 直接使用（推荐）

1. 前往 [Releases](https://github.com/liyuhang90/AutoWallpaper/releases) 页面下载最新版本的 `autowallpaper.exe`。
2. 双击运行即可在程序同级目录自动生成 `config.json` 配置文件。
3. 选择城市（或点击「自动定位」），为各个时段绑定本地壁纸图片，点击 **保存并立即应用**。

### 2. 从源码构建

#### 环境要求
- Go 1.22 或更高版本
- Node.js 18+
- Wails CLI v2：
  ```bash
  go install [github.com/wailsapp/wails/v2/cmd/wails@latest](https://github.com/wailsapp/wails/v2/cmd/wails@latest)