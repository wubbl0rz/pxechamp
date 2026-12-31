{
  lib,
  stdenvNoCC,
  buildGo127Module,
  importNpmLock,
  nodejs_26,
  commit ? "dev",
  # slim leaves out Windows, Quick install and the installers of other systems (internal/server/slim.go).
  slim ? true,
}:

let
  version = "0.1.0-beta.3";

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.difference ../. (
      lib.fileset.unions [
        ../flake.nix
        (lib.fileset.maybeMissing ../flake.lock)
        ../nix
        ../e2e
      ]
    );
  };

  web = stdenvNoCC.mkDerivation {
    pname = "pxechamp-web";
    inherit version src;

    npmRoot = "web";
    npmDeps = importNpmLock { npmRoot = ../web; };
    nativeBuildInputs = [
      nodejs_26
      importNpmLock.npmConfigHook
    ];

    buildPhase = ''
      runHook preBuild
      cd web
      npm run prepare
      npm run build
      runHook postBuild
    '';

    installPhase = ''
      runHook preInstall
      cp -r build $out
      runHook postInstall
    '';
  };
in
buildGo127Module {
  pname = "pxechamp";
  inherit version src;

  # After a change of go.mod: put lib.fakeHash here, build, and take the hash that Nix prints.
  vendorHash = lib.fakeHash;

  subPackages = [ "." ];
  tags = lib.optional slim "slim";
  env.CGO_ENABLED = 0;

  # No release version: with one, the web UI would offer to replace this program with the original one.
  ldflags = [
    "-s"
    "-w"
    "-X github.com/wubbl0rz/pxechamp/internal/server.commit=${commit}"
  ];

  preBuild = ''
    rm -rf web/build
    cp -r ${web} web/build
    chmod -R u+w web/build
  '';

  checkPhase = ''
    runHook preCheck
    go test ${lib.optionalString slim "-tags slim -run Slim"} ./internal/server
    runHook postCheck
  '';
  doCheck = slim;

  meta = {
    description = "Network boot server with images that keep themselves current";
    homepage = "https://github.com/jokresner/pxechamp";
    license = lib.licenses.gpl3Only;
    platforms = lib.platforms.linux;
    mainProgram = "pxechamp";
  };
}
