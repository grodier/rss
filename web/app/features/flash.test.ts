import { afterEach, describe, expect, it, vi } from "vitest";
import { isolate, liveRegion } from "../../shared/test/setup";

isolate();

const start = async () => (await import("./flash")).init();
const flash = `<div class="flash" role="status" data-flash>Subscription updated.</div>`;

afterEach(() => {
  location.hash = "";
});

describe("flash", () => {
  it("focuses the flash without scrolling, and gives up its tabindex once focus leaves", async () => {
    document.body.innerHTML = `<main>${flash}<a href="/feeds">My feeds</a></main>`;
    const el = document.querySelector<HTMLElement>("[data-flash]")!;
    const focus = vi.spyOn(el, "focus");
    await start();

    expect(document.activeElement).toBe(el);
    expect(focus).toHaveBeenCalledWith({ preventScroll: true });
    expect(el.getAttribute("tabindex")).toBe("-1");

    document.querySelector<HTMLElement>("a")!.focus();
    expect(el.hasAttribute("tabindex")).toBe(false);
    expect(liveRegion()).toBe("");
  });

  it("does nothing without a flash", async () => {
    document.body.innerHTML = `<main><a href="/feeds">My feeds</a></main>`;
    await start();
    expect(document.activeElement).toBe(document.body);
    expect(document.querySelector("[aria-live]")).toBeNull();
  });

  it.each([
    ["a field has autofocus", `<main>${flash}<input name="name" autofocus></main>`, ""],
    ["the URL names a row", `<main>${flash}<div id="feed-1"></div></main>`, "#feed-1"],
  ])("leaves focus where it is and announces the flash when %s", async (_, body, hash) => {
    vi.useFakeTimers();
    document.body.innerHTML = body;
    location.hash = hash;
    await start();
    vi.runAllTimers();

    const el = document.querySelector("[data-flash]")!;
    expect(document.activeElement).not.toBe(el);
    expect(el.hasAttribute("tabindex")).toBe(false);
    expect(liveRegion()).toBe("Subscription updated.");
  });

  it("focuses the flash when the URL's fragment names nothing on the page", async () => {
    document.body.innerHTML = `<main>${flash}</main>`;
    location.hash = "#gone";
    await start();
    expect(document.activeElement).toBe(document.querySelector("[data-flash]"));
  });
});
