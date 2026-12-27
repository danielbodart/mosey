# What scripts/build-gui.sh needs to build moseygui on Linux (G3 in
# docs/plans/gui-and-platforms.md, S8 §2): the C libraries Gio links on
# Wayland as static archives (.a), so that they go inside the binary and
# it needs only libc.so.6 and libEGL.so.1 from the system; zig, the C
# compiler; and the tools of the build's checks.
#
# nixpkgs is the flake's own pin, read from flake.lock, so there is one
# pin and the glibc floor check runs against the glibc the flake has.
# It is a plain Nix file, not a flake output: the flake's packages are
# release binaries (flake.nix says why), and this is only a build input.
let
  lock = builtins.fromJSON (builtins.readFile ../flake.lock);
  locked = lock.nodes.${lock.nodes.root.inputs.nixpkgs}.locked;
  pkgs = import
    (builtins.fetchTarball {
      url = "https://github.com/${locked.owner}/${locked.repo}/archive/${locked.rev}.tar.gz";
      sha256 = locked.narHash;
    })
    { };
  st = pkgs.makeStaticLibraries pkgs.stdenv;
in
{
  libffi = pkgs.libffi.override { stdenv = st; };
  wayland = pkgs.wayland.override {
    stdenv = st;
    withDocumentation = false;
  };
  # Only what Gio's Wayland backend calls: no X11 part, no keyboard-layout
  # registry, no tools.
  xkbcommon = (pkgs.libxkbcommon.override {
    stdenv = st;
    withWaylandTools = false;
  }).overrideAttrs (o: {
    mesonFlags = (o.mesonFlags or [ ]) ++ [
      "-Denable-x11=false"
      "-Denable-xkbregistry=false"
      "-Denable-tools=false"
    ];
  });
  # libEGL comes from the system at run time (glvnd dispatches to the
  # driver); only its headers and .pc file are used to build. Gio loads
  # libvulkan with dlopen, so only Vulkan's headers are needed.
  libglvnd = pkgs.libglvnd;
  # zig 0.16, as zigkit pins it: the C compiler (zig cc).
  zig = pkgs.zig_0_16;
  inherit (pkgs) pkg-config vulkan-headers binutils;
  # The headless harness (scripts/gui-harness.sh, §3.8): a compositor
  # with no screen, a virtual keyboard, a screenshot tool, and Mesa's
  # software drivers, so that it needs no GPU and no system libraries.
  inherit (pkgs) sway-unwrapped wtype grim mesa vulkan-loader;
  # wl-copy and wl-paste: the harness reads and sets the clipboard and the
  # primary selection with them (Dan, 2026-12-01). A test tool only: it
  # does not go into moseygui or the release.
  inherit (pkgs) wl-clipboard;
  # sshd, ssh-keygen, ssh-agent and ssh-add: the harness's jump host and
  # destination are a throwaway sshd on 127.0.0.1, with a throwaway agent
  # (jump.md §18). A test tool only.
  inherit (pkgs) openssh;
  # The AT-SPI check (scripts/gui-a11y.sh, docs/spec/accessibility.md
  # §7): a private accessibility bus (dbus-daemon), the registry
  # (at-spi2-core's at-spi2-registryd), and a screen reader's library,
  # libatspi, through pyatspi, as Orca uses it. Test tools only: they do
  # not go into moseygui or the release. gobject-introspection gives the
  # typelibs that pyatspi loads.
  inherit (pkgs) dbus at-spi2-core gobject-introspection;
  a11y-python = pkgs.python3.withPackages (ps: [ ps.pyatspi ps.pygobject3 ]);
}
