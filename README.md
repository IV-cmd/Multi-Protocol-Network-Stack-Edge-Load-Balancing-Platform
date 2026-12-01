# Multi-Protocol Network Stack & Edge Load-Balancing Platform

A network stack and edge load balancer written in Go, built to understand how traffic is actually carried, balanced and recovered under failure.

Planned scope:

- TCP and UDP servers
- HTTP/1.1, HTTP/2 cleartext (h2c) and gRPC services, with measured comparisons
- L4 TCP proxy and L7 reverse proxy with round-robin and least-connections balancing, health checks and connection draining
- Multi-site lab: CoreDNS split-horizon DNS, nftables firewalls, Vault PKI issued mTLS certificates
- TCP congestion and retransmission analysis under `tc netem` fault injection, with packet captures
- Lab provisioning with Terraform (libvirt, cloud-init) and Ansible; Prometheus and Grafana monitoring

See [docs/ROADMAP.md](docs/ROADMAP.md) for the milestone breakdown. Status: M1 in progress.
