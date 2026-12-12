#!/bin/sh
set -e
if [ "${NET_DELAY:-0ms}" != "0ms" ]; then
  netem="delay $NET_DELAY"
  [ "${NET_JITTER:-0ms}" != "0ms" ] && netem="$netem $NET_JITTER distribution normal"
  [ -n "$NET_RATE" ] && netem="$netem rate $NET_RATE"
  [ -n "$NET_LOSS" ] && netem="$netem loss $NET_LOSS"
  tc qdisc replace dev eth0 root netem $netem
fi
[ -n "$RUN_AS" ] && exec su-exec "$RUN_AS" "$@"
exec "$@"
