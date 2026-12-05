# dezirotransito

<img src="assets/icon.png" alt="dezirotransito 应用图标" width="72">

dezirotransito 是 Windows、macOS 和 Linux 上的原生文件中转站。拖进文件或文件夹，松开鼠标切换到目标，再从文件架拖出去。当前文件架在重启后恢复。

[下载 GitHub Releases](https://github.com/qiyuanhuakai/dezirotransito/releases)

## 界面截图

设置截图打开「外观」页，液态玻璃使用示例背景。

| 主题 | 主界面 | 设置界面 |
| --- | --- | --- |
| 平白 · 浅色 | <a href="docs/screenshots/flatwhite-light-shelf.png"><img src="docs/screenshots/flatwhite-light-shelf.png" alt="平白 · 浅色 · 主界面" width="300"></a> | <a href="docs/screenshots/flatwhite-light-settings.png"><img src="docs/screenshots/flatwhite-light-settings.png" alt="平白 · 浅色 · 外观设置" width="320"></a> |
| 平白 · 深色 | <a href="docs/screenshots/flatwhite-dark-shelf.png"><img src="docs/screenshots/flatwhite-dark-shelf.png" alt="平白 · 深色 · 主界面" width="300"></a> | <a href="docs/screenshots/flatwhite-dark-settings.png"><img src="docs/screenshots/flatwhite-dark-settings.png" alt="平白 · 深色 · 外观设置" width="320"></a> |
| 液态玻璃 · 浅色 | <a href="docs/screenshots/liquid-glass-light-shelf.png"><img src="docs/screenshots/liquid-glass-light-shelf.png" alt="液态玻璃 · 浅色 · 主界面" width="300"></a> | <a href="docs/screenshots/liquid-glass-light-settings.png"><img src="docs/screenshots/liquid-glass-light-settings.png" alt="液态玻璃 · 浅色 · 外观设置" width="320"></a> |
| 液态玻璃 · 深色 | <a href="docs/screenshots/liquid-glass-dark-shelf.png"><img src="docs/screenshots/liquid-glass-dark-shelf.png" alt="液态玻璃 · 深色 · 主界面" width="300"></a> | <a href="docs/screenshots/liquid-glass-dark-settings.png"><img src="docs/screenshots/liquid-glass-dark-settings.png" alt="液态玻璃 · 深色 · 外观设置" width="320"></a> |

## 文件架

- 按住主鼠标键来回摇晃，在光标附近唤出。「设置 → 唤出 → 摇晃参数」可调节单程距离、折返次数、识别时限和触发后冷却。Windows、macOS 和 Linux X11 可从当前桌面窗口、应用文件或手动输入添加应用，配置摇晃唤出的白名单或黑名单。Linux X11 可输入实际可执行文件的路径或命令，macOS 支持 Bundle ID。也可以把文件拖到贴边浮球，或按默认的 `Ctrl+Shift+Space`（macOS 为 `⌘⇧Space`）。
- 单击选择，按 Ctrl／⌘ 添加选择，按 Shift 选择范围。拖动文件行可带走该行或当前选中的项目，也可以按住「拖出全部」。设置中可开启批次标题，直接拖动标题可带走该批。
- `Ctrl/⌘+A` 全选，`Ctrl/⌘+V` 粘贴文件，`Ctrl/⌘+C` 复制文件，`Ctrl/⌘+Shift+C` 复制路径。Delete 或 Backspace 移除所选，`Ctrl/⌘+Z` 撤销，Esc 收起。上下方向键和 Shift 支持键盘选择。空格预览选中的项目，macOS 优先使用 Quick Look。内置预览支持图片（含 BMP 和 TIFF）、UTF-8 文本、文件夹、首张 PDF 页面、ZIP/EPUB 清单，以及常见 Office 和 OpenDocument 文件的文本摘录。
- 文件架显示来源目录、图片缩略图和失效引用。右键可打开所在位置、复制路径或重新定位。重复拖入同一路径时会选中已有项目。
- 文件架记录路径引用。移除、清空或成功拖出后自动移除仅改变文件架记录。取消拖出会保留项目。成功拖出默认保留项目并收起窗口。关闭「保持展开」后，文件架失去焦点时自动收起。
- 文件架可拖动边框缩放。缩窄时标题依次显示完整名称、DT 和文件数量。文件数量与原尺寸按钮仍放不下时，自动切换为迷你模式。迷你模式保留数量和操作图标，隐藏文件列表与详情。仍可拖入文件、按住「拖出全部」图标送出整架，点击展开或双击数量恢复。标题栏的排列按钮可切换内容、单行列表、大／中／小图标、按拖入批次堆叠的文件架。点击堆叠可展开其中的项目。
- 文件行和图标可用默认应用打开。右键菜单可删除整个批次，撤销可恢复文件架引用。文件架操作菜单支持复制所选文件路径（每行一个）和将所选项目保存为 ZIP。也可直接将压缩包加入文件架，生成的文件保存在应用配置目录的 archives 子目录。贴边浮球闲置时只露出窄边，停留时展开。设置里的滑杆可以沿当前边缘调整位置，示意图同步显示。
- 在文件或所选文件的菜单中选择「给所选文件打标签」，可把它们加入新建或现有标签。点击文件架右上角的标签图标，便可改名、增删组内文件、删除标签，或把整组重新加入文件架。拖动「拖出整个标签」图标可送出整组，按 Ctrl／⌘ 或 Shift 多选后可从任一所选行拖出。同一文件可以归入多个标签，标签跨重启保留。
- 左击托盘可切换显示或隐藏，右击打开菜单。Linux 托盘激活手势由桌面面板决定。重复启动会唤出已有实例。登录启动可在设置中开启。

界面采用 MyGo Native 和 deziro-ui，提供平白（FlatWhite）、液态玻璃两种材质，均可选择浅色、深色或跟随系统。平白使用预设的不透明底色。液态玻璃可在设置中调整底色不透明度，Windows 和 macOS 可另行开启磨砂背景。弹出菜单保留独立底色。「外观 → 字体」可搜索本机字体，选择「跟随主题」恢复默认。 [MyGo](https://github.com/egoist/mygo) · [deziro-ui](https://github.com/qiyuanhuakai/deziro-ui)

## 自动收纳、后台与更新

- 在「设置 → 文件架」打开「复制文件时自动收纳」，从文件管理器复制文件或文件夹时会自动记录路径，后台收纳保留当前选择和窗口位置。文件图标显示扩展名。
- 文件架隐藏 15 秒后释放缩略图缓存和闲置的边缘窗口。可在「设置 → 系统」开启空闲后销毁文件架渲染器，输入等待秒数即自动保存，默认为 300 秒。设置低于 15 秒时，缓存随渲染器一起释放。唤出时自动重建，文件引用、后台收纳和当前复制任务继续保留。MyGo Native 的主窗口在应用进程内渲染。Windows 可在系统设置里启用工作集裁切。开启后在文件架隐藏 5 秒时执行一次，减少驻留页的同时可能增加缺页。软件渲染可减少 GPU 相关内存，重启后生效。
- 可自更新的安装包启动后和每 12 小时检查 GitHub 发布。可以手动安装，也可以开启自动安装；设置页显示更新下载的字节数和进度。下载包经 Ed25519 签名验证后可重启应用启用。复制进行中不能通过更新面板重启。系统包管理器维护的只读安装可使用包管理器或发布页更新。v0.2.0 用户需手动安装 v0.2.1 才能启用更新。

- 「设置 → 系统」在版本号的右侧提供 GitHub 问题反馈和恢复初始设置。恢复设置会保留文件架、文件标签与复制记录。

## 桌面能力

| 功能 | Windows | macOS | Linux X11 | Linux Wayland |
| --- | --- | --- | --- | --- |
| 文件拖入、拖出和剪贴板 | 支持 | 支持 | 支持 | 支持 |
| 全局快捷键 | 支持 | 支持 | 支持 | 取决于 GlobalShortcuts Portal 后端，需安装桌面入口 |
| 拖拽时摇晃唤出 | 支持 | 使用 CoreGraphics 指针状态 | 通过 X11 指针查询 | 当前不可用 |
| 贴边接收 | 支持 | 支持 | 受窗口管理器层叠策略影响 | 需要支持 layer-shell 的合成器及 `libgtk-layer-shell` |
| 增强复制 | 实验性 | — | — | — |

Linux 安装包依赖 GTK 3。标准 Wayland 窗口可通过应用启动器打开，支持常规文件中转。Sway、Hyprland 等桌面可在系统设置中绑定运行 `dezirotransito`，用桌面的快捷键唤出已有实例。

Wayland 的拖放事件会在指针进入接收表面后送达。贴边入口可以在拖拽进入浮球时唤出文件架。跨应用拖拽时在任意位置识别摇晃，需要合成器侧的输入集成。 [Wayland 拖放协议](https://wayland.freedesktop.org/docs/book/Protocol.html#drag-and-drop)

## Windows 文件传输

在文件架点击底部的「复制或移动到文件夹」图标，选择或拖入一个目标文件夹。可在「传输引擎」下拉栏选择复制引擎，再点击「开始复制」或「移动」。设置中可启用「资源管理器增强粘贴命令」，在文件夹空白处右键打开。Windows 11 可在「显示更多选项」里找到该命令。它读取系统剪贴板的文件列表，并用当前位置设置目标。

默认的「智能并行」引擎由 Go 调度文件，由 C 传输数据和比对跨卷移动的内容。普通文件从 8 MiB 起使用异步 ReadFile / WriteFile 和 I/O 完成端口（IOCP），小文件同步读写。读完的缓冲区直接用于写入，所有并行流合计最多借用 256 MiB 对齐缓冲区。本地文件按数据段大小选择请求尺寸，碎片化稀疏文件可以并行复制已分配区段。「单个大文件」默认使用固定窗口。在「设置 → 复制 → 智能并行引擎」选择「动态请求」后，单独复制至少 2 GiB 的普通文件到快速本地 NTFS 卷时，引擎会用文件本身的数据比较两种配置，再决定后续请求大小。在 2 至不足 8 GiB 时比较 4 MiB × 4 和 2 MiB × 8。对至少 8 GiB 的数据段，缓冲池空闲时可借用 64 MiB，比较 4 MiB × 4 和 16 MiB × 4。持续传输变慢时会重新测量。[10 GiB 普通 NTFS 文件实测](benchmarks/windows-parallel/dense-iocp.md) · [请求大小与稀疏区段实测](benchmarks/windows-parallel/iocp-window.md)

本地 NTFS 上单独复制至少 64 MiB 的普通文件时，可对目标使用无缓冲写入，末尾未对齐的字节单独写入。引擎仍会尝试同卷块克隆、按稀疏区段复制，以及验证长零区段后省去对应写入。对多段零数据，引擎可用 SIMD 检查完整的读缓冲区，确认目标对应区段已读作零后省去写入。设置中的「内核分块」可切回 NtCopyFileChunk。[动态请求与 SIMD 实测](benchmarks/windows-parallel/dynamic-iocp.md)

「CopyFile2 智能」把每个文件完整交给 Windows。遇到多选或目录时，它根据可用逻辑处理器和目标卷选择独立的文件并发上限，并单独限流大文件。单个普通文件只提交一次。快速目标盘上的混合多选会优先启动一批大文件，并让小文件尽早获得复制机会。之前保存的引擎设置和重试任务继续生效。

快速本地卷上的任务按工作负载调度。智能并行和 CopyFile2 在长队列两端查找较大的文件，优先启动耗时可能较长的复制。大量独立小文件、目录树、纯大文件和混合多选分别使用不同的并发上限。单个 GiB 级文件也能按偏移并行，在途请求统一写入同一个暂存文件。使用「内核分块」时，在「设置 → 复制 → 大文件在途窗口上限」中可选择默认的 64 MiB、256 MiB、512 MiB、1 GiB 或自动上探。每个任务至多一个文件使用扩展窗口，其他文件继续复制。[长尾调度实测](benchmarks/windows-parallel/tail-latency.md) · [批量调度实测](benchmarks/windows-parallel/wide-queues.md) · [单次请求大小与三引擎大文件实测](benchmarks/windows-parallel/large-requests.md)

「Robocopy 智能」按源目录合并散文件。选择至少八组独立项目时，32 MiB 及以上的文件单独成批，小文件可以同时复制。可用逻辑处理器、独立批次数、文件数和平均大小共同决定每个进程的 /MT。单棵目录树交给一个进程，多个独立批次最多可由四个进程同时复制。遇到成员复制失败的小文件批次，调度器可拆成两组重试，逐步隔离故障文件。

独立 IOCP、CopyFile2 和 Robocopy 在选择「重命名」时，会并行暂存来自不同目录的同名项目，按选择顺序确定最终名称。前一个源读取失败时，下一个仍可使用第一个空闲名称。[罕见输入与独立读写管线实测](benchmarks/windows-parallel/rare-cases.md)

自写引擎按页枚举目录。目标卷报告寻道惩罚时，批量任务最多同时处理四个项目，其中最多一个大文件。对于中间有大片零的本地 NTFS 普通文件，C 核心会完整校验候选区段，只在确认暂存文件对应区域读作零时省去写入。三种引擎都先暂存再发布。最近任务显示实际运行耗时，重试会继续累计。

同卷移动使用无覆盖重命名。跨卷移动在目标发布后回读目标，逐项核对源身份、文件内容和备用数据流，再清理已核对的源项目。已发布的目标可在任务详情中查看。源已变化、校验失败或清理被取消时，详情会提示检查剩余源项目。移动中异常退出后，请核对两端，再选择需要移动的项目。复制和跨卷移动在遍历时拒绝重解析点。

[Windows 并行传输基准与复测命令](benchmarks/windows-parallel/README.md)

## 从源码构建

需要 Go 1.27.3 或更高版本。Windows amd64 和 arm64 的 C 对象已随源码提供，日常构建支持 `CGO_ENABLED=0`。修改 C 源码后，用 Zig 0.14.1 和 Python 运行 `go generate ./internal/wincopy` 重新编译两种架构。Linux 运行需要 GTK 3 和可用的图形会话。

```sh
go test ./...
go run .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
mygo build
```

`mygo build -platform windows/amd64` 生成 Windows 安装包和便携压缩包。Linux 提供 Debian 安装包与便携压缩包。macOS 可在系统上运行 `mygo build -platform darwin/universal` 生成通用应用及 DMG。

图标的可编辑源文件为 [assets/icon.svg](assets/icon.svg)。项目采用 GPL-3.0-or-later。 [许可证](LICENSE)
