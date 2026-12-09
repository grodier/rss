import { beforeEach, describe, expect, it, vi } from "vitest";
import { isolate } from "../../shared/test/setup";

isolate();

const waitingPage = `
  <main class="column">
    <article class="reader">
      <div class="reader-status" role="status" data-page-fetching data-gave-up="This is taking a while. Reload the page to check again, or read it on example.com.">
        <div class="spinner"></div>
        <div><p class="reader-status-lead">Getting this article from example.com…</p>
        <p data-page-fetching-line>It's usually here in a few seconds.</p></div>
      </div>
    </article>
  </main>`;
const fullPage = `
  <main class="column">
    <article class="reader">
      <div class="article-body"><p>A summary.</p></div>
      <div class="reader-end" data-page-fetching data-gave-up="This is taking a while. Example Site hasn't sent its page yet.">
        <div class="reader-edge" data-page-fetching-busy><span class="reader-offer reader-offer-busy" aria-hidden="true"><span class="spinner"></span>Loading…</span></div>
        <p class="end-line" role="status" data-page-fetching-line>Getting it from Example Site…</p>
        <div class="end-acts" data-page-fetching-gave-up hidden><a class="btn btn-primary" href="https://example.com/a">Read on Example Site</a><a href="/articles/a1">Check again</a></div>
      </div>
    </article>
  </main>`;
const textPage = `<main class="column"><article class="reader"><div class="article-body"><p>Text.</p></div></article></main>`;

let fetchMock: ReturnType<typeof vi.fn>;
let reload: ReturnType<typeof vi.fn>;
let page: string;

beforeEach(() => {
  vi.useFakeTimers();
  document.body.innerHTML = waitingPage;
  page = waitingPage;
  fetchMock = vi.fn(async () => new Response(page, { status: 200 }));
  vi.stubGlobal("fetch", fetchMock);
  reload = vi.fn();
  vi.stubGlobal("location", { href: "http://localhost/articles/a1", reload, assign: vi.fn() });
});

const setup = async () => {
  const mod = await import("./page-fetching");
  mod.init();
  return mod;
};

describe("page-fetching", () => {
  it("does nothing on a page that isn't waiting", async () => {
    document.body.innerHTML = textPage;
    await setup();
    await vi.advanceTimersByTimeAsync(10_000);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("checks the page every INTERVAL, keeping the message while it's still fetching", async () => {
    const { INTERVAL } = await setup();
    await vi.advanceTimersByTimeAsync(INTERVAL);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0][0]).toBe("http://localhost/articles/a1");
    await vi.advanceTimersByTimeAsync(INTERVAL);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(reload).not.toHaveBeenCalled();
    expect(document.querySelector("[data-page-fetching] .spinner")).not.toBeNull();
  });

  it("reloads once the page has something to show, and stops", async () => {
    const { INTERVAL } = await setup();
    page = textPage;
    await vi.advanceTimersByTimeAsync(INTERVAL);
    expect(reload).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(INTERVAL * 3);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("stops after MAX_POLLS, takes the spinner away and says it's taking a while", async () => {
    const { INTERVAL, MAX_POLLS } = await setup();
    await vi.advanceTimersByTimeAsync(INTERVAL * (MAX_POLLS + 5));
    expect(fetchMock).toHaveBeenCalledTimes(MAX_POLLS);
    expect(reload).not.toHaveBeenCalled();
    expect(document.querySelector(".spinner")).toBeNull();
    expect(document.querySelector("[data-page-fetching-line]")!.textContent).toBe(
      "This is taking a while. Reload the page to check again, or read it on example.com.",
    );
  });

  it("at a full article's end, empties the stand-in and shows Read on and Check again when it stops", async () => {
    document.body.innerHTML = fullPage;
    page = fullPage;
    const { INTERVAL, MAX_POLLS } = await setup();
    const acts = document.querySelector<HTMLElement>("[data-page-fetching-gave-up]")!;
    await vi.advanceTimersByTimeAsync(INTERVAL * 2);
    expect(acts.hidden).toBe(true);
    await vi.advanceTimersByTimeAsync(INTERVAL * MAX_POLLS);
    expect(reload).not.toHaveBeenCalled();
    expect(document.querySelector("[data-page-fetching-busy]")!.childElementCount).toBe(0);
    expect(acts.hidden).toBe(false);
    expect(document.querySelector("[data-page-fetching-line]")!.textContent).toBe(
      "This is taking a while. Example Site hasn't sent its page yet.",
    );
  });
});
