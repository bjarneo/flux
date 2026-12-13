#!/usr/bin/env bash
# Run from the checkout in a local graphical terminal. Only the dedicated
# polkit action is visible outside the test mount namespace, until exit.
set -euo pipefail
cd "$(dirname "$0")/.."
if [[ ${1:-} != --inside ]]; then
  [[ $EUID != 0 && -t 0 ]] || { echo "Run as yourself in a desktop terminal." >&2; exit 1; }
  CGO_ENABLED=0 go build -trimpath -o bin/flux-approve ./cmd/flux-approve
  echo "Setup only — your installed sudo may ask for iPhone approval first."
  echo "The three simultaneous desktop and phone tests start after setup."
  exec sudo /usr/bin/unshare --mount --propagation private --fork --kill-child /usr/bin/bash "$PWD/scripts/test-desktop-sudo.sh" --inside
fi

[[ $EUID == 0 && $SUDO_UID -gt 0 && $SUDO_GID -gt 0 ]]
[[ $(readlink /proc/self/ns/mnt) != "$(readlink /proc/1/ns/mnt)" ]]
policy=/usr/share/polkit-1/actions/org.omarchy.flux.sudo.policy
helper=/usr/lib/flux/flux-approve
rule="auth sufficient pam_exec.so quiet stdout $helper"
[[ -f $helper && $(grep -Fxc "$rule" /etc/pam.d/sudo) == 1 ]] || {
  echo "Expected the stock Flux sudo rule." >&2
  exit 1
}
tmp=$(mktemp -d /run/flux-sudo.XXXXXXXX)
cleanup() {
  if [[ -n ${policy_tmp:-} && $policy_tmp -ef $policy ]]; then rm -f -- "$policy"; fi
  rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
install -m 755 bin/flux-approve "$tmp/helper"
# A fallback must fail this test, even if terminal Touch ID would work.
awk -v rule="$rule" '
  $0 == rule { print rule " desktop"; print "auth requisite pam_deny.so"; next }
  $1 !~ /^-?auth$/ { print }
'  /etc/pam.d/sudo > "$tmp/sudo"
mount --bind "$tmp/helper" "$helper"
mount --bind "$tmp/sudo" /etc/pam.d/sudo
# Use an exclusive link to avoid replacing an installed policy.
policy_tmp=$(mktemp /usr/share/polkit-1/actions/.flux-test.XXXXXXXX)
trap 'cleanup; rm -f -- "$policy_tmp"' EXIT
install -m 644 dist/org.omarchy.flux.sudo.policy "$policy_tmp"
ln "$policy_tmp" "$policy"
for _ in {1..30}; do
  if [[ $(pkaction --action-id org.omarchy.flux.sudo) == org.omarchy.flux.sudo ]]; then break; fi
  sleep 0.1
done
[[ $(pkaction --action-id org.omarchy.flux.sudo) == org.omarchy.flux.sudo ]]
# Check the sensor separately from sudo's exit status. A phone approval
# alone would otherwise pass even while an older scan owns the device.
device=$(busctl --timeout=2s call net.reactivated.Fprint /net/reactivated/Fprint/Manager net.reactivated.Fprint.Manager GetDefaultDevice)
device=${device#*\"}
device=${device%\"}
wait_for_scan() {
  local expected=$1 state
  for _ in {1..60}; do
    state=$(busctl --timeout=1s get-property net.reactivated.Fprint "$device" net.reactivated.Fprint.Device finger-needed) || return 1
    if [[ $state == "b $expected" ]]; then return 0; fi
    [[ ! -e $tmp/finished ]] || return 1
    sleep 0.04
  done
  return 1
}
for method in 'iPhone' 'Touch ID' 'Use password'; do
  rm -f "$tmp/finished"
  wait_for_scan false || { echo "Previous scan still active." >&2; exit 1; }
  wait_for_scan true &
  observer=$!
  echo "Choose $method for this request. All methods are available together."
  echo "Testing sudo -k /usr/bin/id -u"
  result=0
  setpriv --reuid="$SUDO_UID" --regid="$SUDO_GID" --init-groups --reset-env \
    /usr/bin/bash --noprofile --norc -c '/usr/bin/sudo -k /usr/bin/id -u; exit $?' || result=$?
  touch "$tmp/finished"
  wait "$observer" || { echo "No Touch ID scan observed during $method." >&2; exit 1; }
  rm -f "$tmp/finished"
  wait_for_scan false || { echo "Touch ID still active after $method." >&2; exit 1; }
  (( result == 0 )) || exit "$result"
  echo "sudo succeeded and the fingerprint reader started and stopped."
done
echo "Tests finished. Regular sudo still uses the installed configuration."
