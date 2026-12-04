# Windows C 文件复制对照

Windows 11，本机 C: 上的 NTFS 同卷复制，MinGW GCC 15.1 `-O3`。源是随机填充的普通文件。每组先预热一轮，再轮换顺序跑六轮。每次先读取源文件，每次写入独立的新目标文件，结束后核对完整 SHA-256。QPC 分别记录复制返回、以及重新打开目标并调用 `FlushFileBuffers` 后的总耗时。表中均为中位数，单位是毫秒。

| 方法 | 512 MiB 返回 | 512 MiB 含刷新 | 512 MiB 复测含刷新 | 64 MiB 含刷新 |
| --- | ---: | ---: | ---: | ---: |
| CopyFile2 | **140.69** | 307.71 | 2179.74 | 46.58 |
| CopyFile2，无缓冲标志 | 270.90 | 273.65 | — | 39.67 |
| C 事件管线，无缓冲 16 MiB × 4 | 248.50 | 251.27 | 1902.99 | 37.95 |
| C IOCP，有缓冲 4 MiB × 8 | 251.40 | 413.78 | — | — |
| C IOCP，无缓冲 4 MiB × 8 | 248.35 | 250.78 | — | — |
| C IOCP，无缓冲 16 MiB × 2 | 236.17 | 238.78 | 1714.86 | 36.68 |
| C IOCP，无缓冲 16 MiB × 4 | 237.02 | 239.74 | **1211.09** | **36.60** |
| C IOCP，无缓冲 16 MiB × 8 | 227.97 | **230.72** | 1551.96 | 37.83 |
| C IOCP，无缓冲 32 MiB × 4 | 237.26 | 239.66 | — | — |

首轮对照里，同步 C 的 1 MiB 缓冲在 512 MiB 样本上返回中位数为 251.66 ms，含刷新为 457.29 ms。该方案在 64 MiB 样本上含刷新为 65.94 ms。事件管线的 16 MiB × 4 在 512 MiB 首轮含刷新为 267.91 ms。

512 MiB 初次 IOCP 测试中，16 MiB × 8 的含刷新中位耗时比 CopyFile2 低约 25%。复测整体耗时波动明显，16 MiB × 4 在复测领先，64 MiB 下与 16 MiB × 2 仅相差 0.08 ms。16 MiB × 4 使用最多 64 MiB 数据缓冲。这组结果适合作为进一步测量的基线。以 API 返回作为终点时，CopyFile2 在两次 512 MiB 测试和 64 MiB 测试里都最快。

`copy.c` 是普通文件的数据复制基准。无缓冲候选使用页对齐缓冲区，测试文件长度是 4 KiB 的整数倍。测量覆盖本机同卷、源文件预读的场景。扩展属性、备用数据流、非对齐文件和 USB／SMB 等目标在本轮测量之外。 [Windows 文件缓冲](https://learn.microsoft.com/en-us/windows/win32/fileio/file-buffering) · [CopyFile2](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-copyfile2) · [重叠 I/O](https://learn.microsoft.com/en-us/windows/win32/sync/synchronization-and-overlapped-input-and-output)

```powershell
gcc -O3 -Wall -Wextra -municode benchmarks/windows-copy-c/copy.c -o dist/copy-bench.exe
python benchmarks/windows-copy-c/run.py dist/copy-bench.exe
python benchmarks/windows-copy-c/run.py dist/copy-bench.exe copyfile2 copyfile2-direct direct16 port4 port4-direct port16-direct-q2 port16-direct-q4 port16-direct-q8 port32-direct
python benchmarks/windows-copy-c/run.py --size-mib 64 dist/copy-bench.exe copyfile2 copyfile2-direct c1m direct16 port16-direct-q2 port16-direct-q4 port16-direct-q8
python benchmarks/windows-copy-c/run.py dist/copy-bench.exe copyfile2 direct16 port16-direct-q2 port16-direct-q4 port16-direct-q8
```
