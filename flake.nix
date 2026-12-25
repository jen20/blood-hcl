{
  description = "Blood HCL development environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
      ...
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = import nixpkgs {
          inherit system;
        };

        blood = pkgs.callPackage ./nix/blood.nix { };
      in
      {
        packages.blood = blood;

        # Go, only to generate the results from go-cty that the tests compare
        # with: `nix develop .#fixtures -c go -C tools/fixtures run . ../../cty/testdata`
        devShells.fixtures = pkgs.mkShell { buildInputs = [ pkgs.go pkgs.gofumpt pkgs.golangci-lint ]; };

        devShells.default = pkgs.mkShell {
          buildInputs = [
            # Blood compiler and tools
            blood

            # Pre-commit lint runner
            pkgs.prek

            # Shell script linter
            pkgs.shellcheck

            # Runs a WebAssembly program, for fuzz/wasm.sh
            pkgs.wasmtime
          ]
          # Blood links with Clang, which the macOS shell already has.
          ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [ pkgs.clang ];

          # Fail if a project pins another Blood version, instead of
          # downloading that version into ~/.blood.
          BLOOD_TOOLCHAIN_AUTO = "0";

          # The linker for WebAssembly. Only this variable names it, because
          # the other programs in the package are not for this shell.
          BLOOD_WASM_LD = "${pkgs.lld}/bin/wasm-ld";

          shellHook = ''
            # Install the prek Git shim if it is not there yet.
            if hooks_dir=$(git rev-parse --git-path hooks 2>/dev/null) \
              && ! grep -qs prek "$hooks_dir/pre-commit"; then
              prek install --config prek.toml \
                || echo "Could not install the prek hooks; run 'prek install --config prek.toml' to see why." >&2
            fi
          '';
        };
      }
    );
}
