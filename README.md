# dezirotransito

dezirotransito 是 Windows、macOS 和 Linux 上的文件中转站。把文件拖进文件架，松开鼠标切换窗口，再把它们拖到目标位置。重启后可以接着整理。

[下载最新正式版](https://github.com/qiyuanhuakai/dezirotransito/releases/latest) · [版本记录](CHANGELOG.md)

<img src="docs/screenshots/flatwhite-light-shelf.png" alt="浅色主题下的文件架主界面" width="380">

## 下载安装

| 系统 | AMD64（x86-64） | ARM64 | 安装方式 |
| --- | --- | --- | --- |
| Windows | `amd64.exe` | `arm64.exe` | 运行文件名含 `setup` 的安装器，自动匹配简体中文或英文 |
| macOS | `amd64.dmg`（Intel） | `arm64.dmg`（Apple 芯片） | 打开 DMG，把应用拖入「应用程序」 |
| Debian / Ubuntu | `_amd64.deb` | `_arm64.deb` | `sudo apt install ./下载的文件.deb` |
| Fedora 等 RPM 系统 | `.x86_64.rpm` | `.aarch64.rpm` | `sudo dnf install ./下载的文件.rpm` |
| Arch Linux | `-x86_64.pkg.tar.zst` | `-aarch64.pkg.tar.zst` | `sudo pacman -U ./下载的文件.pkg.tar.zst` |

Arch 用户也可解开 `-aur.src.tar.gz`，进入含 `PKGBUILD` 的目录后运行 `makepkg -si`。

在「设置 → 系统」检查新版或开启自动更新。Linux 官方 DEB、RPM 和 Arch 的 `dezirotransito-bin` 会下载并验证对应安装包，经系统授权后由原包管理器升级。需要 `pkexec` 和桌面 polkit 授权服务，也可继续通过包管理器更新。使用 v0.4.4 或更早版本的 Linux 系统包时，请先从发布页手动升级一次。

## 使用文件架

| 操作 | 怎么做 |
| --- | --- |
| 唤出 | 点击贴边浮球，或按 `Ctrl+Shift+Space`（macOS 为 `⌘⇧Space`）。Windows、macOS 和 X11 也支持拖拽时摇晃唤出。 |
| 选择与拖出 | 单击选中，Ctrl／⌘ 多选，Shift 选范围。从选中行拖出，也可直接拖动「拖出全部」。 |
| 预览 | 选中文件后按空格。可查看图片、代码、PDF 首页、文件夹和压缩包内容。macOS 也可从预览工具栏打开 Quick Look。 |
| 分组 | 右键给所选文件打标签。在右上角打开标签管理，可改名、调整成员或拖出整组。 |
| 定位与打包 | 右键可打开所在位置或重新定位失效引用。操作菜单可复制路径或把所选项目保存为 ZIP。 |
| 自动收纳 | 在「设置 → 文件架」开启后，从文件管理器复制的文件和文件夹会自动加入文件架。 |

### 关联原件或保留副本

普通拖入只关联原件，不占用额外的文件空间。原件改名或移动后，文件架会尝试找回它，标签和批次随之更新。Windows 优先支持本地 NTFS 同卷移动，macOS 使用文件书签，Linux 在原目录内有限查找。跨盘移动、同名替换或磁盘离线时可能需要右键「重新定位…」。

| 需求 | 操作 |
| --- | --- |
| 临时文件稍后会删除 | 右键文件、所选项或批次，选择「保留副本」。等到显示「已保留」和时间后，再删除原件。 |
| 设置默认收纳方式 | 在「设置 → 文件架 → 副本」中，可分别为手动收纳和新建标签开启自动保留。两项默认关闭，不影响已有标签或剪贴板自动收纳。 |
| 查看占用或更换存储目录 | 在「设置 → 文件架 → 副本」查看所有副本的磁盘占用。更换目录只影响新副本。需要搬走旧副本时，选择「迁移已有副本…」，校验并保存成功后旧副本会移入回收站。 |
| 保留某个版本 | 打开、预览和拖出默认使用副本。右键「打开原件」查看来源，选择「更新副本」重新保存。文件夹后续新增的内容不会自动同步。 |
| 新加入标签的文件都要保留 | 在标签管理中开启「自动保留新加入项的副本」。同一条记录的多个标签共用一份副本。 |
| 找回或清理副本 | 在「… → 已保留的副本」中拖出、重新加入文件架或确认移入回收站。清空文件架、移除标签都不会删除副本或原件。 |

副本占用本机存储空间。保存文件夹时会核对内容，遇到链接、特殊文件或检测到改动会提示失败。保存期间请尽量避免编辑文件夹。

### 文件预览

| 内容 | 预览方式 |
| --- | --- |
| 源码、配置和标记 | 按文件名识别语言，提供语法高亮及可选中的源码。SVG 可在图像和代码之间切换。 |
| 文档与数据 | 支持 Markdown 阅读、CSV／TSV 表格、PDF 首页，以及常见 Office、OpenDocument 和 EPUB 文件的内容摘录。文本支持 UTF-8、带 BOM 的 UTF-16 和常见文本文件的 GB18030。 |
| 文件夹与压缩包 | 列表显示类型图标，可逐级浏览。支持 ZIP、7z、RAR、TAR 和常见压缩变体，可直接预览包内受支持的文件。 |

大型文件及列表会截取部分内容。SVG 图像由应用内渲染器绘制，复杂滤镜等效果可在默认应用中查看。

| 快捷键 | 操作 | 快捷键 | 操作 |
| --- | --- | --- | --- |
| Ctrl／⌘ + A | 全选 | Ctrl／⌘ + V | 粘贴文件 |
| Ctrl／⌘ + C | 复制文件 | Ctrl／⌘ + Shift + C | 复制路径 |
| Delete / Backspace | 移除所选 | Ctrl／⌘ + Z | 撤销 |
| 空格 | 预览 | Esc | 收起 |

默认快捷键可在「设置 → 文件架 → 文件架快捷键」修改。静默启动和隐藏托盘图标也在「设置 → 文件架 → 启动与收起」。界面语言在「外观」页，可选简体中文、English 和 Esperanto。

鼠标停在浮球上会沿屏幕边缘展开双层半环，可在「设置 → 唤出 → 贴边接收」关闭。点击内环可选批次和标签，直接拖动内环可送出整组。外环显示文件类型图标，悬停时在半环中央查看文件详情。按 Ctrl（macOS 也可用 ⌘）点击外环可多选或取消选择。拖动已选文件可一起送出，也可扫过多个扇区再向外拖出。滚轮可翻页。

窗口缩窄时先缩小标题栏，空间更小时会进入迷你文件架。双击左上角应用图标可在普通和迷你文件架之间切换。按住中央文件堆叠拖出全部文件，右键打开操作菜单。中央数字显示文件总数，数字和图标随窗口缩放。图标数量上限可在「设置 → 文件架 → 迷你文件架」调整。

### 从文件管理器收纳

| 文件管理器 | 右键菜单 |
| --- | --- |
| Windows 资源管理器 | 发送到 → dezirotransito（Windows 11 可先打开「显示更多选项」） |
| macOS Finder | 服务 → Send to dezirotransito |
| KDE Dolphin | 操作 → 发送到 dezirotransito |
| Xfce Thunar | 发送到 → dezirotransito |
| GNOME 文件 | 脚本 → Send to dezirotransito |

可一次选中多个本地文件或文件夹。Linux 安装后首次打开 dezirotransito 时注册这些入口。

## Windows 文件传输

在文件架底部点击「复制或移动到文件夹」，选择或拖入目标目录，再选择「开始复制」或「移动」。

| 入口 | 用法 |
| --- | --- |
| 快捷目标 | 最近使用的 5 个目录会自动保存，另可固定 4 个。选中文件后，可直接在可用目录旁点击「复制」或「移动」。 |
| 任务历史 | 查看最近 10 批的来源、目标、时间和结果，打开目标位置或复制失败路径。每批最多保留 64 项明细，优先保留失败和需核对的项目。 |

| 传输引擎 | 工作方式 |
| --- | --- |
| 智能并行（默认） | 应用自行调度读写。单个大文件默认使用固定窗口，可在「设置 → 复制」中试用动态请求。 |
| CopyFile2 智能 | 把每个文件交给 Windows 复制，应用安排不同文件的并发。 |
| Robocopy 智能 | 按源目录合批，使用 Windows 自带的 Robocopy 复制。 |

跨卷移动会先复制并校验目标，再清理源文件。移动中断或源文件发生变化时，请在任务详情中核对两端。也可在设置中启用「资源管理器增强粘贴命令」，从目标文件夹的右键菜单发起复制。

## 外观与桌面集成

文件架支持列表、图标和批次堆叠，拖窄窗口可进入迷你模式。在「设置 → 外观 → 界面材质」中可选择平白、液态玻璃、澄湾、折页或科幻（Sci-Fi）。五套主题都支持浅色、深色和跟随系统。

澄湾和液态玻璃分别记住各自的不透明度。澄湾的「背景不透明度」为 100% 时保留主题原有的半透明效果。系统模糊不可用或开启「减少透明度」时，澄湾使用不透明背景。

| 平白 · 深色 | 液态玻璃 · 浅色 |
| --- | --- |
| <img src="docs/screenshots/flatwhite-dark-shelf.png" alt="平白深色文件架" width="300"> | <img src="docs/screenshots/liquid-glass-light-shelf.png" alt="液态玻璃浅色文件架" width="300"> |
| **澄湾（Cove）· 深色** | **折页（Folio）· 浅色** |
| <img src="docs/screenshots/cove-dark-shelf.png" alt="澄湾深色文件架" width="300"> | <img src="docs/screenshots/folio-light-shelf.png" alt="折页浅色文件架" width="300"> |
| **科幻（Sci-Fi）· 浅色** | **科幻（Sci-Fi）· 深色** |
| <img src="docs/screenshots/scifi-light-shelf.png" alt="科幻浅色文件架" width="300"> | <img src="docs/screenshots/scifi-dark-shelf.png" alt="科幻深色文件架" width="300"> |

可在设置中调整贴边浮球位置、登录启动、摇晃灵敏度和后台内存。Linux 需要 GTK 4.14 或更高版本与图形会话。Wayland 的快捷键取决于桌面 Portal，贴边接收需要 layer-shell，也可在桌面设置中绑定 `dezirotransito` 命令。

## 从源码运行

安装 Go 1.27.3 或更高版本，在项目根目录执行：

```sh
go test ./...
go run .
```

Windows 版本已包含编译好的 C 对象。生成简体中文和英文双语安装包可执行 `go run ./.github/packaging build-windows -platform windows/amd64,windows/arm64`。

其他平台的打包命令见[构建工作流](.github/workflows/build.yml)。

## 许可

dezirotransito 自有代码及资源采用 [MIT + NO CLAUDE（MITNC-1.0）](LICENSE)。该许可证对 Anthropic 及相关方设有限制，详见第 2 条。已发布的旧版本沿用各自随附的许可。

界面采用 [Deziro UI MyGo Native v0.10.5](https://github.com/qiyuanhuakai/deziro-ui/tree/v0.10.5/packages/ui-native)。本项目对该模块及五套原创主题选用 MITNC-1.0。第三方组件保留各自的许可，见[第三方许可声明](THIRD-PARTY-LICENSES.txt)。
