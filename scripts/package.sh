#!/usr/bin/env bash
set -euo pipefail

platform=$(go env GOOS)
arch=$(go env GOARCH)
name="freemegb-$platform-$arch"
stage="build/$name"
mkdir -p "$stage" dist
cp LICENSE README.md "$stage/"

case "$platform" in
  linux)
    go build -trimpath -o "$stage/freemegb" .
    tar -czf "dist/$name.tar.gz" -C build "$name"
    version=$(cat VERSION)
    if [[ "${GITHUB_REF:-}" == refs/tags/* ]]; then
      if [[ ! "$GITHUB_REF_NAME" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?$ ]]; then
        echo "Release tags must use vMAJOR.MINOR.PATCH[-PRERELEASE]" >&2
        exit 1
      fi
      version="${GITHUB_REF_NAME#v}"
      version="${version/-/\~}"
    fi
    make host_deb version="$version"
    ;;
  windows)
    : "${MINGW_PREFIX:?Build Windows packages inside an MSYS2 UCRT64 shell}"
    windres --input=freemegb_windows.rc --output=freemegb_windows.syso
    go build -trimpath -ldflags "-H windowsgui" -o "$stage/freemegb.exe" .
    # Ship the complete GTK runtime closure, including dynamically loaded modules.
    cp "$MINGW_PREFIX"/bin/*.dll "$stage/"
    for path in glib-2.0 gtk-3.0 icons themes licenses fontconfig; do
      if [ -d "$MINGW_PREFIX/share/$path" ]; then
        mkdir -p "$stage/share/$path"
        cp -R "$MINGW_PREFIX/share/$path/." "$stage/share/$path/"
      fi
    done
    mkdir -p "$stage/lib"
    cp -R "$MINGW_PREFIX/lib/gdk-pixbuf-2.0" "$stage/lib/"
    cp -R "$MINGW_PREFIX/lib/gtk-3.0" "$stage/lib/"
    if [ -d "$MINGW_PREFIX/etc/fonts" ]; then
      mkdir -p "$stage/etc"
      cp -R "$MINGW_PREFIX/etc/fonts" "$stage/etc/"
    fi
    # The cache supplied by MSYS2 contains absolute build-machine paths.
    # Regenerate it with paths relative to the installed runtime prefix.
    cp "$MINGW_PREFIX/bin/gdk-pixbuf-query-loaders.exe" "$stage/"
    (cd "$stage" && GDK_PIXBUF_MODULEDIR=lib/gdk-pixbuf-2.0/2.10.0/loaders \
      ./gdk-pixbuf-query-loaders.exe > lib/gdk-pixbuf-2.0/2.10.0/loaders.cache)
    (cd build && zip -qr "../dist/$name.zip" "$name")
    ;;
  darwin)
    app="$stage/FreeMeGB.app/Contents"
    mkdir -p "$app/MacOS" "$app/Resources"
    go build -trimpath -o "$app/MacOS/freemegb" .
    cp scripts/macos-launcher.sh "$app/MacOS/FreeMeGB"
    chmod +x "$app/MacOS/FreeMeGB"
    cp scripts/Info.plist "$app/Info.plist"
    cp ui/freemegb256.png "$app/Resources/"
    tar -czf "dist/$name.tar.gz" -C build "$name"
    ;;
  *)
    echo "Unsupported release platform: $platform" >&2
    exit 1
    ;;
esac
