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

      # Helper: build audioloom, optionally cross-compiling to goos/goarch.
      # Pass null for both to build natively for the current host.
      #
      # To obtain the correct vendorHash after changing dependencies:
      #   nix build .#linux-amd64 2>&1 | grep "got:"
      # then paste the printed hash as the vendorHash value below.
      crossBuild =
        pkgs: goos: goarch:
        pkgs.buildGoModule {
          pname = "audioloom";
          version = "0.1.0";
          src = ./.;
          subPackages = [ "src" ];
          vendorHash = "sha256-kmZ/BUHGzvndrYr+/BBTx5V0C1s5K8OqX+BITnUpupE=";

          # Override build and install so that:
          #   - GOOS/GOARCH are set before `go build` for cross-compilation.
          #   - `go build -o` names the binary `audioloom` regardless of the
          #     source subdirectory name, avoiding the `src` → rename dance.
          #   - Cross-compiled binaries land in $out/bin directly instead of
          #     the GOOS_GOARCH subdirectory that `go install` would create.
          buildPhase = ''
            runHook preBuild
            export CGO_ENABLED=0
            ${if goos != null then "export GOOS=${goos}" else ""}
            ${if goarch != null then "export GOARCH=${goarch}" else ""}
            go build -trimpath -o audioloom ./src
            runHook postBuild
          '';

          installPhase = ''
            runHook preInstall
            mkdir -p $out/bin
            cp audioloom $out/bin/audioloom
            runHook postInstall
          '';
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
