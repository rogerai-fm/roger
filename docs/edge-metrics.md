# Roger Edge metrics: reading your Edge from an outside dashboard

Your Edge can serve its numbers to a monitoring platform you already use. It speaks one format, the
Prometheus text format, on one read-only path: `/metrics`. Prometheus, Grafana Alloy, the Datadog
Agent, Telegraf, VictoriaMetrics and most other collectors can read it.

It is off until you turn it on. Nothing leaves your machine unless a collector you set up asks for it.

Behavior is pinned by `features/edge/metrics_export.feature`.

## Quick start

On the machine that is your Edge's authority:

```sh
roger edge metrics on                 # this machine only: any program on it can read, no token
roger edge metrics status             # where it is, and who last read it
curl http://127.0.0.1:9817/metrics    # see it yourself
```

For a collector on another machine on your network:

```sh
roger edge metrics on --to-lan        # prints a token ONCE. Save it now.
roger edge metrics status --for prometheus   # or grafana, datadog, telegraf
```

Turn it off with `roger edge metrics off`. The running roger opens or closes the endpoint within
its next pass (about 30 seconds). You do not restart anything.

The port is chosen the first time (9817 if it is free) and then kept, so a collector's config keeps
working. `roger edge metrics status` always prints the real address.

## How the pieces fit

Only the authority serves metrics. It already holds the Edge's record, the standing alerts and the
session counts, so there is one place to read and one place to protect.

```mermaid
flowchart LR
  subgraph edge["Your Edge"]
    d1["Machines"]
    d2["Boards"]
    d3["Phones"]
  end

  subgraph auth["The authority machine (roger)"]
    rec["Edge record<br/>devices, readings, last seen"]
    al["Alert log<br/>standing calls"]
    cnt["Counters<br/>alerts raised, sessions"]
    ep["/metrics<br/>read-only, GET and HEAD"]
    rec --> ep
    al --> ep
    cnt --> ep
  end

  d1 -- "presence and readings" --> rec
  d2 -- "presence and readings" --> rec
  d3 -- "presence and readings" --> rec

  subgraph you["Your monitoring"]
    col["Collector<br/>Prometheus, Alloy,<br/>Datadog Agent, Telegraf"]
    store["Metric store"]
    dash["Dashboards and alerts<br/>Grafana, Datadog"]
    col --> store --> dash
  end

  col -- "scrape every 30s<br/>Bearer token off this machine" --> ep
```

Things to notice:

- Devices never talk to your collector. They report to the authority as they always did.
- The collector pulls. The Edge never pushes, and holds no credentials for your monitoring platform.
- The endpoint is a separate listener with one path. It is not the enrollment service and not the
  web console.

## Where to run the collector

There are two supported shapes. Pick by where your collector runs.

```mermaid
flowchart TB
  subgraph A["Shape A: collector on the authority machine (recommended)"]
    direction LR
    a1["roger<br/>127.0.0.1:9817/metrics"] --- a2["Collector on the same machine<br/>no token"]
    a2 -- "its own outbound link" --> a3["Datadog, Grafana Cloud,<br/>or your own store"]
  end
  subgraph B["Shape B: collector elsewhere on your LAN"]
    direction LR
    b1["roger<br/>LAN address:9817/metrics"] -- "Bearer token" --- b2["Collector on another machine"]
    b2 --> b3["Your store and dashboards"]
  end
```

- **Shape A** (`roger edge metrics on`). The endpoint listens on `127.0.0.1` only. Another machine
  cannot connect at all. This is the right shape for the Datadog Agent or Grafana Alloy installed
  on the authority machine.
- **Shape B** (`roger edge metrics on --to-lan`). The endpoint also listens on this machine's
  private LAN addresses, never on a public interface. Every request from another machine needs the
  token.

The endpoint is plain HTTP. The token keeps strangers on your LAN from reading it, but anyone who
can watch your LAN traffic can see the token and the numbers. Do not forward this port to the
internet. If the collector is outside your LAN, use Shape A and let the collector make the outbound
connection.

A request from this machine itself does not need the token, so a scraper on the same machine works
with none. A request that carries a forwarding header needs the token, even from this machine. The
headers are `Forwarded`, `Via`, `X-Real-IP`, `CF-Connecting-IP`, `True-Client-IP` and any header
that starts `X-Forwarded-`. A proxy that adds one cannot hand the numbers out with no token. Give
the proxy's clients the token (`roger edge metrics token --new` makes one). If a proxy is refused
because no token is set, the Edge's events say so.

What this check cannot see: a tunnel (`ssh -L`, `socat`), or a proxy that sends no forwarding
header, still looks like this machine and is answered with no token. nginx with a bare
`proxy_pass` and no `proxy_set_header` lines is such a proxy. Do not put any of these in front of
this port unless it asks for its own credentials.

## What happens on a scrape

Turning it on, and the first read (Shape A):

```mermaid
sequenceDiagram
  actor Owner
  participant CLI as roger edge metrics
  participant Host as Running roger (authority)
  participant Col as Collector (same machine)

  Owner->>CLI: on
  CLI->>CLI: check this machine is the authority
  CLI->>CLI: save the choice (owner-only file)
  CLI-->>Owner: URL, "this machine only"
  Note over Host: next pass, within about 30s
  Host->>Host: read the choice, listen on 127.0.0.1
  Col->>Host: GET /metrics
  Host->>Host: read the Edge once (shared for 1 second)
  Host-->>Col: 200, Prometheus text
  Owner->>CLI: status
  CLI-->>Owner: address, last read when and from where
```

A read from another machine (Shape B):

```mermaid
sequenceDiagram
  actor Owner
  participant CLI as roger edge metrics
  participant Host as Running roger (authority)
  participant Col as Collector (another machine)

  Owner->>CLI: on --to-lan
  CLI->>CLI: make a token, store only its hash
  CLI-->>Owner: URL and the token, shown once
  Owner->>Col: put the token in the collector's config
  Col->>Host: GET /metrics with Authorization: Bearer token
  Host->>Host: hash it, compare in constant time
  alt token is right
    Host-->>Col: 200, Prometheus text
  else missing or wrong
    Host-->>Col: 401 "unauthorized" and nothing else
  end
```

Wrong tokens, and replacing a token:

```mermaid
sequenceDiagram
  participant X as Some address on the LAN
  participant Host as Running roger (authority)
  actor Owner
  participant CLI as roger edge metrics

  loop 20 wrong tokens inside a minute
    X->>Host: GET /metrics with a wrong token
    Host-->>X: 401
  end
  Host->>Host: record one event: that address is slowed
  X->>Host: another wrong token
  Host-->>X: 429 for one minute
  Note over Host: the right token from that address is still answered 200
  Owner->>CLI: token --new
  CLI-->>Owner: the new token, shown once
  Note over Host: the old token stops working at once
  Owner->>Owner: update the collector's config
```

## Setting up a collector

`roger edge metrics status --for <platform>` prints these with your real address. The token is
always a placeholder: roger stores only its hash and cannot print it again.

**Prometheus** (`prometheus.yml`):

```yaml
scrape_configs:
  - job_name: roger_edge
    scrape_interval: 30s
    authorization:
      credentials: <YOUR TOKEN>     # leave the authorization block out for 127.0.0.1
    static_configs:
      - targets: ['192.168.0.10:9817']
```

**Grafana** reads from a metric store. Grafana Alloy does the scraping (`config.alloy`):

```alloy
prometheus.scrape "roger_edge" {
  targets         = [{"__address__" = "192.168.0.10:9817"}]
  scrape_interval = "30s"
  authorization {
    type        = "Bearer"
    credentials = "<YOUR TOKEN>"
  }
  forward_to = [prometheus.remote_write.default.receiver]
}
```

**Datadog Agent** (`conf.d/openmetrics.d/conf.yaml`):

```yaml
instances:
  - openmetrics_endpoint: http://127.0.0.1:9817/metrics
    namespace: roger
    metrics:
      - roger_edge_.*
```

**Telegraf** (`telegraf.conf`):

```toml
[[inputs.prometheus]]
  urls = ["http://192.168.0.10:9817/metrics"]
  metric_version = 2
  bearer_token_string = "<YOUR TOKEN>"
```

A collector that can only send basic auth may send the token as the password, with any user name.
A token in the URL is never accepted.

Scrape every 30 seconds. The Edge updates on about that pace, and reads are shared for one second,
so scraping faster returns the same numbers.

## The metrics

| Metric | Labels | Meaning |
|---|---|---|
| `roger_edge_device_info` | `device`, `kind`, `roger_version` | Always 1. Join it to other series for kind and version. |
| `roger_edge_device_state` | `device`, `state` | 1 for the state the device is in, 0 for the others. |
| `roger_edge_device_last_seen_timestamp_seconds` | `device` | When the Edge last heard it, Unix seconds. |
| `roger_edge_device_cpu_temperature_celsius` | `device` | Processor temperature. |
| `roger_edge_device_load1` | `device` | One-minute load average. |
| `roger_edge_device_disk_used_ratio` | `device` | Fullest disk, 0 to 1. |
| `roger_edge_device_memory_used_ratio` | `device` | Memory in use, 0 to 1. |
| `roger_edge_device_battery_ratio` | `device` | Battery charge, 0 to 1. |
| `roger_edge_device_models_on_air` | `device` | Models the device has on air. |
| `roger_edge_devices` | `state` | The devices on the Edge, counted by state. |
| `roger_edge_alerts_standing` | `rule`, `answered` | Alerts standing now. |
| `roger_edge_alerts_raised_total` | `rule` | Counter. Alerts raised. |
| `roger_edge_sessions_total` | `model`, `outcome` | Counter. Sessions the authority saw carried. |
| `roger_edge_scrape_timestamp_seconds` | none | When the Edge was read for this response. |

The states are the ones the terminal's [3] EDGE screen and the web console draw:

| `state` | On screen | Meaning |
|---|---|---|
| `trouble` | ▲ trouble | A rule is firing on a device that is heard. |
| `newdark` | ○ newly dark | It went dark within the day and nobody has answered. |
| `heard` | ◐ heard | Heard, but there is no control path to it. |
| `air` | ● on air | Heard and controllable. |
| `dark` | ○ dark | Dark, and answered, on stand by, or dark for more than a day. |
| `near` | ◌ nearby | Never 1 for a device on your Edge. Kept so the set matches the screens. |

Rules worth knowing:

- **A missing reading is absent, never 0.** A board with no temperature sensor has no temperature
  series.
- **A dark device keeps its state, info and last-seen series and loses its readings.** A reading
  from before it went dark is not a reading. Most tools draw a dead device as a flat last value.
  This endpoint does not let them.
- **Counters only go up**, across restarts too. Use `rate()` or `increase()` on them.
- **A session is counted once**, by the outcome it had when the authority first saw it. Sessions
  fade after 90 seconds, so the authority must be running to count them. Nothing is counted
  while metrics are off.
- **If the Edge's record cannot be read the answer is 503**, not an empty Edge.

## Device labels and privacy

By default a device is labelled by a short id such as `d99b8eda43d`, not by its name. A phone's
name is often a person's name, and labels get copied into dashboards, alerts and chat channels.

```sh
roger edge metrics status --ids       # which id is which device, on your terminal only
roger edge metrics on --names         # opt in: label devices by the names you gave them
```

With `--names`, a device nobody named keeps its short id, and two devices that share a name get
the short id added, so every series stays distinct.

Whichever you choose, the response never carries a token, a key, a certificate fingerprint, an
address, a login, a session id or any prompt or answer text.

The `model` label is capped at 100 models. Past that, a new model is counted as `other`. Model
names and versions come from your devices, so they are cut to 64 characters, and a version that
does not look like one is left empty.

## Queries to start from

```promql
# Devices that need you right now
sum(roger_edge_devices{state=~"trouble|newdark"})

# Share of the Edge on air
sum(roger_edge_devices{state="air"}) / sum(roger_edge_devices)

# Unanswered alerts, by rule
sum by (rule) (roger_edge_alerts_standing{answered="false"})

# Alerts raised per hour: is the alert system itself healthy?
sum(increase(roger_edge_alerts_raised_total[1h]))

# Session error ratio over 5 minutes
sum(rate(roger_edge_sessions_total{outcome="refused"}[5m]))
  / sum(rate(roger_edge_sessions_total[5m]))

# The five hottest devices, with their kind
topk(5, roger_edge_device_cpu_temperature_celsius
  * on (device) group_left (kind) roger_edge_device_info)

# How long each dark device has been dark, in hours
(time() - roger_edge_device_last_seen_timestamp_seconds
  and on (device) roger_edge_device_state{state=~"dark|newdark"} == 1) / 3600

# Disks that will fill within a day at the current rate
predict_linear(roger_edge_device_disk_used_ratio[6h], 86400) > 1
```

One alert to set on your side. The Edge cannot tell you that it is down:

```yaml
- alert: RogerEdgeNotScraped        # the authority is down, unreachable, or answering 503
  expr: up{job="roger_edge"} == 0
  for: 5m
```

## Answers the endpoint gives

| Status | When |
|---|---|
| 200 | Served. |
| 403 | The request was not addressed by IP address or as `localhost`. This stops a web page from reading the endpoint through your browser. |
| 401 | A request from another machine with no token or a wrong one. The body says nothing more. |
| 404 | Any path other than `/metrics`. |
| 405 | Any method other than GET or HEAD. |
| 429 | That address sent 20 wrong tokens inside a minute. Its wrong tokens wait one minute. The right token is still answered. |
| 503 | The Edge's record could not be read. |

## Commands

| Command | What it does |
|---|---|
| `roger edge metrics on` | Serve on this machine only. |
| `roger edge metrics on --to-lan` | Serve on this machine and your LAN. Makes a token the first time. |
| `roger edge metrics on --names` | Label devices by your names for them. Combine with `--to-lan`. |
| `roger edge metrics off` | Stop serving. The token is kept. |
| `roger edge metrics status` | Address, whether a token is required, who last read it. |
| `roger edge metrics status --for <platform>` | A collector config for prometheus, grafana, datadog or telegraf. |
| `roger edge metrics status --ids` | The short id of every device. |
| `roger edge metrics token` | Whether a token is set. |
| `roger edge metrics token --new` | Replace the token. The old one stops working at once. |

`--to-lan` is not `--lan`. `--lan` is roger's LAN mode and means something else.

## Not yet

- Alerts as events to an Alertmanager-compatible receiver. Today alerts leave through
  `roger edge sink`.
- A JSON Lines export of history, for DuckDB and similar tools.
- OpenTelemetry push.
- TLS on this endpoint.
- A limit on open connections. A host on your LAN can hold sockets open in LAN mode.
