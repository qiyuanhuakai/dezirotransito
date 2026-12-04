# Windows C 文件复制对照

在与前一轮相同的 Windows 11 NTFS 本地 NVMe 上，以 MinGW GCC 15.1 `-O3` 编译。相同的 512 MiB 普通文件每次先预读，目标每次为空。先预热一轮，再用六种方法顺序各跑一次。用 QPC 分开记录返回和追加 `FlushFileBuffers` 的耗时，每次复制后验证完整 SHA-256。

| 方法 | 返回中位数 | 含同步中位数 |
| --- | ---: | ---: |
| 在 C 内直接调用 CopyFile2 | 183.70 ms | 347.36 ms |
| C 同步 ReadFile/WriteFile，1 MiB 缓冲 | 310.90 ms | 488.48 ms |
| C 同步 ReadFile/WriteFile，8 MiB 缓冲 | 308.77 ms | 491.80 ms |

当前样本支持继续使用 CopyFile2。C 循环在两个缓冲尺寸都未追平系统 API。汇编可针对实测的数据变换或内存复制热点。后续可用 C 或 C++ 测试异步重叠 I/O，按设备设置队列深度，并单独测试 USB、跨卷和 SMB。无缓冲 I/O 还需要处理缓冲区、长度及偏移对齐。同卷移动仍以系统重命名为基线。这里没有实测异步 I/O、汇编或跨卷。[Windows 文件缓冲](https://learn.microsoft.com/en-us/windows/win32/fileio/file-buffering)

```powershell
gcc -O3 -Wall -Wextra -municode benchmarks/windows-copy-c/copy.c -o dist/copy-bench.exe
python benchmarks/windows-copy-c/run.py dist/copy-bench.exe
```
