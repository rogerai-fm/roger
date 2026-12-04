# ROGER EDGE - THE [3] EDGE FRAME ALWAYS FITS THE TERMINAL (APPROVED 2026-11-20).
#
# STATUS: APPROVED by the founder 2026-11-20 ("approve both specs"), D1-D5 as recommended.
#
# THE BUG (founder report 2026-11-20, screenshot of v7.1.1): [3] EDGE cannot be navigated on a
# machine that has joined many Towers. Read at aa1fd452:
#
#   1. internal/tui/owner_join.go ownerEdgeView prints "TOWERS YOU JOINED" with one row per pinned
#      Tower and no limit. internal/tui/view.go View() counts those rows as chrome, so the Edge
#      view gets rows = max(1, height - chrome). The founder's config holds 268 pinned Towers, so
#      the Edge view is given one row and finishFrame cuts the frame's top.
#   2. internal/tui/edge_map_view.go edgeNetDetailView and edge_view.go edgeDetailView take a width
#      and no height. A device with many facts draws past the bottom of the terminal.
#
# This spec is the fix for both, and it can ship before the board (features/edge/board.feature).
#
# SCOPE: the Towers blocks above the Edge view, and the two device pages. OUT OF SCOPE: what a
# Tower line or a fact row says, every key that exists today, `roger lan`, the console.
#
# GROUND TRUTH once approved: internal/tui/owner_join.go (ownerEdgeView), internal/tui/view.go
# (View, finishFrame), internal/tui/edge_map_view.go (edgeNetDetailView), internal/tui/edge_view.go
# (edgeDetailView), internal/tui/edge_enrolled_look.go (edgeLookWindow, the "showing" row wording).

Feature: The Edge screen's frame is never taller than the terminal

  Background:
    Given the TUI is on [3] EDGE with a measured terminal size

  # 1. The Towers blocks

  @tui
  Scenario Outline: a short Towers block is drawn in full
    Given this machine has joined <n> Towers
    When [3] EDGE renders at 100x30
    Then "TOWERS YOU JOINED" is followed by <n> Tower rows
    And no fold line is drawn

    Examples:
      | n |
      | 1 |
      | 2 |
      | 3 |

  @tui
  Scenario Outline: a long Towers block folds to one line that says how many
    Given this machine has joined <n> Towers
    When [3] EDGE renders at 100x30
    Then the block is exactly one row: "TOWERS YOU JOINED  <n> Towers · T lists them"
    And no Tower row is drawn on the Edge screen

    Examples:
      | n   |
      | 4   |
      | 25  |
      | 268 |

  @tui
  Scenario: the same fold applies to the Towers this machine owns
    Given this machine owns 9 Towers
    When [3] EDGE renders at 100x30
    Then the block is exactly one row: "YOUR TOWERS  9 Towers · T lists them · I invites a device"

  @tui
  Scenario: T opens the Towers as a page of their own, windowed to the terminal
    Given this machine has joined 268 Towers
    When the owner presses T
    Then the Towers page replaces the Edge body
    And it draws at most as many Tower rows as the body has, and a row "showing 1-N of 268 Towers · ↑↓ moves through them"
    And ↓ past the last drawn row scrolls the window by one
    And esc returns to the Edge view with the same device selected

  # 2026-11-20 review: T was taken ahead of every prompt, so a name could not hold a capital T.
  @tui
  Scenario: a capital T typed into a prompt is a letter
    Given this machine has joined 4 Towers
    And the rename prompt is open on a device
    When the owner types T
    Then the name being typed ends in "T"
    And the Towers page is not open

  @tui
  Scenario: a capital I typed into a prompt is a letter, and makes no invite
    Given this machine owns 2 Towers
    And the rename prompt is open on a device
    When the owner types I
    Then the name being typed ends in "I"
    And no invite was asked for

  @tui
  Scenario: I still makes an invite when no prompt is open
    Given this machine owns 2 Towers
    When [3] EDGE renders at 100x30
    And the owner types I
    Then an invite was asked for

  @tui
  Scenario Outline: the Towers page keeps to the rows it is given
    Given this machine has joined <n> Towers
    When the Towers page is drawn in a body of <rows> rows
    Then it is at most <rows> rows and does not fail

    Examples:
      | n   | rows |
      | 268 | 1    |
      | 268 | 3    |
      | 4   | 2    |

  @tui
  Scenario: the Towers page survives the Towers going away under it
    Given this machine has joined 4 Towers
    And the owner presses T
    When the Towers are gone on the next read
    Then the page draws its heading and no Tower, and does not fail

  @tui
  Scenario: with 268 Towers joined the Edge view keeps its rows
    Given this machine has joined 268 Towers
    And an Edge of 26 devices
    When [3] EDGE renders at 100x30
    Then the frame is at most 30 rows
    And the preset bar and the brand row are on screen
    And the Edge title row "YOUR EDGE" is on screen
    And the selected device is on screen

  @tui
  Scenario Outline: the frame fits at every supported size, whatever the counts
    Given this machine has joined <towers> Towers
    And an Edge of <devices> devices
    When [3] EDGE renders at <size>
    Then the frame is at most the terminal's rows
    And no line is wider than the terminal's columns
    And the selected device is on screen

    Examples:
      | towers | devices | size   |
      | 0      | 1       | 60x20  |
      | 0      | 300     | 60x20  |
      | 268    | 1       | 60x20  |
      | 268    | 300     | 60x20  |
      | 268    | 26      | 80x24  |
      | 268    | 300     | 100x30 |
      | 268    | 300     | 140x44 |

  @tui
  Scenario: no measured height draws everything, as it does today
    Given the terminal height is not known
    And this machine has joined 268 Towers
    When [3] EDGE renders
    Then the Towers block is folded all the same
    And the Edge view is drawn in full

  # 2. The device pages

  @tui
  Scenario: a device page taller than the body is windowed
    Given a device whose page needs 40 rows
    When the owner opens it at 100x30
    Then the frame is at most 30 rows
    And the device's name row stays on screen
    And the last body row reads "more below · ↓ scrolls · esc back to the map"

  @tui
  Scenario: the device page scrolls and stops at its ends
    Given a device page taller than the body is open
    When the owner presses ↓ until the last fact row is on screen
    Then the last body row reads "end · ↑ scrolls · esc back to the map"
    And a further ↓ changes nothing

  @tui
  Scenario: a device page that fits is unchanged
    Given a device whose page needs 12 rows
    When the owner opens it at 100x30
    Then the page is drawn exactly as it is today
    And ← and → still move to another device

  @tui
  Scenario: moving to another device resets the scroll
    Given a device page scrolled down by 8 rows
    When the owner presses →
    Then the next device's page is drawn from its name row
