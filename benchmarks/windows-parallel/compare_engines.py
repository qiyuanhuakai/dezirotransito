"""Compare persistent Go transferbench test binaries on the same warm inputs (Windows)."""

import argparse
import contextlib
import ctypes
import hashlib
import json
import os
from pathlib import Path
import random
import shutil
import msvcrt
import subprocess
import tempfile
import time


def extend(out, length):
    out.flush()
    handle = ctypes.c_void_p(msvcrt.get_osfhandle(out.fileno()))
    kernel = ctypes.windll.kernel32
    if not kernel.SetFilePointerEx(
        handle, ctypes.c_longlong(length), None, 0
    ) or not kernel.SetEndOfFile(handle):
        raise ctypes.WinError()


def allocated(path):
    high = ctypes.c_uint32()
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    size = kernel.GetCompressedFileSizeW(str(path), ctypes.byref(high)) & 0xFFFFFFFF
    if size == 0xFFFFFFFF and ctypes.get_last_error():
        raise ctypes.WinError(ctypes.get_last_error())
    return (high.value << 32) | size


def fixture(base, case):
    # count, bytes per ordinary file, number of nested source directories
    config = {
        "selection": (64, 256 << 10, 0),
        "wide": (1024, 4096, 1),
        "eight-roots": (128, 64 << 10, 0),
        "collision-set": (192, 4096, 0),
        "buried-large": (320, 4096, 0),
        "tree": (512, 4096, 16),
        "media": (8, 16 << 20, 0),
        "large-set": (4, 64 << 20, 0),
        "single64": (1, 64 << 20, 0),
        "single512": (1, 512 << 20, 0),
        "single1g": (1, (1 << 30) + 331, 0),
        "single4g": (1, (4 << 30) + 333, 0),
        "islands1g": (1, (1 << 30) + 331, 0),
        "single10g": (1, (10 << 30) + 337, 0),
        "mixed-heavy-first": (72, 64 << 10, 0),
        "mixed-small-first": (72, 64 << 10, 0),
        "eight-large": (8, 64 << 20, 0),
        "loose-small": (256, 4096, 0),
        "many-large": (16, 32 << 20, 0),
        "batch256": (8, 256 << 20, 0),
        "late-giant": (260, 4096, 0),
        "skewed-large": (21, 32 << 20, 0),
        "interleaved": (208, 16 << 10, 0),
        "odd173": (1, (173 << 20) + 333, 0),
        "sparse512": (1, 512 << 20, 0),
        "fragmented512": (1, 512 << 20, 0),
        "zeroTail512": (1, 512 << 20, 0),
        "zeroMiddle512": (1, 512 << 20, 0),
        "mixed-roots": (36, 64 << 10, 0),
        "preallocated512": (1, 512 << 20, 0),
    }
    count, size, dirs = config[case]
    src = base / "src"
    data = random.Random(945)
    paths, expected = [], {}
    for i in range(count):
        relative = Path(str(i % dirs), f"f{i}.bin") if dirs else Path(f"f{i}.bin")
        path = src / relative
        length = (32 << 20) if case == "interleaved" and i % 13 == 0 else size
        if case == "late-giant" and i >= 256:
            length = (256 << 20) + 337 if i == count - 1 else 32 << 20
        if case == "skewed-large" and i == count - 1:
            length = (384 << 20) + 337
        if (case == "mixed-heavy-first" and i < 8) or (
            case == "mixed-small-first" and i >= 64
        ):
            length = 64 << 20
        if case == "buried-large" and 152 <= i < 160:
            length = 64 << 20
        if case == "collision-set":
            path = src / str(i) / "note.bin"
            relative = Path("note.bin" if i == 0 else f"note ({i + 1}).bin")
        if case == "eight-roots":
            path = src / str(i % 8) / relative
        if case == "mixed-roots":
            path = src / str(i % 2 + (2 if i >= 32 else 0)) / relative
            length = 16 << 20 if i >= 32 else size
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("wb") as out:
            if case in ("sparse512", "fragmented512"):
                subprocess.run(
                    ["fsutil", "sparse", "setflag", str(path)],
                    capture_output=True,
                    check=True,
                )
                extend(out, length)
                extents = 512 if case == "fragmented512" else 8
                extent_size = 64 << 10 if case == "fragmented512" else 1 << 20
                for j in range(extents):
                    out.seek(j * (length // extents))
                    out.write(data.randbytes(extent_size))
            elif case == "islands1g":
                zeros = bytes(1 << 20)
                for j in range(1024):
                    out.write(data.randbytes(1 << 20) if j % 256 < 32 else zeros)
                out.write(data.randbytes(331))
                # A nonzero byte between sample offsets must survive verification.
                out.seek((188 << 20) + 77)
                out.write(b"!")
            else:
                remaining = (
                    min(32 << 20, length)
                    if case in ("zeroTail512", "zeroMiddle512", "preallocated512")
                    else length
                )
                while remaining:
                    n = min(1 << 20, remaining)
                    out.write(data.randbytes(n))
                    remaining -= n
                if case == "zeroTail512":
                    zeros = bytes(1 << 20)
                    while out.tell() < length:
                        out.write(zeros)
                elif case == "zeroMiddle512":
                    zeros = bytes(1 << 20)
                    while out.tell() < length - (32 << 20):
                        out.write(zeros)
                    for _ in range(32):
                        out.write(data.randbytes(1 << 20))
                elif case == "preallocated512":
                    extend(out, length)
            out.flush()
            os.fsync(out.fileno())
        allocation_limit = (34 if case == "fragmented512" else 10) << 20
        if (
            case in ("sparse512", "fragmented512")
            and allocated(path) > allocation_limit
        ):
            raise ValueError("sparse fixture contains excess allocated data")
        paths.append(path)
        with path.open("rb") as f:
            expected[Path("src") / relative if dirs else relative] = (
                hashlib.file_digest(f, "sha256").digest()
            )
    return [src] if dirs else paths, paths, expected


@contextlib.contextmanager
def worker(binary):
    proc = subprocess.Popen(
        [
            str(binary.resolve()),
            "-test.run=^TestEngineComparisonWorker$",
            "-test.timeout=0",
        ],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        text=True,
        encoding="utf-8",
        env={**os.environ, "DEZIRO_ENGINE_WORKER": "1"},
    )
    try:
        yield proc
    finally:
        proc.stdin.close()
        proc.wait(timeout=60)
        if proc.returncode:
            raise RuntimeError(
                f"{binary} exited with {proc.returncode}: {proc.stdout.read()}"
            )


def pin_cpus(count):
    # Children inherit the mask. Restrict both Go and the actual Robocopy processes.
    kernel = ctypes.WinDLL("kernel32", use_last_error=True)
    process = ctypes.c_void_p(-1)
    allowed, system = ctypes.c_size_t(), ctypes.c_size_t()
    if not kernel.GetProcessAffinityMask(
        process, ctypes.byref(allowed), ctypes.byref(system)
    ):
        raise ctypes.WinError(ctypes.get_last_error())
    bits = [
        1 << i for i in range(allowed.value.bit_length()) if allowed.value & (1 << i)
    ]
    if not 1 <= count <= len(bits):
        raise ValueError(f"requested {count} logical CPUs, available {len(bits)}")
    if not kernel.SetProcessAffinityMask(process, ctypes.c_size_t(sum(bits[:count]))):
        raise ctypes.WinError(ctypes.get_last_error())
    os.environ["GOMAXPROCS"] = str(count)


def compare(
    old,
    new,
    cases,
    rounds,
    previous_engine,
    same_staging,
    include_matched,
    matrix=False,
    cpus=None,
    native_matrix=False,
    robo_policy=False,
    native_policy=False,
    stream_engines=None,
    wide_sweep=False,
    window_sweep=False,
    file_window=None,
    request_matrix=None,
    adaptive_iocp=False,
):
    overrides = {}
    if cpus:
        pin_cpus(cpus)
    with contextlib.ExitStack() as stack:
        current = stack.enter_context(worker(new))
        modes = [("copyfile2", current, "native")]
        if request_matrix:
            modes = []
            prior = (
                stack.enter_context(worker(old))
                if "previous-auto" in request_matrix.split(",")
                else None
            )
            for name in request_matrix.split(","):
                if name in ("auto", "previous-auto"):
                    modes.append(
                        (
                            name,
                            prior if name == "previous-auto" else current,
                            "parallel",
                        )
                    )
                    overrides[name] = {"WindowMode": "adaptive", "TraceWindow": True}
                    continue
                if name in ("native", "robocopy"):
                    modes.append((name, current, name))
                    continue
                block, budget = map(int, name.split("x"))
                if (
                    block not in (16, 32, 64, 128, 256)
                    or budget not in (64, 256, 512, 1024)
                    or block > budget
                ):
                    raise ValueError("expected request MiB x window MiB")
                modes.append((name, current, "parallel"))
                overrides[name] = {
                    "RequestMiB": block,
                    "WindowMode": str(budget),
                    "TraceWindow": True,
                }
        elif window_sweep:
            modes = []
            for width in (4, 16, 32, 64):
                name = f"window-{width}"
                modes.append((name, current, "parallel"))
                overrides[name] = {"WindowMode": str(width * 16), "TraceWindow": True}
        elif wide_sweep:
            modes = []
            for engine in ("parallel", "native", "robocopy"):
                for width in (0, 4, 8, 16, 32, 64):
                    label = f"{engine}-{width or 'auto'}"
                    modes.append((label, current, engine))
                    key = {
                        "parallel": "Width",
                        "native": "NativeWidth",
                        "robocopy": "Threads",
                    }[engine]
                    overrides[label] = {key: width}
        elif stream_engines:
            prior = stack.enter_context(worker(old))
            modes = [
                (f"{version}-{engine}", proc, engine)
                for engine in stream_engines.split(",")
                for version, proc in (("old", prior), ("new", current))
            ]
        elif matrix:
            modes = [("auto", current, "robocopy")]
            overrides["auto"] = {"Trial": True}
            for procs in (1, 2, 4):
                for threads in (0, 1, 8, 16):
                    label = f"p{procs}-" + (f"mt{threads}" if threads else "auto")
                    overrides[label] = {
                        "Threads": threads,
                        "Processes": procs,
                        "Trial": True,
                    }
                    modes.append((label, current, "robocopy"))
        elif robo_policy:
            prior = stack.enter_context(worker(old))
            modes = [("auto", current, "robocopy"), ("previous", prior, "robocopy")]
            overrides["auto"] = {"Trace": True}
            for width in (4, 8):
                name = f"mt{width}"
                overrides[name] = {"Trace": True, "Threads": width}
                modes.append((name, current, "robocopy"))
        elif native_matrix or native_policy:
            prior = stack.enter_context(worker(old))
            modes = [("auto", current, "native"), ("previous", prior, "native")]
            if native_matrix:
                overrides["auto"] = {"NativeTrial": True}
            for width in (1, 2, 4, 8, 16, 32) if native_matrix else (1,):
                label = f"width{width}"
                overrides[label] = {"NativeWidth": width}
                modes.append((label, current, "native"))
        elif same_staging:
            modes.insert(0, ("matched-c", current, "matched-c"))
        else:
            prior = stack.enter_context(worker(old))
            modes.insert(0, ("previous", prior, previous_engine))
            if previous_engine == "parallel":
                modes.insert(1, ("current", current, "parallel"))
                if include_matched:
                    modes.append(("matched-c", current, "matched-c"))
        paired_order = bool(
            stream_engines or wide_sweep or window_sweep or request_matrix
        )
        for case in cases:
            with tempfile.TemporaryDirectory() as tmp:
                base = Path(tmp)
                selected, paths, expected = fixture(base, case)
                samples = {name: [] for name, _, _ in modes}
                for r in range(-1, rounds):
                    k = (max(0, r) // 2 if paired_order else max(0, r)) % len(modes)
                    order = modes[k:] + modes[:k]
                    if r >= 0 and (r if paired_order else r // len(modes)) % 2:
                        order.reverse()
                    for name, proc, engine in order:
                        for path in paths:
                            with path.open("rb") as f:
                                while f.read(4 << 20):
                                    pass
                        dest = base / "out"
                        dest.mkdir()
                        request = {
                            "Paths": list(map(str, selected)),
                            "Destination": str(dest),
                            "Engine": engine,
                            **overrides.get(name, {}),
                        }
                        if adaptive_iocp and name == "new-parallel":
                            request["AdaptiveIOCP"] = True
                        if (
                            case in ("late-giant", "skewed-large")
                            and engine == "parallel"
                        ):
                            request["TracePath"] = str(paths[-1])
                        if name in ("old-parallel", "new-parallel") and case in (
                            "single1g",
                            "single4g",
                            "single10g",
                            "islands1g",
                        ):
                            request["TraceWindow"] = True
                            if file_window and name == "new-parallel":
                                request["WindowMode"] = file_window
                        proc.stdin.write(json.dumps(request) + "\n")
                        proc.stdin.flush()
                        reply = proc.stdout.readline()
                        if not reply.startswith("{"):
                            raise RuntimeError(
                                f"{name} returned an invalid worker reply: {reply!r}"
                            )
                        result = json.loads(reply)
                        if "RequestMiB" in request:
                            actual = result.get(
                                "peak_request_mib", result.get("block_mib")
                            )
                            if actual != request["RequestMiB"]:
                                raise ValueError(
                                    f"{name}: requested {request['RequestMiB']} MiB, exercised {actual} MiB"
                                )
                        start = time.perf_counter_ns()
                        for relative in expected:
                            with (dest / relative).open("r+b") as f:
                                os.fsync(f.fileno())
                        result["flush_ms"] = (
                            result["ms"] + (time.perf_counter_ns() - start) / 1e6
                        )
                        for relative, digest in expected.items():
                            if (
                                case
                                in (
                                    "zeroTail512",
                                    "zeroMiddle512",
                                    "preallocated512",
                                    "islands1g",
                                )
                                and (dest / relative).stat().st_file_attributes & 512
                            ):
                                raise ValueError(
                                    f"{name} changed an ordinary file into a sparse file"
                                )
                            with (dest / relative).open("rb") as f:
                                if hashlib.file_digest(f, "sha256").digest() != digest:
                                    raise ValueError(relative)
                        if case in ("sparse512", "fragmented512") and (
                            not (dest / "f0.bin").stat().st_file_attributes & 512
                            or allocated(dest / "f0.bin")
                            > ((34 if case == "fragmented512" else 10) << 20)
                        ):
                            raise ValueError(f"{name} lost sparse attribute")
                        shutil.rmtree(dest)
                        if r >= 0:
                            samples[name].append(result)
                print(
                    json.dumps(
                        {
                            "case": case,
                            "samples": samples,
                            **({"cpus": cpus} if cpus else {}),
                        }
                    ),
                    flush=True,
                )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("previous", type=Path)
    parser.add_argument("current", type=Path)
    parser.add_argument(
        "--cases",
        default="selection,tree,media,single64,single512,sparse512,zeroTail512,mixed-roots,preallocated512,odd173,fragmented512",
    )
    parser.add_argument(
        "--previous-engine", choices=["parallel", "native"], default="parallel"
    )
    parser.add_argument(
        "--same-staging",
        action="store_true",
        help="compare both current engines with identical private-directory staging",
    )
    parser.add_argument(
        "--include-matched",
        action="store_true",
        help="also time the C engine with the same staging as CopyFile2 in each round",
    )
    parser.add_argument("--rounds", type=int, default=12)
    parser.add_argument(
        "--stream-engines", help="paired old/new product engines, comma-separated"
    )
    parser.add_argument(
        "--file-window",
        choices=["64", "256", "512", "1024", "adaptive"],
        help="window setting for the new C worker in paired single-file cases",
    )
    parser.add_argument(
        "--request-matrix",
        help="comma-separated request MiB x window MiB, auto, previous-auto, native or robocopy",
    )
    parser.add_argument("--adaptive-iocp", action="store_true", help="enable dynamic IOCP requests on the new parallel worker")
    parser.add_argument("--window-sweep", action="store_true")
    parser.add_argument("--wide-sweep", action="store_true")
    parser.add_argument("--robo-matrix", action="store_true")
    parser.add_argument("--native-matrix", action="store_true")
    parser.add_argument("--native-policy", action="store_true")
    parser.add_argument("--robo-policy", action="store_true")
    parser.add_argument(
        "--cpus",
        type=int,
        help="pin this driver and all children to N available logical CPUs",
    )
    args = parser.parse_args()
    compare(
        args.previous,
        args.current,
        args.cases.split(","),
        args.rounds,
        args.previous_engine,
        args.same_staging,
        args.include_matched,
        args.robo_matrix,
        args.cpus,
        args.native_matrix,
        args.robo_policy,
        args.native_policy,
        args.stream_engines,
        args.wide_sweep,
        args.window_sweep,
        args.file_window,
        args.request_matrix,
        args.adaptive_iocp,
    )
