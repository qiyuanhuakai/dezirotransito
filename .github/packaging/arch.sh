#!/usr/bin/env bash
# Repackage the same two tested binaries and desktop resources that ship in the debs.
set -euo pipefail
root=$PWD
version=$(jq -r .version mygo.json)
pkgver=${version//-/_}
work=$(mktemp -d)
cd "$work"
for arch in amd64 arm64; do
  deb=$(realpath "$root"/dist/linux-"$arch"/*.deb)
  cp "$deb" "dezirotransito_${pkgver}_${arch}.deb"
done
cat > PKGBUILD <<EOF
pkgname=dezirotransito-bin
pkgver='$pkgver'
pkgrel=1
pkgdesc='Native temporary shelf for files and folders'
arch=('x86_64' 'aarch64')
url='https://github.com/qiyuanhuakai/dezirotransito'
license=('GPL-3.0-or-later')
depends=('gtk3')
provides=("dezirotransito=\$pkgver")
conflicts=('dezirotransito')
options=('!strip' '!debug')
EOF
for pair in x86_64:amd64 aarch64:arm64; do
  arch=${pair%:*}
  goarch=${pair#*:}
  local_deb=dezirotransito_${pkgver}_${goarch}.deb
  # GitHub normalizes tildes in uploaded filenames.
  remote_deb=$(basename "$root"/dist/linux-"$goarch"/*.deb | tr '~' '.')
  echo "source_$arch=('$local_deb::https://github.com/$GITHUB_REPOSITORY/releases/download/v$version/$remote_deb')" >> PKGBUILD
  echo "sha256sums_$arch=('$(sha256sum "$local_deb" | cut -d' ' -f1)')" >> PKGBUILD
done
cat >> PKGBUILD <<'EOF'
noextract=("dezirotransito_${pkgver}_amd64.deb" "dezirotransito_${pkgver}_arm64.deb")
package() {
  local deb_arch=amd64
  if [[ $CARCH == aarch64 ]]; then deb_arch=arm64; fi
  bsdtar -xOf "$srcdir/dezirotransito_${pkgver}_${deb_arch}.deb" data.tar.gz |
    bsdtar -xf - -C "$pkgdir"
}
EOF
out="$root/dist/arch"
mkdir -p "$out"
makepkg --printsrcinfo > .SRCINFO
tar -czf "$out/dezirotransito-$version-aur.src.tar.gz" --transform 's|^|dezirotransito-bin/|' PKGBUILD .SRCINFO
for arch in x86_64 aarch64; do
  cp /etc/makepkg.conf "makepkg-$arch.conf"
  printf '\nCARCH="%s"\nPKGEXT=".pkg.tar.zst"\n' "$arch" >> "makepkg-$arch.conf"
  makepkg --config "$work/makepkg-$arch.conf" --cleanbuild --nodeps --noconfirm
  pkg="dezirotransito-bin-$pkgver-1-$arch.pkg.tar.zst"
  bsdtar -xOf "$pkg" .PKGINFO | grep -Fx "arch = $arch"
  bsdtar -tf "$pkg" > files.txt
  grep -Fx 'opt/dezirotransito/dezirotransito' files.txt
  cp "$pkg" "$out/"
done
