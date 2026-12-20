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
// Xmas Mode: very light canvas snowfall. Off removes it; the choice is kept on this device.
const xmas = (() => {
  let cv, raf = 0, flakes = [];
  const still = matchMedia("(prefers-reduced-motion: reduce)");
  const stop = () => { cancelAnimationFrame(raf); raf = 0; };
  const frame = () => {
    raf = requestAnimationFrame(frame);
    const w = cv.width = innerWidth, h = cv.height = innerHeight, c = cv.getContext("2d");
    c.fillStyle = "#fff"; c.strokeStyle = "rgba(100,130,170,.6)"; c.globalAlpha = .55;
    for (const f of flakes) {
      f.y += f.v; f.x += Math.sin((f.y + f.p) / 40) * .3;
      if (f.y > h + 4) { f.y = -4; f.x = Math.random() * w; }
      c.beginPath(); c.arc(f.x, f.y, f.r, 0, 6.3); c.fill(); c.stroke();
    }
  };
  const go = () => { if (!raf && cv && !document.hidden && !still.matches) raf = requestAnimationFrame(frame); };
  document.addEventListener("visibilitychange", () => document.hidden ? stop() : go());
  return (on) => {
    if (!on) { stop(); if (cv) cv.remove(); cv = null; return; }
    if (cv) return;
    cv = document.createElement("canvas"); cv.id = "xmasSnow"; document.body.appendChild(cv);
    flakes = Array.from({ length: Math.min(45, Math.round(innerWidth / 25)) }, () => ({ x: Math.random() * innerWidth, y: Math.random() * innerHeight, r: 1.5 + Math.random() * 1.8, v: .25 + Math.random() * .45, p: Math.random() * 99 }));
    go();
  };
})();
const xmasOn = () => { try { return localStorage.getItem("tether-xmas") === "1"; } catch { return false; } };
const xmasSet = (on) => { try { localStorage.setItem("tether-xmas", on ? "1" : "0"); } catch { /* not remembered */ } xmas(on); };
addEventListener("DOMContentLoaded", () => xmas(xmasOn()));
