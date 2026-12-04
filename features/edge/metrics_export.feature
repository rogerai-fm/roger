# ROGER EDGE - METRICS FOR OUTSIDE DASHBOARDS: a /metrics endpoint any monitoring platform can read (PROPOSED).
#
# STATUS: APPROVED 2026-11-21 by the founder (D1 "yes lets build the prometheus endpoint", D2-D5 "ok").
# IMPLEMENTED: internal/edgemetrics (the format and the read-only face), cmd/rogerai/edgemetrics.go
# (the switch, the token, the host's listener). The owner's guide with the architecture and sequence
# diagrams the founder asked for is docs/edge-metrics.md.
#
# CORRECTED during the build, 2026-11-21; the corrections APPROVED 2026-11-24 ("4. ok"):
#   - The LAN flag is `--to-lan`, not `--lan`. `--lan` is already roger's global LAN-mode flag
#     (a band filter, ruled 2026-10-06) and is consumed before any subcommand sees it: the first
#     live run of `roger edge metrics on --lan` turned LAN mode on and left the endpoint on loopback.
#   - ADDED `roger edge metrics status --ids`: the table of short id to device. An opaque label
#     is no use to the owner without it. It prints on the owner's terminal only.
#   - The token is stored as its SHA-256 only, so it is "printed once" in the strict sense: it
#     cannot be shown again, only replaced (`token --new`).
#   - The state label uses edgescene's identifiers as they are: trouble, newdark, near, heard, air,
#     dark. A device on the Edge is never "near", so that sample is always 0 and roger_edge_devices
#     carries the other five.
#   - "a dark device keeps its state": the example board went dark an hour ago and nobody answered,
#     which is edgescene's "newdark", so the sentence now says so (review, 2026-11-21).
#   - ADDED from the security review, 2026-11-21: a request must be addressed by IP or as localhost
#     (a web page that points its own hostname at 127.0.0.1 could otherwise read the loopback
#     endpoint from the owner's browser with no token); label values a device chose are bounded;
#     an IPv6 host is slowed as one /64; a refusal is recorded at most once a minute; with --names
#     a device nobody named, or one sharing its name, keeps its short id; nothing is counted
#     while metrics are off.
#   - sessions_total counts a session once, by the outcome it had when the authority first saw it.
#     The model label is capped at 100 distinct models; past that a model is counted as "other".
#   - RULED 2026-11-21 (founder, "ok"): an address slowed for wrong tokens is still answered when
#     it presents the right token. The token is 192 random bits, so the slowing protects nothing
#     against a right token, and making it wait let anyone sharing the collector's address shut
#     the collector out.
#
# APPROVED 2026-11-26 (founder: "proxy fix", then "ok"). Narrows D3.
#   - THE HOLE. "A token required off loopback" read the connection's address only. A reverse proxy
#     on this machine connects from loopback, so it handed the numbers to anyone who could reach
#     the proxy, with no token.
#   - THE CHANGE. A request that carries a forwarding header is treated as off this machine, even
#     when it comes from loopback, so it needs the token. The headers are Forwarded, Via,
#     X-Real-IP, CF-Connecting-IP, True-Client-IP, and any header whose name starts X-Forwarded-.
#     A header that is present counts, even when its value is empty.
#   - WHAT IS UNCHANGED. A local scraper that sends none of these still needs no token. A header is
#     never believed as an address: it only takes away the loopback pass. Wrong tokens are slowed by
#     the connection's address, as before.
#   - WHAT IT CANNOT SEE. A tunnel (ssh -L, socat) or a proxy set to send no forwarding header still
#     looks like this machine. The guide keeps saying so.
#
# THE DIRECTION (founder, 2026-11-21): "focus on the functional parts now ... how industry sets up
# their operational dashboards and metrics ... eventually integrate with something like a datadog
# ... maybe a grafana with duckdb or something more opensource ... allow external integration."
#
# WHAT THE RESEARCH FOUND (2026-11-21, sources in the design notes):
#   - ONE format reaches almost every platform: the Prometheus text exposition format on an HTTP
#     endpoint. Prometheus, VictoriaMetrics, Grafana Alloy, the Datadog Agent (OpenMetrics check),
#     Telegraf, Netdata, New Relic and Zabbix all scrape it. It can be written by hand with the
#     standard library: three escapes and a Content-Type. No new dependency.
#   - OpenTelemetry push reaches Datadog without an Agent, but pulls in a heavy dependency tree,
#     and its names for AI workloads are still changing. Later, not first.
#   - Alerts and acknowledgements are EVENTS and travel badly as metrics: the second step is an
#     alert webhook in the shape Alertmanager receivers accept (the alert sinks already exist).
#   - Grafana with DuckDB is real but a niche: good for SQL over history files, not a live store.
#     The third step, a JSON Lines export of the state log and the events, serves it.
#
# THE METRICS (Prometheus naming: base units, ratios 0..1, _total on counters, one prefix):
#   roger_edge_device_info{device,kind,roger_version}                      1
#   roger_edge_device_state{device,state}                                  0 or 1, one per state
#   roger_edge_device_last_seen_timestamp_seconds{device}
#   roger_edge_device_cpu_temperature_celsius{device}
#   roger_edge_device_load1{device}
#   roger_edge_device_disk_used_ratio{device}
#   roger_edge_device_memory_used_ratio{device}
#   roger_edge_device_battery_ratio{device}
#   roger_edge_device_models_on_air{device}
#   roger_edge_devices{state}                                              the fleet's counts
#   roger_edge_alerts_standing{rule,answered}                              standing calls
#   roger_edge_alerts_raised_total{rule}
#   roger_edge_sessions_total{model,outcome}
#   roger_edge_scrape_timestamp_seconds
# The states are internal/edgescene's, by name, so the terminal, the console and an outside
# dashboard never disagree about what a device is doing.
#
# SECURITY (never out of scope; each is a scenario below):
#   - OFF by default. Turned on by the owner, on this machine, by name.
#   - Bound to loopback unless the owner asks for the LAN; off loopback it REQUIRES a token.
#   - Read-only: GET and HEAD, nothing else, and no other path on that listener.
#   - A device is labelled by a short opaque id unless the owner opts into names: a phone's name
#     is often a person's name.
#   - Never in a label or a value: a token, a key, an address, a prompt, a session id, a login.
#
# SCOPE: the endpoint, its switch, its token and its wording. OUT OF SCOPE for this spec: the
# alert webhook's Alertmanager shape, the JSON Lines export, OpenTelemetry push, and any change
# to the built-in dashboards (each its own spec).
#
# DECISIONS for the founder (each with a recommendation):
#   D1. Build the Prometheus text endpoint first, by hand, with no new dependency. RECOMMENDED.
#   D2. `roger edge metrics on|off|status|token` is the switch; the authority serves it.
#       RECOMMENDED.
#   D3. Off by default, loopback by default, a token required off loopback. RECOMMENDED.
#   D4. Devices are labelled by short id; `--names` opts into the owner's names. RECOMMENDED.
#   D5. A dark device keeps its state, info and last-seen series and loses its readings (a
#       reading from before it went dark is not a reading). RECOMMENDED.
#
# GROUND TRUTH once approved: internal/edge (FleetHealth, AlertLog.Standing, States),
# internal/edgescene (the states), cmd/rogerai/edgehost.go (the authority's listeners),
# internal/netbind (loopback and LAN binds), internal/keyfile (secrets on disk).

Feature: The Edge serves its metrics to outside dashboards, read-only, off until the owner turns it on

  Background:
    Given a set-up machine that is the authority of its Edge

  # 1. The switch

  @edge @security
  Scenario: the endpoint is off until the owner turns it on
    Given a fresh install
    When the authority starts
    Then nothing is listening for metrics
    And `roger edge metrics status` says "metrics are off"

  @edge @security
  Scenario: turning it on serves loopback only and says where
    When the owner runs `roger edge metrics on`
    Then the endpoint listens on 127.0.0.1 only
    And the command prints the URL and says it is reachable from this machine only
    And the choice survives a restart

  @edge @security
  Scenario: the LAN is an explicit choice and comes with a token
    When the owner runs `roger edge metrics on --to-lan`
    Then the endpoint listens on this machine's LAN address
    And a token is generated, stored with owner-only permissions, and printed once
    And the command says every request off this machine needs it

  @edge @security
  Scenario: only the authority serves the endpoint
    Given a member machine that is not the authority
    When its owner runs `roger edge metrics on`
    Then the command refuses and says the authority serves the Edge's metrics

  @edge
  Scenario: turning it off closes the listener and keeps the token for next time
    Given metrics are on for the LAN
    When the owner runs `roger edge metrics off`
    Then nothing is listening for metrics
    And turning it on again uses the same token

  @edge @security
  Scenario: the token can be replaced, and the old one stops working at once
    Given metrics are on for the LAN
    When the owner runs `roger edge metrics token --new`
    Then a request with the old token is refused with 401
    And a request with the new token is served

  # 2. Who may read

  @edge @security
  Scenario Outline: a request off this machine needs the token
    Given metrics are on for the LAN
    When a request arrives from another machine with <credential>
    Then it is answered with <status>
    And a refused request is given no metric and no hint of what is wrong with its token

    Examples:
      | credential                           | status |
      | no Authorization header              | 401    |
      | a wrong bearer token                 | 401    |
      | the token as a query parameter       | 401    |
      | the right bearer token               | 200    |
      | the right token as basic-auth password | 200  |

  @edge @security
  Scenario: the token is compared in constant time and never logged
    Given metrics are on for the LAN
    When requests arrive with right and wrong tokens
    Then no log line, error or response carries a token, right or wrong

  @edge @security
  Scenario: a loopback-only endpoint is not reachable from the LAN
    Given metrics are on without --to-lan
    When another machine on the LAN connects to the port
    Then the connection is refused

  @edge @security
  Scenario Outline: the endpoint is read-only and has one path
    Given metrics are on
    When a request is <request>
    Then it is answered with <status>

    Examples:
      | request            | status |
      | GET /metrics       | 200    |
      | HEAD /metrics      | 200    |
      | POST /metrics      | 405    |
      | DELETE /metrics    | 405    |
      | GET /              | 404    |
      | GET /metrics/../x  | 404    |
      | GET /debug/pprof   | 404    |

  @edge @security
  Scenario Outline: a web page cannot read the endpoint by pointing its own name at this machine
    Given metrics are on
    When a request from this machine is addressed to "<host>"
    Then it is answered with <status>

    Examples:
      | host                         | status |
      | 127.0.0.1:9817               | 200    |
      | localhost:9817               | 200    |
      | [::1]:9817                   | 200    |
      | evil.example:9817            | 403    |
      | 127.0.0.1.evil.example:9817  | 403    |

  @edge @security
  Scenario: repeated wrong tokens are slowed, and the owner is told
    Given metrics are on for the LAN
    When one address sends 20 wrong tokens in a minute
    Then its next requests with a wrong token are answered 429 for a minute
    And a request from that address with the right token is still answered 200
    And the Edge's events record that address was refused, once

  # APPROVED 2026-11-26: a proxy on this machine does not pass as this machine.

  @edge @security
  Scenario Outline: a request a proxy forwarded needs the token, even from this machine
    Given metrics are on
    And a token is set
    When a request from this machine carries the header "<header>"
    Then without a token it is answered 401, with no metric and no hint
    And with the right bearer token it is answered 200

    Examples:
      | header                             |
      | X-Forwarded-For: 203.0.113.7       |
      | X-Forwarded-Host: metrics.example  |
      | X-Forwarded-Proto: https           |
      | X-FORWARDED-FOR: 203.0.113.7       |
      | X-Forwarded-For:                   |
      | Forwarded: for=203.0.113.7         |
      | Via: 1.1 proxy                     |
      | X-Real-IP: 203.0.113.7             |
      | CF-Connecting-IP: 203.0.113.7      |
      | True-Client-IP: 203.0.113.7        |

  @edge @security
  Scenario: a local scraper with no forwarding header still needs no token
    Given metrics are on
    When a request from this machine carries no forwarding header and no token
    Then it is answered 200

  @edge @security
  Scenario: a forwarding header is never believed as an address
    Given metrics are on for the LAN
    When a request from another machine carries "X-Forwarded-For: 127.0.0.1" and no token
    Then it is answered 401
    When a request from this machine carries "X-Forwarded-For: 127.0.0.1" and no token
    Then it is answered 401

  @edge @security
  Scenario: wrong tokens through a proxy are slowed by the connection, not the header
    Given metrics are on
    And a token is set
    When 20 wrong tokens arrive from this machine through a proxy, each with a different "X-Forwarded-For"
    Then the next wrong token from this machine is answered 429
    And a request from this machine with the right token is still answered 200
    And a local scraper with no forwarding header is still answered 200

  @edge @security
  Scenario: with no token set, a forwarded request is refused and the owner can see why
    Given metrics are on without --to-lan and no token is set
    When a request from this machine carries "X-Forwarded-For: 203.0.113.7"
    Then it is answered 401
    And the Edge's events record that a forwarded request was refused because no token is set, once

  @edge
  Scenario: the guide says what the check covers and what it cannot see
    Then docs/edge-metrics.md says a request with a forwarding header needs the token
    And it says a tunnel, or a proxy that sends no forwarding header, still looks like this machine

  # 3. What is served

  @edge
  Scenario: the response is the Prometheus text format a scraper accepts
    Given metrics are on
    When a scraper reads /metrics
    Then the Content-Type is "text/plain; version=0.0.4; charset=utf-8"
    And every metric has a HELP and a TYPE line before its samples
    And every metric name starts "roger_edge_" and every line parses

  @edge
  Scenario: every device has an info series, a state set and a last-seen time
    Given an Edge of a machine on air, a board in trouble and a phone that is dark
    When a scraper reads /metrics
    Then each device has roger_edge_device_info with value 1 and its kind
    And each device has one roger_edge_device_state sample per state, exactly one of them 1
    And each device has roger_edge_device_last_seen_timestamp_seconds in Unix seconds

  @edge
  Scenario: the state names are the ones the terminal and the console draw
    When a scraper reads /metrics
    Then the state label takes exactly the names of internal/edgescene, and no other

  @edge
  Scenario: readings are in base units and absent when the device never reported them
    Given a machine reporting 61.5°C, load 0.42 and a disk 40% full, and a board reporting no temperature
    When a scraper reads /metrics
    Then the machine has cpu_temperature_celsius 61.5, load1 0.42 and disk_used_ratio 0.4
    And the board has no cpu_temperature_celsius series at all
    And no reading is ever exported as 0 because it is missing

  @edge
  Scenario: a dark device keeps its state and loses its readings
    Given a board that went dark an hour ago with a last temperature of 70°C
    When a scraper reads /metrics
    Then its state "newdark" is 1 and its last-seen time is an hour ago
    And it has no temperature, load, disk, memory or battery series

  @edge
  Scenario: the fleet's counts match the board's header
    Given an Edge of 268 devices: 234 on air, 11 heard, 5 in trouble, 3 newly dark, 15 dark
    When a scraper reads /metrics
    Then roger_edge_devices carries those five counts by state
    And nearby devices and the rogers on this machine are not counted

  @edge
  Scenario: standing alerts are counted by rule and by whether they were answered
    Given two unanswered cpu_temp calls and one ROGERed offline call
    When a scraper reads /metrics
    Then roger_edge_alerts_standing{rule="cpu_temp",answered="false"} is 2
    And roger_edge_alerts_standing{rule="offline",answered="true"} is 1

  @edge
  Scenario: counters only go up, across restarts too
    Given roger_edge_alerts_raised_total and roger_edge_sessions_total have been read
    When more alerts are raised, sessions are carried, and the authority restarts
    Then neither counter is ever lower than it was

  # 4. What is never served

  @edge @security
  Scenario: a device is labelled by a short opaque id unless the owner opts into names
    Given a phone the owner named "Nina's iPhone"
    When a scraper reads /metrics
    Then its device label is a short id and the name appears nowhere in the response
    When the owner turns metrics on with --names
    Then its device label is the owner's name for it
    And a device nobody named, and two devices sharing a name, keep their short ids

  @edge @security
  Scenario: nothing secret or personal is in any label or value
    Given an Edge with tokens, keys, addresses, logins, sessions and prompts in its records
    When a scraper reads /metrics
    Then the response holds no token, key, fingerprint, IP address, login, session id or prompt text

  @edge @security
  Scenario: a label value cannot break the format
    Given a device the owner named with a quote, a backslash and a newline, and metrics on with --names
    When a scraper reads /metrics
    Then the name is escaped and every line still parses

  @edge @security
  Scenario: the label set is bounded
    Given an Edge of 3000 devices serving 40 models
    When a scraper reads /metrics
    Then no metric carries both a device and a model label
    And no label is a session, a user, a request or a time

  # 5. Staying honest and cheap

  @edge
  Scenario: an Edge that cannot be read is an error, not an empty fleet
    Given the Edge's record cannot be read
    When a scraper reads /metrics
    Then it is answered 503 and no device series
    And roger_edge_devices is not served as zeros

  @edge
  Scenario: a scrape reads the Edge once and is bounded
    Given an Edge of 3000 devices
    When ten scrapers read /metrics in the same second
    Then the Edge's record is read at most once for them
    And each response arrives within a second

  @edge
  Scenario: the status command says who is reading
    Given metrics are on for the LAN and a scraper has read it
    When the owner runs `roger edge metrics status`
    Then it says the address it listens on, that a token is required, and when it was last read and from where
    And it never prints the token

  # 6. The platforms it is for (each is a line of config on their side, shown by `metrics status`)

  @edge
  Scenario Outline: the status command prints the snippet a platform needs
    Given metrics are on for the LAN
    When the owner runs `roger edge metrics status --for <platform>`
    Then it prints a scrape config for <platform> with this endpoint and a placeholder for the token

    Examples:
      | platform   |
      | prometheus |
      | grafana    |
      | datadog    |
      | telegraf   |
