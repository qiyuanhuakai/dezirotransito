"""Run copy-bench.exe on its local volume with one warm-up and six balanced rounds."""

import hashlib
import itertools
import os
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve()
methods = ("copyfile2", "c1m", "c8m")
samples = {m: [] for m in methods}

def digest(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()

with tempfile.TemporaryDirectory(prefix="transito-cbench-", dir=binary.parent) as cwd:
    root = Path(cwd)
    source = root / "source.bin"
    with source.open("wb") as f:
        for _ in range(512):
            f.write(os.urandom(1024 * 1024))
        f.flush()
        os.fsync(f.fileno())
    expected = digest(source)
    for round_index, order in enumerate(itertools.chain([methods], itertools.permutations(methods))):
        for method in order:
            assert digest(source) == expected
            target = root / f"dest-{round_index}-{method}.bin"
            result = subprocess.check_output([binary, method, source, target], text=True)
            elapsed, synchronized = map(float, result.strip().split(","))
            assert digest(target) == expected
            target.unlink()
            if round_index:
                samples[method].append((elapsed, synchronized))
                print(method, round_index, elapsed, synchronized, flush=True)
    for method, data in samples.items():
        print("MEDIAN", method, *(round(statistics.median(values), 2) for values in zip(*data)))
