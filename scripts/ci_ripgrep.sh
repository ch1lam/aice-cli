#!/usr/bin/env bash
# Put the ripgrep release pinned in internal/deps/versions.go on PATH for the
# later steps of a GitHub Actions job.
set -euo pipefail

platform="$(go env GOOS)/$(go env GOARCH)"
# The asset map comes before the SHA-256 map in versions.go.
read -r asset sha256 < <(awk -F'"' -v platform="$platform" '
	/^var ripgrep(Asset|SHA256)/ { inside = 1 }
	/^}/ { inside = 0 }
	inside && $2 == platform { printf "%s ", $4 }
	END { print "" }' internal/deps/versions.go)
version="${asset#ripgrep-}"
version="${version%%-*}"

cd "$RUNNER_TEMP"
curl -fsSL --connect-timeout 15 --max-time 120 --retry 3 -o "$asset" \
	"https://github.com/BurntSushi/ripgrep/releases/download/${version}/${asset}"
if command -v sha256sum >/dev/null; then
	got="$(sha256sum "$asset" | cut -d' ' -f1)"
else
	got="$(shasum -a 256 "$asset" | cut -d' ' -f1)"
fi
[ "$got" = "$sha256" ] || { echo "ripgrep checksum mismatch: $got" >&2; exit 1; }

case "$asset" in
	*.zip)
		# Git Bash has no unzip, and its GNU tar cannot read zip archives.
		"$(cygpath "$SYSTEMROOT")/System32/tar.exe" -xf "$asset"
		directory="$(cygpath -w "$PWD/${asset%.zip}")"
		;;
	*) tar -xzf "$asset"; directory="$PWD/${asset%.tar.gz}" ;;
esac
echo "$directory" >> "$GITHUB_PATH"
"$directory/rg" --version
