// A held email's page on Settings › Newsletters (#833), which reads like an
// article: its stylesheet is held.css, by the group's name. Confirm's ping
// is the browser's own (Firefox sends none; a confirmation also gets done
// when its newsletter arrives, or when it's dismissed). Every page works
// without this.
import { localizeTimes } from "../../shared/lib/local-times";
import { setupRUM } from "../features/rum";

setupRUM();
localizeTimes(document);
