"""Build an offline desktop distribution on Windows or macOS (Python 3.12+)."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
from urllib.parse import urlparse
from urllib.request import urlopen
import zipfile


ROOT = Path(__file__).resolve().parents[1]
PYTHON = "3.14.10"
PYTHON_BUILD = "20261026"
SCONS_URL = "https://files.pythonhosted.org/packages/ce/bf/931fb9fbb87234c32b8b1b1c15fba23472a10777c12043336675633809a7/scons-4.10.1-py3-none-any.whl"
SCONS_SHA = "bd9d1c52f908d874eba92a8c0c0a8dcf2ed9f3b88ab956d0fce1da479c4e7126"
PYTHON_RELEASE_PATH = "/astral-sh/python-build-standalone/releases/download/"
SDK_RELEASES = {
    "4.0.11": ("7033fec38817ec01909b044ea0193ddd5057255c", "22.16.0"),
    "6.0.12": ("6e9f6885cb17a3d6c8fd488a5cff730f50aba61d", "24.19.0"),
}


def download_candidates(url):
    parsed = urlparse(url)
    if parsed.scheme == "https" and parsed.hostname == "github.com" and PYTHON_RELEASE_PATH in parsed.path:
        path = parsed.path.split(PYTHON_RELEASE_PATH, 1)[1]
        return [
            f"https://mirror.nju.edu.cn/github-release/astral-sh/python-build-standalone/{path}",
            f"https://registry.npmmirror.com/-/binary/python-build-standalone/{path}",
            url,
        ]
    if parsed.scheme == "https" and parsed.hostname == "codeload.github.com":
        return [f"https://gh-proxy.com/{url}", url]
    return [url]


def download(url, destination, digest=None):
    if destination.is_file():
        with destination.open("rb") as source:
            if digest is None or hashlib.file_digest(source, "sha256").hexdigest() == digest:
                return destination
    partial = destination.with_suffix(destination.suffix + ".part")
    last_error = None
    for candidate in download_candidates(url):
        for attempt in range(3):
            try:
                print(f"Downloading {destination.name} from {candidate}", flush=True)
                with urlopen(candidate, timeout=40) as response, partial.open("wb") as target:
                    shutil.copyfileobj(response, target)
                if digest:
                    with partial.open("rb") as source:
                        if hashlib.file_digest(source, "sha256").hexdigest() != digest:
                            raise ValueError(f"Checksum mismatch: {destination.name}")
                partial.replace(destination)
                return destination
            except (OSError, ValueError) as error:
                last_error = error
                if attempt == 2:
                    break
                time.sleep(2)
    raise last_error


def prepare_sdk(cache, version, windows):
    revision, node_version = SDK_RELEASES[version]
    sdk = cache / f"emsdk-{version}"
    if not (sdk / "emsdk.py").is_file():
        url = f"https://codeload.github.com/emscripten-core/emsdk/tar.gz/refs/tags/{version}"
        with tarfile.open(download(url, cache / f"emsdk-{version}.tar.gz")) as archive:
            archive.extractall(cache, filter="data")
    node_name = "node.exe" if windows else "node"
    tools = [f"node-{node_version}-64bit"]
    if not windows:
        tools.append(f"releases-{revision}-64bit")
    for tool in tools:
        for attempt in range(3):
            result = subprocess.run(
                [sys.executable, "-u", sdk / "emsdk.py", "install", tool], cwd=sdk,
            )
            if result.returncode == 0:
                break
            if attempt == 2:
                result.check_returncode()
    nodes = list((sdk / "node").glob(f"*/{node_name}"))
    nodes.extend((sdk / "node").glob(f"*/bin/{node_name}"))
    if len(nodes) != 1:
        raise RuntimeError(f"Cannot locate the pinned Node executable in {sdk}")
    if windows:
        archives = sdk / "downloads"
        archives.mkdir(exist_ok=True)
        url = f"https://storage.googleapis.com/webassembly/emscripten-releases-builds/win/{revision}/wasm-binaries.zip"
        compiler = download(url, archives / f"{revision}-wasm-binaries.zip")
    else:
        compiler = sdk / "upstream"
    return compiler, nodes[0], sdk / "LICENSE"


def install_sdk(sdk, compiler, node, license_path):
    if compiler.is_file():
        sdk.mkdir(parents=True)
        with zipfile.ZipFile(compiler) as archive:
            # Distribute the compiler and runtime. The upstream test suite is
            # large and contains fixtures that are not used by the tools.
            members = [
                name for name in archive.namelist()
                if name.startswith("install/") and not name.startswith("install/emscripten/test/")
            ]
            archive.extractall(sdk, members=members)
        (sdk / "install").rename(sdk / "upstream")
    else:
        def ignore_test_suite(path, names):
            return {"test"} if Path(path) == compiler / "emscripten" and "test" in names else set()

        shutil.copytree(compiler, sdk / "upstream", symlinks=True, ignore=ignore_test_suite)
    node_dir = sdk / "node"
    node_dir.mkdir()
    shutil.copy2(node, node_dir / node.name)
    node_root = node.parent.parent if node.parent.name == "bin" else node.parent
    for notice in node_root.glob("LICENSE*"):
        shutil.copy2(notice, node_dir / notice.name)
    shutil.copy2(license_path, sdk / "EMSDK-LICENSE")


def check_tools(tools, cache, windows):
    python = tools / "python" / ("python.exe" if windows else "bin/python3")
    if subprocess.check_output([python, "-IB", "--version"], text=True).strip() != f"Python {PYTHON}":
        raise RuntimeError("Unexpected bundled Python version")
    subprocess.run([python, "-IB", "-c", "import compression.zstd"], check=True)
    scons = tools / "scons" / "run.py"
    if subprocess.check_output([python, "-IB", scons, "--version"], text=True).strip() != "4.10.1":
        raise RuntimeError("Unexpected bundled SCons version")
    env = {key: value for key, value in os.environ.items()
           if not key.upper().startswith(("EM_", "EMSDK_")) and key.upper() != "EMSDK"}
    for version in SDK_RELEASES:
        sdk = tools / "emscripten" / version
        upstream = sdk / "upstream"
        node = sdk / "node" / ("node.exe" if windows else "node")
        subprocess.run([node, "--version"], check=True)
        with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=cache, delete=False) as config:
            config.write(f"LLVM_ROOT = {json.dumps((upstream / 'bin').as_posix())}\n"
                         f"BINARYEN_ROOT = {json.dumps(upstream.as_posix())}\n"
                         f"NODE_JS = [{json.dumps(node.as_posix())}]\n")
        config_path = Path(config.name)
        try:
            result = subprocess.check_output(
                [python, "-EsB", upstream / "emscripten" / "emcc.py", "--version"],
                env={**env, "EM_CONFIG": str(config_path), "EM_CACHE": str(cache / f"check-{version}")},
                text=True,
            )
            if version not in result:
                raise RuntimeError(f"Unexpected bundled Emscripten version: {result}")
            print(f"Verified bundled Emscripten {version}", flush=True)
        finally:
            config_path.unlink()


def package(args):
    machine = platform.machine().lower()
    architectures = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}
    arch = architectures.get(machine)
    windows = sys.platform == "win32"
    if not arch or (not windows and sys.platform != "darwin") or (windows and arch != "amd64"):
        raise SystemExit("Build on Windows x64 or on a Mac with native arm64/x86_64 Python.")
    os_name = "windows" if windows else "darwin"
    python_arch = "x86_64" if arch == "amd64" else "aarch64"
    triple = f"{python_arch}-{'pc-windows-msvc' if windows else 'apple-darwin'}"
    cache = args.cache.resolve()
    cache.mkdir(parents=True, exist_ok=True)
    output = (args.output or ROOT / "build" / f"offline-{os_name}-{arch}").resolve()
    if output.exists():
        raise SystemExit(f"Output already exists: {output}")

    asset = f"cpython-{PYTHON}+{PYTHON_BUILD}-{triple}-install_only.tar.gz"
    url = f"https://github.com/astral-sh/python-build-standalone/releases/download/{PYTHON_BUILD}/{asset}"
    with ThreadPoolExecutor(max_workers=4) as pool:
        python = pool.submit(download, url, cache / f"python-{os_name}-{arch}.tar.gz")
        scons = pool.submit(download, SCONS_URL, cache / "scons-4.10.1.whl", SCONS_SHA)
        sdks = {version: pool.submit(prepare_sdk, cache, version, windows) for version in SDK_RELEASES}
        python_archive = python.result()
        scons_archive = scons.result()
        sdk_paths = {version: sdk.result() for version, sdk in sdks.items()}

    output.parent.mkdir(parents=True, exist_ok=True)
    staging = Path(tempfile.mkdtemp(prefix=f".{output.name}-", dir=output.parent))
    if windows:
        executable = staging / "GodotTemplateBuilder.exe"
        resources = staging
    else:
        contents = staging / "Godot Template Builder.app" / "Contents"
        executable = contents / "MacOS" / "GodotTemplateBuilder"
        resources = contents / "Resources"
        executable.parent.mkdir(parents=True)
        icon = ROOT / "assets" / "AppIcon.icns"
        resources.mkdir()
        shutil.copyfile(icon, resources / icon.name)
        (contents / "Info.plist").write_bytes(plistlib.dumps({
            "CFBundleIdentifier": "local.godot.templatebuilder",
            "CFBundleIconFile": icon.name,
            "CFBundleName": "Godot Template Builder",
            "CFBundleExecutable": executable.name,
            "CFBundlePackageType": "APPL",
            "CFBundleShortVersionString": "0.1.0",
            "CFBundleVersion": "1",
            "NSHighResolutionCapable": True,
        }))

    tools = resources / "toolchain"
    tools.mkdir(parents=True)
    with tarfile.open(python_archive) as archive:
        archive.extractall(tools, filter="data")
    scons_dir = tools / "scons"
    with zipfile.ZipFile(scons_archive) as archive:
        archive.extractall(scons_dir)
    (scons_dir / "run.py").write_text(
        "from pathlib import Path\n"
        "import sys\n"
        "sys.path.insert(0, str(Path(__file__).resolve().parent))\n"
        "import SCons\n"
        "from SCons.Script import main\n"
        "if sys.argv[1:] == ['--version']:\n"
        "    print(SCons.__version__)\n"
        "else:\n"
        "    main()\n",
        encoding="utf-8",
    )
    with ThreadPoolExecutor(max_workers=len(sdk_paths)) as pool:
        installations = [
            pool.submit(install_sdk, tools / "emscripten" / version, *components)
            for version, components in sdk_paths.items()
        ]
        for installation in installations:
            installation.result()

    check_tools(tools, cache, windows)
    flags = ["-ldflags=-H=windowsgui"] if windows else []
    subprocess.run(
        [args.go, "build", *flags, "-o", executable, "."], cwd=ROOT, check=True,
        env={**os.environ, "GOOS": os_name, "GOARCH": arch, "CGO_ENABLED": "0"},
    )
    executable_name = executable.relative_to(staging)
    staging.rename(output)
    print(f"Packaged {output / executable_name}", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--go", default="go", help="Go compiler path")
    parser.add_argument("--cache", type=Path, required=True, help="Shared download and SDK cache")
    parser.add_argument("--output", type=Path, help="New destination for the complete app bundle")
    package(parser.parse_args())
