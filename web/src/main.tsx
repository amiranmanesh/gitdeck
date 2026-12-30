import { render } from "preact";
import { App } from "./components/App";
import { openSettings } from "./accounts";
import { addFolder } from "./components/Sidebar";
import { boot } from "./store";
import "./styles.css";

// Hook for the native shell's "Add Folder…" menu item.
(window as any).__gitdeck.addFolder = addFolder;
// … and for its "Settings…" item.
(window as any).__gitdeck.openSettings = openSettings;

render(<App />, document.getElementById("app")!);
boot();
