#!/bin/sh
set -eu
state=$(mktemp -d)
stop() {
    touch "$state/stopping"
    if [ -s "$state/worker" ]; then
        read -r worker < "$state/worker"
        if ! kill -TERM "$worker" 2>/dev/null; then
            echo 'catalog worker already exited during shutdown' >&2
        fi
    fi
}
trap stop TERM INT
# Keep Xvfb and Chrome alive until Go finishes Browser.close and database cleanup.
xvfb-run -a sh -ec '
    printf "%s\n" "$$" > "$1/worker"
    test ! -e "$1/stopping" || exit 143
    shift
    exec /catalog-worker "$@"
' sh "$state" "$@" &
child=$!
set +e
wait "$child"
status=$?
# A trapped signal interrupts wait; keep waiting for xvfb-run to reap Go and Xvfb.
while kill -0 "$child" 2>/dev/null; do
    wait "$child"
    status=$?
done
rm -r "$state"
exit "$status"
