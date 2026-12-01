{
  description = "A remote terminal for bad networks: roams, survives lossy links, picks up where it left off";

  # nixos-26.05, the release nix-config builds every host from, as quoin's,
  # frisket's and chase's flakes take it. The package needs little from it
  # (a derivation that installs one file); the dev shell and the VM test
  # need the rest.
  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.05";

  outputs = { self, nixpkgs }:
    let
      lib = nixpkgs.lib;
      linuxSystems = [ "x86_64-linux" "aarch64-linux" ];
      # The dev shell's systems. mosey builds for darwin too (D10, D22:
      # nothing may rule macOS out), so there is a shell for a Mac; the
      # checks, which run VMs and the server's Linux-only sandbox, are
      # Linux's. Not x86_64-darwin: nixpkgs 26.05 is the last release to
      # support it (it warns so on evaluation), and an Intel Mac building
      # mosey has mise. CI evaluates every system it does not build on
      # (scripts/nix-eval-systems.sh).
      systems = linuxSystems ++ [ "aarch64-darwin" ];
      forAllSystems = lib.genAttrs systems;
      forLinux = lib.genAttrs linuxSystems;

      # THE PACKAGE IS THE RELEASE BINARY, not a build from source (Dan,
      # 2026-11-15): the binaries are built once, by mise's Go in CI's build
      # job, tested, attested and published (bootstrap.md §4.6), and
      # building them again here only made a second binary that was not the
      # one released. So a release's tag is a commit of its own, a child of
      # the released trunk commit, that adds nix/release.json: the version,
      # and for each system the asset's URL and hash (scripts/release-json.sh
      # writes it; ci.yml's release job commits and tags it). A flake fetched
      # as github:danielbodart/mosey/v<V> cannot see its tag, only its
      # commit, which is why the version is in the file.
      #
      # On trunk there is no such file and no package: pin a release tag.
      # Absent rather than an error, so `nix flake check` and the dev shell
      # still work on trunk.
      releaseFile = ./nix/release.json;
      release =
        if builtins.pathExists releaseFile
        then lib.importJSON releaseFile
        else null;

      # One static binary (D1) installed as bin/mosey, byte for byte the
      # file `binary` names: no stripping or patching, which a static Go
      # binary needs on neither NixOS nor darwin, and which would make it
      # differ from the release's SHA256SUMS and from what D7 copies to a
      # host.
      #
      # The shell completions are the binary's own (mosey -completion
      # SHELL), installed where bash-completion, zsh and fish look for a
      # package's. Running it needs a binary for the machine doing the
      # build; a cross build goes without them rather than failing.
      mkMosey = pkgs: { version, binary }: pkgs.stdenvNoCC.mkDerivation {
        pname = "mosey";
        inherit version;
        src = binary;
        dontUnpack = true;
        dontConfigure = true;
        dontBuild = true;
        nativeBuildInputs = [ pkgs.installShellFiles ];
        installPhase = ''
          runHook preInstall
          install -Dm0755 $src $out/bin/mosey
          runHook postInstall
        '';
        postInstall = lib.optionalString (pkgs.stdenvNoCC.buildPlatform.canExecute pkgs.stdenvNoCC.hostPlatform) ''
          installShellCompletion --cmd mosey \
            --bash <($out/bin/mosey -completion bash) \
            --zsh <($out/bin/mosey -completion zsh) \
            --fish <($out/bin/mosey -completion fish)
        '';
        dontFixup = true;
        meta = {
          description = "A remote terminal for bad networks: roams, survives lossy links, picks up where it left off";
          homepage = "https://github.com/danielbodart/mosey";
          license = lib.licenses.asl20;
          mainProgram = "mosey";
          # The four the release ships (D10), as release.json lists them.
          platforms = if release == null then [ ] else builtins.attrNames release.assets;
          sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
        };
      };

      # moseygui, mosey in its own window (docs/plans/gui-and-platforms.md),
      # from the release's asset too. Unlike mosey it is patched: it is
      # built with cgo against glibc (G3), and NixOS has no /lib64 loader
      # and no libEGL in a default path, so it gets Nix's loader, and a run
      # path to libglvnd (EGL) and to the Vulkan loader, which Gio opens
      # with dlopen. D7 never copies moseygui (G4), so the patched file
      # need not match SHA256SUMS.
      #
      # moseygui runs the static mosey next to its own file as its server
      # (G4: with cgo the Linux sandbox cannot filter every thread). So
      # both are in libexec/mosey, mosey as a link to the mosey package of
      # the same release, and bin/moseygui is a link: a profile with both
      # packages then has one bin/mosey.
      mkMoseygui = pkgs: { version, binary, mosey }: pkgs.stdenv.mkDerivation {
        pname = "moseygui";
        inherit version;
        src = binary;
        dontUnpack = true;
        dontConfigure = true;
        dontBuild = true;
        nativeBuildInputs = [ pkgs.autoPatchelfHook ];
        buildInputs = [ pkgs.libglvnd ];
        runtimeDependencies = [ pkgs.vulkan-loader ];
        installPhase = ''
          runHook preInstall
          install -Dm0755 $src $out/libexec/mosey/moseygui
          ln -s ${mosey}/bin/mosey $out/libexec/mosey/mosey
          mkdir -p $out/bin
          ln -s ../libexec/mosey/moseygui $out/bin/moseygui
          # The desktop entry and mosey's icon (§3.6), from this flake's
          # source: the release asset is the binary alone.
          install -Dm0644 ${./cmd/moseygui/moseygui.desktop} $out/share/applications/moseygui.desktop
          substituteInPlace $out/share/applications/moseygui.desktop \
            --replace-fail "Exec=moseygui " "Exec=$out/bin/moseygui "
          mkdir -p $out/share/icons
          cp -r ${./gnome-search-provider/icons/hicolor} $out/share/icons/hicolor
          runHook postInstall
        '';
        # The patched loader and run path work: -version prints before any
        # window opens, so it needs no display.
        doInstallCheck = true;
        installCheckPhase = ''
          runHook preInstallCheck
          [ "$($out/bin/moseygui -version)" = ${lib.escapeShellArg version} ]
          grep -qx "Exec=$out/bin/moseygui -new -close-if-idle" $out/share/applications/moseygui.desktop
          test -f $out/share/icons/hicolor/256x256/apps/mosey.png
          runHook postInstallCheck
        '';
        meta = {
          description = "mosey in its own window";
          homepage = "https://github.com/danielbodart/mosey";
          license = lib.licenses.asl20;
          mainProgram = "moseygui";
          platforms = if release == null then [ ] else builtins.attrNames (release.gui or { });
          sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
        };
      };

      # The release's package for each system it has an asset for, and
      # moseygui where the release has one (a release from before it has
      # no "gui" key).
      releasePackages =
        lib.mapAttrs
          (system: asset:
            let
              pkgs = nixpkgs.legacyPackages.${system};
              mosey = mkMosey pkgs {
                inherit (release) version;
                binary = pkgs.fetchurl { inherit (asset) url hash; };
              };
              gui = (release.gui or { }).${system} or null;
            in
            { inherit mosey; default = mosey; }
            // lib.optionalAttrs (gui != null) {
              moseygui = mkMoseygui pkgs {
                inherit (release) version;
                inherit mosey;
                binary = pkgs.fetchurl { inherit (gui) url hash; };
              };
            })
          release.assets;
    in
    {
      packages = if release == null then { } else releasePackages;

      # programs.mosey (nix/module.nix): mosey on PATH and its UDP ports
      # open, and the GNOME search provider as an option, off by default.
      # The key lets a configuration import it from more than one place
      # (a flake-parts module per feature, say) and still get it once.
      nixosModules.default = {
        key = "github:danielbodart/mosey#nixosModules.default";
        _file = ./nix/module.nix;
        imports = [ (import ./nix/module.nix self) ];
      };
      nixosModules.mosey = self.nixosModules.default;

      devShells = forAllSystems (system:
        let pkgs = nixpkgs.legacyPackages.${system}; in
        {
          default = pkgs.mkShell {
            # Go, as mise.toml pins its major.minor, for a shell without
            # mise; openssh for the end-to-end tests, which skip without an
            # sshd; shellcheck and actionlint for mise run check. mkShell's
            # stdenv brings a C compiler, so `CGO_ENABLED=1 go test -race
            # ./...` (mise run race) works here.
            packages = [ pkgs.go_1_27 pkgs.gopls pkgs.openssh pkgs.shellcheck pkgs.actionlint ];
            # Static, as the releases are (D1), rather than a dynamically
            # linked binary that works here and nowhere else.
            CGO_ENABLED = "0";
          };
        });

      # Only what needs Nix to check. The NixOS module (tests/module.nix).
      # And D7's install path on real machines: a client VM running mosey
      # against one server that has it and one that does not, which it
      # copies itself to (tests/install.nix). That tests the release
      # package, so it exists where nix/release.json does: on a release
      # tag, and in CI's nix job, which writes one for the binaries its own
      # run built. The tests, gofmt and vet are mise run check's.
      checks = forLinux (system:
        {
          # The module evaluates, with and without the search provider, and
          # the provider builds. A stand-in mosey, so this runs on trunk too.
          module = import ./tests/module.nix { inherit self nixpkgs system; };
        } // lib.optionalAttrs (self.packages ? ${system}) {
          vm-install = nixpkgs.legacyPackages.${system}.testers.runNixOSTest
            (import ./tests/install.nix { mosey = self.packages.${system}.mosey; });
        });

      formatter = forAllSystems (system: nixpkgs.legacyPackages.${system}.nixpkgs-fmt);
    };
}
