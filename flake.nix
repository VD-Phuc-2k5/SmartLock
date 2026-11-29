{
  description = "Môi trường phát triển SmartLock: Node.js, Python, ESP-IDF";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
    esp-dev.url = "github:mirrexagon/nixpkgs-esp-dev";
  };

  outputs = { self, nixpkgs, flake-utils, esp-dev }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        esp = esp-dev.packages.${system};
      in {
        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            # ESP-IDF 5.5.2 + toolchain ESP32/S2/S3
            esp.esp-idf-xtensa

            nodejs_22
            pnpm

            # Python
            (python3.withPackages (ps: with ps; [
              pip
              pyserial
              paho-mqtt
              aiortc
              aiohttp
              av
            ]))
          ];

          shellHook = ''
            echo "SmartLock dev shell"
            echo "Node.js: $(node --version)"
            echo "pnpm:    $(pnpm --version)"
            echo "Python:  $(python --version)"
            echo "ESP-IDF: $(idf.py --version 2>/dev/null || echo 'chưa có')"
          '';
        };
      });
}
