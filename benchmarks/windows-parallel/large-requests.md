# 单次请求大小与三种引擎的大文件实测

2026-12-05，Windows 29712.1013，Core Ultra 9 275HX（24 个逻辑处理器），约 64 GiB 内存。源文件和目标文件位于同一块 YMTC PC411 NTFS SSD。数据是可复现的密集随机字节，在 1、4、10 GiB 之后分别追加 331、333、337 字节。

通过产品的实际复制入口运行。每种配置预热一次，随后变换顺序。每次先预读整个源文件，在新目录执行完整任务，返回后对目标文件执行 `fsync`，最后逐字节流式计算 SHA-256 与源摘要比较。96 次计时复制与 37 次预热复制均通过完整哈希校验。表中每格为返回 / 含强制刷新时间的中位数，单位为秒。哈希耗时另计。测试覆盖同盘热源，缓存和 SSD 持续写入状态会影响数值。

## 三种引擎

| 引擎 | 1 GiB，三轮 | 4 GiB，两轮 | 10 GiB，三轮 |
| --- | --- | --- | --- |
| 自写，4 × 16 MiB | 0.32 / 3.50 | 1.31 / 1.80 | 3.94 / 4.70 |
| CopyFile2 | 0.28 / 3.37 | 1.65 / 2.04 | 12.03 / 15.44 |
| Robocopy | 0.31 / 2.26 | 1.31 / 1.92 | 5.25 / 5.93 |

10 GiB 的单轮返回范围为自写默认 3.89–4.29 秒、CopyFile2 5.76–16.56 秒、Robocopy 3.93–23.59 秒。

## 自写引擎的单次 NtCopyFileChunk 请求

命令行和原始数据采用「单次请求 MiB × 总窗口 MiB」，例如 `64x256` 表示 4 个 64 MiB 请求。表中的并发是最多允许多少个尚未回收的请求。每个请求都有独立的源和目标偏移。

| 每次请求（MiB） | 请求数 | 总窗口（MiB） | 1 GiB | 4 GiB | 10 GiB |
| --- | --- | --- | --- | --- | --- |
| 16 | 4 | 64 | 0.32 / 3.50 | 1.31 / 1.80 | 3.94 / 4.70 |
| 32 | 2 | 64 | 1.89 / 3.26 | 1.92 / 2.37 | — |
| 64 | 1 | 64 | 3.33 / 4.00 | 3.50 / 3.80 | — |
| 16 | 16 | 256 | — | 1.20 / 1.91 | — |
| 64 | 4 | 256 | — | 2.30 / 2.57 | 6.34 / 7.06 |
| 128 | 2 | 256 | — | 2.58 / 2.72 | — |
| 256 | 1 | 256 | — | 3.92 / 3.99 | 10.18 / 10.32 |

另做两轮 10 GiB 配对测试，固定四个在途请求。4 × 16 MiB 为 **16.06 / 21.26 秒**，4 × 256 MiB（1 GiB 窗口）为 **25.10 / 26.98 秒**。两轮都实际提交了 256 MiB 请求，未回收请求峰值均为 4。该组基线也明显慢于前面的三引擎矩阵，比较单次请求大小时应以这一组的 16.06 秒作基线。

## 自动上探的产品路径

在「设置 → 复制 → 大文件在途窗口上限」选择「自动上探」。旧版为 `17225e6`。同一轮也运行 64 MiB 固定窗口，三个配置各测三轮。

| 文件 | 旧版自动 | 新版自动 | 固定 4 × 16 MiB | 新版最终配置（请求数 × MiB，逐轮） |
| --- | --- | --- | --- | --- |
| 1 GiB | 0.28 / 2.62 | 0.31 / 3.20 | 0.27 / 2.84 | 4×16、4×16、4×16 |
| 4 GiB | 1.44 / 2.05 | 1.16 / 2.02 | 1.65 / 2.28 | 4×16、4×16、4×16 |
| 10 GiB | 4.75 / 5.25 | 3.93 / 4.68 | 11.12 / 12.28 | 4×16、4×16、4×16 |

1 GiB 的初版候选探测了两个窗口，三轮最终都回到 4 × 16 MiB。返回中位数 0.34 秒，旧版为 0.30 秒。定稿在自动预算仅够 128 MiB 时直接使用 4 × 16 MiB，独立复测中，定稿返回中位数为 0.31 秒，旧版为 0.28 秒，1 GiB 样本未观察到加速。4 GiB 和 10 GiB 实测使用更大的预算，定稿沿用该组测过的探测路径。新版在两个大小各三轮中均有两轮返回更快。

新策略从 4 × 16 MiB 起步，以实际文件数据比较相邻两档。第一档按 128 MiB 区段计时，区段内的请求全部完成后再比较。达到 4 GiB 时可在同一候选窗口分别试增加请求数或增大单次请求。耗时比当前最佳值降低超过 5% 才接受候选。大请求失去优势后停止尝试更大的请求。后续区段变慢超过三分之一时将窗口减半。每个文件按剩余数据量、可用内存和任务窗口上限限制探测。内核拒绝过大的请求时，调度器在对应偏移以 16 MiB 重试。已完成的区段只计入一次。

## 系统引擎的无缓冲对照

同一份 10 GiB 文件，各测两轮。对照版本仅向 CopyFile2 传入 `COPY_FILE_NO_BUFFERING` 或向 Robocopy 传入 `/J`。保留产品的进度、暂存及发布路径。[CopyFile2 参数](https://learn.microsoft.com/en-us/windows/win32/api/winbase/ns-winbase-copyfile2_extended_parameters) · [Robocopy 参数](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/robocopy)

| 引擎 | 产品默认 | 无缓冲 |
| --- | --- | --- |
| CopyFile2 | 14.19 / 16.38 | 14.43 / 14.43 |
| Robocopy | 3.97 / 4.59 | 10.46 / 10.47 |

CopyFile2 开启无缓冲后一轮更快、一轮更慢。Robocopy 加 `/J` 的两轮都更慢。本次保留两个系统引擎的常规缓存策略。自写引擎的默认窗口为 4 × 16 MiB，扩大请求和队列的探测仅在用户选择「自动上探」时进行。

## 复测

分别在基线和当前代码编译 Windows 测试程序。固定请求测试可以将同一个当前程序作为两个参数，`previous-auto` 使用第一个程序。

~~~powershell
go test -c -tags transferbench -o new.exe .
$driver = "benchmarks/windows-parallel/compare_engines.py"
python $driver old.exe new.exe --request-matrix 16x64,32x64,64x64,native,robocopy --cases single1g --rounds 3
python $driver old.exe new.exe --request-matrix 16x64,32x64,64x64,16x256,64x256,128x256,256x256,native,robocopy --cases single4g --rounds 2
python $driver old.exe new.exe --request-matrix 16x64,64x256,256x256,native,robocopy --cases single10g --rounds 3
python $driver old.exe new.exe --request-matrix previous-auto,auto,16x64 --cases single1g,single4g,single10g --rounds 3
python $driver old.exe new.exe --request-matrix 16x64,256x1024 --cases single10g --rounds 2
~~~

无缓冲实验用 Go 的 `-overlay` 临时替换两个源文件来构建 `unbuffered.exe`。在 `native_copy_windows.go` 的 `copyNativeEntry` 将普通文件的初始 flags 设为 `0x1000`，在 `robocopy_windows.go` 的 `roboScheduler.run` 把 `/J` 加到启动参数。运行 `python $driver old.exe unbuffered.exe --stream-engines native,robocopy --cases single10g --rounds 2`。

[全部逐轮测量（JSONL）](large-requests-ntfs.jsonl)
