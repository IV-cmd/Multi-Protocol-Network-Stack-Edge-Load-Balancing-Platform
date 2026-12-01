#!/usr/bin/env bash
# Starts netstackd, sends PING over TCP and UDP, then checks a clean SIGTERM shutdown.
set -euo pipefail
cd "$(dirname "$0")/.."
go build -o bin/netstackd ./cmd/netstackd
bin/netstackd -tcp 127.0.0.1:9000 -udp 127.0.0.1:9001 2>/dev/null &
pid=$!
trap 'kill $pid 2>/dev/null || true' EXIT
sleep 0.5

exec 3<>/dev/tcp/127.0.0.1/9000
echo PING >&3
read -r -t 2 reply <&3
echo "tcp: $reply"
exec 3>&-

exec 4<>/dev/udp/127.0.0.1/9001
echo PING >&4
# bash read consumes one byte per recv, which truncates a datagram; head reads it whole
reply=$(timeout 2 head -c 5 <&4)
echo "udp: ${reply%$'\n'}"
exec 4>&-

kill -TERM $pid
wait $pid
echo "shutdown exit code: $?"
