# dezirotransito

<img src="assets/icon.png" alt="dezirotransito 应用图标" width="72">

dezirotransito 是 Windows、macOS 和 Linux 上的原生文件中转站。拖进文件或文件夹，松开鼠标切换到目标，再从文件架拖出去。当前文件架在重启后恢复。

[下载 GitHub Releases](https://github.com/qiyuanhuakai/dezirotransito/releases)

## 文件架

- 按住主鼠标键来回摇晃，在光标附近唤出。也可以把文件拖到贴边浮球，或按默认的 `Ctrl+Shift+Space`（macOS 为 `⌘⇧Space`）。
- 单击选择，按 Ctrl／⌘ 添加选择，按 Shift 选择范围。拖动文件行可带走该行或当前选中的项目，也可以按住「拖出全部」。设置中可开启批次标题，直接拖动标题可带走该批。
- `Ctrl/⌘+A` 全选，`Ctrl/⌘+V` 粘贴文件，`Ctrl/⌘+C` 复制文件，`Ctrl/⌘+Shift+C` 复制路径。Delete 或 Backspace 移除所选，`Ctrl/⌘+Z` 撤销，Esc 收起。上下方向键和 Shift 支持键盘选择。
- 文件架显示来源目录、图片缩略图和失效引用。右键可打开所在位置、复制路径或重新定位。重复拖入同一路径时会选中已有项目。
- 文件架记录路径引用。移除、清空或成功拖出后自动移除仅改变文件架记录。取消拖出会保留项目。成功拖出默认保留项目并收起窗口，固定窗口后会保持展开。
- 文件架可拖动边框缩放。缩小后只显示数量，仍可接收文件，也可拖动数字送出整架文件。双击数字展开。标题栏的排列按钮可切换列表、大／中／小图标、按拖入批次堆叠的文件架。点击堆叠可展开其中的项目。
- 文件行右侧可打开所在位置、移出文件；图标视图右上角也可移除。贴边浮球闲置时只露出窄边，停留时展开。设置里的屏幕示意图显示当前停靠位置。
- 左击托盘可切换显示或隐藏，右击打开菜单。Linux 托盘激活手势由桌面面板决定。重复启动会唤出已有实例。登录启动可在设置中开启。

界面采用 MyGo Native 和 deziro-ui，提供平白（FlatWhite）、液态玻璃两种材质，均可选择浅色、深色或跟随系统。桌面提供原生背景材质时，液态玻璃可使用它。 [MyGo](https://github.com/egoist/mygo) · [deziro-ui](https://github.com/qiyuanhuakai/deziro-ui)

## 桌面能力

| 功能 | Windows | macOS | Linux X11 | Linux Wayland |
| --- | --- | --- | --- | --- |
| 文件拖入、拖出和剪贴板 | 支持 | 支持 | 支持 | 支持 |
| 全局快捷键 | 支持 | 支持 | 支持 | 取决于 GlobalShortcuts Portal 后端，需安装桌面入口 |
| 拖拽时摇晃唤出 | 支持 | 使用 CoreGraphics 指针状态 | 通过 X11 指针查询 | 当前不可用 |
| 贴边接收 | 支持 | 支持 | 受窗口管理器层叠策略影响 | 需要支持 layer-shell 的合成器及 `libgtk-layer-shell` |
| 增强复制 | 实验性 | — | — | — |

Linux 安装包依赖 GTK 3。标准 Wayland 窗口可通过应用启动器打开，支持常规文件中转。Sway、Hyprland 等桌面可在系统设置中绑定运行 `dezirotransito`，用桌面的快捷键唤出已有实例。

## Windows 增强复制

在文件架点击底部的「增强复制到文件夹」图标，选择或拖入一个目标文件夹，再开始复制。设置中可启用「资源管理器增强粘贴命令」，在文件夹空白处右键打开。Windows 11 可在「显示更多选项」里找到该命令。它读取系统剪贴板的文件列表，并用当前位置设置目标。

可以选择 Robocopy，或使用 CopyFile2 的内置调度器。进度条显示本轮复制的字节数与速度。Robocopy 的速率根据该进程的写入量估算。任务详情显示完成与跳过的项目，提供取消和重试，重启后可查看最近一次任务。两种后端都支持保留两份或跳过同名项。目标文件会先写入同卷暂存目录，完成后再发布到目标名称。复制遇到链接、目录联接或其他重解析点时会报告错误。普通系统拖放和粘贴由接收应用处理。

## 从源码构建

需要 Go 1.27.3 或更高版本。Linux 运行需要 GTK 3 和可用的图形会话。

```sh
go test ./...
go run .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
mygo build
```

`mygo build -platform windows/amd64` 生成 Windows 安装包和便携压缩包。Linux 提供 Debian 安装包与便携压缩包。macOS 可在系统上运行 `mygo build -platform darwin/universal` 生成通用应用及 DMG。

图标的可编辑源文件为 [assets/icon.svg](assets/icon.svg)。项目采用 GPL-3.0-or-later。 [许可证](LICENSE)
