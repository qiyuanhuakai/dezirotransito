# dezirotransito

<img src="assets/icon.png" alt="dezirotransito 应用图标" width="64">

把文件或文件夹拖进文件架，松开鼠标切换窗口，再把文件拖到目标位置。文件架记录的是路径，重启后仍可接着用。

[下载最新正式版](https://github.com/qiyuanhuakai/dezirotransito/releases/latest) · [版本记录](CHANGELOG.md) · [Windows 传输实测](benchmarks/windows-parallel/README.md)

## 下载与安装

| 系统 | AMD64（x86-64） | ARM64 | 安装方式 |
| --- | --- | --- | --- |
| Windows | 安装器名含 `amd64` | 安装器名含 `arm64` | 运行 `setup` EXE |
| macOS | Intel 版 DMG | Apple 芯片版 DMG | 打开磁盘映像，将应用拖入「应用程序」 |
| Debian / Ubuntu | `_amd64.deb` | `_arm64.deb` | `sudo apt install ./下载的文件.deb` |
| Fedora 等 RPM 系统 | `.x86_64.rpm` | `.aarch64.rpm` | `sudo dnf install ./下载的文件.rpm` |
| Arch Linux | `-x86_64.pkg.tar.zst` | `-aarch64.pkg.tar.zst` | `sudo pacman -U ./下载的文件.pkg.tar.zst` |

Arch 发布另附 AUR 构建配方。解开 `-aur.src.tar.gz`，进入含 `PKGBUILD` 的目录，运行 `makepkg -si` 即可从相应架构的发布文件构建安装包。

<img src="docs/screenshots/flatwhite-light-shelf.png" alt="浅色主题下的文件架主界面" width="380">

## 使用文件架

| 要做什么 | 操作 |
| --- | --- |
| 唤出 | 拖到贴边浮球、按住主鼠标键来回摇晃，或按 `Ctrl+Shift+Space`（macOS 为 `⌘⇧Space`）。 |
| 选择 | 单击选中。Ctrl／⌘ 可多选，Shift 可选范围。方向键移动选择，配合 Shift 可扩选。 |
| 拖出 | 拖动选中行、批次标题，或按住「拖出全部」。成功后默认保留项目并收起，取消拖出会保留项目。 |
| 分组 | 右键「给所选文件打标签」。右上角标签管理可改名、增删成员、拖出整组或部分文件。标签跨重启保留。 |
| 管理路径 | 右键打开所在位置、复制路径或重新定位失效引用。重复拖入同一路径会选中已有项目。 |
| 打包 | 操作菜单可将所选项目保存为 ZIP，也可把生成的归档加入文件架。归档保存在配置目录的 `archives` 下。 |

文件架中的移除、清空和撤销只改变路径记录。需要移动磁盘上的文件时，请使用 Windows 的「移动」操作。

### 快捷键与预览

| 快捷键 | 操作 | 快捷键 | 操作 |
| --- | --- | --- | --- |
| Ctrl／⌘ + A | 全选 | Ctrl／⌘ + V | 粘贴文件 |
| Ctrl／⌘ + C | 复制文件 | Ctrl／⌘ + Shift + C | 逐行复制路径 |
| Delete / Backspace | 移除所选 | Ctrl／⌘ + Z | 撤销 |
| 空格 | 预览所选 | Esc | 收起文件架 |

macOS 优先使用 Quick Look。内置预览支持图片（含 BMP、TIFF）、UTF-8 文本、文件夹、PDF 首页、ZIP／EPUB 目录，以及常见 Office 和 OpenDocument 文档的文本摘录。

### 外观与布局

| 设置 | 可选项或行为 |
| --- | --- |
| 材质 | 平白、液态玻璃均支持浅色、深色及跟随系统。玻璃底色透明度可调，Windows 和 macOS 可开启磨砂。 |
| 字体 | 在「外观 → 字体」搜索本机字体，或选择「跟随主题」。 |
| 排列 | 内容、单行列表、大／中／小图标或按拖入批次堆叠。点击堆叠可展开该批文件。 |
| 迷你模式 | 拖窄窗口时标题依次缩为 DT 和文件数。再缩窄会隐藏列表，仍可拖入或拖出整架。点击展开或双击数量恢复。 |
| 贴边与收起 | 滑杆调节浮球在屏幕边缘的位置。关闭「保持展开」后，窗口失焦会自动收起。 |

<details>
<summary>查看四种主题下的文件架与外观设置</summary>

| 主题 | 主界面 | 设置界面 |
| --- | --- | --- |
| 平白 · 浅色 | <a href="docs/screenshots/flatwhite-light-shelf.png"><img src="docs/screenshots/flatwhite-light-shelf.png" alt="平白 · 浅色 · 主界面" width="300"></a> | <a href="docs/screenshots/flatwhite-light-settings.png"><img src="docs/screenshots/flatwhite-light-settings.png" alt="平白 · 浅色 · 外观设置" width="320"></a> |
| 平白 · 深色 | <a href="docs/screenshots/flatwhite-dark-shelf.png"><img src="docs/screenshots/flatwhite-dark-shelf.png" alt="平白 · 深色 · 主界面" width="300"></a> | <a href="docs/screenshots/flatwhite-dark-settings.png"><img src="docs/screenshots/flatwhite-dark-settings.png" alt="平白 · 深色 · 外观设置" width="320"></a> |
| 液态玻璃 · 浅色 | <a href="docs/screenshots/liquid-glass-light-shelf.png"><img src="docs/screenshots/liquid-glass-light-shelf.png" alt="液态玻璃 · 浅色 · 主界面" width="300"></a> | <a href="docs/screenshots/liquid-glass-light-settings.png"><img src="docs/screenshots/liquid-glass-light-settings.png" alt="液态玻璃 · 浅色 · 外观设置" width="320"></a> |
| 液态玻璃 · 深色 | <a href="docs/screenshots/liquid-glass-dark-shelf.png"><img src="docs/screenshots/liquid-glass-dark-shelf.png" alt="液态玻璃 · 深色 · 主界面" width="300"></a> | <a href="docs/screenshots/liquid-glass-dark-settings.png"><img src="docs/screenshots/liquid-glass-dark-settings.png" alt="液态玻璃 · 深色 · 外观设置" width="320"></a> |

液态玻璃截图使用示例背景。界面使用 [MyGo Native](https://github.com/egoist/mygo) 和 [deziro-ui](https://github.com/qiyuanhuakai/deziro-ui)。

</details>

## Windows 文件传输

1. 点击文件架底部的「复制或移动到文件夹」，选择或拖入目标目录。
2. 在「传输引擎」下拉栏选择引擎，点击「开始复制」或「移动」。
3. 在最近任务中查看目标、运行时间和失败项目。重试会累计实际运行耗时。

也可在设置中启用「资源管理器增强粘贴命令」。复制文件后，在目标目录空白处右键执行。Windows 11 可在「显示更多选项」中找到它。

| 引擎 | 单个文件如何传输 | 多个文件如何调度 |
| --- | --- | --- |
| 智能并行（默认） | C 核心同步复制小文件，普通文件从 8 MiB 起使用异步读写与 IOCP。可选内核分块。 | Go 按数据量和磁盘特性分配并发。报告寻道惩罚的卷，批量最多同时处理四项，其中最多一个大文件。 |
| CopyFile2 智能 | 每个普通文件完整提交给 Windows 一次。 | 根据处理器和目标卷限制文件并发，大文件单独限流。混合多选尽早启动大文件，也为小文件留出名额。 |
| Robocopy 智能 | 单棵目录树交给一个 Robocopy 进程。 | 按源目录合批，最多同时运行四个进程，按负载分配 `/MT`。小文件批次失败时可拆分重试。 |

三种引擎都先暂存再发布。选择「重命名」时，同名项目可并行传输，再按选择顺序确定最终名称。

### 单个大文件怎样选窗口？

「设置 → 复制 → 智能并行引擎」可切换固定窗口和动态请求。下表的动态配置适用于单独复制普通文件到快速本地 NTFS 卷。

| 配置 | 实际请求 |
| --- | --- |
| 独立 IOCP，固定窗口（默认） | 普通大文件使用 4 个 4 MiB 请求，合计 16 MiB。 |
| 独立 IOCP，动态，2 至不足 8 GiB | 用文件自身的数据比较 4 MiB × 4 和 2 MiB × 8。 |
| 独立 IOCP，动态，至少 8 GiB | 缓冲池空闲时比较 4 MiB × 4 与 16 MiB × 4。持续传输变慢时重新测量。 |
| 内核分块 | 使用 `NtCopyFileChunk`。窗口可选 64 MiB、256 MiB、512 MiB、1 GiB 或自动上探，每个任务最多一个文件使用扩展窗口。 |

同卷热源、10 GiB 普通 NTFS 文件的八轮对照中，动态调度有三轮快于原固定窗口，两轮快于 CopyFile2。[完整数据及复测方法](benchmarks/windows-parallel/dense-iocp.md)

<details>
<summary>稀疏文件、零区段与批量调度</summary>

- 独立 IOCP 直接复用读缓冲写入，进程内各流合计最多借用 256 MiB。本地 NTFS 上单独复制至少 64 MiB 的普通文件时，主体可无缓冲写入，未对齐尾部单独处理。[请求大小与稀疏区段](benchmarks/windows-parallel/iocp-window.md)
- 引擎会尝试同卷块克隆，稀疏文件按已分配区段复制。普通文件中的零区段经过完整验证，且确认目标对应范围读作零后，可省去写入。[动态请求与 SIMD 校验](benchmarks/windows-parallel/dynamic-iocp.md)
- 快速卷上的智能并行和 CopyFile2 会从长队列两端查找大文件。Robocopy 处理至少八组独立项目时，会将至少 32 MiB 的文件单独成批。[混合任务](benchmarks/windows-parallel/tail-latency.md) · [批量并发](benchmarks/windows-parallel/wide-queues.md) · [罕见输入](benchmarks/windows-parallel/rare-cases.md) · [三种引擎的大文件对照](benchmarks/windows-parallel/large-requests.md)

</details>

### 移动文件

| 情况 | 行为 |
| --- | --- |
| 同卷移动 | 使用无覆盖重命名。 |
| 跨卷移动 | 发布目标后回读，逐项核对源身份、内容和备用数据流，再清理已核对的源项目。 |
| 中断或源变化 | 任务详情列出已发布目标和待检查的源项目。异常退出后请先核对两端。 |

复制和跨卷移动在遍历目录时拒绝重解析点。

## 桌面支持

| 功能 | Windows | macOS | Linux X11 | Linux Wayland |
| --- | --- | --- | --- | --- |
| 文件拖入、拖出和剪贴板 | 支持 | 支持 | 支持 | 支持 |
| 全局快捷键 | 支持 | 支持 | 支持 | 取决于 GlobalShortcuts Portal 后端，需安装桌面入口 |
| 拖拽时摇晃唤出 | 支持 | 使用 CoreGraphics 指针状态 | 通过 X11 指针查询 | 当前不可用 |
| 贴边接收 | 支持 | 支持 | 受窗口管理器层叠策略影响 | 需要支持 layer-shell 的合成器及 `libgtk-layer-shell` |
| 增强复制 | 实验性 | — | — | — |

Linux 需要 GTK 3 和图形会话。Wayland 上可通过启动器打开文件架，在 Sway、Hyprland 等桌面也可自行绑定 `dezirotransito` 命令。拖拽进入浮球时可唤出文件架。[Wayland 拖放协议](https://wayland.freedesktop.org/docs/book/Protocol.html#drag-and-drop)

## 后台、唤出与更新

| 入口 | 设置 |
| --- | --- |
| 文件架 | 开启「复制文件时自动收纳」，从文件管理器复制文件或文件夹时，后台记录路径并保留当前选择。 |
| 唤出 | 可设置摇晃距离、折返次数、识别时限和冷却。Windows、macOS 和 X11 支持应用白名单或黑名单，macOS 可用 Bundle ID，X11 可用可执行文件路径或命令。 |
| 托盘 | 左击切换文件架，右击打开菜单。Linux 激活手势由桌面面板决定。重复启动会唤出已有实例，可开启登录启动。 |
| 系统 → 后台内存 | 隐藏 15 秒后释放缩略图缓存。可设置空闲后销毁渲染器，默认 300 秒，唤出时重建。复制任务和后台收纳继续运行。 |
| Windows 后台内存 | 可选隐藏 5 秒后裁切工作集，可能增加后续缺页。切换软件渲染需重启。 |
| 应用更新 | 可自更新的安装启动时及每 12 小时检查新版。支持手动或自动安装，下载经 Ed25519 验签。复制期间无法从更新面板重启。系统包管理器维护的安装随包管理器更新。 |
| 反馈与重置 | 版本号旁可打开 GitHub 问题反馈或恢复初始设置。文件架、标签与复制记录将保留。 |

v0.2.0 用户需要先手动安装支持应用内更新的版本。

## 从源码运行

需要 Go 1.27.3 或更高版本。

```sh
go test ./...
go run .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
mygo build
```

Windows amd64／arm64 的 C 对象已随源码提供，日常构建支持 `CGO_ENABLED=0`。修改 C 核心后，用 Zig 0.14.1 和 Python 运行 `go generate ./internal/wincopy` 重新生成对象。

[构建工作流](.github/workflows/build.yml) · [标签发布工作流](.github/workflows/release.yml) · [可编辑图标](assets/icon.svg) · [GPL-3.0-or-later 许可证](LICENSE)
