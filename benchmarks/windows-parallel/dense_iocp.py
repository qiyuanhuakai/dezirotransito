"""Compare application IOCP requests and CopyFile2 on one dense NTFS file."""

import argparse
import contextlib
import ctypes
import hashlib
import json
import os
from pathlib import Path
import random
import tempfile
from time import perf_counter_ns

from compare_engines import worker

GIB = 1 << 30
MIB = 1 << 20


def create_source(path):
    rng = random.Random(945)
    with path.open("xb") as f:
        for _ in range(10 * GIB // MIB):
            f.write(rng.randbytes(MIB))
        f.flush()
        os.fsync(f.fileno())


def verify_source(path):
    fs = ctypes.create_unicode_buffer(32)
    mount = ctypes.create_unicode_buffer(32768)
    kernel = ctypes.windll.kernel32
    if not kernel.GetVolumePathNameW(str(path), mount, len(mount)):
        raise ctypes.WinError()
    if not kernel.GetVolumeInformationW(
        mount.value, None, 0, None, None, None, fs, len(fs)
    ):
        raise ctypes.WinError()
    if fs.value != "NTFS" or path.stat().st_file_attributes & (512 | 2048 | 16384):
        raise ValueError(
            "a regular, uncompressed and unencrypted NTFS file is required"
        )
    if path.stat().st_size != 10 * GIB:
        raise ValueError("expected a 10 GiB source")
    digest = hashlib.sha256()
    zeros = bytes(4096)
    with path.open("rb") as f:
        while data := f.read(4 * MIB):
            if zeros in data:
                raise ValueError("source contains a zero-filled sector")
            digest.update(data)
    return digest.digest()


def run(proc, source, digest, mode):
    req = {
        "Paths": [str(source)],
        "Engine": "native" if mode == "native" else "parallel",
    }
    if mode != "native":
        req["TraceWindow"] = True
        if mode in ("dynamic", "previous-dynamic"):
            req["AdaptiveIOCP"] = True
        elif mode != "fixed":
            block, depth = map(int, mode.split("x"))
            if (
                block not in (4, 8, 16, 32, 64)
                or not 2 <= depth <= 16
                or block * depth > 256
            ):
                raise ValueError(mode)
            req.update(RequestMiB=block, IOCPDepth=depth)
    with source.open("rb") as f:
        while f.read(4 * MIB):
            pass
    with tempfile.TemporaryDirectory(dir=source.parent) as dest:
        req["Destination"] = dest
        proc.stdin.write(json.dumps(req) + "\n")
        proc.stdin.flush()
        result = json.loads(proc.stdout.readline())
        target = Path(dest) / source.name
        start = perf_counter_ns()
        with target.open("r+b") as f:
            os.fsync(f.fileno())
        result["flush_ms"] = result["ms"] + (perf_counter_ns() - start) / 1e6
        with target.open("rb") as f:
            if hashlib.file_digest(f, "sha256").digest() != digest:
                raise ValueError("output hash mismatch")
        if mode != "native":
            if (
                result["iocp_files"] != 1
                or result["zero_bytes"]
                or result["chunk_files"]
            ):
                raise ValueError(result)
            if mode == "dynamic" and result["peak_request_mib"] != 16:
                raise ValueError("expanded IOCP mode did not run on this volume")
            if "IOCPDepth" in req and (
                result["peak_request_mib"] != block
                or result["settled_depth"] != depth
                or result["pool_blocks"] * 4 != block * depth
                or not 0 < result["pending_bytes_peak"] <= block * depth * MIB
            ):
                raise ValueError(result)
        return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("worker", type=Path)
    parser.add_argument("source", type=Path)
    parser.add_argument(
        "--create-source", action="store_true", help="create a new 10 GiB random input"
    )
    parser.add_argument(
        "--previous-worker", type=Path, help="worker for previous-dynamic"
    )
    parser.add_argument(
        "--modes", default="fixed,4x16,16x4,16x8,32x8,64x4,dynamic,native"
    )
    parser.add_argument("--rounds", type=int, default=2)
    parser.add_argument("--seed", type=int, default=310)
    args = parser.parse_args()
    source = args.source.resolve()
    if args.create_source:
        create_source(source)
    digest = verify_source(source)
    modes = args.modes.split(",")
    rng = random.Random(args.seed)
    with contextlib.ExitStack() as stack:
        proc = stack.enter_context(worker(args.worker))
        prior = None
        if "previous-dynamic" in modes:
            if not args.previous_worker:
                parser.error("previous-dynamic requires --previous-worker")
            prior = stack.enter_context(worker(args.previous_worker))
        if len(modes) == 4:
            rng.shuffle(modes)
        for lap in range(args.rounds):
            if len(modes) == 4:
                order = [modes[(lap + i) % 4] for i in (0, 1, 3, 2)]
            elif lap % 2 == 0:
                rng.shuffle(modes)
                order = modes
            else:
                order = list(reversed(modes))
            for mode in order:
                result = run(
                    prior if mode == "previous-dynamic" else proc, source, digest, mode
                )
                print(
                    json.dumps(
                        dict(round=lap + 1, mode=mode, sha256=digest.hex(), **result)
                    ),
                    flush=True,
                )
