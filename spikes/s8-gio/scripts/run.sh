#!/usr/bin/env bash
# Runs an S8 binary on NixOS, which has no libvulkan.so.1 in the default
# library path. A Nix package of the GUI would add this path itself.
set -euo pipefail
cd "$(dirname "$0")/.."
vl=$(nix-build --no-out-link static-libs.nix -A vulkan-loader)
LD_LIBRARY_PATH="$vl/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}" exec "$@"
