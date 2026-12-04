# ROGER EDGE - THE BOARD IN THE WEB CONSOLE: the terminal's board for a large Edge, in the browser.
#
# STATUS: APPROVED 2026-11-22 (founder: "approved, go with your recommendations on D1 to D4").
#
# THE DIRECTION (founder, 2026-11-21): "make sure both webui and cli are on par." Earlier:
# "something equivalent for the webui that we always keep up to date", and "use best practices,
# dry ... easy to understand and modularized."
#
# THE GAP, measured 2026-11-21 on the 257-device demo Edge: the terminal draws that Edge as the
# board (board.feature): one cell per device, three sizes, filter, sort, grouping, tint and a
# numbers-only view, in one screen. The console draws the same Edge as 257 full sprites, six to a
# row, on a page about 40,000 pixels tall, with no filter, no sort and no grouping. The screenshot is
# kept with the article assets, outside this repository (20-web-console-257.png).
#
# WHAT. On an Edge the terminal draws as the board, the console draws the board too:
#   - the same header (the counts by state and the bar) and the same six states and shapes
#   - the same three sizes: S cells, M chips for what needs you and cells for the rest, L cards
#   - the same filter words, the same four sorts, the same four groupings, the same three tints
#   - the same numbers-only view
#   - a click (or enter) on a device opens the inspector the console already has
# A small Edge keeps the scene, as in the terminal. The rule that picks board or scene is one rule.
#
# ONE DEFINITION. Today the board's rules live inside internal/tui (which devices match a filter,
# each sort's order and tie-break, the groups and their order, the counts, when the board is
# drawn, which devices "need you"). They move, unchanged, to a new package internal/edgeboard that
# takes plain devices and returns the arranged board. The terminal draws from it and the console's
# GET /api/edge/board returns it. The browser's script only lays it out: a guard test fails if the
# script filters, sorts, groups or words a state itself, as the scene's guard does today.
# The terminal's behaviour does not change: board.feature's scenarios must pass untouched.
#
# WHAT DOES NOT COME OVER, and why:
#   - Fitting to rows (board.feature section 10): a page scrolls, so nothing is folded to fit. A
#     group of more than 200 healthy cells is still drawn as cells, never as sprites.
#   - The arrow-key walk across cells: the browser's own tab order and a click do that job.
#
# SECURITY. The route is a read behind the console's token, GET only. The filter is text matched
# against names: it is bounded, never run as a pattern, and never echoed as markup. Every name is
# drawn as text.
#
# DECISIONS for the founder (each with a recommendation):
#   D1. Arranging happens on the SERVER, one request per change (a filter is sent after a short
#       pause in typing). RECOMMEND this: one definition, and 257 devices is a small answer. The
#       other choice is to copy the rules into the browser's script, which is two definitions.
#   D2. The size the owner picks in the console is the SAME saved setting as the terminal's
#       (edge_board_size). RECOMMEND the same setting: one Edge, one choice.
#   D3. With the board focused, the terminal's letters work in the browser too: / filter, < >
#       sort, w group, z size, t tint, m numbers, d report. RECOMMEND yes, and every one of them
#       is also a visible control, so nothing needs a key.
#   D4. The board is drawn for the same Edge the terminal draws it for (more than 24 devices).
#       RECOMMEND the same rule, with no separate threshold for the browser.
#
# BUILD NOTES 2026-11-22 (additions the scenarios imply but do not name):
#   - D2 needs a write. POST /api/edge/board/size {size: s|m|l|auto} saves the terminal's setting.
#     It sits behind the console's existing write guard: POST only, the token, 403 without it.
#     Founder 2026-11-22: "1. ok".
#   - The snapshot of a large Edge (GET /api/edge) carries "large", "saved_size" and the sizes on
#     offer, and no sprites, so the page picks the board and an auto size with no rule of its own.
#   - Under the board the page's rack (the Andon tiles) folds: a tile only for a unit in trouble,
#     every unit still counted, and a line that says the board draws the rest. Without the fold
#     the rack drew one tile per device, about 8,000 pixels on the 257-device demo.
#     Founder 2026-11-22: "2. ok".
#
# GROUND TRUTH once approved: internal/edgeboard (the rules), internal/tui/edge_board.go (draws
# from it), internal/webui (the route), internal/webui/assets/console-edge-board.js (lays it out).
#
# Tags: @edge the shared rules; @web the console; @tui the terminal is unchanged; @security.

Feature: A large Edge is drawn as the same board in the web console as in the terminal

  Background:
    Given an Edge with an authority on this machine
    And the console is open on the Edge page

  # 1. When the board is drawn

  @web
  Scenario Outline: the console draws the board for the Edge the terminal draws it for
    Given an Edge of <n> devices
    Then the terminal draws the <view>
    And the console draws the <view>

    Examples:
      | n   | view  |
      | 1   | scene |
      | 24  | scene |
      | 25  | board |
      | 257 | board |

  @web
  Scenario: the board replaces the sprites, it is not drawn under them
    Given an Edge of 257 devices
    Then no device is drawn as a sprite
    And the page's EDGE section is shorter than 3 screens at size S

  @web
  Scenario: the nearby devices and the rogers on this machine are said, as in the terminal
    Given an Edge of 257 devices, 4 devices nearby and 2 rogers on this machine
    Then the header says 257 devices
    And the 4 nearby devices are drawn in their own group
    And the 2 rogers are not counted as devices

  # 2. The header

  @web
  Scenario: the header is the terminal's header
    Given an Edge of 257 devices
    Then the counts by state equal the terminal's, in the same order
    And the bar's segments are in the same proportions
    And each count carries its state's shape, so no state is told by colour alone

  @web
  Scenario: a filter does not change the header's counts
    Given the board filtered by "dark"
    Then the header still counts the whole Edge
    And it says how many of them are shown

  # 3. The three sizes

  @web
  Scenario Outline: each size draws the terminal's vocabulary
    Given an Edge of 257 devices with 8 that need the owner
    When the size is <size>
    Then <drawn>

    Examples:
      | size | drawn                                                                    |
      | S    | every device is one cell                                                 |
      | M    | the 8 that need the owner are named chips and the rest are cells         |
      | L    | the 8 that need the owner are cards with their reading and the rest cells |

  @web
  Scenario: with no size chosen the console picks one from the page's width
    Given no size is saved
    Then a narrow page draws S, a medium page M and a wide page L
    And the header says the size and "auto"

  @web
  Scenario: the size the owner picks is the terminal's saved size
    When the owner picks size S in the console
    Then the terminal's [3] EDGE opens at size S
    And picking "auto" in the console clears the saved size

  @web @security
  Scenario Outline: a size that is not one of the three is refused
    When GET /api/edge/board?size=<value> is asked with the console's token
    Then it is answered 400

    Examples:
      | value |
      | xl    |
      | 0     |
      | S;rm  |

  # 4. Filter

  @edge
  Scenario Outline: a filter word matches what it matches in the terminal
    Given an Edge of 257 devices
    When the board is filtered by "<text>" in the terminal and in the console
    Then both draw the same devices

    Examples:
      | text         |
      | pi-0         |
      | board        |
      | dark         |
      | tag:barn     |
      | gemma        |
      | pi-0 dark    |
      | PI-0         |

  @web
  Scenario: the filter is sent after a pause in typing, and the newest answer wins
    When the owner types "pi-0" quickly
    Then the console asks for the board once
    And an older answer arriving late does not replace a newer one

  @web
  Scenario: a filter that matches nothing says so and how to clear it
    When the board is filtered by "zzz"
    Then the board says nothing matches and how many devices are still on the Edge
    And a clear control empties the filter

  @web @security
  Scenario: a filter is text, never a pattern and never markup
    When the board is filtered by "<img src=x onerror=alert(1)>"
    Then the filter is shown as those characters
    And no element is created from it
    When the board is filtered by ".*(a+)+$"
    Then it is matched as those characters

  @web @security
  Scenario: a filter longer than 200 characters is refused
    When GET /api/edge/board is asked with a filter of 201 characters
    Then it is answered 400
    And nothing is read

  # 5. Sort and group

  @edge
  Scenario Outline: each sort gives the terminal's order
    Given an Edge of 257 devices
    When the board is sorted by <sort> in the terminal and in the console
    Then both list the devices in the same order

    Examples:
      | sort      |
      | status    |
      | name      |
      | kind      |
      | last seen |

  @edge
  Scenario Outline: each grouping gives the terminal's groups
    Given an Edge of 257 devices, some tagged
    When the board is grouped by <group> in the terminal and in the console
    Then both draw the same groups in the same order with the same counts

    Examples:
      | group  |
      | status |
      | kind   |
      | tag    |
      | none   |

  @web
  Scenario: a device with two tags is drawn once, under its first tag
    Given a device tagged "barn" and "gate" and the board grouped by tag
    Then it is drawn once, under "barn"

  @web
  Scenario: sort and grouping are not saved
    Given the owner sorted by name and grouped by kind
    When the page is opened again
    Then the board is sorted and grouped by status

  @web @security
  Scenario Outline: a sort or a grouping that is not on the list is refused
    When GET /api/edge/board?<query> is asked with the console's token
    Then it is answered 400

    Examples:
      | query        |
      | sort=price   |
      | group=owner  |
      | tint=rainbow |

  # 6. Tint and the numbers-only view

  @web
  Scenario Outline: a tint colours the cells as the terminal does
    When the tint is <tint>
    Then each cell's colour step equals the terminal's for that device
    And each cell keeps its state's shape

    Examples:
      | tint  |
      | state |
      | heat  |
      | load  |

  @web
  Scenario: the numbers-only view shows the terminal's three figures and nothing else
    When the owner picks the numbers view
    Then the console shows the share on the air, the models on the air and the loudest call
    And no device is drawn
    And picking it again brings the board back as it was

  # 7. Choosing a device

  @web
  Scenario: a click on a device opens the inspector the console already has
    When the owner clicks "pi-107"
    Then "pi-107" is selected and its inspector is shown
    And the same click on the scene of a small Edge does the same

  @web
  Scenario: a filter, a sort or a grouping keeps the selection
    Given "pi-107" is selected
    When the owner changes the sort, then the grouping
    Then "pi-107" is still selected

  @web
  Scenario: every device and every control can be reached and used from the keyboard
    When the owner tabs through the board
    Then each device and each control takes focus in reading order, with a visible focus ring
    And enter on a device selects it

  @web
  Scenario Outline: the terminal's letters work when the board has focus
    Given the board has focus and the filter box does not
    When the owner presses <key>
    Then <what>

    Examples:
      | key | what                               |
      | /   | the filter box takes focus         |
      | >   | the sort steps forwards            |
      | <   | the sort steps backwards           |
      | w   | the grouping steps                 |
      | z   | the size steps                     |
      | t   | the tint steps                     |
      | m   | the numbers view opens or closes   |

  @web
  Scenario: a letter typed into the filter box is a letter
    Given the filter box has focus
    When the owner types "wzm"
    Then the filter reads "wzm"
    And the grouping, the size and the view have not changed

  # 8. The route

  @web @security
  Scenario Outline: the board route is a read behind the console's token
    When "<request>" is sent to the console
    Then it is answered <status>

    Examples:
      | request                                          | status |
      | GET /api/edge/board with the console's token     | 200    |
      | GET /api/edge/board with no token                | 403    |
      | POST /api/edge/board with the console's token    | 405    |
      | GET /api/edge/board from another site's page     | 403    |

  @web
  Scenario: an Edge that cannot be read is an error, never an empty board
    Given the fleet cannot be read
    When the console asks for the board
    Then it is answered with the store's own words as an error
    And the console shows that error where the board would be

  @web @security
  Scenario: device, tag and model names are drawn as text
    Given a device is named "<img src=x onerror=alert(1)>"
    Then the name is shown as those characters
    And no element is created from it

  @web
  Scenario: the board keeps up
    Given the board is shown
    When a device goes dark
    Then its cell changes on the console's next read of the Edge
    And the owner's filter, sort, grouping, size and selection are kept

  # 9. One definition

  @edge
  Scenario: the terminal and the console cannot disagree
    Given any Edge
    When the terminal and the console arrange it with the same filter, sort, grouping and size
    Then the groups, their order, their counts and the devices in each are the same

  @web
  Scenario: the console's script decides nothing
    Then the script holds no state name, no sort rule, no filter rule and no shape of its own
    And a state added to the shared definition fails a test until the stylesheet has a class for it

  @tui
  Scenario: the terminal's board is unchanged
    Then every scenario of board.feature passes as it did before the rules moved

  @edge
  Scenario: arranging a large Edge stays quick
    Given an Edge of 2,000 devices
    When the board is arranged with a filter, a sort and a grouping
    Then it is ready in under 100 milliseconds on this machine
