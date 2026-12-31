{
  description = "PXEChamp for networks of NixOS machines";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      forEachSystem = nixpkgs.lib.genAttrs [
        "aarch64-linux"
        "x86_64-linux"
      ];
    in
    {
      packages = forEachSystem (system: {
        default = nixpkgs.legacyPackages.${system}.callPackage ./nix/package.nix {
          commit = self.shortRev or self.dirtyShortRev or "dev";
        };
      });

      nixosModules.default = import ./nix/module.nix self;
    };
}
