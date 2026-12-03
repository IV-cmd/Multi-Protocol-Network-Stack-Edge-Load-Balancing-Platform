# Roadmap

Multi-protocol network stack and edge load-balancing platform in Go.
Each milestone is a separate, reviewable increment that leaves `main` green.

## Working rules

- Small files, one idea each. One commit adds one behavior, with its test.
- Every blocking call has a timeout or a shutdown path; no unbounded buffers or queues.
- Standard library first. Tests with `-race`; CI runs `go vet` and `go test -race`.
- Numbers in the README come from a command in the repo, not from memory.

Legend: **[local]** = runs on any Linux box with Go and Docker. **[lab host]** = needs root, KVM, `tc` and `tcpdump`.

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

**Build** (`internal/l7proxy`, reuses balancer, pool, health from the L4 proxy)
- `httputil.ReverseProxy` with `Rewrite` (not the legacy `Director`): correct `X-Forwarded-*`/`Forwarded`, hop-by-hop header stripping, request ID.
- Tuned `http.Transport` per backend (idle conns, `MaxConnsPerHost`, response-header timeout), h2c upstream support.
- Streaming and flush (SSE), WebSocket upgrade passthrough, gRPC passthrough with trailers intact.
- Retries only for idempotent methods with a bounded retry budget; passive outlier ejection (consecutive 5xx); HTTP health checks (`/healthz`), draining shared with the L4 proxy.
- Path/host routing table.

**Depth**: request smuggling and header normalization, why retries need budgets (retry storms), connection reuse and head-of-line effects, body replay limits.

**Done when**: conformance tests for hop-by-hop and smuggling edge cases, fuzz on routing and header handling, chaos test (kill backend mid-request), ADR on retry policy. **[local]**

## Observability and hardening

**Build**
- Prometheus metrics (RED + saturation): requests, errors, latency histograms, active connections, backend health and in-flight gauges, drain state, retry counts. `/metrics`, `/healthz`, `/readyz`, optional `pprof` on a separate admin port.
- Grafana dashboards as provisioned JSON in the repo; alert rules (error ratio, p99, no-healthy-backends).
- Hardening pass: pprof CPU/alloc profiles with a recorded before/after optimization, 30-minute soak test for leaks, slowloris and oversize-header tests, `govulncheck` clean.
- Baseline comparison against HAProxy or nginx in Docker.

**Depth**: cardinality control, histogram bucket choice, SLI/SLO definition, reading a flame graph.

**Done when**: dashboard screenshot, one measured optimization with numbers, soak test shows flat goroutine and heap. **[local]** for code and metrics, Docker baseline if the daemon runs.

## Lab as code: sites, DNS, firewalls, mTLS, VMs

**Build**
- Two-tier lab: (a) container/netns version for fast iteration, (b) real multi-VM version on a KVM host.
- CoreDNS split-horizon: internal vs external answers by client source (`view` plugin), per-site zones, forwarders.
- nftables per-site rulesets: default-drop, stateful, per-service allow, rate limiting, logging. Syntax-checked with `nft -c`.
- Vault PKI: offline-style root, intermediate, role with short TTL, issuance and renewal; proxies reload certs via `tls.Config.GetCertificate`/`GetClientCertificate`; mTLS between sites with authorization on the client cert SAN/SPIFFE-style ID.
- Terraform (libvirt provider, cloud-init) provisions the VMs; Ansible roles configure CoreDNS, nftables, Vault, the Go binaries (systemd units), Prometheus, Grafana.

**Depth**: split-horizon trade-offs, PKI hierarchy and revocation vs short-lived certs, rotating certs without dropping connections, idempotent config management.

**Done when**: `make lab-up` works end to end for the container version **[local]**; `terraform validate`, `ansible-lint` and a full `terraform apply` on a KVM host **[lab host]**.

## Fault injection and TCP behavior analysis

**Build**
- `tc netem` scripts for delay, jitter, loss, reordering, duplication, and rate limiting (with `tbf`), applied per interface with clean teardown.
- Experiment matrix run through the proxies: throughput and tail latency vs loss and RTT; CUBIC vs BBR (`sysctl`); health-check and timeout behavior under degraded links.
- Capture workflow: `tcpdump` on each hop, `tshark` filters to identify retransmissions, dup-ACKs, fast retransmit vs RTO, zero-window; `ss -ti` snapshots for cwnd, RTT, retrans counters.
- Compare measured throughput to the Mathis model (`MSS/RTT * 1.22/sqrt(p)`) and explain deviations.
- Final write-up with plots; a polished README and architecture diagram.

**Depth**: congestion control, loss recovery, bufferbloat, why netem changes what the proxy's timeouts should be.

**Done when**: reproducible `make experiments`, committed pcaps and plots, written analysis. **[lab host]** (needs `tc`, `tcpdump`, root, ideally the VM lab).

---

## Order and dependencies

The first five stages are sequential and run locally. The lab stage splits into a container lab (local) and a VM lab (lab host). The fault-injection stage needs a lab host.
Checkpoint: after observability there is a complete, defensible Go project; the lab and fault-injection stages add the infrastructure and network-analysis story.
