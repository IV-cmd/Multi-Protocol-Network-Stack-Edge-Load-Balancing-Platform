# Multi-Protocol Network Stack & Edge Load-Balancing Platform

A network stack and edge load balancer written in Go, built to understand how traffic is carried, balanced and recovered under failure.

Planned scope:

- TCP and UDP servers
- HTTP/1.1, HTTP/2 cleartext (h2c) and gRPC services, with measured comparisons
- L4 TCP proxy and L7 reverse proxy with round-robin and least-connections balancing, health checks and connection draining
- Prometheus metrics and a Grafana dashboard
- mTLS from the proxies to the backends, and fault-injection tests (backend death, slow and stalled peers)

Out of scope: a multi-site lab (CoreDNS, nftables, Vault, Terraform, Ansible) and `tc netem` packet analysis, which need a lab host.

See [docs/ROADMAP.md](docs/ROADMAP.md) for the breakdown.

## Run

```bash
go run ./cmd/netstackd        # TCP :9000, UDP :9001, HTTP :9002 (HTTP/1.1 and h2c), gRPC :9003
bash scripts/demo.sh          # sends PING over each and checks a clean shutdown
go test -race ./...
```

gRPC has a unary `Reply`, a streaming `Count` and the standard health service; messages over 4 KiB are rejected.

TCP proxy: `go run ./cmd/netstackd -proxy :9100 -backends 127.0.0.1:9000,127.0.0.1:9005 -lb least-conn` forwards raw TCP to the backends (`round-robin` is the default), skips backends that fail a TCP connect probe every 2 s, tries the next backend when a dial fails, and finishes live connections for up to 10 s on shutdown. Not done: per-backend drain endpoint, rise/fall health thresholds, idle timeout.

HTTP reverse proxy: `-l7 :9200 -l7-backends 127.0.0.1:9002` forwards HTTP to the backends with `X-Forwarded-*` set by the proxy, tries the next backend when a connection cannot be opened, and answers 502 when none is reachable. It reuses the TCP probe of the L4 proxy. Not done: retries after a request was sent, routing by path, per-request least-connections.

Metrics: `netstackd` serves `/metrics` (Prometheus text) and `/healthz` on `-admin` (default `127.0.0.1:9090`): L7 requests, 5xx errors and time spent, plus per-backend up/down and, for the L4 proxy, active connections. `docker compose -f deploy/docker-compose.yml up` starts Prometheus (127.0.0.1:9091) and Grafana (127.0.0.1:3000) with a provisioned dashboard. I could not run the compose stack where I built this, so the dashboard is untested.

The protocol is one command per line (TCP) or datagram (UDP): `PING` replies `PONG`, `ECHO <text>` replies `<text>`, `QUIT` replies `BYE` and closes a TCP connection.

## Results

Round trip over loopback, one client, median of five runs on a 4 vCPU VM (client and server share the cores):

| | ns/op | allocs/op |
|---|---|---|
| TCP, persistent connection | 4,573 | 2 |
| UDP | 4,181 | 4 |
| HTTP/1.1 POST, keep-alive | 70,858 | 80 |
| gRPC unary | 112,500 | 187 |
| TCP echo round trip, direct | 6,074 | 2 |
| TCP echo round trip, through the proxy | 12,423 | 2 |
| HTTP POST, direct (httptest) | 98,110 | 77 |
| HTTP POST, through the reverse proxy | 250,726 | 185 |
| trivial HTTP handler, plain | 932 | 10 |
| trivial HTTP handler, with request metrics | 1,156 | 11 |

```bash
go test -run '^$' -bench . -benchmem -count=5 ./internal/tcpsrv ./internal/udpsrv
```

50 concurrent HTTP requests over one connection, 10 ms of work each, median of five runs:

| | time for all 50 |
|---|---|
| HTTP/1.1 | 520 ms |
| h2c | 11.8 ms |

Two backends, 20 connections where every second one is held 500 ms: peak concurrent connections per backend was 1 and 10 with round-robin, 6 and 5 with least-connections.

HTTP/1.1 handles one request at a time per connection; h2c runs them as parallel streams. `go test -run '^$' -bench Concurrent -count=5 ./internal/httpsrv`

## Status

TCP, UDP, HTTP (HTTP/1.1 and h2c), gRPC servers, the L4 TCP proxy, the L7 reverse proxy and metrics done. Next: mTLS to the backends and fault-injection tests.
