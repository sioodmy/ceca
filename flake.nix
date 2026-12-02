{
  description = "Ceca — Minimalist desktop music player & library manager for ceca.db";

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
          mpv
          ffmpeg
          yt-dlp
          transmission_4
          wireplumber
        ];

        cecaWeb = pkgs.buildNpmPackage {
          pname = "ceca-web";
          version = "2.0.0";
          src = ./web;
          npmDepsHash = "sha256-RaDD8hIBMm/jRMb/uRR2jFAPVTDWT5YM1nwnW0KSsb8=";
          CECA_WEB_OUTDIR = "dist";

          installPhase = ''
            runHook preInstall
            mkdir -p $out
            cp -r dist/* $out/
            runHook postInstall
          '';
        };

        cecad = pkgs.buildGoModule {
          pname = "cecad";
          version = "2.0.0";
          src = ./daemon;
          vendorHash = "sha256-EBu+0qGj8utsxpLh6CeRREhIEKPdUGX8h2pD+wKPuwY=";
          subPackages = [ "cmd/cecad" ];

          preBuild = ''
            rm -rf internal/server/webdist
            mkdir -p internal/server/webdist
            cp -r ${cecaWeb}/* internal/server/webdist/
          '';

          ldflags = [ "-s" "-w" ];

          nativeBuildInputs = with pkgs; [ makeWrapper ];

          postInstall = ''
            wrapProgram $out/bin/cecad \
              --prefix PATH : ${lib.makeBinPath runtimeDeps}
          '';

          meta = with lib; {
            description = "Ceca background music daemon (mpv + MPRIS2 + ceca.db manager)";
            mainProgram = "cecad";
          };
        };

        ceca = pkgs.stdenv.mkDerivation {
          pname = "ceca";
          version = "2.0.0";
          src = ./desktop;

          nativeBuildInputs = with pkgs; [
            pkg-config
            wrapGAppsHook4
            makeWrapper
            desktop-file-utils
          ];

          buildInputs = with pkgs; [
            gtk4
            webkitgtk_6_0
            glib-networking
            hicolor-icon-theme
            gst_all_1.gstreamer
            gst_all_1.gst-plugins-base
            gst_all_1.gst-plugins-good
            gst_all_1.gst-plugins-bad
          ];

          buildPhase = ''
            runHook preBuild
            $CC -O2 -Wall -Wextra -o ceca src/main.c $(pkg-config --cflags --libs gtk4 webkitgtk-6.0)
            runHook postBuild
          '';

          installPhase = ''
            runHook preInstall
            mkdir -p $out/bin \
              $out/share/applications \
              $out/share/icons/hicolor/scalable/apps \
              $out/share/systemd/user

            install -m 755 ceca $out/bin/ceca
            ln -s ${cecad}/bin/cecad $out/bin/cecad

            install -m 644 data/dev.ceca.player.desktop $out/share/applications/dev.ceca.player.desktop
            install -m 644 data/dev.ceca.player.svg $out/share/icons/hicolor/scalable/apps/dev.ceca.player.svg
            desktop-file-validate $out/share/applications/dev.ceca.player.desktop
            substitute data/cecad.service $out/share/systemd/user/cecad.service \
              --replace-fail "@cecad@" "$out/bin/cecad"
            runHook postInstall
          '';

          preFixup = ''
            gappsWrapperArgs+=(
              --prefix PATH : ${lib.makeBinPath ([ cecad ] ++ runtimeDeps)}
            )
          '';

          meta = with lib; {
            description = "Ceca desktop music player & library manager for ceca.db";
            mainProgram = "ceca";
          };
        };
      in
      {
        packages = {
          default = ceca;
          ceca = ceca;
          cecad = cecad;
          web = cecaWeb;
        };

        apps = {
          default = flake-utils.lib.mkApp { drv = ceca; };
          cecad = flake-utils.lib.mkApp { drv = cecad; };
        };

        devShells.default = pkgs.mkShell {
          nativeBuildInputs = with pkgs; [
            pkg-config
            gcc
            go
            nodejs_24
            gnumake
          ];

          buildInputs = with pkgs; [
            gtk4
            webkitgtk_6_0
            glib-networking
            gst_all_1.gstreamer
            gst_all_1.gst-plugins-base
            gst_all_1.gst-plugins-good
            gst_all_1.gst-plugins-bad
          ];

          packages = runtimeDeps;
        };
      }
    );
}
