"use strict";
// A small one-shot animation beside each page heading (style in heading-anim.css, theme colours only).
// setNav(id) calls headingAnim(id); the icon is added to the heading once the page has drawn it and replays on every navigation.
// Add a page = add one entry to HEAD_ANIM (page id from NAV_TABS/MENU -> inner SVG on a 48x48 box). The resting drawing is the final pose.
// Classes: ac/ok/wn/bd/mu = stroke colour, fa/fo/fw = fill, fc = card fill; pop/drop/rise/fade/draw/... = the motions in the css (--d = delay).
const HEAD_ANIM = {
  // a lamp whose beam stutters on, then a little pawn is lit
  overview: `<path class="glow flick" d="M21 12h6l12 28H9z" style="--d:.2s"/><ellipse class="fa flick" cx="24" cy="41" rx="14" ry="3" style="--d:.2s;fill-opacity:.4"/>
    <rect class="fc" x="17" y="4" width="14" height="8" rx="2"/><circle class="fa flick" cx="24" cy="12" r="2.2" style="--d:.2s"/>
    <circle class="ac fade" cx="24" cy="32" r="3" style="--d:1.5s"/><path class="ac fade" d="M24 35v4" style="--d:1.5s"/>`,
  // desktop and server slide in, smack, settle side by side, lights on
  machines: `<g class="smackl"><rect class="fc" x="3" y="10" width="19" height="14" rx="2"/><path d="M12.5 24v6M7 30h11"/><circle class="fo fade" cx="12.5" cy="17" r="2" style="--d:1.4s"/></g>
    <g class="smackr"><rect class="fc" x="28" y="8" width="16" height="30" rx="2"/><path d="M32 15h8M32 21h8"/><circle class="fo fade" cx="36" cy="31" r="2" style="--d:1.5s"/></g>
    <path class="wn burst gone" d="M25 22v-6M25 22v6M25 22l-5-5M25 22l5-5M25 22l-6 0M25 22l6 0"/>`,
  // drives stack up
  storage: [32, 21, 10].map((y, i) => `<g class="drop" style="--d:${i * .45}s"><rect class="fc" x="7" y="${y}" width="34" height="8" rx="2"/><path class="mu" d="M12 ${y + 4}h12"/><circle class="fo fade" cx="35" cy="${y + 4}" r="1.8" style="--d:${1.5 + i * .15}s"/></g>`).join(""),
  // a hub links up its neighbours
  network: `<path class="ac draw" pathLength="1" d="M24 24L10 10" style="--d:.1s"/><path class="ac draw" pathLength="1" d="M24 24L38 10" style="--d:.3s"/><path class="ac draw" pathLength="1" d="M24 24L10 38" style="--d:.5s"/><path class="ac draw" pathLength="1" d="M24 24L38 38" style="--d:.7s"/>
    <circle class="fc" cx="10" cy="10" r="4.5"/><circle class="fc pop" cx="38" cy="10" r="4.5" style="--d:.6s"/><circle class="fc pop" cx="10" cy="38" r="4.5" style="--d:.8s"/><circle class="fc pop" cx="38" cy="38" r="4.5" style="--d:1s"/>
    <circle class="fa pop" cx="24" cy="24" r="6" style="--d:0s"/>`,
  // a parcel parachutes in, the chute folds away, a tick pops up
  updates: `<g class="chute gone"><path class="ac" d="M10 16a14 10 0 0 1 28 0z"/><path class="mu" d="M12 16l9 14M36 16l-9 14M24 16v14"/></g>
    <g class="land"><rect class="fc" x="11" y="26" width="26" height="16" rx="2"/><path d="M11 32h26M24 26v6"/></g>
    <circle class="fo pop" cx="38" cy="14" r="7" style="--d:1.5s"/><path class="pop" d="M35 14l2.5 2.5 4-5" style="--d:1.6s;stroke:var(--card)"/>`,
  // virtual machines fill up a host
  hypervisors: `<rect class="fc" x="5" y="6" width="38" height="36" rx="3"/>
    ${[[11, 12], [26, 12], [11, 26], [26, 26]].map(([x, y], i) => `<rect class="ac pop" x="${x}" y="${y}" width="11" height="10" rx="2" style="--d:${.2 + i * .3}s"/>`).join("")}`,
  // a shield is drawn, a tick lands inside it
  backups: `<path class="fc ac draw" pathLength="1" d="M24 5l16 6v10c0 10-7 17-16 21-9-4-16-11-16-21V11z" style="--t:.8s"/><path class="ok draw" pathLength="1" d="M16 24l6 6 11-12" style="--d:.9s;--t:.5s"/>`,
  // a book opens and its lines are written
  kb: `<rect class="fc" x="24" y="8" width="19" height="30" rx="2"/><g class="unfold"><rect class="fc" x="5" y="8" width="19" height="30" rx="2"/>
    <path class="mu draw" pathLength="1" d="M10 16h9M10 22h9M10 28h6" style="--d:.8s"/></g>
    <path class="ac draw" pathLength="1" d="M29 16h9M29 22h9M29 28h6" style="--d:1s"/><path class="ac" d="M24 8v30"/>`,
  // two chain links slide together and snap shut
  links: `<g class="smackl"><rect class="ac fc" x="3" y="16" width="24" height="16" rx="8"/></g><g class="smackr"><rect class="fc" x="21" y="16" width="24" height="16" rx="8"/></g>
    <path class="wn burst gone" d="M24 9v-5M17 10l-3-3M31 10l3-3M24 39v5M17 38l-3 3M31 38l3 3"/>`,
  // a bell rings
  alerts: `<path class="wn fade" d="M8 18q-3 6 0 12M40 18q3 6 0 12" style="--d:.5s"/><g class="wob"><path class="wn fc" d="M12 34c3-3 3-8 3-12a9 9 0 0 1 18 0c0 4 0 9 3 12z"/><path class="wn" d="M24 8V5M20 38a4 4 0 0 0 8 0"/></g>`,
  // a gear spins into place
  automations: `<g class="spin"><circle class="fc" cx="24" cy="24" r="11"/><circle class="ac" cx="24" cy="24" r="4.5"/>
    ${[0, 1, 2, 3, 4, 5, 6, 7].map(i => { const t = i * Math.PI / 4, c = Math.cos(t), n = Math.sin(t); return `<path d="M${(24 + 11 * c).toFixed(1)} ${(24 + 11 * n).toFixed(1)}L${(24 + 17 * c).toFixed(1)} ${(24 + 17 * n).toFixed(1)}" style="stroke-width:5"/>`; }).join("")}</g>`,
  // a prompt is typed, the cursor blinks
  scripts: `<rect class="fc" x="4" y="8" width="40" height="32" rx="3"/><path class="mu" d="M4 15h40"/>
    <path class="ac draw" pathLength="1" d="M11 22l5 4-5 4" style="--d:.3s;--t:.4s"/><path class="draw" pathLength="1" d="M21 31h6" style="--d:.8s;--t:.3s"/>
    <path class="ok blink" d="M30 31h6" style="--d:1.2s"/>`,
  // a magnifier checks the lines of a log
  audit: `<rect class="fc" x="7" y="5" width="28" height="38" rx="2"/><path class="mu draw" pathLength="1" d="M12 13h17M12 20h17M12 27h11M12 34h8" style="--d:.1s;--t:.9s"/>
    <g class="sweep"><circle class="fc ac" cx="31" cy="27" r="7"/><path class="ac" d="M36 32l7 7"/></g>`,
  // a key slides in and turns
  tokens: `<g class="turn"><circle class="ac" cx="14" cy="24" r="7"/><circle class="fa" cx="14" cy="24" r="2"/><path d="M21 24h20M35 24v6M40 24v4"/></g>`,
  // the padlock shackle snaps shut
  credentials: `<path class="drop" d="M16 22v-6a8 8 0 0 1 16 0v6" style="--d:0s"/><rect class="fc" x="10" y="22" width="28" height="20" rx="3"/><circle class="ac" cx="24" cy="31" r="2.5"/><path class="ac" d="M24 33v4"/>
    <path class="ok fade gone" d="M16 6l-2-3M32 6l2-3M24 4V1" style="--d:.55s"/>`,
  // sliders settle on their values
  settings: [[14, 30, "-18px"], [24, 16, "16px"], [34, 28, "-10px"]].map(([y, x, f], i) => `<path class="mu" d="M6 ${y}h36"/><circle class="fc ac slide" cx="${x}" cy="${y}" r="4" style="--x:${f};--d:${i * .25}s"/>`).join(""),
  // the new password is typed, dot by dot
  password: `<rect class="fc" x="3" y="14" width="42" height="20" rx="4"/>
    ${[12, 21, 30].map((x, i) => `<circle class="fa pop" cx="${x}" cy="24" r="2.5" style="--d:${.3 + i * .35}s"/>`).join("")}<path class="ok blink" d="M37 19v10" style="--d:1.4s"/>`,
};

(() => {
  const app = document.getElementById("app");
  let want = null, since = 0, shown = null; // page waiting for its heading; the page whose icon is already played
  const draw = id => `<span class="hanim" aria-hidden="true"><svg viewBox="0 0 48 48" focusable="false">${HEAD_ANIM[id]}</svg></span>`;
  function attach() {
    const id = want || shown;
    if (!id || !HEAD_ANIM[id]) return;
    const hd = app.querySelector(".bar-row > strong, .bar-row > h2, .login h2"); // pageHead() draws an h2 (since 0.2.13 the selector only knew strong)
    if (!hd || hd.querySelector(".hanim")) return;
    hd.querySelector(":scope > img.ic")?.remove(); // the animation replaces the still icon
    hd.insertAdjacentHTML("afterbegin", draw(id));
    // a heading redrawn later by a live refresh keeps the final pose instead of replaying
    if (want) { hd.firstChild.classList.add("play"); shown = want; want = null; }
  }
  const mo = new MutationObserver(() => { if (want && Date.now() - since > 8000) want = null; attach(); });
  mo.observe(app, { childList: true, subtree: true });
  window.headingAnim = id => { want = id; shown = null; since = Date.now(); }; // the page's own redraw then adds the icon
})();
