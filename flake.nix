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
        pyEnv = pkgs.python3.withPackages (ps: with ps; [
          pip pyserial paho-mqtt aiortc aiohttp av
        ]);
      in {
        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            esp.esp-idf-xtensa
            nodejs_22
            pnpm
            go
            golangci-lint
            clang-tools
            ruff
            cppcheck
            pyEnv
          ];

          shellHook = ''
            export WEBRTC_PYTHON=${pyEnv}/bin/python
            echo "SmartLock dev shell"
            echo "Node.js: $(node --version)"
            echo "pnpm:    $(pnpm --version)"
            echo "Python:  $($WEBRTC_PYTHON --version)"
            echo "ESP-IDF: $(idf.py --version 2>/dev/null || echo 'chưa có')"
          '';
        };
      });
}
