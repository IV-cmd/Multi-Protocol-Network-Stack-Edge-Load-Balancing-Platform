# Roadmap

Multi-protocol network stack and edge load-balancing platform in Go.
Each step is a separate, reviewable increment that leaves `main` green.

## Working rules

- Small files, one idea each. One commit adds one behavior, with its test.
- Every blocking call has a timeout or a shutdown path; no unbounded buffers or queues.
- Standard library first. Tests with `-race`; CI runs `go vet` and `go test -race`.
- Numbers in the README come from a command in the repo, not from memory.

Legend: **[local]** = runs on any Linux box with Go and Docker.

---

## Foundation, TCP server, UDP server

**Build**
- Line protocol (`PING`, `ECHO`, `QUIT`) shared by both servers.
- TCP server: goroutine per connection, idle and write deadlines, bounded line length, connection cap, drain on shutdown.
- UDP server: one read loop, oversize datagrams dropped.
- `netstackd` command and round-trip benchmarks.
- Later, one commit each: UDP worker pool with counted drops, `SO_REUSEPORT` multi-socket mode, accept backoff.

**Depth**: stream vs datagram semantics, framing, half-close, backlog, why UDP drops are silent.

**Done when**: tests pass under `-race`, benchmark numbers recorded. **[local]**

## HTTP/1.1 vs h2c, and gRPC

**Build**
- `net/http` server with all four timeouts set, `MaxHeaderBytes`, Go 1.24 `Server.Protocols` for h2c (no extra dependency).
- gRPC service: unary, server-streaming, bidirectional streaming; health service, reflection, interceptors for logging, deadlines, panic recovery.
- `cmd/loadgen`: own load generator that records latency in an HDR histogram and avoids coordinated omission (open-loop fixed-rate mode).
- Experiment: HTTP/1.1 keep-alive (N connections) vs h2c (1 connection, N streams): throughput, p50/p99/p999, behavior with one slow response (head-of-line blocking).

**Depth**: multiplexing, HPACK, flow control windows, stream vs connection limits, gRPC framing and trailers, deadline propagation.

**Done when**: results table plus Wireshark/tcpdump capture of the h2c frames committed in `docs/`, ADR on closed- vs open-loop measurement. **[local]**

## L4 TCP proxy

**Build** (`internal/l4proxy`, `internal/balancer`, `internal/pool`)
- Backend pool with a `Balancer` interface: round-robin (atomic counter) and least-connections (atomic in-flight counts, deterministic tiebreak).
- Bidirectional copy using `io.Copy` on `*net.TCPConn` so Linux `splice` is used; correct half-close (`CloseWrite`) so no truncated responses.
- Active health checks (TCP connect probe, rise/fall thresholds, jitter) plus passive ejection on dial failure; dial timeout and retry to the next healthy backend.
- Connection draining: a backend marked draining gets no new connections, existing ones finish until a drain deadline, then are closed. Admin HTTP endpoint to drain/undrain. Proxy-level graceful shutdown reuses the same mechanism.
- Idle timeout, per-backend connection limits.

**Depth**: L4 vs L7 trade-offs, splice/zero-copy, FIN/RST semantics, why least-connections beats round-robin under uneven connection lifetimes (prove it with a test and a plot), health-check flapping.

**Done when**: integration tests with flaky/slow/killed backends, race-clean, benchmark vs direct connection (proxy overhead in µs and throughput), ADR on drain state machine. **[local]**

## L7 reverse proxy

**Build** (`internal/l7proxy`, reuses the balancer and its health checks)
- `httputil.ReverseProxy` with `Rewrite`: sets `X-Forwarded-For`, strips hop-by-hop headers, 502 when no backend answers.
- A transport whose dial picks from `balancer.Pool.Candidates()`, so failover and health ejection work as in the L4 proxy.
- Served with `httpsrv.Serve`, so timeouts and drain on shutdown are shared. Streaming and upgrades come from `ReverseProxy` itself.

**Depth**: L4 vs L7 trade-offs, why the proxy must rewrite headers, connection reuse to backends.

**Done when**: tests for headers, failover and 502 pass under `-race`; overhead vs a direct request measured. **[local]**

## Observability

**Build**
- `/metrics` in Prometheus text format, written by hand: requests and errors per proxy, active connections and up/down per backend.
- `docker compose` file with Prometheus and Grafana and one provisioned dashboard.

**Depth**: counters vs gauges, why labels must stay few, rate() and what a dashboard should answer.

**Done when**: a test scrapes `/metrics` and checks the values; the dashboard loads if the Docker daemon runs here. **[local]**

## mTLS and fault-injection tests

**Build**
- Fault injector for tests: a connection wrapper that delays, cuts or stalls traffic; tests drive both proxies through backend death mid-transfer, slow backends and stalled peers, checking failover, health ejection and drain.
- mTLS from the proxies to the backends: `crypto/tls` with a required client certificate, a test CA created inside the tests, certificate flags on `netstackd`.

**Depth**: what a half-dead peer looks like to a proxy, why timeouts matter more than error handling, what mTLS authenticates and what it does not.

**Done when**: fault tests pass under `-race`, a client without a valid certificate is refused. **[local]**

---

## Order and out of scope

Stages run in order and all of them run locally. Each is meant to stay small enough to read in one sitting.
Out of scope: the multi-site lab (CoreDNS, nftables, Vault, Terraform, Ansible) and packet-level analysis with `tc netem` and `tcpdump`. They need a lab host with root and KVM, so none of it was run or measured here.
