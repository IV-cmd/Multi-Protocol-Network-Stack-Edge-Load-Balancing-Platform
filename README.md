# Multi-Protocol Network Stack & Edge Load-Balancing Platform

A network stack and edge load balancer written in Go, built to understand how traffic is actually carried, balanced and recovered under failure.

Planned scope:

- TCP and UDP servers
- HTTP/1.1, HTTP/2 cleartext (h2c) and gRPC services, with measured comparisons
- L4 TCP proxy and L7 reverse proxy with round-robin and least-connections balancing, health checks and connection draining
- Multi-site lab: CoreDNS split-horizon DNS, nftables firewalls, Vault PKI issued mTLS certificates
- TCP congestion and retransmission analysis under `tc netem` fault injection, with packet captures
- Lab provisioning with Terraform (libvirt, cloud-init) and Ansible; Prometheus and Grafana monitoring

## Run

```bash
go run ./cmd/netstackd          # TCP :9000, UDP :9001
bash scripts/demo-m1.sh         # builds, sends PING over both, checks clean shutdown
go test -race ./...
```

Protocol (one command per line or datagram): `PING` replies `PONG`, `ECHO <text>` replies `<text>`, `QUIT` replies `BYE` and closes a TCP connection.

## Results (M1)

Median of five runs on a 4 vCPU VM, client and server on the same host. Details in [docs/bench/m1.md](docs/bench/m1.md).

| Benchmark | ns/op |
|---|---|
| TCP round trip, persistent connection | 6,512 |
| TCP connect + request + close | 149,281 |
| UDP round trip | 30,838 |
| UDP parallel, 1 socket / 4 `SO_REUSEPORT` sockets | 10,157 / 7,079 |

Design decisions: [docs/adr/001-concurrency-and-overload.md](docs/adr/001-concurrency-and-overload.md). See [docs/ROADMAP.md](docs/ROADMAP.md) for the milestone breakdown.

Status: M1 done (TCP and UDP servers), M2 next.
