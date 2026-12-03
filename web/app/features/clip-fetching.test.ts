import { beforeEach, describe, expect, it, vi } from "vitest";
import { isolate } from "../../shared/test/setup";

isolate();

const waitingPage = `
  <main class="column">
    <article class="reader">
      <div class="reader-status" role="status" data-clip-fetching data-gave-up="This is taking a while. Reload the page to check again, or read it on example.com.">
        <div class="spinner"></div>
        <div><p class="reader-status-lead">Getting this article from example.com…</p>
        <p data-clip-fetching-line>It's usually here in a few seconds.</p></div>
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
  const mod = await import("./clip-fetching");
  mod.init();
  return mod;
};

describe("clip-fetching", () => {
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
    expect(document.querySelector("[data-clip-fetching] .spinner")).not.toBeNull();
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
    expect(document.querySelector("[data-clip-fetching-line]")!.textContent).toBe(
      "This is taking a while. Reload the page to check again, or read it on example.com.",
    );
  });
});
