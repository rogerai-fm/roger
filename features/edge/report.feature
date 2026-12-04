# ROGER EDGE - THE REPORT: is this Edge healthy, what changed, and what needs a look.
#
# STATUS: APPROVED 2026-11-24 (founder: "4. ok"), with the corrections below. BUILT 2026-11-21 on
# the founder's "lets continue to iterate and enhance, make sure both webui and cli are on par",
# read as the go-ahead with D1-D5 as recommended.
#
# Not godog-bound: the scenarios are pinned by Go tests, as events.feature and trouble_feed.feature
# are - internal/edgereport/edgereport_test.go (sections 1 to 7 and 11), internal/edge/
# signoffof_test.go (the shared sums), cmd/rogerai/edgereport_test.go (section 8),
# internal/tui/edge_report_test.go (section 9), internal/webui/edge_report_test.go (section 10).
#
# CORRECTED during the build, 2026-11-21, for the founder's nod:
#   - The console is guarded by its token, not a session, and answers 403 where the draft said 401.
#     A report that cannot be read is 503 there, and a build with none wired is 501.
#   - A machine on no Edge is told "this machine is not on an Edge yet", the sentence every other
#     Edge command already uses, not a new one.
#   - While the panel is open it owns every key: esc, q or d close it, tab steps the window, r
#     re-reads it. The screen's footer offers "d report" where there is one to open.
#   - How many sections a short pane hides is said on the panel's hint line. A pane too short for a
#     titled section (60 by 16) keeps one line of freshness and one of the standing calls.
#   - What changed sums the six most common kinds and counts the rest; a top list of flapping
#     rules is cut at 5 like the others.
#   - A history with no state log at all is marked "STALE: no judging on record".
#   - FROM THE REVIEW, 2026-11-21:
#       * The report is read on the authority, so only the authority's screen offers d and only
#         its console shows the REPORT section. A member machine is not offered a key that could
#         only answer "not here".
#       * [3] EDGE does not re-read itself on a timer, and neither does the panel: it re-reads
#         when the screen does, and r re-reads it. The draft's "within one refresh" meant that.
#       * The console reads the report when the tab shows it, when a window is picked, and then
#         every 30 seconds: not on the one-second tick, because the read is the whole history.
#       * The newest sample of the state log stands only for the time since it, so watched time
#         and dead air can never exceed the window. This also corrects the sign-off by up to a
#         minute, since both count from one sum.
#       * A run of the same event keeps its count on its line ("x34", as `roger edge events`).
#         An event from another day shows its date.
#       * Names lose every control and format character (C1 controls, bidi overrides and
#         zero-width marks too), not only the ASCII ones.
#       * A never-judged report carries no figure as JSON either. A history of only damaged
#         lines is a stale record, not "never judged".
#   - Not done: the "one refresh" and "under 1 second" scenarios are pinned in-process (a refresh
#     call, and a timed Build), not against a running roger.
#
# THE DIRECTION (founder, 2026-11-21): "focus on the functional parts now, take a look at how
# industry sets up their operational dashboards and metrics." And: "use best practices, dry ... so
# we can maintain the code properly and its easy to understand and modularized."
#
# WHY. The board answers "what is every device doing now". An operator's next questions are the
# ones every operations dashboard is built around, and today each needs a different screen or
# cannot be answered at all:
#   - Is anybody answering the alerts, and are the rules any good?   (alert health)
#   - What changed since I last looked?                              (what changed)
#   - Which devices cause most of the trouble?                       (top offenders)
#   - If one device dies, which model goes off the air?              (model coverage)
#   - Can I trust these figures, or is nobody judging?               (freshness)
#
# WHAT. One report, read from what the Edge already records. NOTHING NEW IS RECORDED and no
# listener is added. Three faces draw the same report:
#   - `roger edge report [--window 1h|8h|24h] [--json]`
#   - the terminal: d on the [3] EDGE board and scene opens it, esc closes it
#   - the web console: a REPORT section on the Edge page, from GET /api/edge/report
#
# ONE DEFINITION. A new package internal/edgereport holds the figures and the wording: inputs in
# (the alert history, the state log, the standing calls, the events, the devices, now), a Report
# out. The CLI, the terminal and the console only lay it out, as internal/edgescene does for the
# scene. The existing sign-off figures (raised, cleared, loudest, dead air) and the events
# timeline are REUSED, not written again.
#
# WHAT IT READS (all existing):
#   internal/edge/alertlog.go   the alert history (10,000 lines kept), the standing calls with
#                               their acknowledgements and stand-bys, the state log (one sample
#                               a minute, 24 hours kept), SignOff
#   internal/edge/events.go     the merged events timeline
#   the fleet                   each device's instances and the models (bands) they have on air
#
# RESEARCH behind the sections (2026-11-21): alert-quality figures that paging tools lead with
# (time to acknowledge, time to resolve, noisy and flapping rules), the "what changed" overlay
# that deploy and incident dashboards put first, top-N offender lists, and the staleness mark
# good dashboards put on every panel. The Edge has no request latency to report, so the four
# golden signals are not copied: only what the Edge really measures is shown.
#
# HONEST LIMITS, said on the report itself:
#   - The longest window is 24 hours, because the state log keeps 24 hours.
#   - Dead air counts only minutes somebody was judging. A gap in judging is not dead air.
#   - "Answered" is known only for calls still standing: an acknowledgement leaves with its call.
#     So time to answer is given for standing calls, and time to clear for cleared ones.
#   - Session figures are not in the report yet: they are counted only while metrics are on.
#
# DECISIONS for the founder (each with a recommendation):
#   D1. The key is d ("the day's report"). It is the one plain letter the Edge screens do not
#       use. RECOMMEND d.
#   D2. Windows are 1h, 8h (a shift) and 24h, default 24h. RECOMMEND as written.
#   D3. A rule is FLAPPING when it raised 3 or more calls on one device inside the window.
#       RECOMMEND 3.
#   D4. A model is marked ONE DEVICE when exactly one live device carries it. RECOMMEND marking
#       it in the plain colour with a word, not in red: it is a risk, not an alarm.
#   D5. Top lists show 5 lines. RECOMMEND 5.
#
# GROUND TRUTH once approved: internal/edgereport (the figures and words), cmd/rogerai/
# edgereport.go (the command), internal/tui (the panel), internal/webui/edge.go (the route).
#
# Tags: @edge figures; @cli the command; @tui the panel; @web the console; @security.

Feature: One report says whether the Edge is healthy, what changed and what needs a look

  Background:
    Given an Edge with an authority on this machine
    And the time is 2026-11-21 12:00

  # 1. The window

  @edge
  Scenario Outline: the report covers the window asked for
    When the report is read with window "<window>"
    Then it covers the <minutes> minutes ending now

    Examples:
      | window | minutes |
      | 1h     | 60      |
      | 8h     | 480     |
      | 24h    | 1440    |

  @edge
  Scenario: the default window is 24 hours
    When the report is read with no window
    Then it covers the 1440 minutes ending now

  @cli @security
  Scenario Outline: a window that is not one of the three is refused
    When the owner runs "roger edge report --window <value>"
    Then it exits 2
    And it says the window is one of 1h, 8h or 24h
    And nothing is read

    Examples:
      | value    |
      | 48h      |
      | 0        |
      | -1h      |
      | 1h30m    |
      | forever  |
      | 1h;ls    |

  @edge
  Scenario: an event exactly at the start of the window is inside it, one a second older is not
    Given a call was raised exactly 24 hours ago
    And a call was raised 24 hours and 1 second ago
    When the report is read with window "24h"
    Then it counts 1 call raised

  @edge
  Scenario: nothing from the future is counted
    Given the history holds a call stamped 10 minutes from now
    When the report is read
    Then it counts 0 calls raised

  # 2. Freshness: can these figures be trusted

  @edge
  Scenario: a report read while a roger is judging says how fresh it is
    Given the state log's last sample is 20 seconds old
    When the report is read
    Then it says "judged 20s ago"
    And it is not marked stale

  @edge
  Scenario Outline: a report nobody has judged for a while is marked stale
    Given the state log's last sample is <age> old
    When the report is read
    Then it <mark>

    Examples:
      | age        | mark                    |
      | 119s       | is not marked stale     |
      | 120s       | is marked stale         |
      | 14 minutes | is marked stale         |
      | 3 days     | is marked stale         |

  @edge
  Scenario: a stale report says so first, and says what to do
    Given the state log's last sample is 14 minutes old
    When the report is read
    Then its first line says "STALE: last judged 14m ago"
    And it says to keep a roger running on the authority
    And the devices' states are given as of then, not as of now

  @edge
  Scenario: an Edge that was never judged says so and gives no figure
    Given the state log is empty
    And the alert history is empty
    When the report is read
    Then it says nothing has been judged yet
    And no count, rate or percentage is shown

  @edge
  Scenario: the report says how much of the window was watched
    Given the state log holds samples for 370 of the last 1440 minutes
    When the report is read with window "24h"
    Then it says "watched 6h 10m of 24h"

  @edge
  Scenario: a record that cannot be read is an error, never an empty report
    Given the alert history cannot be read
    When the owner runs "roger edge report"
    Then it exits 1
    And it says the Edge's record could not be read
    And no figure is printed

  @edge
  Scenario: a damaged line in the history is skipped and counted
    Given the alert history holds 3 good lines and 1 damaged line
    When the report is read
    Then the 3 good lines are counted
    And it says 1 line of the record could not be read

  # 3. Now: the standing calls

  @edge
  Scenario: the standing calls are counted by whether somebody answered
    Given 2 calls stand unanswered
    And 1 call stands answered by "ana"
    And 1 call stands on stand by
    When the report is read
    Then it says 4 calls stand: 2 unanswered, 1 answered, 1 on stand by

  @edge
  Scenario: the oldest unanswered call is named with its age
    Given a call on "pi-garage" has stood unanswered for 3 hours
    And a call on "pi-attic" has stood unanswered for 10 minutes
    When the report is read
    Then it names "pi-garage" as the oldest unanswered call, 3h

  @edge
  Scenario: a call standing past 24 hours is stale, and the report says the rule may be wrong
    Given a call on "pi-garage" has stood for 30 hours
    When the report is read
    Then it counts 1 stale call
    And it says a call that stands that long is a sign the rule is wrong

  @edge
  Scenario: no call standing is said plainly
    Given no call stands
    When the report is read
    Then it says "no calls standing"

  @edge
  Scenario: a test call is never counted anywhere on the report
    Given the owner sent a test call 5 minutes ago
    When the report is read
    Then it counts 0 calls raised
    And no device is listed for it

  # 4. Alert health over the window

  @edge
  Scenario: calls raised and cleared in the window are counted
    Given 5 calls were raised in the window
    And 3 of them cleared in the window
    When the report is read
    Then it says "raised 5, cleared 3"

  @edge
  Scenario: time to clear is the median and the longest of the calls that cleared
    Given calls cleared after 2 minutes, 10 minutes and 3 hours
    When the report is read
    Then time to clear is "median 10m, longest 3h"

  @edge
  Scenario: a clear whose raise is older than the history is not timed
    Given a call cleared in the window and its raise is not in the history
    When the report is read
    Then it counts 1 call cleared
    And time to clear is not shown

  @edge
  Scenario: time to answer is given for the calls standing answered
    Given a call was raised 60 minutes ago and answered 15 minutes later
    When the report is read
    Then time to answer is "15m"
    And it says this is for standing calls only

  @edge
  Scenario: with nothing cleared or answered the times are absent, never 0
    Given 2 calls were raised and none cleared or was answered
    When the report is read
    Then time to clear is not shown
    And time to answer is not shown

  @edge
  Scenario Outline: a rule that keeps raising on one device is flapping
    Given the rule "cpu_temp > 85" raised <n> calls on "pi-garage" in the window
    When the report is read
    Then the rule <flapping>

    Examples:
      | n | flapping                                   |
      | 2 | is not listed as flapping                  |
      | 3 | is listed as flapping on "pi-garage", 3x   |
      | 9 | is listed as flapping on "pi-garage", 9x   |

  @edge
  Scenario: a flapping rule comes with what to do
    Given the rule "cpu_temp > 85" raised 4 calls on "pi-garage" in the window
    When the report is read
    Then it says the line may be too tight for that device

  @edge
  Scenario: the same rule raising once on each of three devices is not flapping
    Given the rule "disk > 90" raised 1 call on each of 3 devices in the window
    When the report is read
    Then no rule is listed as flapping
    And the rule "disk > 90" is the noisiest rule, 3 calls

  @edge
  Scenario: the pile-up figure is the calls raised in the last hour, whatever the window
    Given 12 calls were raised in the last hour
    And 30 calls were raised in the 23 hours before
    When the report is read with window "24h"
    Then it says "12 in the last hour"

  # 5. What changed

  @edge
  Scenario: what changed is the events timeline inside the window, newest first
    Given "pi-garage" went dark 3 hours ago
    And "pi-attic" was enrolled 2 hours ago
    And "pi-garage" was heard again 1 hour ago
    When the report is read
    Then what changed lists, in order: "pi-garage" heard again, "pi-attic" enrolled, "pi-garage" went dark

  @edge
  Scenario: what changed is summed by kind above its lines
    Given 2 devices went dark and 1 was enrolled in the window
    When the report is read
    Then it says "2 went dark, 1 enrolled"

  @edge
  Scenario: what changed shows the newest 10 and says how many more
    Given 34 events happened in the window
    When the report is read
    Then what changed shows 10 lines
    And it says "24 more: roger edge events --since 24h"

  @edge
  Scenario: a quiet window says nothing changed
    Given no event happened in the window
    When the report is read
    Then it says "nothing changed"

  # 6. Top offenders

  @edge
  Scenario: the devices that raised the most calls are listed, most first
    Given "pi-garage" raised 6 calls, "pi-attic" 2 and "pi-shed" 1 in the window
    When the report is read
    Then the most calls are listed as "pi-garage" 6, "pi-attic" 2, "pi-shed" 1

  @edge
  Scenario: a tie is broken by name, so the list never shuffles between reads
    Given "pi-b" and "pi-a" each raised 2 calls in the window
    When the report is read twice
    Then both reads list "pi-a" before "pi-b"

  @edge
  Scenario: at most 5 devices are listed, and the rest are counted
    Given 8 devices raised calls in the window
    When the report is read
    Then 5 devices are listed
    And it says "and 3 more"

  @edge
  Scenario: dead air is the minutes a device was dark while somebody was judging
    Given "pi-garage" was dark for 90 of the 600 minutes that were judged
    When the report is read
    Then "pi-garage" has 1h 30m of dead air
    And it was on the air 85% of the watched time

  @edge
  Scenario: a gap in judging is not dead air
    Given nobody judged for 5 hours of the window
    And "pi-garage" was dark in the sample before the gap and the sample after it
    When the report is read
    Then those 5 hours are not counted as dead air

  @edge
  Scenario: a device with no dead air is not on the dead air list
    Given every device was on the air for the whole window
    When the report is read
    Then it says "no dead air"

  @edge
  Scenario: a device that was removed still owns the calls it raised
    Given "pi-old" raised 4 calls and was then removed from the Edge
    When the report is read
    Then "pi-old" is listed with 4 calls, marked removed

  # 7. Model coverage

  @edge
  Scenario: each model on the air is listed with the live devices that carry it
    Given "qwen3" is on the air on 3 live devices
    And "whisper" is on the air on 1 live device
    When the report is read
    Then coverage lists "whisper" 1 device, then "qwen3" 3 devices

  @edge
  Scenario: a model carried by one live device is marked
    Given "whisper" is on the air on 1 live device
    When the report is read
    Then "whisper" is marked "ONE DEVICE"

  @edge
  Scenario: a model whose every carrier is dark is off the air
    Given "whisper" is carried by 2 devices and both are dark
    When the report is read
    Then "whisper" is marked "OFF AIR"
    And it is listed first

  @edge
  Scenario: a dark carrier does not count toward coverage
    Given "qwen3" is carried by 3 devices and 1 is dark
    When the report is read
    Then coverage lists "qwen3" 2 devices

  @edge
  Scenario: an Edge with no model on the air says so
    Given no device has a model on the air
    When the report is read
    Then it says "no models on the air"

  @edge
  Scenario: a long list of models is cut, the ones at risk kept
    Given 40 models are on the air and 2 of them are on one device
    When the report is read
    Then the 2 models on one device are shown
    And at most 10 models are listed
    And it says "and 30 more"

  @edge @security
  Scenario: a model name a device chose cannot break the report
    Given a device reports a model named with a newline, an escape sequence and 500 characters
    When the report is read
    Then the name is shown on one line, without control characters, cut to 64 characters

  # 8. The command

  @cli
  Scenario: the report prints in sections, in a fixed order
    When the owner runs "roger edge report"
    Then it prints, in order: freshness, standing calls, alert health, what changed, most calls, dead air, model coverage
    And it exits 0

  @cli
  Scenario: --json is the same report as data
    When the owner runs "roger edge report --json"
    Then it prints one JSON object with "schema": 1
    And every figure the text report shows is in it
    And a figure the text report leaves out as unknown is absent or null, never 0
    And times are RFC 3339 and durations are whole seconds

  @cli
  Scenario: the report is a read
    Given the Edge's files are noted
    When the owner runs "roger edge report"
    Then no file under the authority's directory has changed

  @cli
  Scenario: a machine that is not the authority is told where to run it
    Given this machine is a member of the Edge and not its authority
    When the owner runs "roger edge report"
    Then it exits 1
    And it says the report is read on the authority

  @cli
  Scenario: with no Edge it says so
    Given this machine has no Edge
    When the owner runs "roger edge report"
    Then it exits 1
    And it says this machine is not on an Edge yet

  @cli
  Scenario: a pipe gets no colour and no control characters
    When the owner runs "roger edge report" into a pipe
    Then the output has no escape sequence

  # 9. The terminal panel

  @tui
  Scenario: d opens the report over the board, and esc closes it
    Given the [3] EDGE board is shown
    When the owner presses d
    Then the report is shown
    And the hint line says esc closes and tab changes the window
    And the screen's footer offered "d report" before it was opened
    When the owner presses esc
    Then the board is shown as it was, with the same device chosen

  @tui
  Scenario: d opens the report over the scene too
    Given the [3] EDGE scene is shown
    When the owner presses d
    Then the report is shown

  @tui
  Scenario: tab steps the window
    Given the report is shown for 24h
    When the owner presses tab
    Then the report is shown for 1h
    When the owner presses tab
    Then the report is shown for 8h
    When the owner presses tab
    Then the report is shown for 24h

  @tui
  Scenario: d while a filter is being typed is a letter, not the report
    Given the board's filter is being typed
    When the owner presses d
    Then the filter reads "d"
    And the report is not shown

  @tui
  Scenario: the panel re-reads when asked
    Given the report is shown
    When a call is raised
    And the owner presses r
    Then the report shows it

  @tui
  Scenario: a member machine is not offered the report
    Given this machine is a member of the Edge and not its authority
    When [3] EDGE is shown
    Then the footer does not offer "d report"
    And d opens nothing

  @web
  Scenario: the console reads the report slowly
    Given the console is open on the Edge page
    Then the report is read when the page shows it and when a window is picked
    And otherwise no more than once every 30 seconds

  @tui
  Scenario Outline: the panel fits the frame it is given
    Given the terminal is <cols> by <rows>
    When the owner presses d
    Then no line is wider than the frame
    And the freshness line and the standing calls are always shown
    And a section that does not fit is left out whole, and the panel says how many are hidden

    Examples:
      | cols | rows |
      | 60   | 16   |
      | 80   | 24   |
      | 120  | 40   |
      | 200  | 60   |

  @tui
  Scenario: red is used only for what is an alarm
    Given a model is on one device and a call stands unanswered
    When the report is shown
    Then the unanswered call is red
    And the model on one device is not red
    And nothing is told by colour alone

  @tui
  Scenario: an unenrolled machine has no report key
    Given this machine has no Edge
    When the owner presses d on [3] EDGE
    Then nothing opens

  # 10. The web console

  @web
  Scenario: the console draws the same report
    Given the console is open on the Edge page
    When the REPORT section loads
    Then every figure equals the one "roger edge report --json" gives for the same moment

  @web
  Scenario: the console's window buttons are the same three
    When the owner picks 8h in the REPORT section
    Then the console asks GET /api/edge/report?window=8h
    And the section shows the 8 hour report

  @web @security
  Scenario Outline: the report route is a read behind the console's own token
    When "<request>" is sent to the console
    Then it is answered <status>

    Examples:
      | request                                             | status |
      | GET /api/edge/report with the console's token       | 200    |
      | GET /api/edge/report with no token                  | 403    |
      | POST /api/edge/report with the console's token      | 405    |
      | GET /api/edge/report?window=48h with the token      | 400    |
      | GET /api/edge/report from another site's page       | 403    |

  @web @security
  Scenario: device and model names are drawn as text
    Given a device is named "<img src=x onerror=alert(1)>"
    When the REPORT section loads
    Then the name is shown as those characters
    And no element is created from it

  @web
  Scenario: a stale report is marked in the console as it is in the terminal
    Given the state log's last sample is 14 minutes old
    When the REPORT section loads
    Then it shows "STALE: last judged 14m ago" above every figure

  # 11. One definition

  @edge
  Scenario: the three faces cannot disagree
    Given any Edge record
    When the command, the terminal panel and the console read the report at the same moment
    Then every figure and every word for a state is the same on all three

  @edge
  Scenario: the report and the sign-off agree
    Given any Edge record
    When the report and the sign-off are read for the same window
    Then calls raised, calls cleared, the loudest device and each device's dead air are equal

  @edge
  Scenario: reading a full record stays quick
    Given the alert history holds 10,000 lines and the state log 1,440 samples of 300 devices
    When the report is read
    Then it is ready in under 1 second on this machine
