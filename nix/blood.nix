# The Blood toolchain, from the archives that upstream publishes. The compiler
# is written in Blood, so building it from source needs one of these anyway.
#
# To update, change `version` and copy the new hashes from SHA256SUMS.txt in
# the release (`nix hash convert --hash-algo sha256 --to sri <hex>`).
{
  lib,
  stdenvNoCC,
  fetchurl,
  autoPatchelfHook,
}:

let
  version = "0.0.22";

  archives = {
    aarch64-darwin = {
      host = "macos-arm64";
      hash = "sha256-wlmQ7/F4ffChvgSmYXP19Gwy0MnJB2bsOyinDW8X1cQ=";
    };
    x86_64-linux = {
      host = "linux-x86_64";
      hash = "sha256-8hiUUldZZ/ANdU6KnGfcapFfnY6BELZVFNz1JUfiC3s=";
    };
    aarch64-linux = {
      host = "linux-arm64";
      hash = "sha256-KkART/E3CX6jkQNR+IWXYnEq9WfV1Dh8z5LtFQcdpGg=";
    };
  };

  inherit (stdenvNoCC.hostPlatform) system;
  archive = archives.${system} or (throw "blood: no prebuilt toolchain for ${system}");
in
stdenvNoCC.mkDerivation {
  pname = "blood";
  inherit version;

  src = fetchurl {
    url = "https://github.com/anomalyco/blood/releases/download/v${version}/blood-${version}-${archive.host}.tar.gz";
    inherit (archive) hash;
  };

  sourceRoot = ".";

  nativeBuildInputs = lib.optionals stdenvNoCC.hostPlatform.isLinux [ autoPatchelfHook ];

  dontConfigure = true;
  dontBuild = true;

  # Stripping would invalidate the code signature on macOS.
  dontStrip = true;

  # `blood` finds std-store next to its real path, so keep them together and
  # link the commands into bin.
  installPhase = ''
    runHook preInstall

    mkdir -p $out/bin $out/lib/blood
    cp -R blood blood-dev std-store share \
      LICENSE README.md THIRD-PARTY-NOTICES.md UNICODE-LICENSE.txt \
      $out/lib/blood/
    ln -s ../lib/blood/blood ../lib/blood/blood-dev $out/bin/

    runHook postInstall
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck

    HOME=$(mktemp -d) BLOOD_TOOLCHAIN=local BLOOD_CALLS=off \
      $out/bin/blood --version | grep -F "blood ${version} "

    runHook postInstallCheck
  '';

  meta = {
    description = "Systems programming language that compiles to native code and WebAssembly";
    homepage = "https://github.com/anomalyco/blood";
    license = lib.licenses.mit;
    mainProgram = "blood";
    platforms = lib.attrNames archives;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
  };
}
