# ROGER EDGE - THE BOARD: ONE SCREEN FOR A HANDFUL OF DEVICES OR HUNDREDS (APPROVED 2026-11-20).
#
# STATUS: APPROVED by the founder 2026-11-20 ("approve both specs"), D1-D5 as recommended. Every dated correction below for the founder's nod: APPROVED 2026-11-24 ("4. ok").
# Mockups (drawn from example data in the real internal/look palette, interactive):
# https://claude.ai/artifact/Vwk21p3M3tWx8MpYXLzff1
#
# THE DIRECTION (founder, 2026-11-20): "create something more visually pleasing, think of it as an
# ascii game ... support a bunch of different devices that are connected through roger and need
# management and could be filtered and sorted ... visually meaningful and easy to understand with
# colors ... design small, medium and large designs and allow users to choose ... pressing m
# should always go to some ultra minimalistic representation of the view we are on ... a dashboard
# type metric showing numbers rather than the actual nodes."
#
# WHAT IT REPLACES: the rail list of a LARGE Edge (more than 24 devices, this machine counted:
# enrolled_edge_look.feature ruling R3, 2026-10-14). A small Edge is unchanged: its tree, and the
# list it falls back to in a short or narrow pane, with their facts and notes.
#
# NARROWED 2026-11-20 during the build, for the founder's nod: the draft's D1 put the board
# wherever the list is drawn. On a small Edge in a short or narrow pane that list also carries
# the authority facts, the adoption code of a device being adopted, and the notes, which four
# approved specs pin (empty_edge, enrollment_root_trust, topology_view, enrolled_edge_look).
# The board draws devices, not those, so a small Edge keeps its list. On a large Edge the board
# carries the adoption rows and the sessions row itself. This spec supersedes
# features/edge/map_scale.feature (proposed 2026-09-21, never built): its GRID and LIST become the
# board's sizes, and its fold and dark-node rules are carried over below.
#
# THE BOARD IN FOUR RULES:
#   1. One device can always be ONE CELL. The shape is the state and the colour repeats it.
#   2. Attention expands, healthy compresses. Trouble, newly dark and nearby devices get names;
#      healthy ones stay cells until selected or filtered.
#   3. The SIZE picks the vocabulary (S cells, M chips, L cards and an inspector); the owner can
#      overrule the size, and the choice is remembered.
#   4. The frame never exceeds the terminal. Groups fold to a count, lowest priority first, and a
#      fold always says how many it hides.
#
# THE STATES, in status order (the default sort and the default grouping):
#   | state      | cell | no-Unicode | colour | when                                                    |
#   | trouble    | ▲    | !          | Live   | a rule is firing on a device that is heard               |
#   | newly dark | ○    | x          | Live   | the offline rule is firing and nobody has ROGERed it     |
#   | nearby     | ◌    | ?          | Glow   | discovered on this network, not on the Edge yet          |
#   | heard      | ◐    | o          | Glow   | heard, not on air                                        |
#   | on air     | ●    | #          | Signal | on air                                                   |
#   | dark       | ○    | .          | Ash    | dark and ROGERed, on stand by, or stale                  |
# Red stays the one alarm colour (the Edge look's rule). No state is told by colour alone.
#
# RESEARCH behind the rules (2026-11-20): the Datadog host map (one cell per host, grouped), htop
# (aggregate when tiles stop fitting), k9s pulses and "/" filters, btop and nvitop (auto size plus
# a manual key, symbol tiers for weak fonts), the Cogmind developer on r/roguelikedev (few hues,
# labels over memory, avoid modal windows), no-color.org. Links are on the mockup page.
#
# SCOPE: the drawing and keys of the enrolled [3] EDGE main body when it is the board, and what m
# draws on [3] EDGE. OUT OF SCOPE, unchanged: the tree map of a small Edge, the empty state, the
# setup wizard, the device pages (frame_fits.feature fits them), the rack (`roger edge fleet`),
# the console, every existing action key and what it does, every Edge fact and rule.
#
# DECISIONS for the founder (each with a recommendation):
#   D1. The board replaces the list of a large Edge (narrowed, see above). On a small Edge v
#       still switches the tree and the list. RECOMMENDED.
#   D2. Sizes: S under 80 columns or under 24 rows; L from 120 columns and 36 rows; M otherwise.
#       RECOMMENDED.
#   D3. m on [3] EDGE draws numbers only (the mini view) on every Edge, small or large. This
#       rewrites the approved windowshade scenarios of enrolled_edge_look.feature section 4 and
#       the goldens enrolled_edge_80x24_shade and enrolled_edge_26_100x30_shade. RECOMMENDED.
#   D4. New keys: / filter, < and > sort, w group, z size. RECOMMENDED.
#
# CORRECTED 2026-11-20 during the build, for the founder's nod: the draft said the readout offers
# "k ROGER it · s stand by 1h" and that s is stand by. On [3] EDGE k is up and s is add a device;
# ROGER and stand by live in the fleet window (o). The readout now points there, and s keeps its
# meaning. A node kind is machine, board or phone and nothing else, so the draft's "sensors" are
# boards here (216 boards on air, not 207 and 9). A tree of 24 devices needs about 80 rows, so that
# example is drawn at 140x90, not 140x60.
#   D5. The size choice is saved in the config (edge_board_size: auto, s, m, l). RECOMMENDED.
#
# GROUND TRUTH once approved: internal/tui/edge_enrolled_look.go (edgeEnrolledLines, edgeLookList,
# edgeLookWindow, edgeListNote), internal/tui/edge_map_view.go (edgeNetItems, edgeMoveNetSel,
# edgeHoldNet), internal/tui/edge.go (the key switch, edgeMaxGraphNodes), internal/tui/view.go and
# view_compact.go (the windowshade), internal/look (palette, eye), internal/glyphs (the no-Unicode
# set), internal/edge (Presence, FleetHealth, AlertLog: firing, ROGER, stand by, stale).

Feature: The Edge board shows every device at three sizes, filtered, sorted and grouped, and m shows numbers only

  Background:
    Given a set-up machine "shed" that is the authority of its Edge
    And the TUI is on [3] EDGE with a measured terminal size

  # 1. When the board is drawn

  @tui
  Scenario Outline: a large Edge is the board, a small one is as it was
    Given an Edge of <devices> devices
    When [3] EDGE renders at <size>
    Then the body is <body>

    Examples:
      | devices | size   | body      |
      | 3       | 100x30 | the tree  |
      | 24      | 140x90 | the tree  |
      | 12      | 80x24  | the list  |
      | 25      | 100x30 | the board |
      | 25      | 60x20  | the board |
      | 268     | 100x30 | the board |

  @tui
  Scenario: on a small Edge v still switches the tree and the list and keeps the selection
    Given an Edge of 6 devices drawn as the tree with "garage" selected
    When the owner presses v
    Then the body is the list and "garage" is selected
    When the owner presses v
    Then the body is the tree and "garage" is selected

  @tui
  Scenario: a large Edge still shows a device being adopted and its code
    Given an Edge of 30 devices with a device being adopted
    When [3] EDGE renders at 100x40
    Then the body is the board
    And the adopting device's name and its code are on screen

  @tui
  Scenario: an Edge too large for the tree says why v did nothing
    Given an Edge of 268 devices
    When the owner presses v
    Then the body is still the board
    And the status line says "268 devices do not fit the tree"

  # 2026-11-20 review: the nearby devices are drawn too, so they are said, not folded into the count.
  @tui
  Scenario: the reason counts the devices and the nearby ones apart
    Given an Edge of 30 devices and 4 nearby
    When the owner presses v
    Then the status line says "30 devices and 4 nearby do not fit the tree"

  # 2026-11-20 review: a roger is not a device. Counting two rogers made 30 devices read 32.
  @tui
  Scenario: the rogers on this machine are drawn in a group of their own and are not devices
    Given an Edge of 30 devices and two rogers running on this machine
    When the board renders at 100x40
    Then the header counts "YOUR EDGE 30 devices" and "●30"
    And a group "ROGERS HERE 2" names both rogers
    And a roger can be selected, and its buttons are the roger's

  # 2. The header: the counts and the bar

  @tui
  Scenario: the header counts every state, each with its shape
    Given an Edge of 268 devices: 234 on air, 11 heard, 5 in trouble, 3 newly dark, 15 dark
    And 4 devices nearby
    When the board renders
    Then the header reads "YOUR EDGE 268 devices" then "●234 ◐11 ▲5 ○3 ○15 ◌4"
    And each count is in its state's colour
    And nearby devices are not part of the 268

  @tui
  Scenario: a state with no devices is left out of the header
    Given an Edge with no device in trouble
    When the board renders
    Then the header has no "▲" count

  @tui
  Scenario: the bar is the fleet in proportion, and no state with a device is invisible
    Given an Edge of 268 devices of which 1 is in trouble
    When the board renders
    Then the bar under the header is as wide as the body
    And each state's segment is proportional to its count
    And the trouble segment is at least one cell wide

  # 3. The cell wall

  @tui
  Scenario: at size S every device is one cell
    Given an Edge of 268 devices and 4 nearby
    When the board renders at 60x20
    Then the wall has 272 cells in rows of at most 58
    And each cell is its state's shape in its state's colour
    And the cells are in the current sort order, left to right, top to bottom

  @tui
  Scenario: the selected cell is drawn in reverse and the readout names it
    Given the board at 60x20 with "pi-044" selected
    When the board renders
    Then exactly one cell is drawn in reverse
    And the readout under the wall starts "▲ pi-044" and says its kind, its state and when it was last heard

  @tui
  Scenario Outline: the readout says what matters for the selected device's state
    Given the selected device is <device>
    When the board renders
    Then the readout's second row is <row>

    Examples:
      | device                               | row                                                        |
      | in trouble for "cpu 91°C over 85"    | the firing rule and how long, then "o opens the fleet window to ROGER it" |
      | newly dark for 9 minutes             | "offline over 5m · 9m", then "o opens the fleet window to ROGER it" |
      | nearby                               | "i invite · a approve"                                     |
      | on air and serving "gemma-3n"        | "serves gemma-3n" and its load and temperature             |
      | on air and serving nothing           | "serves no model yet" and its load and temperature         |
      | dark                                 | "serves" what it last served, with no load or temperature  |

  # 2026-11-20 review: newly dark is the offline rule unanswered, not any old call on a dark device.
  @tui
  Scenario: only the offline rule makes a dark device newly dark
    Given a dark device whose only unanswered call is a temperature rule
    When the board renders
    Then the header counts "○15" dark and still "○3" newly dark

  @tui
  Scenario: a reading the device never reported is absent, never zero
    Given an on air device that has reported no temperature
    When it is selected on the board
    Then the readout shows no temperature at all

  # 4. Size M: chips for what needs you

  @tui
  Scenario: at size M the groups are drawn in status order, each with its count
    Given an Edge of 268 devices and 4 nearby
    When the board renders at 100x30
    Then the groups appear in the order TROUBLE, NEWLY DARK, NEARBY, HEARD, ON AIR, DARK
    And each group's heading is its shape, its word and its count
    And a state with no devices has no heading

  @tui
  Scenario: trouble, newly dark, nearby and heard devices are named chips
    Given the board at 100x30
    When it renders
    Then each device in TROUBLE is a chip with its shape, its name and the reading that crossed
    And each device in NEWLY DARK is a chip with its name and how long it has been dark
    And each device in NEARBY and HEARD is a chip with its shape and its name
    And a name longer than its chip is cut with an ellipsis, never wrapped

  @tui
  Scenario: on air machines are chips and the rest are cells by kind
    Given the board at 100x30 with 7 machines, 216 boards and 11 phones on air
    When it renders
    Then this machine and the machines are named chips, this machine first
    And "boards 216" and "phones 11" are each a labelled cell wall
    And a kind with no on air device has no row

  @tui
  Scenario: dark devices are one cell wall that says how old the oldest is
    Given 15 dark devices, the oldest dark for 23 days
    When the board renders at 100x30
    Then the DARK heading reads "○ DARK 15  oldest 23d"
    And the 15 devices are cells in Ash

  @tui
  Scenario: a dark device is kept at every size
    Given a dark device "pi-090"
    When the board renders at S, M and L
    Then "pi-090" has a cell at every size and can be selected

  # 5. Size L: cards and the inspector

  @tui
  Scenario: at size L what needs the owner is drawn as cards
    Given the board at 140x44 with 5 devices in trouble and 3 newly dark
    When it renders
    Then one group "▲ NEEDS YOU 8" holds 8 cards
    And a trouble card has the name, the kind glyph with the reading and its duration, and a meter with a tick at the rule's threshold
    And the meter is red from the tick onward
    And a newly dark card says how long it has been dark and "no reading since then"

  @tui
  Scenario: at size L on air machines are cards with what they serve
    Given the board at 140x44
    When it renders
    Then each on air machine is a card with its name, the model it serves, and a load meter
    And a machine serving nothing says "machine" where the model would be

  @tui
  Scenario: the inspector follows the selection
    Given the board at 140x44 with "pi-044" selected
    When it renders
    Then a pane on the right is separated by a rule
    And it shows the device's eye, name, kind, STATUS, ALERT, CPU, LOAD, DISK, SERVES, PATH, TAGS and LATELY
    And it ends with the keys that act on this device
    When the owner moves the selection to "garage"
    Then the inspector shows "garage"

  @tui
  Scenario: the inspector shows only what the device has
    Given a nearby device is selected at 140x44
    Then the inspector has no CPU, LOAD, DISK, SERVES or PATH row
    And its keys are "i invite" and "a approve"

  @tui
  Scenario: the summary row is the fleet's numbers
    Given the board at 140x44
    When it renders
    Then a row under the bar reads the on air share, the count of models on air, the fleet's mean load with a sparkline, and the hottest device
    And the hottest device is in red only if its rule is firing

  # 6. Choosing the size

  @tui
  Scenario Outline: the size follows the terminal
    When the board renders at <terminal>
    Then the size is <size>

    Examples:
      | terminal | size |
      | 60x20    | S    |
      | 79x40    | S    |
      | 100x23   | S    |
      | 80x24    | M    |
      | 119x60   | M    |
      | 140x35   | M    |
      | 120x36   | L    |
      | 200x60   | L    |

  @tui
  Scenario: z cycles auto, S, M, L and says which
    Given the board on auto at 140x44
    When the owner presses z
    Then the size is S and the header's right end reads "size S"
    When the owner presses z twice more
    Then the size is L
    When the owner presses z
    Then the size is auto and the header's right end reads "size L · auto"

  @tui
  Scenario: a chosen size that does not fit draws the largest that does, and says so
    Given the owner chose size L
    When the board renders at 100x30
    Then the board is drawn at size M
    And the header's right end reads "size L needs 120x36 · drawing M"

  @tui
  Scenario: a chosen smaller size is honoured on a large terminal
    Given the owner chose size S
    When the board renders at 200x60
    Then the board is drawn at size S

  @tui
  Scenario: the chosen size is remembered
    Given the owner chose size M
    When roger is closed and opened again on [3] EDGE
    Then the size is M
    And the config holds edge_board_size "m"

  @tui
  Scenario: a config value that is not a size is read as auto
    Given the config holds edge_board_size "huge"
    When the board renders
    Then the size is auto

  @tui
  Scenario: a resize re-fits the board and keeps the selection
    Given the board on auto at 140x44 with "pi-107" selected
    When the terminal becomes 60x20
    Then the board is drawn at size S with "pi-107" selected

  # 7. Moving

  @tui
  Scenario: the arrows move in two dimensions
    Given the board at 60x20 with the first cell selected
    When the owner presses →
    Then the second cell is selected
    When the owner presses ↓
    Then the cell under it is selected
    And ← on the first cell and ↑ on the top row change nothing

  @tui
  Scenario: ↓ from a short row lands on the nearest cell of the row below
    Given a group whose last row is shorter than the one above
    When the owner presses ↓ from a cell with nothing under it
    Then the last cell of the row below is selected

  @tui
  Scenario: the arrows cross from one group to the next
    Given the last TROUBLE chip is selected at 100x30
    When the owner presses →
    Then the first device of the next group is selected

  @tui
  Scenario: ↓ on the bottom row drops into the action buttons, as it does today
    Given the bottom row of the board is selected and the device has actions
    When the owner presses ↓
    Then the first action button has the focus

  @tui
  Scenario: enter opens the selected device's page and esc comes back to the same cell
    Given "pi-044" is selected on the board
    When the owner presses enter and then esc
    Then the board is drawn with "pi-044" selected

  # 8. Filter

  @tui
  Scenario: / filters as the owner types
    Given an Edge of 268 devices
    When the owner presses / and types "pi-0"
    Then only devices whose name contains "pi-0" are drawn
    And the header reads "/pi-0" and "99 of 268"
    And the counts and the bar still describe the whole Edge

  @tui
  Scenario Outline: a filter word matches name, kind, state, tag or model
    When the owner filters by <text>
    Then the board draws <what>

    Examples:
      | text           | what                                              |
      | dark           | the dark and the newly dark devices               |
      | trouble        | the devices with a firing rule                    |
      | nearby         | the devices not on the Edge yet                   |
      | phone          | the phones                                        |
      | tag:greenhouse | the devices the owner tagged "greenhouse"         |
      | gemma          | the devices serving a model whose name has "gemma" |
      | PI-04          | the same as "pi-04": the match ignores case       |

  @tui
  Scenario: two words must both match
    When the owner filters by "board dark"
    Then only dark boards are drawn

  @tui
  Scenario: a filter that matches nothing says so and loses nothing
    When the owner filters by "zzz"
    Then the body reads "nothing matches /zzz · 268 devices are still on your Edge · esc clears"
    And no device is drawn

  @tui
  Scenario: enter keeps the filter, esc clears it
    Given the owner is typing the filter "dark"
    When the owner presses enter
    Then the filter stays and the arrows move among the matches
    When the owner presses esc
    Then the filter is cleared and every device is drawn
    And a second esc leaves [3] EDGE as it does today

  @tui
  Scenario: while the filter is being typed, letters are text and not keys
    Given the owner is typing a filter
    When the owner types "f"
    Then the filter reads "f"
    And no forget is started

  # 2026-11-20 review: a filter left typing took every key but ctrl+c.
  @tui
  Scenario: leaving [3] EDGE ends the filter
    Given the owner is typing the filter "dark"
    When the owner leaves [3] EDGE and comes back
    Then no filter is shown and every device is drawn

  @tui
  Scenario: the filter does not outlive the board
    Given the owner is typing a filter on an Edge of 30 devices
    When the Edge shrinks to 10 devices
    Then the next key is the screen's own, not text

  @tui
  Scenario: a selection the filter hides moves to the first match
    Given "garage" is selected
    When the owner filters by "pi-04"
    Then the first match is selected

  # 9. Sort and group

  @tui
  Scenario: > and < cycle the sort and the header names it
    Given the board sorted by status
    When the owner presses >
    Then the sort is name and the header reads "sort name"
    When the owner presses > twice more
    Then the sort is last seen
    When the owner presses >
    Then the sort is status
    And < steps the same cycle backwards

  @tui
  Scenario Outline: each sort has one order and a stable tie-break
    Given the board sorted by <sort>
    Then devices are ordered by <order>, then by name

    Examples:
      | sort      | order                                                       |
      | status    | trouble, newly dark, nearby, heard, on air, dark, then kind |
      | name      | name                                                        |
      | kind      | this machine, machines, boards, phones                      |
      | last seen | the longest unheard first                                   |

  @tui
  Scenario: w cycles the grouping
    Given the board grouped by status
    When the owner presses w
    Then the groups are the kinds, each with its count, and each device keeps its state's shape and colour
    When the owner presses w
    Then the groups are the owner's tags, with "untagged" last
    When the owner presses w
    Then there are no groups: one wall in sort order
    When the owner presses w
    Then the groups are the states again

  @tui
  Scenario: a device with two tags is drawn once, under its first tag
    Given a device tagged "barn" and "gate" and the board grouped by tag
    Then it is drawn once, under "barn"

  @tui
  Scenario: sort, group and filter keep the selection
    Given "pi-107" is selected
    When the owner changes the sort, then the grouping
    Then "pi-107" is still selected

  @tui
  Scenario: sort and grouping are not saved
    Given the owner sorted by name and grouped by kind
    When roger is closed and opened again on [3] EDGE
    Then the board is sorted and grouped by status

  # 10. Fitting the rows

  @tui
  Scenario: when the rows run out, groups fold from the lowest priority and say what they hide
    Given 165 dark devices and the board at 100x24 needs more rows than the body has
    When the board is given fewer and fewer rows
    Then DARK is folded first to one row "○ DARK 165 · folded"
    And then the on air kind walls fold to one row "● ON AIR 234 · boards 216 · phones 11 · folded"
    And then HEARD, then NEARBY, then NEWLY DARK, then TROUBLE
    And drawn at 100x24 the frame is at most 24 rows

  # CORRECTED 2026-11-20 during the build, for the founder's nod: the draft folded 15 dark devices,
  # which take one row and so save nothing folded. A fold has to earn its row.
  @tui
  Scenario: a group is not folded when folding it saves no row
    Given the board at 100x24 needs more rows than the body has
    When it renders
    Then DARK, one row of 15 cells, is drawn and not folded
    And a group folded for another's sake is drawn again when the rows allow

  @tui
  Scenario: the group holding the selection is never folded
    Given the selection is on a dark device and the rows have run out
    When the board renders
    Then DARK is drawn with the selection in it
    And the other groups fold in its place

  @tui
  Scenario: the group holding the selection is windowed when it alone does not fit
    Given 1500 dark devices, the selection on one of them, at 100x24
    When the board renders
    Then DARK is a window that holds the selection, with a row "showing A-B of 1515"
    And the other groups fold in its place
    And the frame is at most the terminal's rows

  @tui
  Scenario: the arrows reach into a folded group, which opens
    Given 165 dark devices, DARK folded, and the last on air device selected
    When the owner presses →
    Then the first dark device is selected and DARK is drawn

  @tui
  Scenario: a wall too long for the rows is windowed around the selection
    Given 3000 on air boards at 60x20
    When the board renders
    Then the wall draws as many rows as fit, holding the selection
    And a row reads "showing cells 1-N of 3000 · ↑↓ moves through them"

  @tui
  Scenario Outline: no line is wider than the terminal and the frame is never taller
    Given an Edge of <devices> devices
    When the board renders at <size>
    Then no line is wider than the terminal's columns
    And the frame is at most the terminal's rows
    And the selected device is on screen

    Examples:
      | devices | size   |
      | 25      | 40x12  |
      | 268     | 60x20  |
      | 268     | 80x24  |
      | 268     | 100x30 |
      | 268     | 140x44 |
      | 3000    | 60x20  |
      | 3000    | 200x60 |

  @tui
  Scenario: a terminal too small for the board draws the mini view
    Given a terminal of 30x8
    When [3] EDGE renders
    Then the body is the mini view's first row

  # 11. The mini view (m)

  @tui
  Scenario: m draws numbers only
    Given an Edge of 268 devices and 4 nearby at 100x30
    When the owner presses m
    Then the body is exactly three rows
    And the first row is the windowshade's title with "268" and "●234 ◐11 ▲5 ○3 ○15 ◌4" and ends "m:expand"
    And the second row is the bar, then the on air share, the count of models on air and the mean load
    And the third row names the loudest device in trouble with its rule and duration, how many more need the owner, and how many are nearby
    And no device row, chip, cell wall or card is drawn

  @tui
  Scenario: with nothing wrong the third row says so
    Given an Edge with no firing rule and nothing nearby
    When the mini view renders
    Then the third row reads "all quiet"

  @tui
  Scenario: the loudest is chosen the way the TROUBLE tab sorts
    Given two devices in trouble
    When the mini view renders
    Then the third row names the one edge.SortCalls puts first

  @tui
  Scenario Outline: the mini view narrows without wrapping
    When the mini view renders at <cols> columns
    Then it draws <rows>

    Examples:
      | cols | rows                                              |
      | 100  | all three rows                                    |
      | 79   | the first row and the third                       |
      | 50   | the first row only, counts before the title's words |

  @tui
  Scenario: m is the mini view on a small Edge too
    Given an Edge of 3 devices drawn as the tree
    When the owner presses m
    Then the body is the mini view with "3" and the counts

  @tui
  Scenario: m toggles and keeps the selection
    Given "pi-107" is selected on the board
    When the owner presses m and then m again
    Then the board is drawn with "pi-107" selected

  @tui
  Scenario: in the mini view enter expands onto the loudest device
    Given the mini view names "pi-044" as the loudest
    When the owner presses enter
    Then the board is drawn with "pi-044" selected

  @tui
  Scenario: in the mini view the keys that act on a device do nothing
    Given the mini view
    When the owner presses f
    Then no forget is started and the status line says "m expands to pick a device"

  # 2026-11-20 review: alt+m with a prompt open hid the prompt while it still owned the keys.
  @tui
  Scenario: the mini view never hides an open prompt
    Given the rename prompt is open on the board
    When the owner presses alt+m
    Then the rename prompt is still on screen

  @tui
  Scenario: the mini view is still while nothing is live
    Given the mini view with no relay, no agent turn and nothing on air changing
    When two frames are drawn a second apart
    Then they are identical

  # 12. Colour, glyphs and motion

  @tui
  Scenario: under NO_COLOR the board has no colour and reads the same
    Given NO_COLOR is set
    When the board renders at S, M and L
    Then no line carries a colour escape
    And every state is told by its shape and every group by its word
    And the selected device is marked by reverse video or by a leading ">"

  @tui
  Scenario: without Unicode the board uses the plain set
    Given the terminal's glyph set is ASCII
    When the board renders
    Then the cells are "!", "x", "?", "o", "#" and "."
    And meters are drawn as "[####....]" with "|" at the threshold
    And rules and the inspector's separator are "-" and "|"

  @tui
  Scenario: newly dark and dark differ without colour
    Given NO_COLOR is set and the glyph set is Unicode
    When the board renders at M
    Then newly dark devices are under "NEWLY DARK" and dark ones under "DARK"
    And in an ungrouped wall a newly dark cell is "⊗" and a dark cell is "○"

  @tui
  Scenario: red is used for alarm and selection only
    When the board renders in colour
    Then Live is on trouble and newly dark devices, their counts, their bar segments and firing readings
    And nothing else on the board is Live

  @tui
  Scenario: the board is still at rest
    Given reduced motion is on, or nothing is live
    When two frames are drawn a second apart
    Then they are identical

  # 13. What does not change

  @tui
  Scenario Outline: every existing key keeps its meaning on the board
    Given a device the key applies to is selected on the board
    When the owner presses <key>
    Then <what> happens exactly as it does on the list today

    Examples:
      | key | what                         |
      | i   | the invite                   |
      | a   | the approve                  |
      | f   | the forget, with its confirm |
      | n   | the rename                   |
      | h   | the health screen            |
      | o   | the fleet screen             |
      | s   | the add-a-device line        |
      | b   | the bind                     |
      | r   | the re-read                  |
      | e   | the setup wizard             |
      | tab | the action buttons           |

  @tui
  Scenario: the board never draws a device that is not in the Edge's record or heard nearby
    Given the Edge's record and the nearby list
    When the board renders
    Then the cells are exactly those devices, each once

  @tui
  Scenario: an Edge that cannot be read is not drawn as an empty board
    Given the Edge's record cannot be read
    When [3] EDGE renders
    Then the body says the Edge could not be read and "r retries"
    And no count, bar or cell is drawn

  # =====================================================================================
  # 14. Added 2026-11-20 on the founder's "continue to iterate and enhance", for the founder's nod
  # =====================================================================================

  @tui
  Scenario: t tints the cells by heat, then load, then state again, and the shape stays the state
    Given the board at 100x40 with a cool board, a hot board and a board with no reading
    When the owner presses t
    Then the header names the tint "heat"
    And the cool board's cell and the hot board's are different colours, and neither is red
    And the board with no reading is dim
    And a device in trouble is still red and still "▲"
    When the owner presses t
    Then the header names the tint "load"
    When the owner presses t
    Then the header names no tint

  @tui
  Scenario: with no colour the tint says why it did nothing
    Given NO_COLOR is set
    When the owner presses t
    Then the status line says "the tint is a colour: this terminal draws none"

  @tui
  Scenario: a board with a row to spare carries its legend, and the legend is the first thing to go
    When the board renders at 100x40
    Then a legend row names every state with its shape
    When the board renders at 100x30
    Then no legend row is drawn

  @tui
  Scenario: the legend follows the tint
    Given the board at 100x40
    When the owner presses t
    Then the legend reads "tint heat" from "cool" to "hot", and says a firing rule stays red

  @tui
  Scenario: home and end jump to the first and the last device, and PgDn moves five rows
    Given the board at 100x60
    When the owner presses end
    Then the last device in the drawing order is selected
    When the owner presses home
    Then the first device in the drawing order is selected
    And PgDn from there lands where five ↓ do

  @tui
  Scenario: a click selects the device under it, a second click opens it, and the wheel moves by rows
    Given the board at 100x40
    When the owner clicks on "pi-107"
    Then the board is drawn with "pi-107" selected
    When the owner clicks on it again
    Then its page is open
    When the owner presses esc
    And the owner turns the wheel down
    Then the selection is on a row below

  @tui
  Scenario: a click on no device changes nothing
    Given the board at 100x40
    When the owner clicks on the bar
    Then the selection has not moved

  # A fresh call on a device that went dark weeks ago is not news.
  @tui
  Scenario: a device dark for more than a day is dark, not newly dark, however new its call
    Given a device dark for 6 days whose offline call fired just now
    When the board renders
    Then the header counts "○15" dark and still "○3" newly dark

  # =====================================================================================
  # 15. THE SCENE: a small Edge as ASCII art. Added 2026-11-20 on the founder's "more like a
  #     game, really an ascii game", for the founder's nod. The host turns it on (config
  #     edge_view: classic turns it off); v switches a small Edge between it and the classic map.
  # =====================================================================================

  @tui
  Scenario: a small Edge is drawn as sprites on a wire
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    Then this machine is a mast, and every device is its kind's sprite with its name under it
    And a wire runs from the mast with a drop to each device
    And each tile says its state with its shape, and what it serves
    And the header, the bar and the legend are the board's

  @tui
  Scenario: a dark device's sprite goes out and its drop is broken
    Given the scene is on and an Edge with a dark machine "workshop"
    When [3] EDGE renders at 110x34
    Then the "workshop" sprite's screen is blank and its drop is "┊"
    And its tile reads "○ dark" and how long

  @tui
  Scenario: the arrows, enter and the mouse work on sprites as they do on cells
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    Then → moves the selection to the next sprite and marks its name
    And a click on a sprite's name selects it
    And enter opens the selected device's page

  @tui
  Scenario: v switches a small Edge between the scene and the classic map
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    And the owner presses v
    Then the classic map is drawn and the status line says "EDGE - the classic map (v for the scene)"
    When the owner presses v
    Then the scene is drawn again

  @tui
  Scenario: sprites that do not fit the rows give way to the board's chips
    Given the scene is on and an Edge of 20 devices
    When [3] EDGE renders at 100x30
    Then no sprite is drawn and every device is a chip or a cell
    And the frame is at most the terminal's rows

  @tui
  Scenario Outline: the scene fits every size it is drawn at
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at <size>
    Then no line is wider than the terminal's columns
    And the frame is at most the terminal's rows

    Examples:
      | size   |
      | 60x20  |
      | 80x24  |
      | 100x30 |
      | 140x44 |
      | 250x60 |

  @tui
  Scenario: the scene still says how a device joins and what discovery is doing
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    Then a "JOIN HERE" row carries the address and a "DISCOVERY" row is drawn

  @tui
  Scenario: without Unicode the sprites are plain characters
    Given the terminal's glyph set is ASCII
    And the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    Then the scene's rows hold no character outside ASCII

  @tui
  Scenario: with the scene off a small Edge is the classic map
    Given an Edge of 6 devices
    When [3] EDGE renders at 140x60
    Then the body is the tree

  # The scene has the board's three sizes: z is its zoom.
  @tui
  Scenario: at size L the sprites are drawn large
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 140x44
    Then every sprite is five rows tall over its name, and the mast is the tallest thing on the wire
    And the selection, the wire and the tiles' words are as at size M

  @tui
  Scenario: z zooms the scene: cells, sprites, large sprites
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 140x44
    And the owner presses z
    Then the header's right end reads "size S" and the devices are cells, not sprites
    When the owner presses z
    Then the header's right end reads "size M" and the sprites are three rows tall
    When the owner presses z
    Then the header's right end reads "size L" and the sprites are five rows tall

  @tui
  Scenario: large sprites that do not fit give way to the smaller ones before the chips
    Given the scene is on and an Edge of 12 devices
    When [3] EDGE renders at 140x44
    Then the sprites are three rows tall

  # =====================================================================================
  # 16. THE SCENE MOVES. Added 2026-11-21 on the founder's go ("ok, do it") to relax the
  #     still-at-idle rule on this one screen. Reduced motion, NO_COLOR, a pipe and the windowshade
  #     keep it still, and a large Edge's board never moves.
  # =====================================================================================

  @tui
  Scenario: the mast rings, a signal runs down the wire, and the clock runs while the scene is up
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    And the terminal allows motion
    When [3] EDGE renders at 110x34
    Then the app's clock is running
    And over the next frames the mast's rings change and a signal moves along the wire
    And the names, the states and the words under the sprites do not move

  @tui
  Scenario: a device in trouble flashes its mark and a dark one sleeps
    Given the scene is on, the terminal allows motion, and an Edge with a board in trouble and a dark machine
    When [3] EDGE renders at 110x34
    Then over the next frames a "!" comes and goes over the board in trouble
    And a "z" comes and goes over the dark machine

  @tui
  Scenario: with reduced motion the scene is still and the clock rests
    Given the scene is on and an Edge of this machine, a machine, a board, a phone and a roger
    When [3] EDGE renders at 110x34
    Then the app's clock is not running for the scene
    And two frames a second apart are the same

  @tui
  Scenario: the windowshade and a large Edge's board do not move
    Given the terminal allows motion
    And an Edge of 268 devices and 4 nearby
    When [3] EDGE renders at 110x34
    Then the app's clock is not running for the scene

  # =====================================================================================
  # 17. THE SAME SCENE IN THE WEB CONSOLE, KEPT IN STEP. Added 2026-11-21 on the founder's
  #     "something equivalent for the webui that we always keep up to date", for the founder's nod.
  #
  #     One definition, two surfaces: internal/edgescene holds every state (its name, shape and
  #     word), the rule that classifies a device, and every sprite. The terminal draws from it, and
  #     the console's GET /api/edge carries "scene" built from it: each device with its state, its
  #     words and its art. The browser's script (console-edge-scene.js) only lays that out.
  #
  #     What keeps them in step is pinned by Go tests, not by these scenarios:
  #       internal/edgescene/edgescene_test.go    the states, the classifying rule, every sprite
  #       internal/webui/edge_scene_test.go       the console's scene is the terminal's, byte for
  #                                               byte in its art; and THE GUARD: a state or a
  #                                               sprite kind with no class in console.css fails,
  #                                               and so does a script that draws or words a state
  #                                               itself
  #     The console does not have the terminal's filter, sort, tint or zoom yet.
  # =====================================================================================
