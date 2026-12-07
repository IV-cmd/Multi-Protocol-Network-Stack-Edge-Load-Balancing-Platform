# Multi-Protocol Network Stack & Edge Load-Balancing Platform

[![ci](https://github.com/IV-cmd/Multi-Protocol-Network-Stack-Edge-Load-Balancing-Platform/actions/workflows/ci.yml/badge.svg)](https://github.com/IV-cmd/Multi-Protocol-Network-Stack-Edge-Load-Balancing-Platform/actions/workflows/ci.yml)
![Go 1.24](https://img.shields.io/badge/go-1.24-00ADD8)
![deps](https://img.shields.io/badge/direct%20deps-grpc--go%20only-informational)
![license](https://img.shields.io/badge/license-MIT-green)

A network stack and edge load balancer written in Go, built to understand how traffic is carried, balanced and recovered under failure. One daemon, `netstackd`, serves a small line protocol over TCP, UDP, HTTP/1.1, h2c and gRPC, and puts an L4 and an L7 proxy with health checks, failover, metrics and mutual TLS in front of it.

Standard library first; the only direct dependency is grpc-go. Go 1.24.

**Contents:** [Architecture](#architecture) · [Request flow](#request-flow) · [Run](#run) · [Results](#results) · [Metrics](#metrics-and-monitoring) · [Tests](#what-the-tests-pin) · [Limits](#limits)

> The diagrams and charts below are Mermaid, so GitHub draws them in the page; the buttons on each diagram zoom and pan it. Click any **▸** line to expand the details.

## Architecture

```mermaid
flowchart LR
    subgraph clients[Clients]
        tc[TCP client]
        uc[UDP client]
        hc[HTTP/1.1 or h2c client]
        gc[gRPC client]
        pc[proxied TCP client]
        lc[proxied HTTP client]
    end

    subgraph netstackd
        direction TB
        tcp[":9000 TCP<br/>line protocol<br/>conn cap, drain"]
        udp[":9001 UDP<br/>line protocol<br/>oversize dropped"]
        http[":9002 HTTP<br/>HTTP/1.1 + h2c<br/>mTLS with -cert"]
        grpc[":9003 gRPC<br/>Reply, Count, health"]
        l4[":9100 L4 proxy<br/>raw TCP relay, half-close"]
        l7[":9200 L7 proxy<br/>httputil.ReverseProxy"]
        pool[["balancer.Pool<br/>round-robin / least-conn<br/>TCP probe every 2 s"]]
        lp(["lineproto<br/>PING / ECHO / QUIT"])
        reg[("metrics.Registry")]
        admin[":9090 admin<br/>/metrics, /healthz"]
    end

    subgraph backends[Backends]
        b1[backend 1]
        b2[backend 2]
        bn[backend n]
    end

    tc --> tcp
    uc --> udp
    hc --> http
    gc --> grpc
    pc --> l4
    lc --> l7
    tcp & udp & http & grpc --> lp
    l4 --> pool
    l7 --> pool
    pool -- "dial, failover" --> b1 & b2 & bn
    pool -. "health probe" .-> b1 & b2 & bn
    l7 -- "requests, 5xx, time" --> reg
    pool -- "up, active conns" --> reg
    reg --> admin
    admin --> prom[(Prometheus :9091)] --> graf[Grafana :3000]
```

TCP, HTTP, gRPC and the proxies stop the same way: stop accepting, let live work finish for up to 10 s (5 s on the admin port), then cut off what is left. UDP has nothing to drain.

<details>
<summary><b>Package map</b>: what imports what</summary>

```mermaid
flowchart TD
    main["cmd/netstackd<br/>main.go, proxy.go, admin.go"]
    main --> tcpsrv & udpsrv & httpsrv & grpcsrv & l4proxy & l7proxy & balancer & metrics & mtls
    tcpsrv --> lineproto
    udpsrv --> lineproto
    httpsrv --> lineproto
    grpcsrv --> lineproto
    l4proxy --> balancer
    l7proxy --> balancer
    metrics --> balancer
    l4proxy -. tests .-> fault["fault<br/>(tests only)"]
    l4proxy -. tests .-> tcpsrv
    grpcsrv --> grpcgo[(grpc-go)]
```

| Package | Job |
|---|---|
| `lineproto` | parses one command, returns the reply and whether to close |
| `tcpsrv` | accept loop, connection slots, idle and line limits, drain; also runs the L4 proxy handler |
| `udpsrv` | one read loop, one reply per datagram |
| `httpsrv` | `net/http` server with all timeouts, HTTP/1.1 and h2c on one port, drain |
| `grpcsrv` | hand-written service description (no protoc), health service, 4 KiB message cap |
| `balancer` | backend list, rotation, least-connections order, health probe |
| `l4proxy` | dials the first healthy backend and relays bytes both ways |
| `l7proxy` | `ReverseProxy` with a transport that fails over on dial errors |
| `metrics` | Prometheus text format, request counters, backend gauges |
| `mtls` | one TLS 1.3 config for both ends: certificate required, same CA |
| `fault` | listener that cuts a connection after N bytes, for tests |

</details>

## Request flow

### L4 proxy: one TCP connection

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant S as tcpsrv (L4 :9100)
    participant P as balancer.Pool
    participant B1 as backend 1
    participant B2 as backend 2

    S->>S: take a slot (max-conns) before Accept
    C->>S: connect
    S->>P: Candidates()
    P-->>S: healthy backends in try order
    S->>B1: dial (2 s timeout)
    B1--xS: refused
    S->>B2: dial
    B2-->>S: connected, Active += 1
    par client to backend
        C->>B2: bytes (io.Copy)
    and backend to client
        B2->>C: bytes (io.Copy)
    end
    C->>S: FIN
    S->>B2: CloseWrite (half-close), reply still flows back
    B2->>C: rest of the reply, FIN
    S->>S: Active -= 1, free the slot
```

If every backend refuses, the client sees a closed connection. A copy error closes both sides so neither goroutine waits forever.

### L7 proxy: one HTTP request

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as metrics.Track
    participant R as ReverseProxy (L7 :9200)
    participant F as failover transport
    participant B as backends

    C->>M: POST / (X-Forwarded-For: spoofed)
    M->>R: start timer
    R->>R: Rewrite: SetXForwarded (client value replaced)
    R->>F: RoundTrip
    loop each healthy backend from Pool.Candidates()
        F->>B: send request (HTTPS when -cert is set)
        alt dial error
            B--xF: refused, try the next one
        else request reached the backend
            B-->>F: response or error, no retry
        end
    end
    alt got a response
        F-->>R: response
        R-->>C: response
    else nothing answered
        R-->>C: 502 bad gateway
    end
    M->>M: requests_total += 1, errors_total += 1 if status >= 500
```

Retry happens only on dial errors: once a backend may have seen the request, it is never sent twice.

<details>
<summary><b>Health checks</b>: how a backend leaves and rejoins the pool</summary>

```mermaid
stateDiagram-v2
    [*] --> Up
    Up --> Down: TCP probe fails (1 s timeout)
    Down --> Up: next probe connects
    Up --> Up: probe ok, every 2 s
    Down --> Down: probe fails
    note right of Down
        skipped by Candidates()
        netstack_backend_up = 0
    end note
```

One failed probe ejects a backend and one success brings it back; there are no rise/fall thresholds yet.

</details>

<details>
<summary><b>Shutdown</b>: SIGINT / SIGTERM to exit</summary>

```mermaid
flowchart LR
    sig[SIGINT / SIGTERM] --> ctx[context cancelled]
    ctx --> stop[close listeners:<br/>stop accepting]
    stop --> wait{live work done<br/>within drain?}
    wait -- yes --> exit[Serve returns]
    wait -- "no (10 s, admin 5 s)" --> cut[close remaining<br/>connections] --> exit
    exit --> join[main joins every server's error] --> bye([process exits])
```

Any one server failing calls the same `stop()`, so a dead server takes the whole process down instead of leaving it half alive.

</details>

<details>
<summary><b>Mutual TLS</b>: L7 proxy to HTTP backend</summary>

```mermaid
sequenceDiagram
    participant P as L7 proxy (-cert -key -ca)
    participant H as HTTP server (-cert -key -ca)
    P->>H: ClientHello (TLS 1.3 minimum)
    H-->>P: server certificate
    P->>P: verify against -ca (RootCAs)
    H->>P: CertificateRequest
    P-->>H: client certificate
    H->>H: verify against -ca (ClientCAs), RequireAndVerifyClientCert
    alt certificate from our CA
        H-->>P: handshake done, request served
    else other CA or no certificate
        H--xP: handshake refused
    end
```

</details>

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

<details>
<summary><b>Try it by hand</b></summary>

```console
$ go run ./cmd/netstackd -proxy :9100 -backends 127.0.0.1:9000 -l7 :9200 -l7-backends 127.0.0.1:9002
$ printf 'PING\nECHO hi\nQUIT\n' | nc 127.0.0.1 9000
PONG
hi
BYE
$ curl -s --http2-prior-knowledge -d PING 127.0.0.1:9002
PONG
$ curl -s -d PING 127.0.0.1:9200          # through the L7 proxy
PONG
$ curl -s 127.0.0.1:9090/metrics | grep '^netstack_l7_requests'
netstack_l7_requests_total 1
```

</details>

## Results

Machine: 4 vCPU VM, Linux 6.18.44, Go 1.24.7, grpc-go v1.72.2. Everything runs over loopback, and client, server and proxy share the same 4 cores, so the ratios mean more than the absolute values. All timings are the median of 5 runs unless a row says otherwise.

**In the repo** (rerun with the command): TCP and UDP round trips, `go test -run '^$' -bench . -benchmem -count=5 ./internal/tcpsrv ./internal/udpsrv`; h2c against HTTP/1.1, `go test -run '^$' -bench Concurrent -count=5 ./internal/httpsrv`.
**One-off** (measured with throwaway tests and benchmarks that I deleted afterwards; the setup is written next to each result): HTTP/1.1 and gRPC round trips, both proxies, load-balancing comparison, metrics overhead, connection cost, connection cap, shutdown timings.

| At a glance | |
|---|---|
| raw TCP round trip | **4.6 µs** |
| h2c vs HTTP/1.1, 50 concurrent on one connection | **44x faster** |
| L4 proxy overhead | **+6.3 µs** (2.0x) |
| L7 proxy overhead | **+153 µs** (2.6x) |
| least-conn vs round-robin, peak on the busiest backend | **6 vs 10** connections |
| metrics per request | **+224 ns** |
| mutual TLS 1.3 vs plain TCP, new connection | **21x** |

### Round trip per protocol

One persistent connection, one request at a time.

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Round trip per request, µs (lower is better)"
    x-axis ["TCP", "UDP", "HTTP/1.1", "gRPC unary"]
    y-axis "µs" 0 --> 120
    bar [4.573, 4.181, 70.858, 112.5]
```

| | median ns/op | allocs/op | runs (min to max) |
|---|---|---|---|
| TCP line protocol | 4,573 | 2 | not kept |
| UDP | 4,181 | 4 | not kept |
| HTTP/1.1 POST, keep-alive | 70,858 | 80 | 65,445 to 75,144 |
| gRPC unary | 112,500 | 187 | 110,752 to 129,158 |

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Allocations per request (lower is better)"
    x-axis ["TCP", "UDP", "HTTP/1.1", "gRPC unary"]
    y-axis "allocs/op" 0 --> 200
    bar [2, 4, 80, 187]
```

HTTP/1.1 costs about 15x the raw TCP round trip and gRPC about 1.6x HTTP/1.1. I did not profile where the time goes; the client libraries and header handling are the likely share.

### HTTP/1.1 against h2c

50 concurrent POSTs over a single connection (`MaxConnsPerHost 1`), each handled in 10 ms. The server allows 100 concurrent streams.

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Time for 50 concurrent 10 ms requests on one connection, ms"
    x-axis ["HTTP/1.1", "h2c"]
    y-axis "ms" 0 --> 550
    bar [519.6, 11.8]
```

| | time for all 50 | runs (min to max) |
|---|---|---|
| HTTP/1.1 | 519.6 ms | 518.7 to 521.8 |
| h2c | 11.8 ms | 11.46 to 12.03 |

```mermaid
gantt
    title Why: one connection, 50 requests of 10 ms (first 5 shown)
    dateFormat x
    axisFormat %L ms
    section HTTP/1.1, one at a time
    req 1 :0, 10
    req 2 :10, 20
    req 3 :20, 30
    req 4 :30, 40
    req 5 :40, 50
    section h2c, parallel streams
    req 1 :0, 10
    req 2 :0, 10
    req 3 :0, 10
    req 4 :0, 10
    req 5 :0, 10
```

HTTP/1.1 serves one request at a time per connection, so 50 x 10 ms = 500 ms is its floor (520 measured). h2c runs the 50 as parallel streams: about 44x faster. A lost packet stalls every stream on the one TCP connection, which this test does not exercise.

### Cost of each proxy

Each pair has its own baseline, because the two benchmarks use different backends.

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "L4 TCP echo, persistent connection, µs"
    x-axis ["direct", "through L4 proxy"]
    y-axis "µs" 0 --> 14
    bar [6.074, 12.423]
```

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "L7 HTTP POST, keep-alive, µs"
    x-axis ["direct", "through L7 proxy"]
    y-axis "µs" 0 --> 270
    bar [98.11, 250.726]
```

| | direct | through the proxy | added |
|---|---|---|---|
| L4 TCP echo, persistent connection (range 11,337 to 13,108 via proxy) | 6,074 ns | 12,423 ns | about 6.3 µs (2.0x) |
| L7 HTTP POST, keep-alive (range 221,256 to 264,129 via proxy) | 98,110 ns | 250,726 ns | about 153 µs (2.6x) |

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "L7 bytes allocated per request, kB"
    x-axis ["direct", "through L7 proxy"]
    y-axis "kB" 0 --> 50
    bar [6.365, 48.28]
```

Allocation per request: L4 stays at 16 B and 2 allocs. The L7 proxy goes from 6,365 B and 77 allocs to 48,280 B and 185 allocs. The jump to 48 KB is probably the per-request copy buffer of `httputil.ReverseProxy` (it has a `BufferPool` hook); I have not confirmed or fixed that.

### Round-robin against least-connections

Two backends, 20 connections opened 10 ms apart, every second one held for 500 ms and the rest for 5 ms. Peak concurrent connections per backend, identical in 3 runs:

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Peak concurrent connections per backend"
    x-axis ["RR backend 1", "RR backend 2", "LC backend 1", "LC backend 2"]
    y-axis "connections" 0 --> 12
    bar [1, 10, 6, 5]
```

| | backend 1 | backend 2 |
|---|---|---|
| round-robin | 1 | 10 |
| least-connections | 6 | 5 |

The pattern alternates, so round-robin sent every long connection to the same backend. Least-connections follows the live counts and spreads them. The L7 proxy is round-robin only.

### Connection cap: take a slot before `Accept`

3,000 clients each hold their connection 20 ms after the reply; median of 3 runs, no `-race`.

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Peak RSS by connection cap, MB"
    x-axis ["max-conns 50", "max-conns 3000"]
    y-axis "MB" 0 --> 60
    bar [44.828, 54.028]
```

| `-max-conns` | elapsed | peak active handlers | peak RSS | failed clients |
|---|---|---|---|---|
| 50 | 1.407 s | 50 | 44,828 kB | 0 |
| 3,000 | 207 ms | 2,968 | 54,028 kB | 0 |

The cap holds exactly (peak 50) and nobody fails, because waiting clients queue in the kernel backlog. The ideal time is 3,000 x 20 ms / 50 = 1.2 s. The cap saves about 9.2 MB of RSS, roughly 3 kB per avoided handler; the RSS includes the test's own 3,000 client goroutines in both runs. Not measured: more clients than the backlog holds (4,096 here).

### Shutdown

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Time from cancel to Serve returning, ms"
    x-axis ["HTTP 200 ms work, 5 s drain", "HTTP 1 s work, 100 ms drain", "gRPC endless stream, 200 ms drain"]
    y-axis "ms" 0 --> 300
    bar [276, 101, 210]
```

| server | work in flight | drain | `Serve` returned after cancel | client saw |
|---|---|---|---|---|
| HTTP | one POST, 200 ms | 5 s | 276 ms | its reply |
| HTTP | one POST, 1 s | 100 ms | 101 ms | an error (connection cut) |
| gRPC | endless stream | 200 ms | about 0.21 s | not checked |

Without the hard-stop fallback after the drain, the gRPC test hangs until its 5 s guard and fails. The 276 ms for 200 ms of work (about 150 ms remained) is unexplained; I suspect `Shutdown` polling for idle connections but did not check.

### Metrics, gRPC streams and TLS

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Cost of opening one connection on loopback, µs"
    x-axis ["plain TCP", "mutual TLS 1.3"]
    y-axis "µs" 0 --> 1600
    bar [71.575, 1484.58]
```

```mermaid
%%{init: {"xyChart": {"showDataLabel": true}, "themeVariables": {"xyChart": {"plotColorPalette": "#2f7fc1"}}}}%%
xychart-beta
    title "Trivial handler with and without request metrics, ns"
    x-axis ["plain", "with metrics.Track"]
    y-axis "ns" 0 --> 1200
    bar [932, 1156]
```

| | result |
|---|---|
| Request metrics on a trivial handler | 932 ns, 10 allocs plain; 1,156 ns, 11 allocs counted: +224 ns, next to 250,726 ns for an L7 request |
| New connection, plain TCP | 71,575 ns (69,444 to 73,433) |
| New connection, mutual TLS 1.3 | 1,484,580 ns (1,469,464 to 1,608,428): about 21x, so the L7 proxy reuses backend connections |
| gRPC `Count`, 5 streams cancelled by the client | goroutines stay at 11 after every run: no leak per cancelled stream |
| gRPC `Count`, 100 messages at a 10 ms tick | 1.050 s (floor 1.0 s), single run |

<details>
<summary><b>Static charts</b> (SVG, redrawn by <code>scripts/plots.py</code>)</summary>

![Round trip per protocol](docs/plots/round-trip.svg)
![50 concurrent requests](docs/plots/h2c-vs-http1.svg)
![Direct against proxied](docs/plots/proxy-overhead.svg)
![Peak connections per backend](docs/plots/balancing.svg)
![Cost of a new connection](docs/plots/new-connection.svg)

</details>

## Metrics and monitoring

`netstackd` writes the Prometheus text format by hand on the admin port (`127.0.0.1:9090/metrics`); `/healthz` answers `ok`.

```mermaid
flowchart LR
    l7[L7 proxy] -- "metrics.Track" --> reg[(Registry)]
    pool[balancer.Pool] -- "Up(), Active" --> reg
    reg -- "GET /metrics" --> prom[(Prometheus<br/>127.0.0.1:9091)]
    prom --> graf[Grafana 127.0.0.1:3000<br/>netstackd dashboard]
    graf --> p1[L7 requests/s]
    graf --> p2[L7 error ratio]
    graf --> p3[backend up / down]
```

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `netstack_l7_requests_total` | counter | | requests the L7 proxy served |
| `netstack_l7_errors_total` | counter | | responses with status 500 or above |
| `netstack_l7_request_seconds_sum` | counter | | total seconds spent serving; average latency is `rate(sum) / rate(requests_total)` |
| `netstack_backend_up` | gauge | `proxy`, `addr` | 1 if the backend passes its health probe |
| `netstack_backend_active_connections` | gauge | `proxy`, `addr` | connections being relayed to the backend |

| Grafana panel | PromQL |
|---|---|
| L7 requests per second | `rate(netstack_l7_requests_total[1m])` |
| L7 error ratio (status 500+) | `rate(netstack_l7_errors_total[1m]) / rate(netstack_l7_requests_total[1m])` |
| Backend up (1) or down (0) | `netstack_backend_up` |

Start it with `docker compose -f deploy/docker-compose.yml up`: Prometheus on 127.0.0.1:9091 and Grafana on 127.0.0.1:3000 with the dashboard provisioned. I could not run that stack where I built this, so the dashboard is untested.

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

CI runs `go vet` and `go test -race` on every push and pull request.

## Limits

- Not done: per-backend drain endpoint, rise/fall health thresholds (one failed probe ejects a backend), idle timeout on proxied connections, routing by path, retries after a request was sent, least-connections for HTTP, certificate rotation and revocation. The L4 proxy and the gRPC server use plain TCP.
- Not tested: streaming, WebSocket and gRPC through the L7 proxy, malformed protobuf, throughput of large transfers, behavior with thousands of proxied connections, the Prometheus and Grafana setup.
- Out of scope: a multi-site lab (CoreDNS, nftables, Vault, Terraform, Ansible) and `tc netem` packet analysis, which need a lab host. Nothing in this repo claims results from them.

`docs/ROADMAP.md` has the plan, `scripts/plots.py` redraws the SVG charts from the recorded medians.
