// The pages that manage things (Settings, My feeds, tags) and have no
// enhancement of their own beyond My feeds' search, its clear button,
// dates and kinds' tabs, a shared timeline's Copy buttons and the flash
// (those with password fields or imports are account's). Their stylesheet is
// settings.css, by the group's name. Every page works without this.
import { localizeTimes } from "../../shared/lib/local-times";
import { init as initSearchClear } from "../../shared/lib/search-clear";
import { init as initCopyField } from "../features/copy-field";
import { init as initFeedsFilter } from "../features/feeds-filter";
import * as flash from "../features/flash";
import { setupRUM } from "../features/rum";
import * as timelineTabs from "../features/timeline-tabs";

setupRUM();
localizeTimes(document);
initSearchClear();
initFeedsFilter();
initCopyField();
timelineTabs.init();
flash.init(); // last, so nothing set up after it moves focus
