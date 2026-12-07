#!/usr/bin/env python3
"""Draws the README charts into docs/plots/ (stdlib only). The values are the medians recorded
for the commands listed in the README; rerun those commands and edit CHARTS to refresh."""
import os

CHARTS = {
    "round-trip": ("Round trip per request, one connection (lower is better)", "µs", [
        ("TCP line protocol", 4.573, "#2a7"), ("UDP", 4.181, "#2a7"),
        ("HTTP/1.1 keep-alive POST", 70.858, "#37c"), ("gRPC unary", 112.5, "#c53")]),
    "proxy-overhead": ("Direct vs through the proxy (lower is better)", "µs", [
        ("L4 TCP echo, direct", 6.074, "#2a7"), ("L4 TCP echo, via proxy", 12.423, "#c53"),
        ("L7 HTTP POST, direct", 98.11, "#2a7"), ("L7 HTTP POST, via proxy", 250.726, "#c53")]),
    "h2c-vs-http1": ("50 concurrent requests, one connection, 10 ms each", "ms", [
        ("HTTP/1.1", 519.6, "#c53"), ("h2c", 11.8, "#2a7")]),
    "balancing": ("Peak concurrent connections per backend, uneven lifetimes", "connections", [
        ("round-robin, backend 1", 1, "#c53"), ("round-robin, backend 2", 10, "#c53"),
        ("least-conn, backend 1", 6, "#2a7"), ("least-conn, backend 2", 5, "#2a7")]),
    "new-connection": ("Cost of opening one connection, loopback", "µs", [
        ("plain TCP", 71.575, "#2a7"), ("mutual TLS 1.3", 1484.58, "#c53")]),
}

def svg(title, unit, rows):
    w, left, bar, gap, top = 760, 220, 26, 12, 56
    h = top + len(rows) * (bar + gap) + 20
    scale = (w - left - 110) / max(v for _, v, _ in rows)
    out = [f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}" font-family="sans-serif" font-size="13">',
           f'<rect width="{w}" height="{h}" fill="#fff"/>',
           f'<text x="16" y="26" font-weight="bold" font-size="15" fill="#222">{title}</text>',
           f'<text x="16" y="44" fill="#666" font-size="12">unit: {unit}</text>']
    for i, (label, v, color) in enumerate(rows):
        y = top + i * (bar + gap)
        out.append(f'<text x="{left - 8}" y="{y + 18}" text-anchor="end" fill="#222">{label}</text>')
        out.append(f'<rect x="{left}" y="{y}" width="{max(v * scale, 2):.1f}" height="{bar}" fill="{color}"/>')
        out.append(f'<text x="{left + v * scale + 6:.1f}" y="{y + 18}" fill="#222">{v:g}</text>')
    return "\n".join(out) + "\n</svg>\n"

os.makedirs("docs/plots", exist_ok=True)
for name, (title, unit, rows) in CHARTS.items():
    open(f"docs/plots/{name}.svg", "w").write(svg(title, unit, rows))
