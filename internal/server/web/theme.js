"use strict";
// Theme names and colours. Runs in <head> so the page never flashes the wrong colours.
const THEMES = [
  ["space", "Deep space", "Navy, stars, orange"], ["neon", "Neon Lights", "Magenta and cyan glow"], ["synthwave", "Synthwave", "Purple, sunset horizon"],
  ["terminal", "Terminal", "Green on black"], ["forest", "Forest", "Northern-light greens"], ["ocean", "Ocean", "Deep teal"],
  ["midnight", "Midnight", "Clean blue dark"], ["dark", "Ember", "Warm charcoal"],
  ["light", "Daylight", "Bright and warm"], ["slate", "Slate", "Cool grey light"], ["sepia", "Paper", "Soft cream"], ["auto", "Auto", "Follows your device"],
];
function applyTheme(t) {
  if (t && t !== "auto") document.documentElement.dataset.theme = t; else delete document.documentElement.dataset.theme;
  try { localStorage.setItem("tether-theme", t); } catch { /* private mode: not remembered */ }
}
(() => { let t = "space"; try { t = localStorage.getItem("tether-theme") || "space"; } catch { /* default */ } applyTheme(THEMES.some(x => x[0] === t) ? t : "space"); })();
