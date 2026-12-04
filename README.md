# Multi-Protocol Network Stack & Edge Load-Balancing Platform

A network stack and edge load balancer written in Go, built to understand how traffic is carried, balanced and recovered under failure.

Planned scope:

- TCP and UDP servers
- HTTP/1.1, HTTP/2 cleartext (h2c) and gRPC services, with measured comparisons
- L4 TCP proxy and L7 reverse proxy with round-robin and least-connections balancing, health checks and connection draining
- Multi-site lab: CoreDNS split-horizon DNS, nftables firewalls, Vault PKI issued mTLS certificates
- TCP congestion and retransmission analysis under `tc netem` fault injection, with packet captures
- Lab provisioning with Terraform (libvirt, cloud-init) and Ansible; Prometheus and Grafana monitoring

See [docs/ROADMAP.md](docs/ROADMAP.md) for the breakdown.

## Run

```bash
go run ./cmd/netstackd        # TCP :9000, UDP :9001, HTTP :9002 (HTTP/1.1 and h2c)
bash scripts/demo.sh          # sends PING over each and checks a clean shutdown
go test -race ./...
```

The protocol is one command per line (TCP) or datagram (UDP): `PING` replies `PONG`, `ECHO <text>` replies `<text>`, `QUIT` replies `BYE` and closes a TCP connection.

## Results

Round trip over loopback, one client, median of five runs on a 4 vCPU VM (client and server share the cores):

| | ns/op | allocs/op |
|---|---|---|
| TCP, persistent connection | 4,573 | 2 |
| UDP | 4,181 | 4 |

```bash
go test -run '^$' -bench . -benchmem -count=5 ./internal/tcpsrv ./internal/udpsrv
```

50 concurrent HTTP requests over one connection, 10 ms of work each, median of five runs:

| | time for all 50 |
|---|---|
| HTTP/1.1 | 520 ms |
| h2c | 11.8 ms |

HTTP/1.1 handles one request at a time per connection; h2c runs them as parallel streams. `go test -run '^$' -bench Concurrent -count=5 ./internal/httpsrv`

## Status

TCP, UDP and HTTP (HTTP/1.1 and h2c) servers done. Next: gRPC.
