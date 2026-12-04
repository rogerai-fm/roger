# ROGER EDGE - THE WEB CONSOLE SHOWS WHAT THE TERMINAL SHOWS: closing the gaps a side-by-side
# reading of the two surfaces found on 2026-11-22.
#
# STATUS: APPROVED 2026-11-24 ("4. ok"). Sections 1 to 5 BUILT 2026-11-22 on the founder's word
# ("keep iterating locally until we have parity with the tui edge, i'll review that next").
# Section 6 APPROVED 2026-11-24 ("3. yes, yes yes") and BUILT the same day.
#
# THE METHOD. Every key and every page of the terminal's [3] EDGE was read against the console's
# EDGE tab. What follows is what the terminal showed and the console did not. Everything in
# sections 1 to 5 is drawn from what GET /api/edge and GET /api/edge/board already read: no new
# write, no new permission. Section 6 adds three writes.
#
# NOT COMING OVER, and why:
#   - The arrow-key walk across cells (console_board.feature, approved: the browser's tab order
#     and a click do that job).
#   - The map / list / scene toggle (v): the console draws the view the Edge's size calls for.
#   - The setup wizard (e): the console points to the terminal for it (onboard.feature).
#
# GROUND TRUTH: internal/webui/assets/console-edge-inspect.js (what the inspector adds),
# internal/webui/edge_board.go (the numbers), internal/edgeboard (Hottest), internal/webui/
# edge_parity.go (section 6). Run under godog by internal/webui/edge_parity_bdd_test.go.

Feature: The console's EDGE tab shows what the terminal's [3] EDGE shows

  # 1. The inspector is next to the board

  Scenario: on a large Edge the selected device's card is directly under the board
    Given the board is shown and the owner clicks a device
    Then its card is drawn directly under the board, above the report
    And the card is scrolled into view
    And on a small Edge the card stays where it was

  # 2. This machine, once enrolled

  Scenario: selecting this machine shows the facts the terminal's machine page shows
    Given this machine is on an Edge and is selected
    Then its card says the machine line, the authority lines and the discovery line, in the server's words

  Scenario: the line that adds a device is one click away
    Given this machine is selected and the server sent the line to enroll against
    Then the card shows that line as text with a copy control

  # 3. One device

  Scenario: an actuate capability says who confirmed it
    Given a device whose actuate capability was confirmed by "ana"
    Then its card says "confirmed by ana" beside the capability

  Scenario: a device's drift is on its own card
    Given the Edge expects "gemma" on a device and found "llama"
    Then that device's card says what was expected and what was found, as an alert
    And a device with no drift says nothing about drift
    And a fact the device has not reported is said as not reported, not as a difference

  # 4. Agents that are not running

  Scenario: an agent kept on this Edge that is not running is still drawn
    Given a persistent agent "watcher" whose roger is not running
    Then the Edge tab lists "watcher" as offline, with the device it runs on
    And an agent that is running is not listed as offline
    And with none offline the list is not drawn

  # 5. The numbers

  Scenario: the numbers view carries the terminal's load, hottest and nearby figures
    Given a large Edge with readings and a device nearby
    When the owner picks the numbers view
    Then it also says the average load, the hottest device with its temperature, and how many are nearby waiting
    And an Edge with no reading says nothing about load or heat

  # 6. Three writes the terminal has (founder, 2026-11-24: "3. yes, yes yes")
  #
  # Each is a new route, POST only, behind the console's token, with a small body. Each calls the
  # SAME host function the terminal's key calls, so the two cannot drift. The server checks what
  # the terminal checks before it acts, so a request built by hand cannot do more than the button.

  Scenario: an offline agent can be resumed from the console
    Given a persistent agent "watcher" whose roger is not running
    Then the offline list offers Resume beside "watcher"
    When the owner presses Resume
    Then the console asks the host to resume "watcher", as the terminal's u does
    And the console says it returns to the rogers here shortly

  Scenario: an offline agent can be removed from the console, after a confirmation
    Given a persistent agent "watcher" whose roger is not running
    Then the offline list offers Remove beside "watcher"
    When the owner presses Remove
    Then the console asks first, and says that remove ends the persistence and stops nothing
    When the owner confirms
    Then the console asks the host to remove "watcher", as the terminal's x does
    And "watcher" is no longer listed

  Scenario Outline: resume and remove act only on an offline agent
    When the console is asked to <action> "<name>"
    Then it is refused with <code> and the host is not called

    Examples:
      | action | name       | code                                     |
      | resume | scout      | 409, because scout is running            |
      | remove | scout      | 409, because scout is running            |
      | resume | ghost      | 409, because no agent of that name is kept |
      | remove | ghost      | 409, because no agent of that name is kept |
      | resume |            | 400                                      |
      | remove | a/b        | 400                                      |

  Scenario: this roger can be renamed from the console
    Given this machine's roger is named "roger"
    Then this machine's controls offer Rename, filled with "roger"
    When the owner types "workbench" and saves
    Then the console asks the host to rename this roger "workbench", as the terminal's n does
    And an empty name or a name the terminal would refuse is refused with its reason, and nothing changes

  Scenario: the line that allows another machine is shown, never sent
    Given this build knows this user's public key
    Then this machine's controls offer "allow a machine"
    When the owner presses it
    Then the console shows "roger edge authority allow <this user's public key>" with a copy control, as the terminal's y does
    And the key is read once with the Edge, behind the token, and is the public half only

  Scenario: a build that cannot do one of these does not offer it
    Given a build with no hook for resume, remove, rename or the user's key
    Then the console offers none of them
    And each route answers 501

  @security
  Scenario: each new write is behind the token, POST only, with a small body
    Then each of the three routes refuses a request with no token
    And refuses a GET
    And refuses a body larger than the setting limit
