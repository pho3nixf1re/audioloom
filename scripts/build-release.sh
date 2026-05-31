#!/usr/bin/env bash
set -euo pipefail

PLATFORMS=(linux-amd64 darwin-amd64 darwin-arm64)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
BUILD_DIR="${REPO_ROOT}/build"

for platform in "${PLATFORMS[@]}"; do
	echo "Building ${platform}..."

	nix_link="${BUILD_DIR}/.nix-${platform}"
	out_dir="${BUILD_DIR}/${platform}"

	nix build "${REPO_ROOT}#${platform}" --out-link "${nix_link}"

	rm -rf "${out_dir}"
	mkdir -p "${out_dir}"
	cp "${nix_link}/bin/audioloom" "${out_dir}/audioloom"
	rm -f "${nix_link}"

	echo "  -> ${out_dir}/audioloom"
done

echo ""
echo "Done. Release binaries:"
for platform in "${PLATFORMS[@]}"; do
	echo "  build/${platform}/audioloom"
done
