# Windows 并行传输基准

在 Windows 工作树根目录运行以下命令。基准会创建临时源和独立目标，结束后由 Go 测试框架清理。

```powershell
go test -run '^$' -bench BenchmarkTransfer -benchtime=1x -count=5 .
```

下表为 Windows 11、本机 C 盘 NTFS、Core Ultra 9 275HX、Go 1.27.4 的一次五轮复测。单位为毫秒，取中位数。每次先预读源，计时到任务返回，随后逐字节校验，未追加目标刷新。按方法分组运行，整机负载未固定。「固定」为当前工作树的 CopyFile2 选项，逐个处理顶层项目，目录内最多四路。智能和固定两种方式均计入调度、暂存和发布。Robocopy 对照每批只启动一次，直接写入空目标，使用 `/MT:8`。

| 输入 | 智能并行 | 固定 CopyFile2 | Robocopy | 智能模式实测峰值 |
|---|---:|---:|---:|---:|
| 多选 64 × 256 KiB | 179.3 | 261.6 | 167.7 | 8 |
| 16 个子目录，共 512 × 4 KiB | 390.6 | 570.4 | 704.9 | 24–32 |
| 单个 64 MiB 文件 | 34.4 | 45.7 | 84.6 | 1 |

首版并行发布时，多选样本三轮中位数为 354 ms。改为同一任务内串行发布、边遍历边计量后，一次五轮复测为 50 ms，同组 Robocopy 为 58 ms。上表较晚的复测中多选排名反转，目录样本在两次复测中均领先。并发峰值统计应用同时发出的操作数。单文件仍由 CopyFile2 完成。

## 移动与正确性

```powershell
go test -race ./...
```

跨卷集成测试可以指向另一个已有可写文件系统。它只在两端自行创建的临时目录内传输和清理测试数据。以下路径用于本机 NTFS 与 WSL Ubuntu 之间的实测，两端作源与作目标的文件、目录移动均通过。

```powershell
$env:DEZIRO_TRANSFER_TEST_VOLUME = '\\wsl.localhost\Ubuntu\tmp'
go test -run '^TestMoveBetweenVolumes$' -v -count=1 .
```

本机 NTFS 测试另行注入 Windows 的跨设备重命名错误，覆盖备用数据流、只读文件、源被替换、目标内容不同、文件占用和源目录出现新文件。以上数据不包含 USB 或远程 SMB 吞吐测量。
