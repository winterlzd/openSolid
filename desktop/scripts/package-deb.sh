#!/bin/sh
# WebKitGTK 6 starts its sandbox via bubblewrap. Ubuntu 24.04 restricts
# unprivileged user namespaces to applications with an AppArmor profile.
set -eu
deb=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
root=$work/root
dpkg-deb --raw-extract "$deb" "$root"
test -x "$root/opt/opensolid/opensolid"
test ! -e "$root/DEBIAN/postinst"
test ! -e "$root/DEBIAN/prerm"
mkdir -p "$root/etc/apparmor.d"
cat > "$root/etc/apparmor.d/opensolid" <<'PROFILE'
abi <abi/4.0>,
include <tunables/global>

profile opensolid /opt/opensolid/opensolid flags=(unconfined) {
  userns,
  include if exists <local/opensolid>
}
PROFILE
echo /etc/apparmor.d/opensolid >> "$root/DEBIAN/conffiles"
cat > "$root/DEBIAN/postinst" <<'INSTALL'
#!/bin/sh
set -e
profile=/etc/apparmor.d/opensolid
if [ "$1" = configure ] && [ -f "$profile" ] && [ -f /etc/apparmor.d/abi/4.0 ] &&
   [ ! -e /etc/apparmor.d/disable/opensolid ] && command -v aa-enabled >/dev/null && aa-enabled -q; then
  apparmor_parser -r "$profile"
fi
INSTALL
cat > "$root/DEBIAN/prerm" <<'REMOVE'
#!/bin/sh
set -e
if [ "$1" = remove ] && [ -f /etc/apparmor.d/opensolid ] && command -v apparmor_parser >/dev/null; then
  apparmor_parser -R /etc/apparmor.d/opensolid || true
fi
REMOVE
chmod 0755 "$root/DEBIAN/postinst" "$root/DEBIAN/prerm"
dpkg-deb --root-owner-group --build "$root" "$work/opensolid.deb"
mv "$work/opensolid.deb" "$deb"
