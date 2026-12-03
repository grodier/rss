import { pollSelf } from "../../shared/lib/poll-self";

// INTERVAL is the wait between checks, and MAX_POLLS how many make about
// half a minute.
export const INTERVAL = 2000; // ms
export const MAX_POLLS = 15;

// A clipping's article page while its page is still being fetched
// ([data-clip-fetching], "Getting this article…", #908): check the page
// every INTERVAL while it's visible, and once it no longer says so (the
// text, the description, or "couldn't get"), reload it, so every
// enhancement sets up on what arrived. After MAX_POLLS the spinner goes and
// the line says it's taking a while (data-gave-up), since nothing is
// checking any more; a reload checks again. Without JavaScript, a meta
// refresh in <noscript> reloads the page instead.
export function init(): void {
  const waiting = document.querySelector<HTMLElement>("[data-clip-fetching]");
  if (!waiting) return;
  pollSelf({
    interval: INTERVAL,
    maxPolls: MAX_POLLS,
    onGiveUp: () => {
      waiting.querySelector(".spinner")?.remove();
      const line = waiting.querySelector("[data-clip-fetching-line]");
      if (line && waiting.dataset.gaveUp) line.textContent = waiting.dataset.gaveUp;
    },
    onPage: (doc) => {
      if (doc.querySelector("[data-clip-fetching]")) return false;
      location.reload();
      return true;
    },
  });
}
