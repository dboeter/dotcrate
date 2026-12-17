import { mount } from "svelte";
import App from "./App.svelte";
import { Client } from "./api/client";
import "./app.css";

// The launch redirect puts the key in the fragment (#k=...), which the
// browser never sends to a server (gui.md, Local security). Move it into sessionStorage and
// take it out of the address bar.
const storageKey = "dotcrate-ui-key";
const match = /^#k=([^&]+)/.exec(location.hash);
if (match?.[1]) {
  sessionStorage.setItem(storageKey, match[1]);
  history.replaceState(null, "", location.pathname + location.search);
}
const key = sessionStorage.getItem(storageKey) ?? "";

const target = document.getElementById("app");
if (!target) throw new Error("no #app element");
mount(App, { target, props: { client: key ? new Client({ key }) : null } });
