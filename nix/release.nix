{ lib, stdenvNoCC, fetchurl }:
let
  release = lib.importJSON ./release.json;
  target = {
    aarch64-darwin = "darwin_arm64";
    x86_64-linux = "linux_amd64";
    aarch64-linux = "linux_arm64";
  }.${stdenvNoCC.hostPlatform.system};
in
stdenvNoCC.mkDerivation {
  pname = "obk";
  inherit (release) version;
  src = fetchurl {
    url = "https://github.com/73ai/openbotkit/releases/download/v${release.version}/openbotkit_${release.version}_${target}.tar.gz";
    hash = release.hashes.${target};
  };
  sourceRoot = ".";
  installPhase = ''
    install -Dm755 obk $out/bin/openbotkit
    ln -s openbotkit $out/bin/obk
  '';
  dontFixup = true;
  meta.mainProgram = "obk";
}
