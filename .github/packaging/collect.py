"""Stage only the release assets, with updater payloads named separately from installers."""

import base64
import json
import os
from pathlib import Path
import shutil
import sys

config = json.loads(Path("mygo.json").read_text(encoding="utf-8"))
version = config["version"]
slug = config["name"]
out = Path("packages")
groups = {
    "windows": ["windows-amd64", "windows-arm64"],
    "linux": ["linux-amd64", "linux-arm64"],
    "darwin-amd64": ["darwin-amd64", "darwin-universal"],
    "darwin-arm64": ["darwin-arm64"],
}


def installer_names(group):
    if group == "windows":
        return [f"{slug}-setup-{version}-{arch}.exe" for arch in ("amd64", "arm64")]
    if group.startswith("darwin-"):
        return [f"{slug}-{version}-{group.split('-')[1]}.dmg"]
    debver = version.replace("-", ".")
    rpmver = version.replace("-", ".", 1)
    return [
        *(f"{slug}_{debver}_{arch}.deb" for arch in ("amd64", "arm64")),
        *(f"{slug}-{rpmver}-1.{arch}.rpm" for arch in ("x86_64", "aarch64")),
        *(
            f"{slug}-bin-{version.replace('-', '_')}-1-{arch}.pkg.tar.zst"
            for arch in ("x86_64", "aarch64")
        ),
        f"{slug}-{version}-aur.src.tar.gz",
    ]


def payload_name(target):
    return f"{slug}-{version}-{target}.mygo-update"


def validate(target, manifest, payload):
    if (
        manifest["version"] != version
        or not payload.is_file()
        or manifest["size"] != payload.stat().st_size
        or manifest["size"] <= 0
        or len(base64.b64decode(manifest["signature"], validate=True)) != 64
    ):
        raise ValueError(f"Invalid signed update for {target}")


def collect(group):
    out.mkdir(exist_ok=True)
    for name in installer_names(group):
        matches = [
            p
            for p in Path("dist").glob("*/*")
            if p.is_file()
            and (
                p.name == name
                or (p.suffix in (".deb", ".rpm") and p.name.replace("~", ".") == name)
            )
        ]
        if len(matches) != 1 or not matches[0].stat().st_size:
            raise ValueError(f"Expected one installer for {name}, got {matches}")
        shutil.copyfile(matches[0], out / name)
    if not os.environ.get("GITHUB_REF", "").startswith("refs/tags/v"):
        return
    for target in groups[group]:
        stage = Path("dist") / target
        manifest_name = f"update-{target}.json"
        manifest = json.loads((stage / manifest_name).read_text(encoding="utf-8"))
        archive = stage / f"{slug}-{version}-{target}.tar.gz"
        validate(target, manifest, archive)
        payload = payload_name(target)
        shutil.copyfile(archive, out / payload)
        # MyGo authenticates the archive digest, independently of its URL suffix.
        manifest["url"] = (
            f"https://github.com/{os.environ['GITHUB_REPOSITORY']}/releases/download/v{version}/{payload}"
        )
        (out / manifest_name).write_text(
            json.dumps(manifest, indent=2) + "\n", encoding="utf-8"
        )


def verify():
    expected = set()
    for group, targets in groups.items():
        expected.update(installer_names(group))
        for target in targets:
            name = f"update-{target}.json"
            payload = payload_name(target)
            expected.update((name, payload))
            manifest = json.loads((out / name).read_text(encoding="utf-8"))
            validate(target, manifest, out / payload)
            if manifest["url"].rsplit("/", 1)[-1] != payload:
                raise ValueError(f"Invalid update URL in {name}")
    actual = {p.name for p in out.iterdir() if p.is_file() and p.stat().st_size}
    if actual != expected:
        raise ValueError(f"Release asset mismatch: {actual ^ expected}")


if __name__ == "__main__":
    if sys.argv[1] == "--verify":
        verify()
    else:
        collect(sys.argv[1])
