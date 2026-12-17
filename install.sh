#!/bin/sh
set -eu

# OpenBotKit installer
# curl -fsSL https://openbotkit.dev/install.sh | sh

REPO="73ai/openbotkit"
INSTALL_DIR="${OBK_INSTALL_DIR:-$HOME/.local/bin}"
OBK_DIR="$HOME/.obk"
VERSION=""
SWIFT_SRC_TMP=""
NEEDS_NEW_SHELL=""

log()   { printf "\033[1;32m==> %s\033[0m\n" "$1"; }
warn()  { printf "\033[1;33m    %s\033[0m\n" "$1"; }
fatal() { printf "\033[1;31merror: %s\033[0m\n" "$1" >&2; exit 1; }

check_cmd() { command -v "$1" >/dev/null 2>&1; }

need_cmd() {
    if ! check_cmd "$1"; then
        fatal "need '$1' (command not found)"
    fi
}

download() {
    if check_cmd curl; then
        curl -fsSL -o "$2" "$1"
    elif check_cmd wget; then
        wget -qO "$2" "$1"
    else
        fatal "need 'curl' or 'wget' (neither found)"
    fi
}

detect_platform() {
    need_cmd uname
    need_cmd mktemp
    need_cmd chmod
    need_cmd tar

    OS=$(uname -s | tr '[:upper:]' '[:lower:]')
    ARCH=$(uname -m)

    # Detect Rosetta 2: uname -m lies under translation
    if [ "$OS" = "darwin" ] && [ "$ARCH" = "x86_64" ]; then
        if sysctl hw.optional.arm64 2>/dev/null | grep -q ': 1'; then
            ARCH="arm64"
        fi
    fi

    case "$ARCH" in
        x86_64|amd64)  ARCH="amd64" ;;
        arm64|aarch64) ARCH="arm64" ;;
        *) fatal "unsupported architecture: $ARCH" ;;
    esac
    case "$OS" in
        darwin|linux) ;;
        *) fatal "unsupported OS: $OS" ;;
    esac
}

get_latest_version() {
    # The API allows 60 requests an hour per IP; the release page redirect has no such limit.
    if check_cmd curl; then
        curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" | sed -n 's#.*/releases/tag/##p'
        return
    fi
    download "https://api.github.com/repos/${REPO}/releases/latest" /dev/stdout 2>/dev/null \
        | grep '"tag_name"' | head -1 | sed 's/.*"tag_name": *"\([^"]*\)".*/\1/'
}

install_binary() {
    VERSION=$(get_latest_version)
    if [ -z "$VERSION" ]; then
        fatal "could not look up the latest release on GitHub. Check your connection and try again, or install from source:
    git clone https://github.com/${REPO} && cd openbotkit && make install
  requires: go (https://go.dev/dl/)"
    fi

    log "Downloading obk ${VERSION} (${OS}/${ARCH})"

    ARCHIVE="openbotkit_${VERSION#v}_${OS}_${ARCH}.tar.gz"
    URL="https://github.com/${REPO}/releases/download/${VERSION}/${ARCHIVE}"

    tmpdir=$(mktemp -d)
    trap 'rm -rf "$tmpdir"' EXIT

    download "$URL" "$tmpdir/$ARCHIVE"
    tar -xzf "$tmpdir/$ARCHIVE" -C "$tmpdir"

    mkdir -p "$INSTALL_DIR"
    mv "$tmpdir/obk" "$INSTALL_DIR/obk"
    chmod +x "$INSTALL_DIR/obk"
    ln -sf "$INSTALL_DIR/obk" "$INSTALL_DIR/openbotkit"
}

install_from_source() {
    if ! check_cmd go; then
        fatal "go is required to build from source — install it first: https://go.dev/dl/"
    fi

    log "Building obk from source"
    mkdir -p "$INSTALL_DIR"
    GOBIN="$INSTALL_DIR" go install "github.com/${REPO}@latest"
    ln -sf "$INSTALL_DIR/openbotkit" "$INSTALL_DIR/obk"
}

install_macos_app() {
    [ "$OS" = "darwin" ] || return 0
    [ -n "$VERSION" ] || return 0

    app_asset="openbotkit-app_${VERSION#v}_darwin_${ARCH}.tar.gz"
    app_base="https://github.com/${REPO}/releases/download/${VERSION}"
    app_tmp=$(mktemp -d)

    if ! download "$app_base/$app_asset" "$app_tmp/$app_asset" 2>/dev/null; then
        warn "OpenBotKit.app is not part of ${VERSION}, so macOS asks for permissions again after every update"
        rm -rf "$app_tmp"
        return 0
    fi

    log "Installing OpenBotKit.app"
    download "$app_base/openbotkit_${VERSION#v}_checksums.txt" "$app_tmp/checksums.txt"
    expected=$(awk -v name="$app_asset" '$2 == name { print $1 }' "$app_tmp/checksums.txt")
    actual=$(shasum -a 256 "$app_tmp/$app_asset" | awk '{ print $1 }')
    if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
        fatal "checksum mismatch for $app_asset"
    fi

    app_dir="$HOME/Applications/OpenBotKit.app"
    mkdir -p "$HOME/Applications"
    rm -rf "$app_dir.new" "$app_dir.old"
    mkdir "$app_dir.new"
    tar -xzf "$app_tmp/$app_asset" -C "$app_dir.new" --strip-components=1
    if [ -d "$app_dir" ]; then mv "$app_dir" "$app_dir.old"; fi
    mv "$app_dir.new" "$app_dir"
    rm -rf "$app_dir.old" "$app_tmp"

    if ls "$OBK_DIR"/bin/openbotkit-* >/dev/null 2>&1; then
        warn "Your background services still start through shell wrappers. Run 'obk service install' to move them onto OpenBotKit.app."
    fi
}

install_macos_helper() {
    [ "$OS" = "darwin" ] || return 0

    log "Installing macOS helper (Apple Contacts & Notes)"
    mkdir -p "$OBK_DIR/bin"

    # Try pre-built binary from release
    if [ -n "$VERSION" ]; then
        HELPER_URL="https://github.com/${REPO}/releases/download/${VERSION}/obkmacos-darwin-${ARCH}"
        if download "$HELPER_URL" "$OBK_DIR/bin/obkmacos" 2>/dev/null; then
            chmod +x "$OBK_DIR/bin/obkmacos"
            return 0
        fi
    fi

    # Build from source if swiftc available
    if check_cmd swiftc; then
        SCRIPT_DIR="$(cd "$(dirname "$0")" 2>/dev/null && pwd || echo "")"
        if [ -n "$SCRIPT_DIR" ] && [ -f "$SCRIPT_DIR/swift/obkmacos.swift" ]; then
            SWIFT_SRC="$SCRIPT_DIR/swift/obkmacos.swift"
        else
            SWIFT_SRC=$(mktemp)
            download "https://raw.githubusercontent.com/${REPO}/master/swift/obkmacos.swift" "$SWIFT_SRC"
            SWIFT_SRC_TMP="$SWIFT_SRC"
        fi
        swiftc -O -o "$OBK_DIR/bin/obkmacos" "$SWIFT_SRC"
        if [ -n "$SWIFT_SRC_TMP" ]; then rm -f "$SWIFT_SRC_TMP"; fi
    else
        log "Xcode Command Line Tools required for Apple Contacts/Notes"
        xcode-select --install 2>/dev/null || true
        warn "Complete the Xcode install dialog, then re-run this script"
    fi
}

# Create an env script that can be sourced from shell rc files
write_env_script() {
    mkdir -p "$OBK_DIR"
    cat > "$OBK_DIR/env" <<ENVEOF
# OpenBotKit PATH setup (sourced by shell rc)
case ":\${PATH}:" in
    *":${INSTALL_DIR}:"*) ;;
    *) export PATH="${INSTALL_DIR}:\$PATH" ;;
esac
ENVEOF
}

ensure_path() {
    write_env_script

    case ":$PATH:" in
        *":$INSTALL_DIR:"*) return 0 ;;
    esac
    NEEDS_NEW_SHELL=1
    SOURCE_LINE=". \"$OBK_DIR/env\""

    case "${SHELL:-}" in
        */zsh)  [ -e "$HOME/.zshrc" ] || touch "$HOME/.zshrc" ;;
        */bash) [ -e "$HOME/.bashrc" ] || [ -e "$HOME/.bash_profile" ] || [ -e "$HOME/.profile" ] || touch "$HOME/.profile" ;;
    esac

    for rc in "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.profile"; do
        if [ ! -f "$rc" ] || grep -q "$OBK_DIR/env" "$rc" 2>/dev/null; then
            continue
        fi
        if [ -w "$rc" ]; then
            printf '\n# OpenBotKit\n%s\n' "$SOURCE_LINE" >> "$rc"
        else
            warn "$rc is read-only. Add this line to your shell config yourself:"
            warn "  $SOURCE_LINE"
        fi
    done

    # Also write GITHUB_PATH for CI environments
    if [ -n "${GITHUB_PATH:-}" ]; then
        echo "$INSTALL_DIR" >> "$GITHUB_PATH"
    fi

    export PATH="$INSTALL_DIR:$PATH"
}

install_skills() {
    if check_cmd obk; then
        log "Installing skills"
        obk update --skills-only 2>/dev/null || true
    fi
}

print_done() {
    echo ""
    log "OpenBotKit installed successfully!"
    echo ""
    echo "  Get started:"
    echo "    \$ obk setup"
    echo ""
    if [ -n "$NEEDS_NEW_SHELL" ]; then
        warn "To use obk in this terminal, run: . \"$OBK_DIR/env\""
    fi
}

main() {
    detect_platform

    if [ "${1:-}" = "--source" ]; then
        install_from_source
    else
        install_binary
    fi

    install_macos_app
    install_macos_helper
    ensure_path
    install_skills
    print_done
}

main "$@"
