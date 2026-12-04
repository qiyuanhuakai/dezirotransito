"""Run copy-bench.exe on its local volume with one warm-up and six recorded rounds."""

import argparse
import hashlib
import os
from pathlib import Path
import statistics
import subprocess
import tempfile

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--size-mib", type=int, default=512)
parser.add_argument("binary", type=Path)
parser.add_argument("methods", nargs="*")
args = parser.parse_args()
if args.size_mib < 1:
    parser.error("--size-mib must be positive")

binary = args.binary.resolve()
methods = tuple(args.methods) or ("copyfile2", "c1m", "async1", "async4", "direct1", "direct4", "direct16")
samples = {m: [] for m in methods}

def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()

with tempfile.TemporaryDirectory(prefix="transito-cbench-", dir=binary.parent) as cwd:
    root = Path(cwd)
    source = root / "source.bin"
    with source.open("wb") as f:
        for _ in range(args.size_mib):
            f.write(os.urandom(1024 * 1024))
        f.flush()
        os.fsync(f.fileno())
    expected = digest(source)
    print(f"Fixture: {args.size_mib} MiB, SHA-256 {expected}", flush=True)
    # Rotate the starting position and reverse every other round.
    orders = [methods]
    for i in range(6):
        order = methods[i % len(methods):] + methods[:i % len(methods)]
        orders.append(order if i % 2 == 0 else order[::-1])
    for round_index, order in enumerate(orders):
        for method in order:
            if digest(source) != expected:
                raise RuntimeError("Source checksum changed")
            target = root / f"dest-{round_index}-{method}.bin"
            result = subprocess.check_output([binary, method, source, target], text=True)
            elapsed, synchronized = map(float, result.strip().split(","))
            if digest(target) != expected:
                raise RuntimeError(f"Destination checksum mismatch for {method}")
            target.unlink()
            if round_index:
                samples[method].append((elapsed, synchronized))
                print(method, round_index, elapsed, synchronized, flush=True)
    for method, data in samples.items():
        print("MEDIAN", method, *(round(statistics.median(values), 2) for values in zip(*data)))
