// The enhancements of the Settings pages that have any: password fields,
// imports and their progress. Their stylesheet is settings.css, which the
// other pages that manage things share. Every page works without them.
import "../styles/settings.css";
import * as busyForms from "../../shared/lib/busy-forms";
import { localizeTimes } from "../../shared/lib/local-times";
import * as passwordToggle from "../../shared/lib/password-toggle";
import * as backForward from "../features/back-forward";
import * as flash from "../features/flash";
import * as importStatus from "../features/import-status";
import { setupRUM } from "../features/rum";

setupRUM(); // first, so a setup that throws can't stop the page being measured
localizeTimes(document);
backForward.init();
busyForms.init();
importStatus.init();
passwordToggle.init();
// None of these pages has a flash yet, but setting it up here too keeps
// flash.ts in the chunk with announce, which every group that sets up the
// flash loads anyway, rather than a chunk of its own for the reading pages.
flash.init(); // last, so nothing set up after it moves focus
