import { pollSelf } from "../../shared/lib/poll-self";

// INTERVAL is the wait between checks, and MAX_POLLS how many make about
// half a minute.
export const INTERVAL = 2000; // ms
export const MAX_POLLS = 15;

// An article page while a page is still being fetched for it, a clipping's
// or a full article asked for ([data-page-fetching], "Getting this
// article…"): check the page every INTERVAL while it's visible, and once it
// no longer says so (the text, the description, or "couldn't get"), reload
// it, so every enhancement sets up
// on what arrived. After MAX_POLLS the spinner goes and the line says it's
// taking a while (data-gave-up), since nothing is checking any more; a
// reload checks again. A full article's wait, at the end of the text, also
// empties its stand-in ([data-page-fetching-busy]) and shows its Read on and
// Check again ([data-page-fetching-gave-up]). Without JavaScript, a meta
// refresh in <noscript> reloads the page instead.
export function init(): void {
  const waiting = document.querySelector<HTMLElement>("[data-page-fetching]");
  if (!waiting) return;
  pollSelf({
    interval: INTERVAL,
    maxPolls: MAX_POLLS,
    onGiveUp: () => {
      waiting.querySelector(".spinner")?.remove();
      waiting.querySelector("[data-page-fetching-busy]")?.replaceChildren();
      waiting.querySelector<HTMLElement>("[data-page-fetching-gave-up]")?.removeAttribute("hidden");
      const line = waiting.querySelector("[data-page-fetching-line]");
      if (line && waiting.dataset.gaveUp) line.textContent = waiting.dataset.gaveUp;
    },
    onPage: (doc) => {
      if (doc.querySelector("[data-page-fetching]")) return false;
      location.reload();
      return true;
    },
  });
}
