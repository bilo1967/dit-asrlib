"""Prepare the pinned upstream toolchain and the configure-only entry point."""

import sys
from pathlib import Path


def replace_once(text, old, new):
    if text.count(old) != 1:
        raise ValueError(f"Unexpected upstream Kroko source around {old!r}")
    return text.replace(old, new, 1)


def remove_section(text, start, end):
    opening = text.index(start)
    closing = text.index(end, opening)
    return text[:opening] + text[closing:]


source, output = map(Path, sys.argv[1:])
output.mkdir(parents=True, exist_ok=True)

dockerfile = (source / "Dockerfile.windows").read_text(encoding="utf-8")
dockerfile = replace_once(dockerfile, "ARG XWIN_VERSION=0.6.5", "ARG XWIN_VERSION=0.10.0")
start = dockerfile.index("    nsis " + "\\")
end = dockerfile.index("\n\n# Modern CMake", start)
dockerfile = (
    dockerfile[:start]
    + "    python3 " + "\\" + "\n && rm -rf /var/lib/apt/lists/*"
    + dockerfile[end:]
)
dockerfile = replace_once(dockerfile, "curl -sLo /tmp/cmake.tar.gz", "curl -fsSL --retry 2 --connect-timeout 10 --max-time 120 -o /tmp/cmake.tar.gz")
dockerfile = replace_once(dockerfile, "curl -sLo xwin.tar.gz", "curl -fsSL --retry 2 --connect-timeout 10 --max-time 120 -o xwin.tar.gz")
dockerfile = remove_section(dockerfile, "# Cache Microsoft's VC++", "ENV XWIN_DIR")
dockerfile = remove_section(dockerfile, "# Windows CPython target", "# Sherpa-onnx's cmake/show-info")
dockerfile = remove_section(dockerfile, "# Windows-native OpenSSL", "ENV OPENSSL_ROOT_DIR")
dockerfile = dockerfile[:dockerfile.index("COPY in_windows_container.sh")]
(output / "Dockerfile").write_bytes(dockerfile.encode("utf-8"))

script = (source / "in_windows_container.sh").read_text(encoding="utf-8")
script = script[:script.index("# Build only the online websocket server target")]
script = replace_once(script, 'INSTALL_DIR=/out', 'INSTALL_DIR="$BUILD_DIR/install"')
script = replace_once(script, 'rm -rf "$BUILD_DIR"\n', "")
script = replace_once(script, 'find "$INSTALL_DIR" -mindepth 1 -maxdepth 1 -exec rm -rf {} +\n', "")
script = replace_once(script, "OPENFST_DIR=/tmp/openfst-prepatched", 'OPENFST_DIR="$BUILD_DIR/openfst-prepatched"')
(output / "configure.sh").write_bytes(script.encode("utf-8"))
