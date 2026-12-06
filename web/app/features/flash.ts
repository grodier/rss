import { announce } from "../../shared/lib/announce";

// A flash (partials/flash.html) is a status, but it arrives with a whole
// page, the one a post redirects to, and screen readers don't reliably read
// out a live region that's already there when the page loads. So init moves
// focus to it, as GOV.UK's notification banner does: a screen reader reads
// it first, and Tab goes on from it. It takes focus without scrolling (it's
// at the top of the column), shows no ring (base.css) and gives up its
// tabindex once focus leaves, so a click on it later doesn't focus it.
//
// Where the page has already put the reader somewhere, focus stays there
// and the flash is said in the page's live region instead: a field with
// autofocus (a form shown again with an error) or the element the URL's
// fragment names (the row an action came from, which the page scrolls to).
export function init(): void {
  const flash = document.querySelector<HTMLElement>("[data-flash]");
  if (!flash) return;
  const target = location.hash.length > 1 && document.getElementById(location.hash.slice(1));
  if (target || document.querySelector("[autofocus]")) {
    announce(flash.textContent ?? "");
    return;
  }
  flash.tabIndex = -1;
  flash.addEventListener("blur", () => flash.removeAttribute("tabindex"), { once: true });
  flash.focus({ preventScroll: true });
}
