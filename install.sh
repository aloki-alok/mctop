#!/bin/sh
# Install the latest mctop release. Usage:
#   curl -fsSL https://mctop.org/install | sh
# Override the install directory with MCTOP_INSTALL_DIR (default /usr/local/bin,
# falling back to $HOME/.local/bin when that is not writable).
set -eu

REPO="aloki-alok/mctop"

err() {
	echo "install: $1" >&2
	exit 1
}

need() {
	command -v "$1" >/dev/null 2>&1 || err "missing required command: $1"
}

need uname
need tar
if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL "$1" -o "$2"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -qO "$2" "$1"; }
else
	err "need curl or wget"
fi

os=$(uname -s)
case "$os" in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) err "unsupported OS: $os (use the prebuilt binaries on GitHub Releases)" ;;
esac

arch=$(uname -m)
case "$arch" in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) err "unsupported architecture: $arch" ;;
esac

archive="mctop_${os}_${arch}.tar.gz"
base="https://github.com/${REPO}/releases/latest/download"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

echo "install: downloading $archive"
fetch "${base}/${archive}" "${tmp}/${archive}" || err "download failed; no release for ${os}/${arch} yet?"

echo "install: verifying checksum"
fetch "${base}/checksums.txt" "${tmp}/checksums.txt" || err "could not fetch checksums"
if command -v sha256sum >/dev/null 2>&1; then
	sum=$(sha256sum "${tmp}/${archive}" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
	sum=$(shasum -a 256 "${tmp}/${archive}" | awk '{print $1}')
else
	err "need sha256sum or shasum to verify the download"
fi
grep -q "$sum" "${tmp}/checksums.txt" || err "checksum mismatch, refusing to install"

tar -xzf "${tmp}/${archive}" -C "$tmp" mctop || err "could not extract mctop"

if [ -n "${MCTOP_INSTALL_DIR:-}" ]; then
	dir="$MCTOP_INSTALL_DIR"
	mkdir -p "$dir" || err "cannot create $dir"
else
	dir="/usr/local/bin"
	if [ ! -w "$dir" ]; then
		dir="${HOME}/.local/bin"
		mkdir -p "$dir"
	fi
fi
install -m 0755 "${tmp}/mctop" "${dir}/mctop"

echo "install: $("${dir}/mctop" version) installed to ${dir}/mctop"

completion() {
	mkdir -p "$(dirname "$2")" 2>/dev/null && "${dir}/mctop" completion "$1" >"$2" 2>/dev/null && echo "install: $1 completions in $2"
}
if [ -z "${MCTOP_NO_COMPLETIONS:-}" ] && "${dir}/mctop" completion bash >/dev/null 2>&1; then
	if command -v bash >/dev/null 2>&1; then
		completion bash "${XDG_DATA_HOME:-${HOME}/.local/share}/bash-completion/completions/mctop"
	fi
	if command -v fish >/dev/null 2>&1; then
		completion fish "${XDG_CONFIG_HOME:-${HOME}/.config}/fish/completions/mctop.fish"
	fi
	if command -v zsh >/dev/null 2>&1; then
		zdir=$(zsh -ic 'for d in $fpath; do [[ -w $d && ( $d == $HOME/* || $d == */site-functions ) ]] && { print -r -- $d; break; }; done' </dev/null 2>/dev/null | tail -n 1)
		if [ -n "$zdir" ] && [ -d "$zdir" ]; then
			completion zsh "${zdir}/_mctop"
		else
			echo "install: for zsh completions, run: mctop completion zsh > ~/.zfunc/_mctop, and add fpath+=~/.zfunc before compinit in ~/.zshrc"
		fi
	fi
fi
case ":${PATH}:" in
	*":${dir}:"*) ;;
	*) echo "install: add ${dir} to your PATH to run mctop" ;;
esac
found=$(command -v mctop 2>/dev/null || true)
if [ -n "$found" ] && [ "$found" != "${dir}/mctop" ]; then
	echo "install: warning: ${found} runs first on your PATH, and it is $("$found" version 2>/dev/null || echo "another build")"
	echo "install: remove it (Homebrew: brew uninstall mctop), or put ${dir} earlier on PATH"
fi
