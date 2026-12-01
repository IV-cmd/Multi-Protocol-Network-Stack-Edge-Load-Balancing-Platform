# 001. Concurrency model and overload behavior

## Context

The servers must stay predictable when clients are slow, numerous or hostile. Go makes a goroutine per connection cheap, but unbounded accepts and unbounded queues turn overload into memory exhaustion.

## Decision

**TCP: goroutine per connection.** Blocking reads with per-call deadlines keep the handler a straight loop (read line, reply). An event loop would save stack memory at the cost of hand-written state machines; at the connection counts this project targets, stacks are not the limit.

**TCP: take a slot before `Accept`.** A semaphore of `MaxConns` slots is acquired first, so surplus clients wait in the kernel backlog and see a connect that completes but is not served, instead of being accepted and refused. Accept-then-reject costs a goroutine and a syscall per refused client and invites reconnect storms.

**UDP: bounded queue, drop on overflow.** Readers never block: a full queue drops the datagram and increments `Dropped`; an oversize datagram increments `Oversize`. UDP has no backpressure channel, so blocking the reader only moves the loss into the kernel socket buffer where it is invisible. Counting drops makes the loss observable.

## Consequences

- Idle and write deadlines are mandatory: a stalled client occupies a slot until the deadline, so the deadlines bound how long a slot can be held.
- Shutdown stops accepting, waits `DrainTimeout`, then closes remaining connections.
- Dropped UDP datagrams are only visible through `Stats()` until M5 exports them as metrics.
