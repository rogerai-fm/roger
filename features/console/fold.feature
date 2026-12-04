# THE NODE CONSOLE - FOLDING: the owner closes the sections they do not need.
#
# STATUS: APPROVED 2026-11-24 (founder: "4. ok"). BUILT 2026-11-23 on the founder's word ("on the
# webui we need to have a way to collapse some of the sections, theyre can be way too many"). The
# board and the report do not fold, and a closed heading shows no count (founder 2026-11-24: "no").
#
# THE GAP. The EDGE tab stacks ten sections under the board: Candidates, Sessions, Andon, Trouble,
# Events, Expected, Standing, Alarms, Where alerts go, Grants. On a real Edge that is a long page
# and most of it is not what the owner came for.
#
# WHAT. Each of those headings is a button. A press closes the section under it, a second press
# opens it. One control at the top of the tab closes them all, or opens them all. Every section
# starts open. The board, the device card and the report are not sections: they stay.
#
# WHERE IT IS KEPT (founder, 2026-11-23: "shouldn't in browser be sufficient?" and then "go with
# your recommendation"). In the browser, and nowhere else. A first build saved the list in roger's
# config through a new write route. That was more than a fold needs, so it was taken out: there is
# no route, no config field, and nothing about folds on the served page. The cost is known and
# accepted: a browser keeps its storage per address and port, so the list starts over when the
# console comes up on another port, in a private window, or after site data is cleared.
#
# NOTHING IS LOST. A closed section is still filled in the background. Opening it shows what is
# true now, with no wait.
#
# SECURITY. Folding sends nothing and writes nothing on the machine. What the browser kept is read
# only as a list of names to match against the page's own sections. It is never written into the
# page as markup, so a value someone tampered with can close a section and nothing else.
#
# GROUND TRUTH: internal/webui/assets/console-fold.js, internal/webui/assets/console.html
# (data-fold), internal/webui/folds_test.go. Run under godog by internal/webui/console_bdd_test.go.

Feature: The owner folds the console's sections

  Scenario: every section starts open
    Given the browser has kept no closed sections
    Then every section heading is a button that says it is open
    And the control at the top says "collapse all"

  Scenario: a press closes a section and a second press opens it
    When the owner presses the "Events" heading
    Then the Events section is hidden at once
    And the heading says it is closed
    And the browser keeps the closed list
    When the owner presses it again
    Then the section is shown and the heading says it is open

  Scenario: a closed section stays closed in the same browser
    Given the browser has kept "events" and "grants" as closed
    When the console's page is loaded again at the same address
    Then both sections are closed
    And the others are open

  Scenario: one control closes or opens everything
    Given some sections are open
    Then the control says "collapse all"
    When the owner presses it
    Then every section is closed and the control says "expand all"
    When the owner presses it again
    Then every section is open

  Scenario: the control speaks for the sections on show
    Given some sections are not shown on this machine
    And every section that is shown is closed
    Then the control says "expand all"
    When a section that was not shown appears, open
    Then the control says "collapse all"

  Scenario: with no section on show there is no control
    Given the Edge shows no sections
    Then the control is not shown

  Scenario: a closed section keeps up
    Given the Trouble section is closed
    When a new call is raised
    And the owner opens Trouble
    Then the call is there

  Scenario: a browser that will not keep the list still folds
    Given the browser's storage cannot be read or written
    Then every section starts open
    When the owner closes a section
    Then it closes
    And nothing is reported as an error

  Scenario: a kept name that the page does not have is dropped
    Given the browser has kept "gone" and the page has no such section
    Then nothing is closed because of it
    And the next press keeps a list without "gone"

  @security
  Scenario: what the browser kept is never drawn
    Given the browser's kept list holds markup
    Then no section is closed
    And none of it is written into the page

  @security
  Scenario: folding adds no way to write to the machine
    Then the console has no route for folds
    And the served page carries nothing about folds
    And the page's script sends nothing when a section is closed
