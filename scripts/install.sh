#!/usr/bin/env sh
set -eu

repo="markthebault/interplan"
binary="interplan"

fail() {
  echo "interplan installer: $*" >&2
  exit 1
}

need() {
  command -v "$1" >/dev/null 2>&1 || fail "required command not found: $1"
}

need uname
need mktemp
need tar
need awk
need sed

if command -v curl >/dev/null 2>&1; then
  resolve_latest_tag() {
    latest_url="$(curl --proto '=https' --tlsv1.2 -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest")" || return 1
    printf '%s\n' "$latest_url" | sed -n 's#.*/releases/tag/\([^/?#]*\).*#\1#p'
  }
  download() {
    curl --proto '=https' --tlsv1.2 -fsSL "$1" -o "$2"
  }
elif command -v wget >/dev/null 2>&1; then
  resolve_latest_tag() {
    wget --https-only --secure-protocol=TLSv1_2 --server-response --spider "https://github.com/$repo/releases/latest" 2>&1 \
      | awk 'tolower($1) == "location:" && $2 ~ /\/releases\/tag\// { loc = $2 } END { sub(/\r$/, "", loc); print loc }' \
      | sed -n 's#.*/releases/tag/\([^/?#]*\).*#\1#p'
  }
  download() {
    wget --https-only --secure-protocol=TLSv1_2 -qO "$2" "$1"
  }
else
  fail "required command not found: curl or wget"
fi

os_raw="$(uname -s)"
arch_raw="$(uname -m)"

case "$os_raw" in
  Darwin) os="darwin" ;;
  Linux) os="linux" ;;
  *) fail "unsupported operating system: $os_raw. Download a release manually from https://github.com/$repo/releases" ;;
esac

case "$arch_raw" in
  x86_64|amd64) arch="amd64" ;;
  arm64|aarch64) arch="arm64" ;;
  *) fail "unsupported architecture: $arch_raw" ;;
esac

install_dir="${INTERPLAN_INSTALL_DIR:-}"
if [ -z "$install_dir" ]; then
  if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
    install_dir="/usr/local/bin"
  else
    install_dir="$HOME/.local/bin"
  fi
fi

tag="${INTERPLAN_VERSION:-}"
if [ -z "$tag" ]; then
  tag="$(resolve_latest_tag)" || fail "could not determine latest release tag"
fi
[ -n "$tag" ] || fail "could not determine latest release tag"

if ! printf '%s\n' "$tag" | awk '/^v[0-9]+\.[0-9]+\.[0-9]+([-.][A-Za-z0-9.]+)?$/ { ok = 1 } END { exit !ok }'; then
  fail "invalid release tag: $tag"
fi

archive="interplan_${tag}_${os}_${arch}.tar.gz"
base_url="https://github.com/$repo/releases/download/$tag"
archive_url="$base_url/$archive"
checksums_url="$base_url/checksums.txt"

tmp="$(mktemp -d)"
staged=""
cleanup() {
  rm -rf "$tmp"
  if [ -n "$staged" ] && [ -e "$staged" ]; then
    rm -f "$staged"
  fi
}
trap cleanup EXIT INT TERM

echo "Installing interplan $tag for $os/$arch"
download "$archive_url" "$tmp/$archive" || fail "could not download $archive_url"
download "$checksums_url" "$tmp/checksums.txt" || fail "could not download $checksums_url"

expected="$(awk -v f="$archive" '$2 == f { print tolower($1); exit }' "$tmp/checksums.txt")"
[ -n "$expected" ] || fail "checksum for $archive not found"
if ! printf '%s\n' "$expected" | awk 'length($0) == 64 && /^[0-9a-f]+$/ { ok = 1 } END { exit !ok }'; then
  fail "invalid checksum format for $archive"
fi

if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp/$archive" | awk '{ print tolower($1) }')"
elif command -v shasum >/dev/null 2>&1; then
  actual="$(shasum -a 256 "$tmp/$archive" | awk '{ print tolower($1) }')"
else
  fail "required command not found: sha256sum or shasum"
fi

[ "$actual" = "$expected" ] || fail "checksum mismatch for $archive"

tar -xzf "$tmp/$archive" -C "$tmp" "$binary" || fail "could not extract $binary from $archive"
[ -f "$tmp/$binary" ] && [ ! -L "$tmp/$binary" ] || fail "archive did not contain regular file $binary"

mkdir -p "$install_dir"
staged="$(mktemp "$install_dir/.${binary}.tmp.XXXXXX")"
cp "$tmp/$binary" "$staged"
chmod 755 "$staged"
mv -f "$staged" "$install_dir/$binary"
staged=""

echo "Installed $binary to $install_dir/$binary"

case ":$PATH:" in
  *":$install_dir:"*) ;;
  *)
    echo "Note: $install_dir is not in your PATH. Add it to use '$binary' from any shell."
    ;;
esac

"$install_dir/$binary" --help >/dev/null 2>&1 || true
