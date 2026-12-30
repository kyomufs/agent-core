{
  lib,
  buildGoModule,
  src,
  version ? "0.1.0",
  revision ? "flake",
}:

buildGoModule rec {
  pname = "agent-core";
  inherit src version;

  vendorHash = "sha256-g+yaVIx4jxpAQ/+WrGKxhVeliYx7nLQe/zsGpxV4Fn4=";

  subPackages = [ "src" ];

  ldflags = [
    "-s"
    "-w"
    "-X"
    "main.buildCommit=${revision}"
    "-X"
    "main.buildDate=unknown"
  ];

  postInstall = ''
    mv $out/bin/src $out/bin/agent-core
    install -Dm755 scripts/agent-core-tools.sh $out/bin/agent-core-tools
  '';

  meta = {
    description = "Manage agent tools, the DSH profile, and a clean portable config";
    mainProgram = "agent-core";
    platforms = lib.platforms.linux;
  };
}
