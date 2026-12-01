# Roadmap

Multi-protocol network stack and edge load-balancing platform in Go.
Each milestone is a separate, reviewable, tagged increment (`m1` … `m7`) that leaves `main` green.

## Standards for every milestone (the "production grade" bar)

- Go 1.24, one module, `internal/` for everything not meant to be imported, `cmd/` for binaries.
- `context.Context` on every blocking call; no goroutine without an owner and a shutdown path.
- Timeouts everywhere (dial, read, write, idle, header). No unbounded buffers or queues.
- `slog` structured logs. No global mutable state. Config via flags and env, validated at startup.
- Tests: table-driven, `-race`, `goleak` for goroutine leaks, fuzz targets for every parser, benchmarks with `-benchmem` for hot paths.
- CI (GitHub Actions): `go vet`, `golangci-lint`, `go test -race ./...`, `govulncheck`.
- Docs: one ADR per non-obvious decision (`docs/adr/NNN-*.md`), README section with results, `docs/interview/mN.md` listing the questions this milestone lets you answer.
- Definition of done: all above green, a runnable demo script, numbers recorded (not claimed).

Legend: **[local]** = runs on any Linux box with Go and Docker. **[lab host]** = needs root, KVM, `tc` and `tcpdump`.

---

## M1. Foundation, TCP server, UDP server

**Build**
- Repo scaffold, Makefile, CI, lint config, ADR template.
- TCP server (`internal/tcpsrv`): accept loop, goroutine per connection, connection cap via semaphore, per-conn read/write/idle deadlines, `net.KeepAliveConfig`, `TCP_NODELAY` choice documented, newline-framed echo/command protocol with a max line length.
- Graceful shutdown: stop accepting, wait for in-flight with a deadline, then force-close.
- UDP server (`internal/udpsrv`): `ReadFromUDPAddrPort`, worker pool fed by a bounded channel, `sync.Pool` buffers, oversize-datagram handling, `SO_REUSEPORT` through `ListenConfig.Control` for multi-socket scale-out.
- Client and load tools in `cmd/`.

**Depth**: TCP stream vs UDP datagram semantics, framing, half-close, backlog and `somaxconn`, why drops under UDP overload are silent, buffer reuse and GC pressure.

**Done when**: fuzz on the line parser, leak-free shutdown test, benchmark of conns/sec and datagrams/sec, ADR on concurrency model (goroutine-per-conn vs worker pool). **[local]**

## M2. HTTP/1.1 vs h2c, and gRPC

**Build**
- `net/http` server with all four timeouts set, `MaxHeaderBytes`, Go 1.24 `Server.Protocols` for h2c (no extra dependency).
- gRPC service: unary, server-streaming, bidirectional streaming; health service, reflection, interceptors for logging, deadlines, panic recovery.
- `cmd/loadgen`: own load generator that records latency in an HDR histogram and avoids coordinated omission (open-loop fixed-rate mode).
- Experiment: HTTP/1.1 keep-alive (N connections) vs h2c (1 connection, N streams): throughput, p50/p99/p999, behavior with one slow response (head-of-line blocking).

**Depth**: multiplexing, HPACK, flow control windows, stream vs connection limits, gRPC framing and trailers, deadline propagation.

**Done when**: results table plus Wireshark/tcpdump capture of the h2c frames committed in `docs/`, ADR on closed- vs open-loop measurement. **[local]**

## M3. L4 TCP proxy

**Build** (`internal/l4proxy`, `internal/balancer`, `internal/pool`)
- Backend pool with a `Balancer` interface: round-robin (atomic counter) and least-connections (atomic in-flight counts, deterministic tiebreak).
- Bidirectional copy using `io.Copy` on `*net.TCPConn` so Linux `splice` is used; correct half-close (`CloseWrite`) so no truncated responses.
- Active health checks (TCP connect probe, rise/fall thresholds, jitter) plus passive ejection on dial failure; dial timeout and retry to the next healthy backend.
- Connection draining: a backend marked draining gets no new connections, existing ones finish until a drain deadline, then are closed. Admin HTTP endpoint to drain/undrain. Proxy-level graceful shutdown reuses the same mechanism.
- Idle timeout, per-backend connection limits.

**Depth**: L4 vs L7 trade-offs, splice/zero-copy, FIN/RST semantics, why least-connections beats round-robin under uneven connection lifetimes (prove it with a test and a plot), health-check flapping.

**Done when**: integration tests with flaky/slow/killed backends, race-clean, benchmark vs direct connection (proxy overhead in µs and throughput), ADR on drain state machine. **[local]**

## M4. L7 reverse proxy

**Build** (`internal/l7proxy`, reuses balancer, pool, health from M3)
- `httputil.ReverseProxy` with `Rewrite` (not the legacy `Director`): correct `X-Forwarded-*`/`Forwarded`, hop-by-hop header stripping, request ID.
- Tuned `http.Transport` per backend (idle conns, `MaxConnsPerHost`, response-header timeout), h2c upstream support.
- Streaming and flush (SSE), WebSocket upgrade passthrough, gRPC passthrough with trailers intact.
- Retries only for idempotent methods with a bounded retry budget; passive outlier ejection (consecutive 5xx); HTTP health checks (`/healthz`), draining shared with M3.
- Path/host routing table.

**Depth**: request smuggling and header normalization, why retries need budgets (retry storms), connection reuse and head-of-line effects, body replay limits.

**Done when**: conformance tests for hop-by-hop and smuggling edge cases, fuzz on routing and header handling, chaos test (kill backend mid-request), ADR on retry policy. **[local]**

## M5. Observability and hardening

**Build**
- Prometheus metrics (RED + saturation): requests, errors, latency histograms, active connections, backend health and in-flight gauges, drain state, retry counts. `/metrics`, `/healthz`, `/readyz`, optional `pprof` on a separate admin port.
- Grafana dashboards as provisioned JSON in the repo; alert rules (error ratio, p99, no-healthy-backends).
- Hardening pass: pprof CPU/alloc profiles with a recorded before/after optimization, 30-minute soak test for leaks, slowloris and oversize-header tests, `govulncheck` clean.
- Baseline comparison against HAProxy or nginx via Docker where the daemon works.

**Depth**: cardinality control, histogram bucket choice, SLI/SLO definition, reading a flame graph.

**Done when**: dashboard screenshot, one measured optimization with numbers, soak test shows flat goroutine and heap. **[local]** for code and metrics, Docker baseline if the daemon runs.

## M6. Lab as code: sites, DNS, firewalls, mTLS, VMs

**Build**
- Two-tier lab: (a) container/netns version that runs here for fast iteration, (b) real multi-VM version for your machine.
- CoreDNS split-horizon: internal vs external answers by client source (`view` plugin), per-site zones, forwarders.
- nftables per-site rulesets: default-drop, stateful, per-service allow, rate limiting, logging. Syntax-checked with `nft -c`.
- Vault PKI: offline-style root, intermediate, role with short TTL, issuance and renewal; proxies reload certs via `tls.Config.GetCertificate`/`GetClientCertificate`; mTLS between sites with authorization on the client cert SAN/SPIFFE-style ID.
- Terraform (libvirt provider, cloud-init) provisions the VMs; Ansible roles configure CoreDNS, nftables, Vault, the Go binaries (systemd units), Prometheus, Grafana.

**Depth**: split-horizon trade-offs, PKI hierarchy and revocation vs short-lived certs, rotating certs without dropping connections, idempotent config management.

**Done when**: `make lab-up` works end to end for the container version **[local]**; `terraform validate`, `ansible-lint` and a full `terraform apply` on a KVM host **[lab host]**.

## M7. Fault injection and TCP behavior analysis

**Build**
- `tc netem` scripts for delay, jitter, loss, reordering, duplication, and rate limiting (with `tbf`), applied per interface with clean teardown.
- Experiment matrix run through the proxies: throughput and tail latency vs loss and RTT; CUBIC vs BBR (`sysctl`); health-check and timeout behavior under degraded links.
- Capture workflow: `tcpdump` on each hop, `tshark` filters to identify retransmissions, dup-ACKs, fast retransmit vs RTO, zero-window; `ss -ti` snapshots for cwnd, RTT, retrans counters.
- Compare measured throughput to the Mathis model (`MSS/RTT * 1.22/sqrt(p)`) and explain deviations.
- Final write-up with plots; a polished README and architecture diagram.

**Depth**: congestion control, loss recovery, bufferbloat, why netem changes what the proxy's timeouts should be.

**Done when**: reproducible `make experiments`, committed pcaps and plots, written analysis. **[lab host]** (needs `tc`, `tcpdump`, root, ideally the M6 VMs).

---

## Order and dependencies

M1 to M5 are sequential and run locally. M6 splits into a container lab (local) and a VM lab (lab host). M7 needs a lab host.
Checkpoint: after M5 there is a complete, defensible Go project; M6 and M7 add the infrastructure and network-analysis story from the original description.
