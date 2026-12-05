# 长尾调度与数据复制路径对照

Windows 11（29712.1013），Core Ultra 9 275HX，源和目标在同一块 YMTC PC411 NTFS SSD。任务从产品复制入口运行。每次预读源文件，创建空目标目录，记录任务返回耗时，再强制刷新目标并与源文件核对完整 SHA-256。每个配置先预热一次，后续轮换顺序。表中单位均为毫秒。

## 大文件排在队尾

基线为 v0.3.2。快速本地目标上，智能并行和 CopyFile2 在多选复制的独立名称组多于根任务数时，读取队首至多 96 组和队尾至多 16 个额外组的元数据。按逻辑大小对采样到的 32 MiB 及以上普通文件稳定排序，优先启动最大的几组，再穿插小文件。同名组整体移动，组内顺序保留。采样范围以外的文件继续按原有顺序派发。

每组七轮。下表是自写引擎的中位数，箭头为 v0.3.2 → 本轮。最大文件派发从任务开始计至进入该文件的复制函数。最后一成从第 ⌈0.9 × 文件数⌉ 个目标发布完成计至任务返回。两项均为应用侧计时。

| 选择顺序 | 最大文件派发 | 最后一成 | 任务返回 | 含强制刷新 |
| --- | --- | --- | --- | --- |
| 256 个 4 KiB、3 个 32 MiB，最后 256 MiB | 106.6 → 5.1 | 81.1 → 5.0 | 180.1 → 119.5 | 806.2 → 750.0 |
| 20 个 32 MiB，最后 384 MiB | 59.7 → 3.0 | 107.6 → 80.6 | 209.0 → 173.8 | 568.1 → 565.6 |

小文件在前的七轮里，最后一成文件的最长收尾时间从 159.7 毫秒降至 6.5 毫秒。交错组含 16 个 32 MiB 和 192 个 16 KiB 文件。两组队尾大文件均有 337 字节的非对齐尾部。

| 对照 | 任务返回 | 含强制刷新 |
| --- | --- | --- |
| 自写，256 个 4 KiB | 108.4 → 99.6 | 663.1 → 647.7 |
| 自写，大小文件交错 | 106.3 → 104.0 | 707.3 → 694.8 |
| CopyFile2，小文件在前 | 219.2 → 177.1 | 646.4 → 824.8 |
| CopyFile2，大文件大小悬殊 | 190.6 → 159.2 | 563.5 → 519.1 |

CopyFile2 在小文件居前的任务中更早返回，但含刷新的中位数从 646.4 增至 824.8 毫秒。后台写入使这两种计时终点出现了不同结果。

## 哪些复制路径可以超过直接分块传输

在同一产品路径做两项独立对照，各五轮。普通随机文件使用自写引擎默认的 NtCopyFileChunk 队列，与该引擎的 1 MiB ReadFile / WriteFile 缓冲循环对照。结构化文件的前 32 MiB 为随机数据，其余 480 MiB 分别为显式写入的零或仅扩展 EOF 的区域，对照直接分块传输全部内容与 v0.3.2 已有的零尾优化。零尾候选由完整扫描或锁定文件的有效数据范围确认。每次验证输出仍为普通文件。

| 文件 | 复制路径 | 任务返回 | 含强制刷新 |
| --- | --- | --- | --- |
| 512 MiB 随机 | 内核分块 | 166.2 | 332.3 |
| 512 MiB 随机 | 缓冲循环 | 266.9 | 433.3 |
| 1 GiB 随机加 331 字节 | 内核分块 | 300.3 | 579.9 |
| 1 GiB 随机加 331 字节 | 缓冲循环 | 534.8 | 896.8 |
| 512 MiB 显式零尾 | 内核分块 | 144.9 | 283.8 |
| 512 MiB 显式零尾 | 验证零尾 | 43.7 | 55.3 |
| 512 MiB 扩展 EOF | 内核分块 | 127.2 | 260.8 |
| 512 MiB 扩展 EOF | 验证有效范围 | 10.5 | 28.8 |

同一支持块克隆的 ReFS 卷还可以让两个独立文件共享数据区段，后续写入时再分配。自写引擎已经会尝试块克隆。本轮只测了 NTFS，冷缓存、跨盘、网络共享和 ReFS 的表现需分别测量。[微软 ReFS 块克隆说明](https://learn.microsoft.com/en-us/windows-server/storage/refs/block-cloning)

## 复测

在 v0.3.2 源码中使用本轮的 `engine_comparison_windows_test.go` 构建基线，以记录相同的派发和完成时点。两个版本分别执行 `go test -c -tags transferbench -o <输出路径> .`。用本轮驱动运行下列命令。

~~~powershell
$driver = "benchmarks/windows-parallel/compare_engines.py"
python $driver old.exe new.exe --stream-engines parallel,native --cases late-giant,skewed-large --rounds 7
python $driver old.exe new.exe --stream-engines parallel --cases loose-small,interleaved --rounds 7
~~~

复制路径对照使用 v0.3.2 的同一调度逻辑。编译缓冲循环对照时，在 `internal/wincopy/core_windows.go` 将导入表中的 `NtCopyFileChunk` 地址置零，走产品已有的回退路径。编译完整分块对照时，在 `src/copy.c` 的 `data` 中跳过调用 `zero_tail` 和 `copy_zero_middle` 的条件块，以固定版本的 Zig 重新运行 `go generate ./internal/wincopy` 后编译。普通文件实验的 old/new 分别是默认版本、缓冲循环。零尾实验分别是完整分块、默认版本。

~~~powershell
python $driver default.exe buffered.exe --stream-engines parallel --cases single512,single1g --rounds 5
python $driver full-chunks.exe default.exe --stream-engines parallel --cases zeroTail512,preallocated512 --rounds 5
~~~

[逐轮计时、收尾时间与实际复制路径](tail-latency-ntfs.jsonl)
