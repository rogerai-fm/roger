# THE NODE CONSOLE - LIGHT AND DARK: a control in the header picks the theme.
#
# STATUS: APPROVED 2026-11-24 (founder: "4. ok"). BUILT 2026-11-22 on the founder's word ("yes add
# the theme control").
#
# THE GAP (founder, 2026-11-22): "didn't we have a way to change the theme dark/light i didn't see
# it". The public site has a toggle. The node console had none: it followed the system setting
# and nothing else.
#
# WHAT. A control in the console's header steps through three choices: auto (follow the system),
# light, dark. The choice is saved in roger's own config (console_theme), not in the browser:
# the console's port can change from one run to the next, and a browser keeps its storage per
# port, so a choice kept in the browser would be lost.
#
# NO FLASH. The saved choice is on the page before it is first painted: the server writes it into
# the page it serves.
#
# SECURITY. Saving is a write behind the console's token, POST only. The value is one of three
# words; anything else is refused. The page's shell is served without a token, as it always was,
# and now carries the theme word: it is not a secret.
#
# GROUND TRUTH: internal/webui/theme.go, internal/webui/assets/console-theme.js,
# cmd/rogerai/edgeboardsize.go (the saved settings). Run under godog by
# internal/webui/console_bdd_test.go.

Feature: The owner picks the node console's theme

  Scenario: with no choice saved the console follows the system
    Given no theme is saved
    Then the page is served with no theme of its own
    And it is dark on a system set to dark and light on a system set to light
    And the control says "auto"

  Scenario Outline: a saved choice wins over the system
    Given the theme "<theme>" is saved
    Then the page is served already marked "<theme>"
    And it is drawn <theme> whatever the system is set to
    And the control says "<theme>"

    Examples:
      | theme |
      | light |
      | dark  |

  Scenario: the control steps auto, light, dark and round again
    Given the control says "auto"
    When the owner presses it three times
    Then it says "light", then "dark", then "auto"
    And each press changes the page at once, without a reload
    And each press saves the choice

  Scenario: the choice outlives the browser and the port
    Given the owner picked "dark"
    When the console is started again on another port
    Then the page is served already marked "dark"

  Scenario: a choice that could not be saved is said, and the page keeps the theme it had
    Given saving fails
    When the owner presses the control
    Then the error is shown
    And the page and the control go back to the theme they had

  Scenario: the control can be used from the keyboard and says what it is
    Then it is a button in the header with a visible focus ring
    And a screen reader hears "theme" and the choice in force

  @security
  Scenario Outline: saving the theme is a write behind the console's token
    When "<request>" is sent to the console
    Then it is answered <status>

    Examples:
      | request                                               | status |
      | POST /api/theme {"theme":"dark"} with the token       | 200    |
      | POST /api/theme {"theme":"auto"} with the token       | 200    |
      | POST /api/theme {"theme":"dark"} with no token        | 403    |
      | GET /api/theme with the token                         | 405    |
      | POST /api/theme {"theme":"blue"} with the token       | 400    |
      | POST /api/theme {"theme":"dark\"><script>"} with the token | 400 |
      | POST /api/theme with a body that is not JSON          | 400    |

  @security
  Scenario: a saved value that is not a theme is never written into the page
    Given the config holds a theme of "\"><script>alert(1)</script>"
    Then the page is served with no theme of its own

  Scenario: both themes draw every state of the Edge
    Then every colour the console draws with is defined in the dark theme and in the light one
    And a dark page under a light system uses the same values as a dark page under a dark system
