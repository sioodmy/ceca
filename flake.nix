{
  description = "Ceca";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachSystem [ "x86_64-linux" "aarch64-linux" ] (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        lib = pkgs.lib;

        runtimeDeps = with pkgs; [
          ffmpeg
          yt-dlp
        ];

        ceca = pkgs.rustPlatform.buildRustPackage {
          pname = "ceca";
          version = "0.1.0";
          src = lib.cleanSource ./.;

          cargoLock = {
            lockFile = ./Cargo.lock;
          };

          nativeBuildInputs = with pkgs; [
            pkg-config
            makeWrapper
          ];

          postInstall = ''
            wrapProgram $out/bin/ceca \
              --prefix PATH : ${lib.makeBinPath runtimeDeps}
          '';

          meta = with lib; {
            description = "Music library organizer with web frontend";
            mainProgram = "ceca";
          };
        };
      in
      {
        packages = {
          default = ceca;
          ceca = ceca;
        };

        apps.default = flake-utils.lib.mkApp {
          drv = ceca;
        };

        devShells.default = pkgs.mkShell {
          inputsFrom = [ ceca ];

          packages = with pkgs; [
            cargo
            rustc
            rust-analyzer
            rustfmt
            clippy
          ] ++ runtimeDeps;

          RUST_SRC_PATH = "${pkgs.rustPlatform.rustLibSrc}";
        };
      }
    );
}
