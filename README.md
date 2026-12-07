# Multi-Protocol Network Stack & Edge Load-Balancing Platform

A network stack and edge load balancer written in Go, built to understand how traffic is carried, balanced and recovered under failure. One daemon, `netstackd`, serves a small line protocol over TCP, UDP, HTTP/1.1, h2c and gRPC, and puts an L4 and an L7 proxy with health checks, failover, metrics and mutual TLS in front of it.

Standard library first; the only direct dependency is grpc-go. Go 1.24.

## Architecture

```
netstackd
 ├─ :9000 TCP    line protocol, connection cap, drain on shutdown
 ├─ :9001 UDP    line protocol, oversize datagrams dropped
 ├─ :9002 HTTP   HTTP/1.1 and h2c on one port (mutual TLS with -cert)
 ├─ :9003 gRPC   unary Reply, streaming Count, health service
 ├─ :9100 L4 proxy ─┐   raw TCP relay, half-close kept
 ├─ :9200 L7 proxy ─┴─> balancer.Pool: round-robin or least-connections,
 │                       TCP health probe every 2 s, failover on dial error
 └─ :9090 admin   /metrics (Prometheus text), /healthz
```

TCP, HTTP, gRPC and the proxies stop the same way: stop accepting, let live work finish for up to 10 s (5 s on the admin port), then cut off what is left. UDP has nothing to drain.

## Run

```bash
go run ./cmd/netstackd        # TCP, UDP, HTTP and gRPC on their default ports
bash scripts/demo.sh          # PING over every protocol and both proxies, then a clean shutdown
bash scripts/demo_mtls.sh     # mutual TLS with a throwaway CA made by openssl
go test -race ./...
```

| Flag | Default | Meaning |
|---|---|---|
| `-tcp`, `-udp`, `-http`, `-grpc` | `:9000`, `:9001`, `:9002`, `:9003` | listen addresses |
| `-max-conns` | 1024 | concurrent TCP connections served; extra clients wait in the kernel backlog |
| `-proxy`, `-backends`, `-lb` | off | L4 proxy address, comma-separated backends, `round-robin` or `least-conn` |
| `-l7`, `-l7-backends` | off | L7 reverse proxy address and its backends |
| `-cert`, `-key`, `-ca` | off | mutual TLS: the HTTP server requires client certificates from this CA; the L7 proxy presents the same certificate to its backends |
| `-admin` | `127.0.0.1:9090` | `/metrics` and `/healthz`; empty turns it off |

The line protocol is one command per line (TCP) or datagram (UDP): `PING` replies `PONG`, `ECHO <text>` replies `<text>`, `QUIT` replies `BYE` and closes a TCP connection. HTTP takes the command as a POST body; gRPC takes it as a `StringValue`.

Monitoring: `docker compose -f deploy/docker-compose.yml up` starts Prometheus (127.0.0.1:9091) and Grafana (127.0.0.1:3000) with a provisioned dashboard. I could not run that stack where I built this, so the dashboard is untested.

## Results

Machine: 4 vCPU VM, Linux 6.18.44, Go 1.24.7, grpc-go v1.72.2. Everything runs over loopback, and client, server and proxy share the same 4 cores, so the ratios mean more than the absolute values. All timings are the median of 5 runs unless a row says otherwise.

**In the repo** (rerun with the command): TCP and UDP round trips, `go test -run '^$' -bench . -benchmem -count=5 ./internal/tcpsrv ./internal/udpsrv`; h2c against HTTP/1.1, `go test -run '^$' -bench Concurrent -count=5 ./internal/httpsrv`.
**One-off** (measured with throwaway tests and benchmarks that I deleted afterwards; the setup is written next to each result): HTTP/1.1 and gRPC round trips, both proxies, load-balancing comparison, metrics overhead, connection cost, connection cap, shutdown timings.

### Round trip per protocol

One persistent connection, one request at a time.

| | median ns/op | allocs/op | runs (min to max) |
|---|---|---|---|
| TCP line protocol | 4,573 | 2 | not kept |
| UDP | 4,181 | 4 | not kept |
| HTTP/1.1 POST, keep-alive | 70,858 | 80 | 65,445 to 75,144 |
| gRPC unary | 112,500 | 187 | 110,752 to 129,158 |

![Round trip per protocol](docs/plots/round-trip.svg)

HTTP/1.1 costs about 15x the raw TCP round trip and gRPC about 1.6x HTTP/1.1. I did not profile where the time goes; the client libraries and header handling are the likely share.

### HTTP/1.1 against h2c

50 concurrent POSTs over a single connection (`MaxConnsPerHost 1`), each handled in 10 ms. The server allows 100 concurrent streams.

| | time for all 50 | runs (min to max) |
|---|---|---|
| HTTP/1.1 | 519.6 ms | 518.7 to 521.8 |
| h2c | 11.8 ms | 11.46 to 12.03 |

![50 concurrent requests](docs/plots/h2c-vs-http1.svg)

HTTP/1.1 serves one request at a time per connection, so 50 x 10 ms = 500 ms is its floor (520 measured). h2c runs the 50 as parallel streams: about 44x faster. A lost packet stalls every stream on the one TCP connection, which this test does not exercise.

### Cost of each proxy

Each pair has its own baseline, because the two benchmarks use different backends.

| | direct | through the proxy | added |
|---|---|---|---|
| L4 TCP echo, persistent connection (range 11,337 to 13,108 via proxy) | 6,074 ns | 12,423 ns | about 6.3 µs (2.0x) |
| L7 HTTP POST, keep-alive (range 221,256 to 264,129 via proxy) | 98,110 ns | 250,726 ns | about 153 µs (2.6x) |

![Direct against proxied](docs/plots/proxy-overhead.svg)

Allocation per request: L4 stays at 16 B and 2 allocs. The L7 proxy goes from 6,365 B and 77 allocs to 48,280 B and 185 allocs. The jump to 48 KB is probably the per-request copy buffer of `httputil.ReverseProxy` (it has a `BufferPool` hook); I have not confirmed or fixed that.

### Round-robin against least-connections

Two backends, 20 connections opened 10 ms apart, every second one held for 500 ms and the rest for 5 ms. Peak concurrent connections per backend, identical in 3 runs:

| | backend 1 | backend 2 |
|---|---|---|
| round-robin | 1 | 10 |
| least-connections | 6 | 5 |

![Peak connections per backend](docs/plots/balancing.svg)

The pattern alternates, so round-robin sent every long connection to the same backend. Least-connections follows the live counts and spreads them. The L7 proxy is round-robin only.

### Connection cap: take a slot before `Accept`

3,000 clients each hold their connection 20 ms after the reply; median of 3 runs, no `-race`.

| `-max-conns` | elapsed | peak active handlers | peak RSS | failed clients |
|---|---|---|---|---|
| 50 | 1.407 s | 50 | 44,828 kB | 0 |
| 3,000 | 207 ms | 2,968 | 54,028 kB | 0 |

The cap holds exactly (peak 50) and nobody fails, because waiting clients queue in the kernel backlog. The ideal time is 3,000 x 20 ms / 50 = 1.2 s. The cap saves about 9.2 MB of RSS, roughly 3 kB per avoided handler; the RSS includes the test's own 3,000 client goroutines in both runs. Not measured: more clients than the backlog holds (4,096 here).

### Shutdown

| server | work in flight | drain | `Serve` returned after cancel | client saw |
|---|---|---|---|---|
| HTTP | one POST, 200 ms | 5 s | 276 ms | its reply |
| HTTP | one POST, 1 s | 100 ms | 101 ms | an error (connection cut) |
| gRPC | endless stream | 200 ms | about 0.21 s | not checked |

Without the hard-stop fallback after the drain, the gRPC test hangs until its 5 s guard and fails. The 276 ms for 200 ms of work (about 150 ms remained) is unexplained; I suspect `Shutdown` polling for idle connections but did not check.

### Metrics, gRPC streams and TLS

| | result |
|---|---|
| Request metrics on a trivial handler | 932 ns, 10 allocs plain; 1,156 ns, 11 allocs counted: +224 ns, next to 250,726 ns for an L7 request |
| New connection, plain TCP | 71,575 ns (69,444 to 73,433) |
| New connection, mutual TLS 1.3 | 1,484,580 ns (1,469,464 to 1,608,428): about 21x, so the L7 proxy reuses backend connections |
| gRPC `Count`, 5 streams cancelled by the client | goroutines stay at 11 after every run: no leak per cancelled stream |
| gRPC `Count`, 100 messages at a 10 ms tick | 1.050 s (floor 1.0 s), single run |

![Cost of a new connection](docs/plots/new-connection.svg)

## What the tests pin

| Package | Behavior checked |
|---|---|
| `lineproto`, `tcpsrv`, `udpsrv` | commands and `QUIT`; idle and oversize-line connections closed; extra clients wait for a slot; idle connections cut after the drain; oversize datagrams dropped |
| `httpsrv` | POST only, 405 and 413; an in-flight request finishes during shutdown; HTTP/1.1 and h2c on one port |
| `grpcsrv` | unary reply; `Count` stops at the client's deadline; health `SERVING`; 4 KiB cap gives `ResourceExhausted`; shutdown cuts an endless stream after the drain |
| `l4proxy` | both directions and half-close; failover past a dead backend; a backend cut after 5 bytes ends cleanly and frees its connection count |
| `l7proxy` | client `X-Forwarded-For` replaced; 502 with a dead backend; failover; HTTPS to backends when a TLS config is given |
| `balancer` | rotation; least-connections prefers the idle backend; a dead backend is ejected and taken back |
| `metrics` | exact Prometheus text; request and 5xx counters; backend gauges |
| `mtls` | a certificate from our CA gets through; another CA's and none are refused |

CI runs `go vet` and `go test -race`.

## Limits

- Not done: per-backend drain endpoint, rise/fall health thresholds (one failed probe ejects a backend), idle timeout on proxied connections, routing by path, retries after a request was sent, least-connections for HTTP, certificate rotation and revocation. The L4 proxy and the gRPC server use plain TCP.
- Not tested: streaming, WebSocket and gRPC through the L7 proxy, malformed protobuf, throughput of large transfers, behavior with thousands of proxied connections, the Prometheus and Grafana setup.
- Out of scope: a multi-site lab (CoreDNS, nftables, Vault, Terraform, Ansible) and `tc netem` packet analysis, which need a lab host. Nothing in this repo claims results from them.

`docs/ROADMAP.md` has the plan, `scripts/plots.py` redraws the charts from the recorded medians.
