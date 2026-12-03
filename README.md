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
go run ./cmd/netstackd        # TCP :9000, UDP :9001
bash scripts/demo.sh          # sends PING over both and checks a clean shutdown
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

## Status

TCP and UDP servers done. Next: HTTP and gRPC services.
