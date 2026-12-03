Feature: Search engines can tell that RogerAI, "Roger AI" and rogerai.fm are one company
  People search for the name as one word and as two, and other products use similar
  names. The site must state its name variants, its home and its identity in
  machine-readable form, serve the icon files crawlers ask
  for, and keep the API host out of the crawl. No claim here may go beyond what the
  site already says about the company.

  Rule: Structured data names every spelling of the brand

    Scenario: The Organization lists the two-word spelling and the domain as alternate names
      Given any built page of the site
      When its Organization structured data is read
      Then "name" is exactly "RogerAI"
      And "alternateName" contains "Roger AI"
      And "alternateName" contains "rogerai.fm"
      And "alternateName" contains "RogerAI.fm"

    Scenario: The WebSite lists the same alternate names
      Given the built homepage
      When its WebSite structured data is read
      Then "name" is exactly "RogerAI"
      And "alternateName" contains "Roger AI"

    Scenario: Alternate names never include another company's name or a product we do not ship
      Given any built page of the site
      Then no "alternateName" value contains another company's domain, "Minecraft" or an unreleased model name

    Scenario: The structured data stays valid JSON with one Organization id
      Given any built page of the site
      Then every "application/ld+json" block parses as JSON
      And exactly one node has the id "https://rogerai.fm/#org"
      And the existing "sameAs", "legalName", "logo" and "subOrganization" values are unchanged

    Scenario: The iOS app keeps its own alternate names
      Given the built App page
      Then its SoftwareApplication "alternateName" is still "RogerAI.fm App" and "RogerAI.fyi"

  Rule: The two-word spelling appears in visible copy, written one way: "RogerAI (Roger AI)"

    Scenario: The homepage says the spelling where it says what the company is
      Given a visitor opens the homepage
      Then the lead under "What RogerAI is." starts with "RogerAI (Roger AI) is an AI company in Orange County, California."
      And the rest of that lead is unchanged

    Scenario: The Company page states the spelling in a sentence
      Given a visitor opens the Company page
      Then the visible text contains the sentence "RogerAI (Roger AI) is based in Orange County, California."

    Scenario: The FAQ opens its first answer with the spelling
      Given a visitor opens the FAQ page
      Then the "What is RogerAI?" answer starts with "RogerAI (Roger AI) is an AI company in Orange County, California."
      And the FAQPage structured data carries the same answer text

    Scenario: The spelling is introduced one way across the site
      Given any built page of the site
      Then no visible text or description says "sometimes written Roger AI" or "also written Roger AI"

    Scenario: The FAQ answers the questions Google shows for the name
      Given a visitor opens the FAQ page
      Then there is a question "What is RogerAI?"
      And there is a question "Who makes RogerAI?"
      And the "Who makes RogerAI?" answer names RogerAI, Inc., a Delaware corporation, and Orange County, California
      And it says the engineering team has years of experience in high-tech manufacturing and industrial machine learning
      And it names no person and no employer
      And both questions are present in the page's FAQPage structured data with the same answer text

    Scenario: The FAQ says plainly that other products share the name
      Given a visitor opens the FAQ page
      Then there is a question "Is RogerAI the same as other products called Roger AI?"
      And the answer says RogerAI is at rogerai.fm and is not affiliated with other products using the name
      And the answer names no other company

    Scenario: The homepage title is unchanged and the description carries the spelling
      Given the built homepage
      Then the title is still "RogerAI - local AI models and inference infrastructure"
      And the meta description is "RogerAI (Roger AI) is an American AI research and infrastructure company building open models for constrained hardware alongside an OpenAI-compatible network."
      And the Open Graph and Twitter descriptions keep their own shorter text
      And the meta description still passes homepage_company_research_branding.feature
      And the meta description is no longer than 160 characters

    Scenario: New copy follows house style
      Given the new homepage, Company and FAQ text
      Then it contains no em dash
      And it states no metric, customer, revenue figure or player count

  Rule: Crawlers get the icon files they request

    Scenario: The legacy icon path exists
      When a crawler requests "/favicon.ico"
      Then the response is 200 with an icon content type
      And the file holds at least a 48x48 image

    Scenario: A raster icon is declared next to the SVG
      Given any built page of the site
      Then the head keeps the existing SVG icon link
      And the head declares a PNG icon whose side is a multiple of 48 pixels
      And that PNG exists in the built site at the declared size

    Scenario: The Apple touch icon is a PNG
      Given any built page of the site
      Then the "apple-touch-icon" link points at a 180x180 PNG that exists in the built site

    Scenario: The icons match the brand mark
      Given the generated PNG and ICO icons
      Then each is rendered from "favicon.svg"
      And a source hash file pins each one to the SVG, as the social cards are pinned

  Rule: The API host is not crawled

    Scenario: The broker serves a robots file that disallows everything
      Given the broker has finished starting, since before that it refuses every path but its health probes
      When any client requests "/robots.txt" on the broker host
      Then the response is 200 with content type "text/plain"
      And the body is "User-agent: *" followed by "Disallow: /"

    Scenario Outline: The robots file needs no credentials and changes no state
      When an unauthenticated client sends <method> to "/robots.txt" on the broker host
      Then the response status is <status>
      And no ledger, session or rate-limit record is written

      Examples:
        | method | status |
        | GET    | 200    |
        | HEAD   | 200    |
        | POST   | 405    |

    Scenario: The site's own robots file is unchanged
      Given the built site
      Then "robots.txt" still allows all paths and still declares "https://rogerai.fm/sitemap.xml"

  Rule: Pages that should stay out of the index stay out

    Scenario: Account pages and the retired Why page remain noindex
      Given the built site
      Then dashboard, console, keys, account, private, confidential and why pages carry "noindex"
      And none of them is listed in "sitemap.xml"
