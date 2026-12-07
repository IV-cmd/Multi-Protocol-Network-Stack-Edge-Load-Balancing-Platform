#!/usr/bin/env bash
# Starts netstackd, sends PING over TCP, UDP, HTTP and the proxy, then checks a clean SIGTERM shutdown.
set -euo pipefail
cd "$(dirname "$0")/.."
go build -o bin/netstackd ./cmd/netstackd
bin/netstackd -tcp 127.0.0.1:9000 -udp 127.0.0.1:9001 -http 127.0.0.1:9002 -proxy 127.0.0.1:9100 -backends 127.0.0.1:9000 2>/dev/null &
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
reply=$(timeout 2 head -c 5 <&4) # head reads the whole datagram; bash read takes one byte per recv and truncates it
echo "udp: ${reply%$'\n'}"
exec 4>&-

echo "http/1.1: $(curl -s -d PING 127.0.0.1:9002)"
echo "h2c: $(curl -s --http2-prior-knowledge -d PING 127.0.0.1:9002)"

exec 5<>/dev/tcp/127.0.0.1/9100
echo PING >&5
read -r -t 2 reply <&5
echo "proxy: $reply"
exec 5>&-

kill -TERM $pid
wait $pid
echo "shutdown exit code: $?"
