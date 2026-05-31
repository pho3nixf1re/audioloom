{
  description = "Audioloom – interleave two audiobook chapter streams into a single M4B";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];

      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f system);

      # Helper: build audioloom for an explicit GOOS/GOARCH pair.
      # Set vendorHash to the correct value after running:
      #   nix build .#packages.x86_64-linux.default 2>&1 | grep 'got:'
      crossBuild =
        pkgs: goos: goarch:
        pkgs.buildGoModule {
          pname = "audioloom";
          version = "0.1.0";
          src = ./.;
          subPackages = [ "src" ];
          # Update this hash after `go mod vendor` by running `nix build` and
          # pasting the "got:" value printed in the error message.
          vendorHash = "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=";
          CGO_ENABLED = "0";
          GOOS = goos;
          GOARCH = goarch;
        };
    in
    {
      # ── Dev shell ───────────────────────────────────────────────────────────
      devShells = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          default = pkgs.mkShell {
            packages = [
              pkgs.go
              pkgs.ffmpeg
            ];
          };
        }
      );

      # ── Packages ────────────────────────────────────────────────────────────
      packages = forAllSystems (
        system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
        in
        {
          # Native build for the current host.
          default = crossBuild pkgs null null;

          # Named cross-compilation targets.
          "linux-amd64" = crossBuild pkgs "linux" "amd64";
          "darwin-amd64" = crossBuild pkgs "darwin" "amd64";
          "darwin-arm64" = crossBuild pkgs "darwin" "arm64";
        }
      );
    };
}
