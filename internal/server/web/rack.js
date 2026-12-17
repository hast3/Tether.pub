"use strict";
// Rack diagram: turns a Rackwright .rack.json into static SVG text (no live data yet).
// Hand-ported from Rackwright's Plate.tsx and route.ts. Faceplates are GENERIC by device type:
// no brand art ever ships, so a Dell/UniFi/Synology plate in the file is drawn as a plain server/switch/AP.
// Rack.svg(doc, face, logical) -> SVG string. Names are escaped; nothing from the file is parsed as markup.
const Rack = (() => {
  const UH = 26, RW = 480, RAIL = 24, HDR = 46, PADB = 10, AP_D = 64, LANE = 5, MAX_DUCT = 12, MAX_TRAY = 14, UNSUP = 90;
  const PORT_COLORS = { RJ45: "#6aa84f", SFP: "#e69138", "SFP+": "#f1c232", QSFP: "#cc4125", "Fiber LC": "#3d85c6", Power: "#555a62", Console: "#7a8fa6", Mgmt: "#8e7cc3", Other: "#888" };
  const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  const num = (v, d = 0) => (Number.isFinite(+v) ? +v : d);
  const color = (c, d) => (/^#[0-9a-f]{6}$/i.test(c || "") ? c : d); // only #rrggbb gets into an attribute
  const lum = h => { const m = /^#?([0-9a-f]{6})/i.exec(h || ""); if (!m) return 0.5; const n = parseInt(m[1], 16); return (0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255; };
  const fgFor = h => (lum(h) > 0.6 ? "#111111" : "#ffffff");
  const shade = (h, d) => { const m = /^#?([0-9a-f]{6})/i.exec(h || ""); if (!m) return h; const n = parseInt(m[1], 16); return "#" + [n >> 16, (n >> 8) & 255, n & 255].map(v => Math.max(0, Math.min(255, v + d)).toString(16).padStart(2, "0")).join(""); };
  const clip = (s, w, cw) => { s = String(s ?? ""); const n = Math.max(3, Math.floor(w / cw)); return s.length > n ? s.slice(0, n - 1) + "…" : s; };

  // ---- generic plate by device type: ignores any brand in the file ----
  function generic(d) {
    const p = d.plate || {}, k = p.k || "", st = p.style || "", ty = String(d.type || "").toLowerCase();
    if (["dell", "syn_rack", "syn_desk"].includes(k) || /server|storage|nas/.test(ty)) return { st: "srv", bays: num(p.bays), brows: num(p.brows, 1), size: p.size };
    if (k === "uap" || st === "ap" || /wireless|access point/.test(ty)) return { st: "ap", body: "#f2f4f6", bc: "#2a6fdb", lab: "#23262b" };
    if (st === "ups" || /ups/.test(ty) || st === "bp") return { st: st === "bp" ? "bp" : "ups", body: "#222428", bc: "#3ddc5b", lab: "#e6e8eb" };
    if (st === "pdu" || /pdu/.test(ty)) return { st: "pdu", body: "#222428", bc: "#3ddc5b", lab: "#e6e8eb" };
    if (["unifi", "udr"].includes(k) || ["sw", "fw"].includes(st) || /switch|router|firewall|gateway/.test(ty)) return { st: "sw", body: "#2b2e33", bc: "#3b6ea8", lab: "#e6e8eb" };
    return null;
  }
  const blobShape = d => (d.rack == null && String(d.type).toLowerCase() === "wireless" && generic(d)?.st === "ap"
    ? (/nanohd|mr4|mr5|ruckus|r[3-7]\d0|9120|ap-5/i.test(`${d.model} ${d.name}`) ? "squircle" : "disc") : "rect");

  // ---- geometry (port of route.ts / geom.rs) ----
  const rackRect = r => ({ l: r.x, t: r.y, r: r.x + RW + 2 * RAIL, b: r.y + HDR + r.u * UH + PADB });
  function devRect(doc, d) {
    const blob = blobShape(d) !== "rect", w = blob ? AP_D : d.half ? RW / 2 : RW, size = Math.max(num(d.u_size), 1);
    const r = d.rack != null ? doc.racks.find(x => x.id === d.rack) : null;
    if (r) {
      const top = r.y + HDR + (r.u - (d.u + num(d.u_size) - 1)) * UH, left = r.x + RAIL + (d.half && d.side === 1 ? RW / 2 : 0);
      return { l: left, t: top, r: left + w, b: top + size * UH };
    }
    return { l: num(d.fx), t: num(d.fy), r: num(d.fx) + w, b: num(d.fy) + (blob ? AP_D : size * UH) };
  }
  const container = (doc, d) => { const r = d.rack != null ? doc.racks.find(x => x.id === d.rack) : null; return r ? rackRect(r) : devRect(doc, d); };

  function portGeom(doc, d) {
    const ports = d.ports || [], n = ports.length;
    if (!n) return [];
    const rc = devRect(doc, d), g = generic(d);
    if (blobShape(d) !== "rect") { const c = (rc.l + rc.r) / 2; return ports.map((p, i) => [p.id, { x: c + (i - (n - 1) / 2) * 12, y: rc.b - 17, s: 10 }]); }
    const w = rc.r - rc.l, h = rc.b - rc.t;
    const rows = Math.min(n, d.rows > 0 ? d.rows : Math.max(num(d.u_size) * 2, 1)), cols = Math.floor((n + rows - 1) / rows), labw = Math.min(w * 0.3, 150);
    let cell, x0;
    if (g && g.st !== "sw") { cell = Math.min((h - 4) / rows, 14); x0 = rc.r - 8 - cols * cell; }
    else { const area = w - labw - 12; cell = Math.min(area / cols, (h - 4) / rows, 22); x0 = rc.l + labw + 6 + (area - cols * cell) / 2; }
    const y0 = rc.t + (h - rows * cell) / 2, s = Math.max(cell - 3, 4);
    return ports.map((p, i) => [p.id, { x: x0 + Math.floor(i / rows) * cell + cell / 2, y: y0 + (i % rows) * cell + cell / 2, s }]);
  }

  const levels = items => { // greedy interval colouring: overlapping items sharing a key get different lanes
    const out = items.map(() => 0), by = new Map();
    items.forEach(([k, lo, hi], n) => { if (!by.has(k)) by.set(k, []); by.get(k).push([lo, hi, n]); });
    for (const lst of by.values()) {
      lst.sort((a, b) => a[0] - b[0] || a[1] - b[1] || a[2] - b[2]);
      const ends = [];
      for (const [lo, hi, n] of lst) { const lv = ends.findIndex(e => lo > e + LANE); if (lv >= 0) { ends[lv] = hi; out[n] = lv; } else { ends.push(hi); out[n] = ends.length - 1; } }
    }
    return out;
  };
  const visible = (d, face) => d.rack == null || (d.face || "front") === face || d.face === "both";
  const contKey = c => `${c.l.toFixed(0)},${c.t.toFixed(0)}`;
  const ductKey = (c, right) => `${right}:${Math.round((right ? c.r : c.l) / 6)}`;

  function routeAll(doc, face) {
    const cx = c => (c.l + c.r) / 2, pidx = new Map();
    doc.devices.forEach((d, di) => portGeom(doc, d).forEach(([pid, pp]) => pidx.set(pid, [pp, di])));
    let top = Math.min(...doc.racks.map(r => rackRect(r).t)); if (!isFinite(top)) top = 0;
    const mgrs = new Map();
    for (const d of doc.devices) if (d.rack != null && d.type === "Cable manager" && visible(d, face)) { const q = devRect(doc, d); if (!mgrs.has(d.rack)) mgrs.set(d.rack, []); mgrs.get(d.rack).push((q.t + q.b) / 2); }
    const jobs = [];
    for (const c of doc.cables) {
      const A = pidx.get(c.a), B = pidx.get(c.b);
      if (!A || !B || !visible(doc.devices[A[1]], face) || !visible(doc.devices[B[1]], face)) continue;
      const mk = (pp, di) => {
        const d = doc.devices[di], q = devRect(doc, d), ms = d.rack != null ? mgrs.get(d.rack) : null;
        let near;
        if (ms) for (const m of ms) if (Math.abs(m - pp.y) <= 3 * UH && !(q.t < m && m < q.b) && (near === undefined || Math.abs(m - pp.y) < Math.abs(near - pp.y))) near = m;
        let seam, dir, mgr;
        if (near !== undefined) { seam = near; dir = 0; mgr = true; } else if (pp.y - q.t <= q.b - pp.y) { seam = q.t; dir = -1; mgr = false; } else { seam = q.b; dir = 1; mgr = false; }
        return { px: pp.x, py: pp.y, di, seam, dir, cont: container(doc, d), mgr };
      };
      const a = mk(A[0], A[1]), b = mk(B[0], B[1]), same = contKey(a.cont) === contKey(b.cont);
      const mode = same && Math.abs(a.seam - b.seam) < 2.5 ? 0 : same ? 1 : 2, cxa = cx(a.cont), cxb = cx(b.cont);
      let ra, rb;
      if (mode === 1) ra = rb = (a.px + b.px) / 2 >= cxa; else { ra = cxb >= cxa; rb = cxa > cxb; }
      jobs.push({ cable: c.id, a, b, mode, ra, rb, xa: 0, xb: 0, ty: 0, ga: 0, gb: 0, ha: 0, hb: 0, jxA: 0, jxB: 0 });
    }
    const groups = new Map();
    jobs.forEach((j, n) => { for (const [isA, e] of [[true, j.a], [false, j.b]]) { const k = `${e.di}:${Math.round(e.px)}:${e.dir}`; if (!groups.has(k)) groups.set(k, []); groups.get(k).push([n, isA, Math.abs(e.py - e.seam)]); } });
    for (const g of groups.values()) { if (g.length < 2) continue; g.sort((x, y) => y[2] - x[2]); g.forEach(([n, isA], i) => { const off = (i - (g.length - 1) / 2) * 3; if (isA) jobs[n].jxA = off; else jobs[n].jxB = off; }); }
    const gi = [];
    for (const j of jobs) {
      if (j.mode === 0) continue;
      const far = j.mode === 2 ? top : j.b.seam;
      j.ga = gi.length; gi.push([ductKey(j.a.cont, j.ra), Math.min(j.a.seam, far), Math.max(j.a.seam, far)]);
      if (j.mode === 2) { j.gb = gi.length; gi.push([ductKey(j.b.cont, j.rb), Math.min(j.b.seam, top), Math.max(j.b.seam, top)]); }
    }
    const glv = levels(gi), tlv = levels(jobs.filter(j => j.mode === 2).map(j => ["t", Math.min(j.a.px, j.b.px), Math.max(j.a.px, j.b.px)]));
    let tn = 0;
    const gx = (c, right, lv) => { const l = Math.min(lv, MAX_DUCT - 1); return right ? c.r + 8 + l * LANE : c.l - 8 - l * LANE; };
    for (const j of jobs) {
      if (j.mode === 0) continue;
      j.xa = gx(j.a.cont, j.ra, glv[j.ga]);
      if (j.mode === 2) { j.xb = gx(j.b.cont, j.rb, glv[j.gb]); j.ty = top - 18 - Math.min(tlv[tn], MAX_TRAY - 1) * LANE; tn++; } else j.xb = j.xa;
    }
    const hi = [], key = e => `${contKey(e.cont)}${Math.round(e.seam)}${e.dir}`;
    for (const j of jobs) {
      j.ha = hi.length;
      if (j.mode === 0) hi.push([key(j.a), Math.min(j.a.px, j.b.px) - 2, Math.max(j.a.px, j.b.px) + 2]);
      else { hi.push([key(j.a), Math.min(j.a.px, j.xa), Math.max(j.a.px, j.xa)]); j.hb = hi.length; hi.push([key(j.b), Math.min(j.b.px, j.xb), Math.max(j.b.px, j.xb)]); }
    }
    const hlv = levels(hi), off = (level, d) => (d === 0 ? Math.floor((level + 1) / 2) * LANE * (level % 2 === 1 ? 1 : -1) : d * (4 + LANE * (level % 8)));
    return jobs.map(j => {
      const { a, b } = j, ax = a.px + j.jxA, bx = b.px + j.jxB, sa = a.seam + off(hlv[j.ha], a.dir);
      const p = [[a.px, a.py], [ax, a.py], [ax, sa]];
      if (j.mode === 0) p.push([bx, sa], [bx, b.py], [b.px, b.py]);
      else {
        const sb = b.seam + off(hlv[j.hb], b.dir);
        p.push([j.xa, sa]);
        if (j.mode === 2) p.push([j.xa, j.ty], [j.xb, j.ty], [j.xb, sb]); else p.push([j.xa, sb]);
        p.push([bx, sb], [bx, b.py], [b.px, b.py]);
      }
      const q = []; // drop zero-length and collinear points
      for (const pt of p) {
        const l = q[q.length - 1];
        if (l && Math.abs(l[0] - pt[0]) < 0.01 && Math.abs(l[1] - pt[1]) < 0.01) continue;
        while (q.length >= 2) { const m = q[q.length - 1], ll = q[q.length - 2]; if ((Math.abs(ll[0] - m[0]) < 0.01 && Math.abs(m[0] - pt[0]) < 0.01) || (Math.abs(ll[1] - m[1]) < 0.01 && Math.abs(m[1] - pt[1]) < 0.01)) q.pop(); else break; }
        q.push(pt);
      }
      const dirOf = e => (e.dir !== 0 ? e.dir : e.seam >= e.py ? 1 : -1);
      return { cable: j.cable, pts: q, dir_a: dirOf(a), dir_b: dirOf(b) };
    });
  }

  // ---- drawing ----
  function plate(d, g, l, t, r, b, pg, rear) {
    const h = b - t, out = [], pl = Math.min(...pg.map(([cx, , s]) => cx - s / 2), r - 8) - 6;
    const rc = (x0, y0, x1, y1, fill, o = "none") => out.push(`<rect x="${x0}" y="${y0}" width="${Math.max(0, x1 - x0)}" height="${Math.max(0, y1 - y0)}" fill="${fill}" stroke="${o}" stroke-width=".8"/>`);
    const ov = (cx, cy, rad, fill, o = "none") => out.push(`<circle cx="${cx}" cy="${cy}" r="${rad}" fill="${fill}" stroke="${o}" stroke-width=".8"/>`);
    const ln = (x0, y0, x1, y1, c) => out.push(`<line x1="${x0}" y1="${y0}" x2="${x1}" y2="${y1}" stroke="${c}" stroke-width=".8"/>`);
    const tx = (x, y, s, size, fill, bold, anchor = "w") => {
      const lines = s.split("\n");
      out.push(`<text x="${x}" y="${y - (lines.length - 1) * size * 0.6}" fill="${fill}" font-size="${size * 1.3}" font-weight="${bold ? 700 : 400}" text-anchor="${anchor === "w" ? "start" : anchor === "e" ? "end" : "middle"}" dominant-baseline="central" pointer-events="none">${lines.map((s2, i) => `<tspan x="${x}" dy="${i ? size * 1.3 : 0}">${esc(s2)}</tspan>`).join("")}</text>`);
    };
    const vents = (x0, y0, x1, y1, fill, step = 5) => { for (let x = x0; x < x1; x += step) ln(x, y0, x, y1, fill); };
    const done = (lx, labw, fg) => ({ nodes: out.join(""), lx, labw, fg });
    const psus = (d.ports || []).filter(q => q.type === "Power").length || 1;
    const rearServer = () => {
      rc(l + 1, t + 1, r - 1, b - 1, "#2c2e33", "#4a4e54");
      const ph = h > 30 ? (h - 6) / psus : h - 6;
      for (let i = 0; i < psus; i++) {
        let x0, y0, x1, y1;
        if (h > 30) { x0 = l + 4; y0 = t + 3 + i * ph; x1 = l + 64; y1 = t + 3 + (i + 1) * ph - 2; } else { x0 = l + 4 + i * 62; y0 = t + 3; x1 = l + 62 + i * 62; y1 = b - 3; }
        rc(x0, y0, x1, y1, "#1a1b1e", "#6b717a"); ov(x0 + 9, (y0 + y1) / 2, 3, "#3ddc5b"); vents(x0 + 18, y0 + 4, x1 - 4, y1 - 4, "#33363b", 3);
      }
      const x0 = l + (h > 30 ? 68 : 4 + psus * 62 + 4), slots = Math.max(1, Math.floor((pl - 8 - x0) / 60)), sw = (pl - 8 - x0) / slots;
      for (let i = 0; i < slots; i++) { rc(x0 + i * sw + 1, t + 4, x0 + (i + 1) * sw - 1, b - 4, "#202226", "#454950"); rc(x0 + i * sw + 4, t + 7, x0 + (i + 1) * sw - 4, t + 10, "#0c0d0f"); vents(x0 + i * sw + 4, t + 14, x0 + (i + 1) * sw - 4, b - 8, "#2e3136", 3); }
    };
    if (g.st === "srv") {
      if (rear) { rearServer(); return done(l + 6, 54, "#e6e8eb"); }
      rc(l + 1, t + 1, l + 31, b - 1, "#34373c", "#4a4e54"); ov(l + 15, t + h * 0.3, 4.5, "#14151a", "#c9ced4"); ov(l + 15, t + h * 0.3, 1.5, "#3ddc5b"); ov(l + 9, t + h * 0.62, 1.6, "#4aa3ff"); ov(l + 21, t + h * 0.62, 1.6, "#ffb020");
      if (g.bays > 0) {
        const x0 = l + 156, x1 = pl - 4, cnt = g.bays, rows = g.brows || 1, cols = Math.ceil(cnt / rows), gp = 2, bw = (x1 - x0 - gp * (cols - 1)) / cols, bh = (h - 10 - gp * (rows - 1)) / rows;
        rc(x0 - 3, t + 3, x1 + 3, b - 3, "#0c0d0f", "#3a3d42");
        for (let i = 0; i < cnt; i++) {
          const cx = x0 + (i % cols) * (bw + gp), cy = t + 5 + Math.floor(i / cols) * (bh + gp);
          rc(cx, cy, cx + bw, cy + bh, "#24262a", "#5b6068"); rc(cx + 2, cy + 2, cx + bw - 2, cy + bh - 2, "#17181b", "#2f3237");
          if (g.size === "2.5" && bh > 18) rc(cx + 3, cy + bh - 6, cx + bw - 3, cy + bh - 3, "#6b717a"); else if (bw >= 18) { ov(cx + 4, cy + 4, 1.4, "#3ddc5b"); ln(cx + 8, cy + bh / 2, cx + bw - 4, cy + bh / 2, "#3d4046"); }
        }
      } else vents(l + 40, t + 6, pl - 6, b - 6, "#2d3035", 4);
      return done(l + 34, 120, "#e6e8eb");
    }
    const body = g.body, bc = g.bc, lab = g.lab, dark = lum(body) < 0.43, edge = dark ? "#4a4e54" : "#9aa0a6", back = dark ? "#0b0c0e" : "#14161a", cy = t + h / 2, side = shade(body, dark ? 25 : -25);
    rc(l + 1, t + 1, r - 1, b - 1, body, edge); rc(l + 1, b - 4, r - 1, b - 1, bc); rc(l + 1, t + 1, l + 5, b - 1, side); rc(r - 5, t + 1, r - 1, b - 1, side);
    if (g.st === "sw") {
      const room = pl - l - 12;
      if (!rear) { rc(pl, t + 3, r - 3, b - 4, back, "#3a3d42"); if (h >= 30) ov(l + 11, b - 8, 1.6, "#3ddc5b"); return done(l + 10, Math.max(50, room), lab); }
      rc(l + 10, t + 4, l + 54, b - 4, "#15171a", "#5b6068"); rc(l + 15, t + 8, l + 49, b - 8, "#0c0d0f"); ov(l + 32, cy, 2.4, "#3ddc5b");
      vents(l + 64, t + 6, Math.max(l + 66, pl - 40), b - 8, shade(body, dark ? 30 : -35), 4);
      for (const fx of [pl - 28, pl - 10]) if (fx - 7 > l + 66) { ov(fx, cy, 6.5, shade(body, dark ? 20 : -25), "#555a62"); ov(fx, cy, 2, "#555a62"); }
      rc(pl, t + 3, r - 3, b - 4, back, "#3a3d42");
      return done(l + 10, Math.max(50, room - 10), lab);
    }
    if (g.st === "ap") { if (!rear) { ov(l + 15, cy, 9.5, "#ffffff", "#9aa0a6"); ov(l + 15, cy, 6.5, body, bc); ov(l + 15, cy, 2, bc); } else { ov(l + 15, cy, 9.5, shade(body, -20), "#8b9097"); } return done(l + 30, 150, lab); }
    if (g.st === "ups" || g.st === "bp") {
      if (!rear) {
        const x1 = pl - 6, x0 = l + 118;
        if (g.st === "ups") { rc(x0, t + 8, x0 + 62, t + Math.min(h - 22, 36), "#0b1a14", "#6b717a"); ln(x0 + 5, t + 15, x0 + 40, t + 15, bc); for (let i = 0; i < 4; i++) ov(x0 + 8 + i * 15, b - 11, 3, "#17181b", "#6b717a"); vents(x0 + 72, t + 8, x1, b - 8, "#33363b", 4); }
        else { rc(x0, cy - 11, x0 + 34, cy + 11, "#17181b", "#6b717a"); rc(x0 + 4, cy - 7, x0 + 24, cy + 7, bc); tx(x0 + 48, cy, "BATTERY PACK", 6.5, "#9aa0a6", true); vents(x0 + 130, t + 8, x1, b - 8, "#33363b", 4); }
        ov(l + 11, t + 9, 2, "#3ddc5b"); return done(l + 10, 100, lab);
      }
      for (let i = 0; i < 2; i++) { ov(l + 74 + i * 30, cy, h > 40 ? 11 : 9, "#1a1b1e", "#555a62"); ov(l + 74 + i * 30, cy, 3, "#555a62"); }
      rc(l + 130, t + 8, l + 160, t + 8 + Math.min(20, h - 16), "#15171a", "#6b717a"); rc(l + 168, t + 8, l + 202, b - 8, "#15171a", "#6b717a"); tx(l + 222, cy, "REAR", 6, "#9aa0a6", true, "center");
      return done(l + 8, 50, lab);
    }
    // pdu
    if (!rear) { rc(l + 130, cy - 7, l + 168, cy + 7, "#0b1a14", "#6b717a"); ln(l + 135, cy, l + 160, cy, bc); vents(l + 178, t + 7, pl - 8, b - 7, "#33363b", 4); return done(l + 10, 110, lab); }
    rc(pl, t + 3, r - 3, b - 4, back, "#3a3d42"); rc(l + 10, cy - 7, l + 56, cy + 7, "#111214", "#6b717a"); tx(l + 33, cy, "INPUT", 5.5, "#9aa0a6", true, "center");
    return done(l + 10, 100, lab);
  }

  function port(p, cx, cy, s, cable, typeColor) {
    const h = s / 2, typ = p.type, stroke = "#5a5f67", sw = 0.9;
    const R = (x0, y0, x1, y1, fill, o = "none", w = 0.8) => `<rect x="${x0}" y="${y0}" width="${x1 - x0}" height="${y1 - y0}" fill="${fill}" stroke="${o}" stroke-width="${w}"/>`;
    let body;
    if (typ === "RJ45" || typ === "Mgmt") {
      const lit = !!cable;
      body = R(cx - h, cy - h * 0.9, cx + h, cy + h * 0.95, "#2b2e33", stroke, sw) + R(cx - h * 0.72, cy - h * 0.55, cx + h * 0.72, cy + h * 0.75, cable || "#08090a", "#000") + R(cx - h * 0.35, cy + h * 0.45, cx + h * 0.35, cy + h * 0.95, "#2b2e33")
        + (s >= 11 ? [-3, -1, 1, 3].map(i => `<line x1="${cx + i * h * 0.17}" y1="${cy - h * 0.5}" x2="${cx + i * h * 0.17}" y2="${cy - h * 0.1}" stroke="#c9a227" stroke-width=".7"/>`).join("") : "")
        + (s >= 14 ? R(cx - h * 0.62 - 1.4, cy - h * 0.86, cx - h * 0.62 + 1.4, cy - h * 0.64, lit ? "#3ddc61" : "#1d3a25") + R(cx + h * 0.62 - 1.4, cy - h * 0.86, cx + h * 0.62 + 1.4, cy - h * 0.64, lit ? "#ffb21e" : "#3d2f12") : "");
    } else if (typ === "SFP" || typ === "SFP+" || typ === "QSFP") {
      body = R(cx - h, cy - h * 0.8, cx + h, cy + h * 0.8, "#a9afb7", stroke, sw) + R(cx - h * 0.75, cy - h * 0.5, cx + h * 0.75, cy + h * 0.5, cable || "#050506", "#43474d");
    } else if (typ === "Fiber LC") {
      body = R(cx - h, cy - h * 0.7, cx + h, cy + h * 0.7, "#2b2e33", stroke, sw) + [-h * 0.42, h * 0.42].map(dx => `<circle cx="${cx + dx}" cy="${cy}" r="${h * 0.28}" fill="${cable || "#d9dde2"}" stroke="#000" stroke-width=".8"/>`).join("");
    } else if (typ === "Power") {
      body = R(cx - h, cy - h * 0.75, cx + h, cy + h * 0.75, "#d7d9dc", stroke, sw) + `<polygon points="${cx - h * 0.8},${cy - h * 0.5} ${cx + h * 0.8},${cy - h * 0.5} ${cx + h * 0.6},${cy + h * 0.55} ${cx - h * 0.6},${cy + h * 0.55}" fill="${cable || "#111214"}" stroke="#000" stroke-width=".8"/>`;
    } else body = R(cx - h, cy - h * 0.7, cx + h, cy + h * 0.7, "#c4c8ce", stroke, sw) + R(cx - h * 0.65, cy - h * 0.35, cx + h * 0.65, cy + h * 0.35, cable || "#101113", typeColor);
    return `<g>${body}<title>${esc(p.name)}</title></g>`;
  }

  function svg(doc, face = "front", logical = false) {
    const racks = doc.racks.map(r => ({ ...r, x: num(r.x), y: num(r.y), u: Math.max(1, num(r.u, 1)) }));
    doc = { racks, devices: doc.devices || [], cables: doc.cables || [] };
    const pp = new Map();
    doc.devices.forEach(d => portGeom(doc, d).forEach(([id, g]) => pp.set(id, g)));
    const boxes = [...racks.map(rackRect), ...doc.devices.filter(d => d.rack == null).map(d => { const q = devRect(doc, d); return { l: q.l, t: q.t, r: q.r, b: q.b + 24 }; })];
    if (!boxes.length) return "";
    const pad = 40, L = Math.min(...boxes.map(x => x.l)) - pad, T = Math.min(...boxes.map(x => x.t)) - pad - 30, W = Math.max(...boxes.map(x => x.r)) + pad - L, H = Math.max(...boxes.map(x => x.b)) + pad - T;
    const cabOn = pid => { const c = doc.cables.find(x => x.a === pid || x.b === pid); return c ? color(c.color, "#1f6feb") : null; };
    const o = [`<svg xmlns="http://www.w3.org/2000/svg" viewBox="${L} ${T} ${W} ${H}" width="${Math.round(W)}" height="${Math.round(H)}" font-family="system-ui,sans-serif"><rect x="${L}" y="${T}" width="${W}" height="${H}" fill="#14161a"/>`];
    for (const r of racks) {
      const rw = RW + 2 * RAIL, used = new Set();
      doc.devices.forEach(d => { if (d.rack === r.id) for (let i = 0; i < num(d.u_size); i++) used.add(d.u + i); });
      o.push(`<rect x="${r.x}" y="${r.y}" width="${rw}" height="${HDR + r.u * UH + PADB}" rx="4" fill="#1d2025" stroke="#3a3d42"/><text x="${r.x + rw / 2}" y="${r.y + 20}" text-anchor="middle" fill="#e6e8eb" font-size="16" font-weight="600">${esc(r.name)}</text><text x="${r.x + rw / 2}" y="${r.y + 36}" text-anchor="middle" fill="#7d838c" font-size="10.5">${used.size}/${r.u}U used, ${r.u - used.size}U free</text><rect x="${r.x + RAIL - 3}" y="${r.y + HDR - 3}" width="${RW + 6}" height="${r.u * UH + 6}" fill="#0b0c0e" stroke="#2c2f35"/>`);
      for (let i = 0; i < r.u; i++) {
        const y = r.y + HDR + (r.u - i - 1) * UH;
        o.push(`${i % 2 === 0 ? `<rect x="${r.x + RAIL}" y="${y}" width="${RW}" height="${UH}" fill="#111317"/>` : ""}<text x="${r.x + 17}" y="${y + UH / 2 + 0.5}" text-anchor="middle" dominant-baseline="central" fill="#6b717a" font-size="9">${i + 1}</text>`);
      }
    }
    const devs = doc.devices.filter(d => visible(d, face)), center = d => { const q = devRect(doc, d); return [(q.l + q.r) / 2, (q.t + q.b) / 2]; };
    for (const d of devs) {
      const q = devRect(doc, d), { l, t, r, b } = q, col = color(d.color, "#3b6ea8"), g = generic(d), shape = blobShape(d), w = r - l;
      if (shape !== "rect") {
        const cx = l + 32, cy = t + 32;
        o.push(shape === "squircle" ? `<rect x="${cx - 29}" y="${cy - 29}" width="58" height="58" rx="16" fill="#f2f4f6" stroke="#8b9097"/>` : `<circle cx="${cx}" cy="${cy}" r="29" fill="#f2f4f6" stroke="#8b9097"/>`, `<circle cx="${cx}" cy="${cy - 7}" r="2.2" fill="#2a6fdb"/>`,
          `<text x="${cx}" y="${b + 11}" text-anchor="middle" fill="#e6e8eb" font-size="11" font-weight="600">${esc(clip(d.name, 130, 6.2))}</text>${d.ip ? `<text x="${cx}" y="${b + 23}" text-anchor="middle" fill="#8b9097" font-size="9.5">${esc(d.ip)}</text>` : ""}<title>${esc(d.name)}</title>`);
      } else if (logical) {
        o.push(`<rect x="${l + 1}" y="${t + 1}" width="${w - 2}" height="${b - t - 2}" rx="2" fill="${g && g.body ? g.body : col}" stroke="${shade(col, -70)}"/><text x="${l + 8}" y="${(t + b) / 2}" dominant-baseline="central" fill="${fgFor(g && g.body ? g.body : col)}" font-size="13" font-weight="700">${esc(clip(d.name, w - 16, 7.4))}</text>`);
      } else {
        const pg = (d.ports || []).map(p => pp.get(p.id)).filter(Boolean).map(x => [x.x, x.y, x.s]);
        const pl = g ? plate(d, g, l, t, r, b, pg, face === "rear") : null, fg = pl ? pl.fg : fgFor(col), lx = pl ? pl.lx : l + 7, labw = pl ? pl.labw : Math.min(150, w * 0.3), two = b - t >= 22;
        o.push(pl ? "" : `<rect x="${l + 1}" y="${t + 1}" width="${w - 2}" height="${b - t - 2}" rx="2" fill="${d.type === "Cable manager" ? "#1d2024" : col}" stroke="${shade(col, -70)}"/>`, pl ? pl.nodes : "",
          `<text x="${lx}" y="${t + (two ? 9 : (b - t) / 2)}" fill="${fg}" font-size="13" font-weight="700" dominant-baseline="central" pointer-events="none">${esc(clip(d.name, labw - 8, 7.4))}</text>`,
          two ? `<text x="${lx}" y="${t + 21}" fill="${fg}" font-size="10.5" opacity=".85" dominant-baseline="central" pointer-events="none">${esc(clip(d.ip || d.model || d.type, labw - 8, 5.8))}</text>` : "");
        for (const p of d.ports || []) { const gp = pp.get(p.id); if (gp) o.push(port(p, gp.x, gp.y, gp.s, cabOn(p.id), PORT_COLORS[p.type] || "#888")); }
        o.push(`<title>${esc(d.name)}</title>`);
      }
    }
    const cab = id => doc.cables.find(c => c.id === id);
    if (logical) { // one line per device pair, device centre to device centre
      const owner = new Map(); doc.devices.forEach((d, i) => (d.ports || []).forEach(p => owner.set(p.id, i)));
      const seen = new Set();
      for (const c of doc.cables) {
        const ia = owner.get(c.a), ib = owner.get(c.b);
        if (ia == null || ib == null || ia === ib || !visible(doc.devices[ia], face) || !visible(doc.devices[ib], face) || seen.has(ia + ":" + ib) || seen.has(ib + ":" + ia)) continue;
        seen.add(ia + ":" + ib);
        const [x1, y1] = center(doc.devices[ia]), [x2, y2] = center(doc.devices[ib]), cl = color(c.color, "#999");
        o.push(`<line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="#000c" stroke-width="4.2"/><line x1="${x1}" y1="${y1}" x2="${x2}" y2="${y2}" stroke="${cl}" stroke-width="2.2"${c.style === "dashed" ? ' stroke-dasharray="6 4"' : ""}/>`);
      }
    } else for (const rt of routeAll(doc, face)) {
      const c = cab(rt.cable), cl = color(c && c.color, "#999"), dd = rt.pts.map((p, i) => `${i ? "L" : "M"}${p[0]} ${p[1]}`).join(" ");
      const plug = (p, dir) => `<rect x="${p[0] - 3}" y="${dir > 0 ? p[1] : p[1] - 8}" width="6" height="8" fill="${cl}" stroke="#000a"/>`;
      o.push(`<g><path d="${dd}" fill="none" stroke="#000c" stroke-width="3.8"/><path d="${dd}" fill="none" stroke="${cl}" stroke-width="2.2"${c && c.style === "dashed" ? ' stroke-dasharray="6 4"' : ""}/>${plug(rt.pts[0], rt.dir_a)}${plug(rt.pts[rt.pts.length - 1], rt.dir_b)}<title>${esc((c && c.label) || "cable " + rt.cable)}</title></g>`);
    }
    return o.join("") + "</svg>";
  }
  return { svg };
})();
