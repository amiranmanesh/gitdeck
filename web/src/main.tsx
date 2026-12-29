import { render } from "preact";
import { App } from "./components/App";
import { boot } from "./store";
import "./styles.css";

render(<App />, document.getElementById("app")!);
boot();
