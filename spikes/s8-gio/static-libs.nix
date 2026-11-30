# The C libraries Gio links on Wayland, as static archives (.a) built
# against glibc, and the build-time tools S8's build script needs. The
# archives go inside the GUI binary, so that it needs only libc.so.6 and
# the GPU driver from the system (S8 FINDINGS, option B).
#
# nixpkgs is mosey's own pin (flake.lock), so the spike builds against the
# same glibc as mosey. Its glibc headers set the binary's glibc floor.
let
  pkgs = import (builtins.fetchTarball {
    url = "https://github.com/NixOS/nixpkgs/archive/94c3211b0ee8ba969a3f12eb4aff8ba0f72971dd.tar.gz";
    sha256 = "sha256-IEuDsf80ubivfpidbRsIm30HVo7PZIdZt1stRsbaY4Y=";
  }) { };
  st = pkgs.makeStaticLibraries pkgs.stdenv;
in {
  libffi = pkgs.libffi.override { stdenv = st; };
  wayland = pkgs.wayland.override { stdenv = st; withDocumentation = false; };
  # Only what Gio's Wayland backend calls: no X11 part, no keyboard-layout
  # registry, no tools.
  xkbcommon = (pkgs.libxkbcommon.override { stdenv = st; withWaylandTools = false; }).overrideAttrs (o: {
    mesonFlags = (o.mesonFlags or [ ]) ++ [ "-Denable-x11=false" "-Denable-xkbregistry=false" "-Denable-tools=false" ];
  });
  # Gio loads libvulkan with dlopen, so only its headers are needed to
  # compile. vulkan-loader is for running the spike on NixOS, which has no
  # libvulkan.so.1 in the default library path.
  # libEGL comes from the system at run time (glvnd dispatches to the
  # driver). Only its headers and its .pc file are used to build, for the
  # variant with OpenGL on.
  libglvnd = pkgs.libglvnd;
  inherit (pkgs) pkg-config vulkan-headers vulkan-loader binutils;
  # The headless test harness: a compositor with no screen, keys, screenshots.
  inherit (pkgs) sway wtype grim;
  # The default font of the GUI (JetBrains Mono, SIL OFL 1.1).
  inherit (pkgs) jetbrains-mono;
}
