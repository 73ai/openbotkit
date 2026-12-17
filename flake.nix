{
  description = "OpenBotKit";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "aarch64-darwin" ];
      forAll = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
      version = self.shortRev or self.dirtyShortRev or "dev";
      macApp = pkgs: obk: pkgs.runCommand "obk-app" { } ''
        mkdir -p $out/Contents/MacOS
        cp ${obk}/bin/openbotkit $out/Contents/MacOS/openbotkit
        cp ${pkgs.writeText "Info.plist" (pkgs.lib.generators.toPlist { escape = true; } {
          CFBundleExecutable = "openbotkit";
          CFBundleIdentifier = "com.73ai.openbotkit";
          CFBundleName = "OpenBotKit";
          CFBundlePackageType = "APPL";
          LSUIElement = true;
          NSAppleEventsUsageDescription = "OpenBotKit syncs your Apple Notes.";
          NSContactsUsageDescription = "OpenBotKit syncs your contacts.";
        })} $out/Contents/Info.plist
      '';
    in
    {
      packages = forAll (pkgs: rec {
        obk = (pkgs.buildGoModule.override { go = pkgs.go_1_26; }) {
          pname = "obk";
          inherit version;
          src = self;
          vendorHash = "sha256-o3uCh8SOSM4ZOTLQj0aSK6ZTbsGFQ/IowD96fjkCTvE=";
          subPackages = [ "." ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X github.com/73ai/openbotkit/internal/cli.Version=${version}" ];
          doCheck = false;
          postInstall = "ln -s $out/bin/openbotkit $out/bin/obk";
          meta.mainProgram = "obk";
        };
        default = obk;
      });

      devShells = forAll (pkgs: {
        default = pkgs.mkShell { packages = [ pkgs.go_1_26 pkgs.gopls ]; };
      });

      homeManagerModules.default = { config, lib, pkgs, ... }:
        let
          cfg = config.services.obk;
          home = config.home.homeDirectory;
          env = { HOME = home; PATH = "${cfg.package}/bin:/usr/bin:/bin"; };
          app = "${home}/Applications/OpenBotKit.app";
          program = if pkgs.stdenv.hostPlatform.isDarwin then "${app}/Contents/MacOS/openbotkit" else "${cfg.package}/bin/obk";
          args = name: [ program "service" "run" name ] ++ cfg.${name}.extraArgs;
          mkService = name: lib.mkIf cfg.${name}.enable {
            systemd.user.services."obk-${name}" = lib.mkIf pkgs.stdenv.hostPlatform.isLinux {
              Unit = { Description = "OpenBotKit ${name}"; After = [ "network.target" ]; };
              Service = {
                ExecStart = lib.escapeShellArgs (args name);
                Environment = lib.mapAttrsToList (k: v: "${k}=${v}") env;
                Restart = "on-failure";
                RestartSec = 5;
              };
              Install.WantedBy = [ "default.target" ];
            };
            launchd.agents."obk-${name}" = lib.mkIf pkgs.stdenv.hostPlatform.isDarwin {
              enable = true;
              config = {
                Label = "com.openbotkit.obk.${name}";
                ProgramArguments = args name;
                EnvironmentVariables = env;
                RunAtLoad = true;
                KeepAlive = true;
                StandardOutPath = "${home}/.obk/${name}.log";
                StandardErrorPath = "${home}/.obk/${name}.log";
              };
            };
          };
          serviceOpts = name: {
            enable = lib.mkEnableOption "obk ${name}";
            extraArgs = lib.mkOption { type = lib.types.listOf lib.types.str; default = [ ]; };
          };
        in
        {
          options.services.obk = {
            package = lib.mkOption {
              type = lib.types.package;
              default = self.packages.${pkgs.stdenv.hostPlatform.system}.obk;
            };
            signingIdentity = lib.mkOption {
              type = lib.types.str;
              default = "-";
              description = "Keychain identity that signs OpenBotKit.app, so macOS keeps its permissions across updates. The default signs ad hoc, and macOS asks again after every update.";
              example = "Developer ID Application: Jane Doe (ABCDE12345)";
            };
            daemon = serviceOpts "daemon";
            server = serviceOpts "server";
          };
          config = lib.mkMerge [
            (lib.mkIf (cfg.daemon.enable || cfg.server.enable) { home.packages = [ cfg.package ]; })
            (lib.mkIf (pkgs.stdenv.hostPlatform.isDarwin && (cfg.daemon.enable || cfg.server.enable)) {
              home.activation.obkApp = lib.hm.dag.entryBetween [ "setupLaunchAgents" ] [ "writeBoundary" ]
                "run ${pkgs.writeShellScript "install-obk-app" ''
                  set -eu
                  app=${lib.escapeShellArg app}
                  source=${macApp pkgs cfg.package}
                  identity=${lib.escapeShellArg cfg.signingIdentity}
                  stamp="$HOME/.local/state/obk/app-source"
                  [ -d "$app" ] && [ "$(cat "$stamp" 2>/dev/null)" = "$source $identity" ] && exit 0
                  mkdir -p "$(dirname "$app")" "$(dirname "$stamp")"
                  rm -rf "$app.new"
                  cp -R "$source" "$app.new"
                  chmod -R u+w "$app.new"
                  /usr/bin/codesign --force --sign "$identity" "$app.new"
                  rm -rf "$app"
                  mv "$app.new" "$app"
                  echo "$source $identity" > "$stamp"
                ''}";
            })
            (mkService "daemon")
            (mkService "server")
          ];
        };
    };
}
