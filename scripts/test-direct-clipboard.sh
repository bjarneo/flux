#!/bin/sh
# Pair a private FluxKit core with the Android JVM protocol implementation.
set -eu
cd "$(dirname "$0")/.."
(cd macos && swift build --build-tests)

FLUX_CLIPBOARD_TEST_DIR=$(mktemp -d)
export FLUX_CLIPBOARD_TEST_DIR
trap 'rm -rf "$FLUX_CLIPBOARD_TEST_DIR"' EXIT

# Always run the peer. A cached Gradle result leaves no UDP listener.
(cd android && ./gradlew :app:testDebugUnitTest --rerun --tests org.omarchy.flux.net.ClipboardInteropTest --no-build-cache --no-daemon) &
peer=$!
while [ ! -f "$FLUX_CLIPBOARD_TEST_DIR/udp" ]; do
    if ! kill -0 "$peer" 2>/dev/null; then
        wait "$peer"
        echo "The JVM peer did not start" >&2
        exit 1
    fi
    sleep 1
done
result=0
(cd macos && swift test --skip-build --filter ClipboardInteropTests) || result=1
wait "$peer" || result=1
exit "$result"
