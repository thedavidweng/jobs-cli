"""Check snapshot archive layout and real Darwin Mach-O artifacts."""

import argparse
import posixpath
import stat
import subprocess
import tarfile
import tempfile
import zipfile
from pathlib import Path

from release_size import executable


def member_path(name):
    if (not name or "\x00" in name or "\\" in name or name.startswith("/")
            or ":" in name or ".." in name.split("/")):
        raise ValueError(f"unsafe archive path: {name!r}")
    return posixpath.normpath(name)


def archive_layout(file, is_zip):
    layout = {}
    executable_name = "jobs-cli.exe" if is_zip else "jobs-cli"
    binaries = []

    def add(name, kind, mode):
        name = member_path(name)
        if name in layout or (name == "." and kind != "directory"):
            raise ValueError(f"duplicate or invalid archive path: {name}")
        layout[name] = (kind, mode)
        if posixpath.basename(name) == executable_name:
            if name != executable_name:
                raise ValueError(f"executable is not at archive root: {name}")
            if kind != "file" or (not is_zip and not mode & stat.S_IXUSR):
                raise ValueError(f"invalid executable type or permissions: {name}")
            binaries.append(name)

    if is_zip:
        with zipfile.ZipFile(file) as archive:
            for member in archive.infolist():
                mode = member.external_attr >> 16 if member.create_system == 3 else 0
                kind = "directory" if member.is_dir() else "file"
                if stat.S_IFMT(mode) not in (0, stat.S_IFDIR if member.is_dir() else stat.S_IFREG):
                    raise ValueError(f"unsupported archive member type: {member.filename}")
                add(member.orig_filename, kind, stat.S_IMODE(mode))
    else:
        with tarfile.open(fileobj=file, mode="r:gz") as archive:
            for member in archive:
                if not member.isfile() and not member.isdir():
                    raise ValueError(f"unsupported archive member type: {member.name}")
                add(member.name, "directory" if member.isdir() else "file",
                    stat.S_IMODE(member.mode))
    if len(binaries) != 1:
        raise ValueError(f"expected exactly one {executable_name}: {binaries}")
    return layout


def check_archives(directory):
    layouts = {}
    for archive in sorted([*directory.glob("*.tar.gz"), *directory.glob("*.zip")]):
        with archive.open("rb") as file:
            layout = archive_layout(file, archive.suffix == ".zip")
        layouts[archive.name] = layout
        print(archive.name, layout)
    names = [line.split()[1] for line in (directory / "checksums.txt").read_text().splitlines()]
    if not layouts or len(names) != len(layouts) or set(names) != set(layouts):
        raise ValueError(f"archive filenames do not match the checksum manifest: {directory}")
    return layouts


def require_architectures(output, expected):
    actual = output.split()
    if len(actual) != len(expected) or set(actual) != set(expected):
        raise ValueError(f"unexpected Mach-O architectures: {actual}; expected {expected}")


def verify_linkage(libraries, load_commands):
    for line in libraries.splitlines()[1:]:
        dependency = line.strip().split(" (compatibility version", 1)[0]
        if dependency and not dependency.startswith(("/usr/lib/", "/System/Library/Frameworks/")):
            raise ValueError(f"unexpected non-system dylib: {dependency}")
    if any(line.strip() == "cmd LC_RPATH" for line in load_commands.splitlines()):
        raise ValueError("unexpected LC_RPATH in SDK-free executable")


def output(*args):
    return subprocess.run(args, capture_output=True, text=True, check=True).stdout


def check_darwin(directory):
    cases = {
        "x86_64": ("x86_64",),
        "arm64": ("arm64",),
        "universal": ("x86_64", "arm64"),
    }
    with tempfile.TemporaryDirectory() as temp:
        binary = Path(temp) / "jobs-cli"
        for target, expected in cases.items():
            archive = directory / f"jobs-cli_darwin_{target}.tar.gz"
            binary.write_bytes(executable(archive))
            arches = output("lipo", "-archs", str(binary))
            require_architectures(arches, expected)
            print(archive.name, "architectures:", arches.strip())
            for arch in expected:
                libraries = output("otool", "-arch", arch, "-L", str(binary))
                commands = output("otool", "-arch", arch, "-l", str(binary))
                verify_linkage(libraries, commands)
                print(libraries, f"{arch}: no LC_RPATH")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("directories", type=Path, nargs="+")
    parser.add_argument("--darwin", action="store_true")
    args = parser.parse_args()
    if args.darwin and len(args.directories) == 1:
        check_darwin(args.directories[0])
    elif not args.darwin and len(args.directories) == 2:
        baseline, current = map(check_archives, args.directories)
        for archive in baseline.keys() & current.keys():
            if baseline[archive] != current[archive]:
                raise ValueError(f"archive layout or stored permissions changed: {archive}")
    else:
        parser.error("expected baseline and current directories, or --darwin current")


if __name__ == "__main__":
    main()
