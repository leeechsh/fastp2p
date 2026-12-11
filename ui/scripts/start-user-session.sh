#!/bin/sh
# Start the optional unprivileged profile shipped in a preview archive.
set -eu
if [ "$(id -u)" = 0 ]; then
    printf '%s\n' 'Please start the user session without sudo.' >&2
    exit 1
fi
base=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
umask 077
state="$HOME/.fastp2p-ui-preview"
mkdir -p "$state"
FASTP2P_UI_SOCKET="$state/control.sock"
export FASTP2P_UI_SOCKET
# Never start or stop the installed system service. A retained lock also lets
# the core recover a stale socket left by a crash.
core="$base/fastp2p"
[ -x "$core" ] || core="$base/FastP2P.app/Contents/MacOS/fastp2p"
nohup "$core" control --config "$state/profile" --socket "$FASTP2P_UI_SOCKET" </dev/null >>"$state/service.log" 2>&1 &
case "$(uname -s)" in
    Darwin) exec "$base/FastP2P.app/Contents/MacOS/fastp2p-ui" ;;
    Linux) exec "$base/fastp2p-tui" ;;
esac
