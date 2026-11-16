{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
    flake-compat = {
      url = "github:edolstra/flake-compat";
      flake = false;
    };
    devshell = {
      url = "github:numtide/devshell";
      inputs = {
        nixpkgs.follows = "nixpkgs";
      };
    };
  };

  outputs = {
    self,
    nixpkgs,
    flake-utils,
    devshell,
    ...
  } @inputs:
    flake-utils.lib.eachDefaultSystem (system: let
      pkgs = import nixpkgs {
        inherit system;
        overlays = [ devshell.overlays.default ];
      };
      version = "0.2.0";
    in rec {
      packages.default = pkgs.buildGoModule {
        pname = "tailfire";
        inherit version;
        src = ./.;
        subPackages = [ "cmd/tailfire" ];
        env.CGO_ENABLED = 0;
        # the tests only talk to httptest servers on loopback, which the nix
        # sandbox allows, so they can run as part of the build
        doCheck = true;
        vendorHash = "sha256-GhCc0/YZQAEkf1cJ4ykHBKtbe/bDk2IVwvd0B44pjbo=";
        ldflags = [
          "-s" "-w"
          "-X main.version=${version}"
        ];
        meta.mainProgram = "tailfire";
      };

      checks = {
        build = packages.default;
        lint = packages.default.overrideAttrs (old: {
          nativeBuildInputs = (old.nativeBuildInputs or []) ++ [pkgs.go-tools];
          doCheck = false;
          buildPhase = ''
            runHook preBuild
            export HOME="$TMPDIR"
            go vet ./...
            staticcheck ./...
            runHook postBuild
          '';
          installPhase = "touch $out";
        });
        fmt = pkgs.runCommand "gofumpt-check" {nativeBuildInputs = [pkgs.gofumpt];} ''
          unformatted="$(gofumpt -l ${./.})"
          if [ -n "$unformatted" ]; then
            echo "gofumpt: needs formatting:" >&2
            echo "$unformatted" >&2
            exit 1
          fi
          touch $out
        '';
      };

      formatter = pkgs.writeShellScriptBin "tf-fmt" ''
        exec ${pkgs.gofumpt}/bin/gofumpt -w "''${@:-.}"
      '';

      devShells.default = pkgs.devshell.mkShell {
        name = "tailfire";
        packages = with pkgs; [
          go
          gofumpt
          go-tools
          git
          nix
          goreleaser
          jq
        ];
        commands = [
          {
            name = "tf-build";
            help = "build the tailfire binary into bin/";
            command = ''go build -o bin/tailfire -ldflags "-w -s" ./cmd/tailfire'';
          }
          {
            name = "tf-lint";
            help = "run go vet, staticcheck and a gofumpt format check";
            command = ''
              go vet ./... && staticcheck ./...
              unformatted="$(gofumpt -l .)"
              if [ -n "$unformatted" ]; then
                echo "gofumpt: needs formatting:" >&2
                echo "$unformatted" >&2
                exit 1
              fi
            '';
          }
          {
            name = "tf-test";
            help = "run the tests";
            command = "go test ./... \"$@\"";
          }
          {
            name = "tf-fmt";
            help = "format all go code with gofumpt";
            command = "gofumpt -w .";
          }
          {
            name = "tf-check";
            help = "run lint, build and test in one go (pre-push)";
            command = "tf-lint && tf-build && tf-test";
          }
          {
            name = "tf-run";
            help = "build and run tailfire against ./config.yaml (e.g. tf-run serve)";
            command = "tf-build && bin/tailfire --config.file config.yaml \"$@\"";
          }
          {
            name = "tf-snapshot";
            help = "build a local goreleaser snapshot release";
            command = "goreleaser release --snapshot --clean";
          }
          {
            name = "tf-tidy";
            help = "run go mod tidy (afterwards refresh vendorHash in flake.nix)";
            command = ''
              go mod tidy
              echo "if go.mod/go.sum changed, set vendorHash to lib.fakeHash in flake.nix and rebuild to get the new one"
            '';
          }
        ];
      };
    });
}
