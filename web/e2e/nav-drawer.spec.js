// The phone menu. It hangs from a sticky bar, so the page cannot scroll it: it has to fit the screen
// and scroll inside itself, or the rows past the foot of a phone cannot be reached at all (founder
// report, 2026-11-30: with Models open the drawer ran 530px past an iPhone SE, 793px with its decks).
import { test, expect } from "@playwright/test";

const PHONES = [["a small phone", 320, 568], ["a phone", 390, 664], ["a phone on its side", 750, 340]];

for (const [name, width, height] of PHONES) {
  test(`${name}: every row of the open menu can be reached`, async ({ browser }) => {
    const ctx = await browser.newContext({ viewport: { width, height }, hasTouch: true, isMobile: true });
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(String(e)));
    await page.goto("/index.html");
    await page.click("#navBurger");
    await expect(page.locator("#navMenu")).toBeVisible();

    const groups = page.locator("#navMenu .nav__group:has(> .nav__more)");
    const n = await groups.count();
    expect(n).toBeGreaterThan(1);
    for (let i = 0; i < n; i++) {
      // Pressing a row while a taller panel above it is open must open that row's panel: nothing
      // may close and move the rows between the finger going down and the click.
      const more = groups.nth(i).locator("> .nav__more");
      await more.click({ timeout: 5000 });
      await expect(more).toHaveAttribute("aria-expanded", "true");
      for (const sub of await groups.nth(i).locator(".nav__more--sub").all()) await sub.click({ timeout: 5000 });

      const state = await page.evaluate(() => {
        const menu = document.getElementById("navMenu");
        const box = menu.getBoundingClientRect();
        const lost = [];
        for (const el of menu.querySelectorAll("a, button")) {
          if (!el.offsetParent) continue;
          el.scrollIntoView({ block: "nearest", behavior: "instant" });
          const r = el.getBoundingClientRect();
          if (r.bottom > innerHeight + 1 || r.top < box.top - 1) lost.push(el.textContent.trim().slice(0, 30));
        }
        return { past: Math.round(menu.getBoundingClientRect().bottom - innerHeight), lost };
      });
      expect(state.past, "the drawer ends on the screen").toBeLessThanOrEqual(0);
      expect(state.lost, "rows that cannot be scrolled onto the screen").toEqual([]);
    }

    // Scrolling the drawer moves the drawer, not the page behind it.
    await page.evaluate(() => document.getElementById("navMenu").scrollTo(0, 0));
    const y = await page.evaluate(() => scrollY);
    const box = await page.locator("#navMenu").boundingBox();
    await page.mouse.move(box.x + 40, box.y + 60);
    await page.mouse.wheel(0, 200);
    await expect.poll(() => page.evaluate(() => document.getElementById("navMenu").scrollTop)).toBeGreaterThan(0);
    expect(await page.evaluate(() => scrollY)).toBe(y);
    expect(errors).toEqual([]);
    await ctx.close();
  });
}

test("widening past the drawer closes it, and the desktop panels dismiss as before", async ({ page }) => {
  await page.setViewportSize({ width: 800, height: 700 });
  await page.goto("/index.html");
  await page.click("#navBurger");
  const more = page.locator("#navMenu .nav__group:has(> .nav__more) > .nav__more").first();
  await more.click();
  await expect(more).toHaveAttribute("aria-expanded", "true");

  await page.setViewportSize({ width: 1100, height: 700 });
  await expect(page.locator("#nav")).not.toHaveClass(/is-menu-open/);
  await expect(more).toHaveAttribute("aria-expanded", "false");   // nothing left hanging over the page

  await more.click();
  await expect(more).toHaveAttribute("aria-expanded", "true");
  await page.mouse.click(550, 600);                                // a press elsewhere on the page
  await expect(more).toHaveAttribute("aria-expanded", "false");
});

test("signed in on a phone: the whole account list can be reached inside the menu", async ({ browser }) => {
  const SITE = `http://127.0.0.1:${Number(process.env.WEB_E2E_PORT) || 4178}`;
  const ctx = await browser.newContext({ viewport: { width: 320, height: 568 }, hasTouch: true, isMobile: true });
  const page = await ctx.newPage();
  await page.addInitScript(() => { window.ROGER_BROKER_CHECK = true; });
  await page.route("https://broker.rogerai.fm/**", (route) => route.fulfill({ status: 200, contentType: "application/json",
    headers: { "access-control-allow-origin": SITE, "access-control-allow-credentials": "true" },
    body: JSON.stringify(new URL(route.request().url()).pathname === "/account" ? { github_login: "ada", provider: "github" } : {}) }));
  await page.route("https://avatars.githubusercontent.com/**", (route) => route.abort());
  await page.route("https://github.com/**", (route) => route.abort());
  await page.goto("/index.html");
  await page.click("#navBurger");
  const pill = page.locator("#navMenu .acctmenu__btn");
  await pill.click({ timeout: 5000 });
  await expect(pill).toHaveAttribute("aria-expanded", "true");
  const lost = await page.evaluate(() => {
    const menu = document.getElementById("navMenu"), top = menu.getBoundingClientRect().top, out = [];
    const items = [...menu.querySelectorAll(".acctmenu__item")];
    for (const el of items) {
      el.scrollIntoView({ block: "nearest", behavior: "instant" });
      const r = el.getBoundingClientRect();
      if (r.bottom > innerHeight + 1 || r.top < top - 1 || r.width < 100) out.push(el.textContent);
    }
    return { n: items.length, out };
  });
  expect(lost.n).toBeGreaterThan(5);
  expect(lost.out).toEqual([]);
  await page.locator("#navMenu .acctmenu__item", { hasText: "Billing" }).click({ timeout: 5000 });
  await expect(page).toHaveURL(/billing\.html/);
  await ctx.close();
});

test("closing the menu closes its panels", async ({ browser }) => {
  const ctx = await browser.newContext({ viewport: { width: 390, height: 664 }, hasTouch: true, isMobile: true });
  const page = await ctx.newPage();
  await page.goto("/index.html");
  await page.click("#navBurger");
  const more = page.locator("#navMenu .nav__group:has(> .nav__more) > .nav__more").first();
  await more.click();
  await page.click("#navBurger");
  await expect(more).toHaveAttribute("aria-expanded", "false");
  await ctx.close();
});

// The account pages have a lean bar with no burger and no drawer: their account list still floats.
for (const [width, height] of [[800, 700], [390, 664]]) {
  test(`signed in on an account page at ${width}px: the list floats and the bar keeps its height`, async ({ browser }) => {
    const SITE = `http://127.0.0.1:${Number(process.env.WEB_E2E_PORT) || 4178}`;
    const ctx = await browser.newContext({ viewport: { width, height } });
    const page = await ctx.newPage();
    await page.addInitScript(() => { window.ROGER_BROKER_CHECK = true; });
    await page.route("https://broker.rogerai.fm/**", (route) => route.fulfill({ status: 200, contentType: "application/json",
      headers: { "access-control-allow-origin": SITE, "access-control-allow-credentials": "true" },
      body: JSON.stringify(new URL(route.request().url()).pathname === "/account" ? { github_login: "ada", provider: "github" } : {}) }));
    await page.route("https://avatars.githubusercontent.com/**", (route) => route.abort());
    await page.goto("/billing.html");
    const pill = page.locator(".acctmenu__btn");
    await expect(pill).toBeVisible();
    const bar = () => page.evaluate(() => Math.round(document.getElementById("nav").getBoundingClientRect().height));
    const before = await bar();
    await pill.click();
    await expect(page.locator(".acctmenu__panel")).toBeVisible();
    expect(await bar(), "opening the list does not grow the bar").toBe(before);
    expect(await page.evaluate(() => getComputedStyle(document.querySelector(".acctmenu__panel")).position)).toBe("absolute");
    const top = await page.evaluate(() => Math.round(document.querySelector(".acctmenu__btn").getBoundingClientRect().top));
    expect(top, "the pill stays on the screen").toBeGreaterThanOrEqual(0);
    await ctx.close();
  });
}
