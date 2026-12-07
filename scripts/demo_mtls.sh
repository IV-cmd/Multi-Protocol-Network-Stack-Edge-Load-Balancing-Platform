#!/usr/bin/env bash
# Mutual TLS: the HTTP server accepts only clients with a certificate from our CA, and the L7 proxy has one.
set -euo pipefail
cd "$(dirname "$0")/.."
d=$(mktemp -d)
trap 'kill ${pid:-} 2>/dev/null || true; rm -rf "$d"' EXIT
key=(-newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes)
openssl req -x509 "${key[@]}" -subj /CN=ca -days 1 -keyout "$d/ca-key.pem" -out "$d/ca.pem" 2>/dev/null
openssl req "${key[@]}" -subj /CN=netstackd -keyout "$d/key.pem" -out "$d/req.pem" 2>/dev/null
openssl x509 -req -in "$d/req.pem" -CA "$d/ca.pem" -CAkey "$d/ca-key.pem" -CAcreateserial -days 1 \
  -extfile <(echo "subjectAltName=IP:127.0.0.1") -out "$d/cert.pem" 2>/dev/null
openssl req -x509 "${key[@]}" -subj /CN=rogue -days 1 -keyout "$d/rogue-key.pem" -out "$d/rogue.pem" 2>/dev/null

go build -o bin/netstackd ./cmd/netstackd
bin/netstackd -tcp 127.0.0.1:9000 -udp 127.0.0.1:9001 -http 127.0.0.1:9002 -l7 127.0.0.1:9200 -l7-backends 127.0.0.1:9002 \
  -cert "$d/cert.pem" -key "$d/key.pem" -ca "$d/ca.pem" 2>/dev/null &
pid=$!
sleep 0.5

curl_tls() { curl -s -m 3 --cacert "$d/ca.pem" "$@" https://127.0.0.1:9002 || echo "refused"; }
echo "through the proxy:         $(curl -s -m 3 -d PING 127.0.0.1:9200)"
echo "direct, our certificate:   $(curl_tls --cert "$d/cert.pem" --key "$d/key.pem" -d PING)"
echo "direct, no certificate:    $(curl_tls -d PING)"
echo "direct, certificate of another CA: $(curl_tls --cert "$d/rogue.pem" --key "$d/rogue-key.pem" -d PING)"
