<!-- en-overview-added -->
> **English Overview** · *Full Chinese documentation is preserved below.*

# ZeroBook

Fast pocket e-book & comic reader for **M5Stack CardputerZero** supporting 20+ formats, CJK typography, and LAN upload.

- **Hardware / Platform**: M5Stack CardputerZero (ARM64 Linux, 320×170)
- **Author**: [Hebian (`wwhebian-sudo`)](https://github.com/wwhebian-sudo)

---

# ZeroBook 口袋阅读

专为 **M5Stack CardputerZero**（`320×170` 屏幕 + 46 键实体键盘）打造的极简、高速、低内存口袋电子书与漫画阅读器。

使用纯 **Go** 交叉编译为单个静态 `linux/arm64` 二进制，直写 `/dev/fb0` 与直读 `/dev/input/cardputer-zero-internal`（`tca8418c`），**无需 X11/Wayland 桌面，实测启动内存仅 ~13.6 MB**。

## 界面预览

| 夜间暗黑阅读 (14px Noto Sans CJK) | 书架与进度条 |
| :---: | :---: |
| ![Reader](screenshots/01_reader_dark.png) | ![Shelf](screenshots/02_shelf.png) |

| 实时预览主题选择器 | 局域网传书 |
| :---: | :---: |
| ![Themes](screenshots/03_themes.png) | ![Upload](screenshots/04_upload.png) |

## 核心特性

- **极速低内存**：`syscall.Mmap` 只读映射系统字库、`FastMeasurer` 仅测字宽不提前光栅化、分页索引磁盘缓存（`~/.config/zerobook/cache/*.gob`），1.8 MB 长篇小说第二次打开秒进。
- **20+ 格式支持**：
  - **电子书**：`.epub`（支持封面缩略图 & 内嵌插图）、`.mobi` / `.azw` / `.azw3` / `.prc`（非 DRM PalmDOC）、`.fb2` / `.fb2.zip`、`.pdf`（调用系统 `pdftotext` 提取中文）
  - **文档 / 网页**：`.docx`、`.rtf`、`.html` / `.htm` / `.xhtml`
  - **纯文本**：`.txt` / `.text` / `.md` / `.markdown` / `.rst` / `.log`（自动识别 `UTF-8` / `BOM` / `GBK` / `GB18030`）
  - **漫画 / 图集**：`.cbz` / `.zip`（内置 JPG/PNG/GIF/WebP/BMP 阅读器 + 后台预解码下一页）、`.cbr` / `.rar` / `.7z`（调用系统 `7z`）
- **中文排版**：标点避头尾、段落首行缩进、章节正则自动识别、切换字号保持当前阅读位置。
- **4 套主题实时预览**：夜间暗黑（默认）、墨水纸白、羊皮暖黄、赛博终端。
- **双字体 & 双渲染**：黑体（Noto Sans CJK SC）/ 宋体（Noto Serif CJK SC，按需懒加载），平滑抗锯齿 / 1-bit 点阵风一键切换。
- **实用功能**：局域网拖拽传书（`:8080`）、书签、目录跳转、百分比跳转（`G`）、全文搜索（`/`）、屏幕背光亮度调节（`L`）、自动翻页（`A`）。

## 按键说明（适配 CardputerZero 官方 `F/X/Z/C` 方向键）

| 分类 | 按键 | 功能 |
|---|---|---|
| 方向 / 翻页 | `Z` / `←` / `PageUp` | 上一页 |
| | `C` / `→` / `PageDown` / `Space` | 下一页 |
| | `F` / `↑` | 上移 / 上一页 |
| | `X` / `↓` | 下移 / 下一页 |
| | `Home` / `End` | 首页 / 末页 |
| | `Enter` | 确认 / 打开（阅读时翻下一页） |
| | `Esc` / `Q` / `Backspace` | 返回 / 退出（自动保存进度） |
| 阅读功能 | `D` | 章节目录 |
| | `B` / `M` | 书签列表 / 当前页加减书签 |
| | `G` / `/` | 百分比跳转 / 全文搜索 |
| | `S` / `N` / `P` | 字号 `12/14/16` / 黑体宋体 / 1-bit 点阵 |
| | `T` / `L` | 实时主题选择器 / 屏幕背光亮度 |
| | `I` | 查看当前页 EPUB 内嵌插图 |
| | `A` / `[` `]` | 自动翻页开关 / 调整行间距 |
| 书架 / 通用 | `U` / `R` / `H` | 局域网传书 / 刷新书架 / 快捷键速查 |

## 安装

### 方式 1：`.deb` 安装包（推荐）
从 [Releases](https://github.com/wwhebian-sudo/ZeroBook/releases) 下载 `zerobook_1.0.0_arm64.deb`：

```bash
sudo dpkg -i zerobook_1.0.0_arm64.deb
```

### 方式 2：从源码交叉编译（Windows / macOS / Linux）

```bash
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o zerobook .
```

书库默认目录为 `~/Books/`，也可以打开 ZeroBook 后按 `U` 通过手机或电脑浏览器直接拖拽传书。

## License

[MIT](LICENSE)
