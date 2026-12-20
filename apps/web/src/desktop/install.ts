// Imported first by the entry point, so the desktop bridge exists before any
// module reads window.neoreadDesktop.
import { installMygoDesktop } from "./mygo-desktop";

installMygoDesktop();
