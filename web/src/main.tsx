import { render } from "preact";
import { App } from "./components/App";
import { addFolder } from "./components/Sidebar";
import { boot } from "./store";
import "./styles.css";

// Hook for the native shell's "Add Folder…" menu item.
(window as any).__gitdeck.addFolder = addFolder;

render(<App />, document.getElementById("app")!);
boot();
