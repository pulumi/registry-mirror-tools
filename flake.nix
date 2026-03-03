{
  description = "Registry Mirror Tools - Pulumi provider package publishing";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
      in
      {
        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            go_1_25
            gopls
            gotools
            golangci-lint

            git
            prek
          ];

          shellHook = ''
            echo "Registry Mirror Tools development environment"
            echo "Go version: $(go version)"
          '';
        };
      }
    );
}
