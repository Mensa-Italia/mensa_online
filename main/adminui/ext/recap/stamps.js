/* Timbri di gomma: due anelli, scritta in tondo, simbolo al centro,
   inchiostro consumato in modo sempre uguale per lo stesso seme.

   Portato dal prototipo approvato (recap2026/prototype/src/stamps.js). Nel
   recap vero i timbri hanno la loro immagine: questo disegno serve al timbro
   del profilo e, come ripiego, ai timbri senza immagine. Differenze dal
   prototipo: gli inchiostri del contratto (black, red, gold, blue), il
   simbolo della "Nuova leva", la data grande al centro quando manca il
   simbolo, i testi in tondo accorciati e con l'escape per l'SVG.

   Il lettore disegna su canvas (il video si registra dal canvas): canvas()
   rende lo stesso timbro dell'SVG su un canvas di appoggio, con la stessa
   geometria (stesso seme, stesse estrazioni nello stesso ordine). svg()
   resta per chi vuole il timbro come immagine vettoriale. */
window.Stamps = (() => {
  const INK = {
    locale: '#1C1C21',          // nero
    nazionale: '#C3262C',       // rosso
    internazionale: '#B3862A',  // oro
    riconoscimento: '#1D4DB0',  // blu
  };
  // gli stessi colori con le chiavi di Stamp.Ink del contratto
  INK.black = INK.locale; INK.red = INK.nazionale; INK.gold = INK.internazionale; INK.blue = INK.riconoscimento;

  function rng(seed) {
    let a = seed >>> 0;
    return () => {
      a = (a + 0x6D2B79F5) | 0;
      let t = Math.imul(a ^ (a >>> 15), 1 | a);
      t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
      return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
    };
  }
  const hash = (s) => { let h = 2166136261; for (const c of s) { h ^= c.charCodeAt(0); h = Math.imul(h, 16777619); } return h >>> 0; };

  // Anello d'inchiostro dal bordo irregolare: corona tra due raggi "mossi".
  function ring(r, w, rnd) {
    const ph = [rnd() * 6.28, rnd() * 6.28, rnd() * 6.28];
    const n = 140, outer = [], inner = [];
    for (let i = 0; i <= n; i++) {
      const a = (i / n) * Math.PI * 2;
      const j = 0.9 * Math.sin(a * 3 + ph[0]) + 0.6 * Math.sin(a * 7 + ph[1]) + 0.35 * Math.sin(a * 13 + ph[2]);
      const ro = r + w / 2 + j * 0.55, ri = r - w / 2 + j * 0.35;
      outer.push(`${(Math.cos(a) * ro).toFixed(2)} ${(Math.sin(a) * ro).toFixed(2)}`);
      inner.push(`${(Math.cos(-a) * ri).toFixed(2)} ${(Math.sin(-a) * ri).toFixed(2)}`);
    }
    return `M${outer.join('L')}ZM${inner.join('L')}Z`;
  }

  const S = 'fill="none" stroke-width="5.5" stroke-linecap="round" stroke-linejoin="round"';
  const ICONS = {
    calice: `<path ${S} d="M-19 -24 L19 -24 L0 0 Z M0 0 L0 20 M-12 21 L12 21"/><circle cx="7" cy="-15" r="3.6"/>`,
    cuore: `<path d="M0 22 C -32 2 -27 -24 -11 -24 C -4 -24 0 -18 0 -13 C 0 -18 4 -24 11 -24 C 27 -24 32 2 0 22 Z"/>`,
    pi: `<path ${S} stroke-width="7" d="M-24 -12 Q -21 -20 -12 -19 L 25 -19 M-8 -18 Q -8 6 -17 21 M10 -18 L10 13 Q 10 22 20 19"/>`,
    colonne: `<path ${S} d="M-29 -13 L0 -28 L29 -13 Z M-19 -6 L-19 15 M-6.5 -6 L-6.5 15 M6.5 -6 L6.5 15 M19 -6 L19 15 M-31 22 L31 22"/>`,
    fiore: `<g>${[0, 1, 2, 3, 4].map(i => { const a = -Math.PI / 2 + i * 2 * Math.PI / 5; return `<circle cx="${(Math.cos(a) * 13).toFixed(1)}" cy="${(Math.sin(a) * 13).toFixed(1)}" r="10.5"/>`; }).join('')}<circle r="6.5" fill="#F4F1EA"/></g>`,
    chiave: `<circle ${S} cx="-15" cy="0" r="11"/><path ${S} d="M-4 0 L27 0 M18 0 L18 10 M26 0 L26 8"/>`,
    onde: `<path ${S} d="M-28 -13 q7 -8 14 0 t14 0 t14 0 t14 0 M-28 1 q7 -8 14 0 t14 0 t14 0 t14 0 M-28 15 q7 -8 14 0 t14 0 t14 0 t14 0"/>`,
    foglia: `<path d="M-22 22 C -26 -8 -2 -26 26 -25 C 25 2 8 24 -22 22 Z"/><path ${S} stroke="#F4F1EA" stroke-width="3.2" d="M-17 17 L15 -15"/>`,
    albero: `<path d="M0 -30 L15 -9 L8 -9 L22 12 L-22 12 L-8 -9 L-15 -9 Z"/><path ${S} d="M0 12 L0 22"/>`,
    bussola: `<circle ${S} stroke-width="3.5" r="27"/><path d="M0 -36 L6 -6 L36 0 L6 6 L0 36 L-6 6 L-36 0 L-6 -6 Z"/><circle r="4" fill="#F4F1EA"/>`,
    stella: `<path d="${star(0, 0, 28, 11.5)}"/>`,
    calendario: `<rect ${S} x="-24" y="-20" width="48" height="42" rx="6"/><path ${S} d="M-24 -8 L24 -8 M-12 -27 L-12 -14 M12 -27 L12 -14"/>`,
    // germoglio: due foglie su uno stelo, per la "Nuova leva"
    germoglio: `<path ${S} d="M0 24 L0 -6 M-20 24 L20 24"/><path d="M0 -4 C -4 -22 -18 -28 -30 -26 C -30 -12 -18 -2 0 -4 Z"/><path d="M0 -10 C 4 -26 16 -32 28 -30 C 28 -16 16 -8 0 -10 Z"/>`,
  };
  function star(cx, cy, R, r) {
    const p = [];
    for (let i = 0; i < 10; i++) { const a = -Math.PI / 2 + i * Math.PI / 5, rr = i % 2 ? r : R; p.push(`${(cx + Math.cos(a) * rr).toFixed(2)} ${(cy + Math.sin(a) * rr).toFixed(2)}`); }
    return 'M' + p.join('L') + 'Z';
  }

  const xml = (v) => String(v).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  // il testo in tondo si rimpicciolisce con la lunghezza: oltre max caratteri
  // si taglia all'ultima parola intera, con i puntini
  function arcText(v, max) {
    const s = String(v || '').trim().toUpperCase();
    if (s.length <= max) return s;
    const cut = s.slice(0, max - 1);
    const sp = cut.lastIndexOf(' ');
    return (sp > max * 0.6 ? cut.slice(0, sp) : cut).replace(/[\s·,.;:–-]+$/, '') + '…';
  }

  /** Geometria del timbro: tutto quello che dipende dal seme, estratto
      sempre nello stesso ordine (puntini, striscia, anelli) per svg() e canvas(). */
  function model(opts) {
    const seed = opts.seed ?? hash(String(opts.top) + opts.bottom);
    const rnd = rng(seed);
    const top = arcText(opts.top, 30), bottom = arcText(opts.bottom, 30);
    const dots = [];
    for (let i = 0; i < 130; i++) {
      const a = rnd() * Math.PI * 2, d = Math.sqrt(rnd()) * 98, r = 0.45 + rnd() * rnd() * 1.5;
      dots.push([+(Math.cos(a) * d).toFixed(1), +(Math.sin(a) * d).toFixed(1), +r.toFixed(2)]);
    }
    const s0 = rnd() * Math.PI * 2, s1 = s0 + 1.25;
    const streak = `M0 0 L${(Math.cos(s0) * 110).toFixed(1)} ${(Math.sin(s0) * 110).toFixed(1)} A110 110 0 0 1 ${(Math.cos(s1) * 110).toFixed(1)} ${(Math.sin(s1) * 110).toFixed(1)} Z`;
    const ring1 = ring(89, 8.5, rnd), ring2 = ring(59, 2.6, rnd);
    return {
      ink: INK[opts.ink] || opts.ink, top, bottom,
      // corpo del testo in tondo che si adatta alla lunghezza dell'arco
      fsTop: Math.min(15, 222 / (top.length * 0.82)), fsBot: Math.min(12.5, 190 / (bottom.length * 0.8)),
      dots, streak, ring1, ring2, icon: ICONS[opts.icon] || '', sub: opts.sub || '',
    };
  }

  let uid = 0;
  /** opts: ink (chiave di INK), top, bottom, icon, sub (testo sotto il simbolo), seed */
  function svg(opts) {
    const id = 'st' + (uid++);
    const m = model(opts);
    const ink = m.ink, icon = m.icon;
    const dots = m.dots.map(([x, y, r]) => `<circle cx="${x.toFixed(1)}" cy="${y.toFixed(1)}" r="${r.toFixed(2)}"/>`).join('');
    const iconY = opts.sub ? -9 : 0;
    // senza simbolo la data (sub) prende il centro, in grande
    const bigSub = !icon && opts.sub;
    return `<svg viewBox="-100 -100 200 200" xmlns="http://www.w3.org/2000/svg">
<defs>
  <path id="${id}t" d="M -67 0 A 67 67 0 0 1 67 0"/>
  <path id="${id}b" d="M -79 0 A 79 79 0 0 0 79 0"/>
  <mask id="${id}m" maskUnits="userSpaceOnUse" x="-110" y="-110" width="220" height="220">
    <rect x="-110" y="-110" width="220" height="220" fill="#fff"/>
    <path d="${m.streak}" fill="#000" opacity="0.32"/>
    <g fill="#000">${dots}</g>
  </mask>
</defs>
<g mask="url(#${id}m)" fill="${ink}" stroke="${ink}" opacity="0.9">
  <path d="${m.ring1}" stroke="none" fill-rule="evenodd"/>
  <path d="${m.ring2}" stroke="none" fill-rule="evenodd"/>
  <text font-family="GothamBlack" font-size="${m.fsTop.toFixed(2)}" letter-spacing="1.3" text-anchor="middle" stroke="none"><textPath href="#${id}t" startOffset="50%">${xml(m.top)}</textPath></text>
  <text font-family="GothamBlack" font-size="${m.fsBot.toFixed(2)}" letter-spacing="1.6" text-anchor="middle" stroke="none"><textPath href="#${id}b" startOffset="50%">${xml(m.bottom)}</textPath></text>
  <path d="${star(-73, 0, 5.2, 2.2)} ${star(73, 0, 5.2, 2.2)}" stroke="none"/>
  ${icon ? `<g transform="translate(0 ${iconY}) scale(${opts.sub ? 0.95 : 1.15})">${icon}</g>` : ''}
  ${bigSub ? `<text y="9" font-family="GothamBlack" font-size="25" letter-spacing="0.6" text-anchor="middle" stroke="none">${xml(opts.sub)}</text>`
    : opts.sub ? `<text y="38" font-family="GothamBlack" font-size="11.5" letter-spacing="1.4" text-anchor="middle" stroke="none">${xml(opts.sub)}</text>` : ''}
</g>
</svg>`;
  }

  /* ---------- su canvas ---------- */

  // I simboli sono frammenti SVG: li si legge una volta con il parser HTML
  // (come quando finivano in innerHTML: con un attributo ripetuto vale il
  // primo) e se ne ricavano forme Path2D con riempimento e tratto ereditati.
  const iconCache = {};
  function iconShapes(key) {
    if (iconCache[key]) return iconCache[key];
    const tpl = document.createElement('template');
    tpl.innerHTML = `<svg>${ICONS[key]}</svg>`;
    const out = [];
    const walk = (el, inh) => {
      for (const c of el.children) {
        const a = (n, d) => (c.hasAttribute(n) ? c.getAttribute(n) : d);
        const st = { fill: a('fill', inh.fill), stroke: a('stroke', inh.stroke), sw: +a('stroke-width', inh.sw), cap: a('stroke-linecap', inh.cap), join: a('stroke-linejoin', inh.join) };
        const tag = c.tagName.toLowerCase();
        if (tag === 'g') { walk(c, st); continue; }
        let p = null;
        if (tag === 'path') p = new Path2D(c.getAttribute('d'));
        else if (tag === 'circle') { p = new Path2D(); const cx = +a('cx', 0), cy = +a('cy', 0), r = +a('r', 0); p.moveTo(cx + r, cy); p.arc(cx, cy, r, 0, Math.PI * 2); }
        else if (tag === 'rect') {
          const x = +a('x', 0), y = +a('y', 0), w = +a('width', 0), h = +a('height', 0), r = Math.min(+a('rx', 0), w / 2, h / 2);
          p = new Path2D(`M${x + r} ${y}H${x + w - r}A${r} ${r} 0 0 1 ${x + w} ${y + r}V${y + h - r}A${r} ${r} 0 0 1 ${x + w - r} ${y + h}H${x + r}A${r} ${r} 0 0 1 ${x} ${y + h - r}V${y + r}A${r} ${r} 0 0 1 ${x + r} ${y}Z`);
        }
        if (p) out.push({ p, ...st });
      }
    };
    // 'ink' = il colore dell'inchiostro, deciso al disegno
    walk(tpl.content.firstChild, { fill: 'ink', stroke: 'ink', sw: 1, cap: 'butt', join: 'miter' });
    return (iconCache[key] = out);
  }

  // larghezze dei caratteri per il testo in tondo (Gotham non ha crenatura:
  // la riga e` la somma delle larghezze)
  const mctx = document.createElement('canvas').getContext('2d');
  // Il testo SVG si posa al corpo che avra` sullo schermo (corpo * scala) e
  // poi si riporta nelle unita` della viewBox: lo stesso qui, con dev = px
  // per unita`, altrimenti i caratteri scivolano di qualche decimo lungo l'arco.
  function advances(text, font, size, dev = 1) {
    mctx.font = `${size * dev}px ${font}`;
    return [...text].map((ch) => mctx.measureText(ch).width / dev);
  }
  /** Scritta su un arco di cerchio come textPath con startOffset 50% e
      text-anchor middle: ogni carattere ha il suo punto medio sull'arco ed
      e` ruotato come la tangente. up=true arco in alto (da sinistra a
      destra passando per l'alto), altrimenti arco in basso. */
  function arcLabel(ctx, text, r, up, font, size, ls, dev = 1) {
    const chars = [...text], adv = advances(text, font, size, dev);
    const total = adv.reduce((a, w) => a + w + ls, 0), len = Math.PI * r;
    let d = len / 2 - total / 2;
    ctx.font = `${size}px ${font}`;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'alphabetic';
    chars.forEach((ch, i) => {
      const mid = d + adv[i] / 2;
      d += adv[i] + ls;
      if (mid < 0 || mid > len) return; // fuori dall'arco: non si disegna
      const th = up ? Math.PI + mid / r : Math.PI - mid / r;
      ctx.save();
      ctx.translate(Math.cos(th) * r, Math.sin(th) * r);
      ctx.rotate(up ? th + Math.PI / 2 : th - Math.PI / 2);
      ctx.fillText(ch, 0, 0);
      ctx.restore();
    });
    ctx.textAlign = 'left';
  }
  /** Testo centrato in x=0 con spaziatura (come text-anchor middle). */
  function centerLabel(ctx, text, y, font, size, ls, dev = 1) {
    const adv = advances(text, font, size, dev);
    let x = -adv.reduce((a, w) => a + w + ls, 0) / 2;
    ctx.font = `${size}px ${font}`;
    ctx.textAlign = 'left';
    ctx.textBaseline = 'alphabetic';
    [...text].forEach((ch, i) => { ctx.fillText(ch, x, y); x += adv[i] + ls; });
  }

  /** Il timbro su un canvas px x px (la viewBox -100..100 dell'SVG riempie
      il canvas). Inchiostro, maschera dell'inchiostro consumato e opacita`
      0,9 sono gia` applicati: chi lo usa lo disegna e basta. */
  function canvas(opts, px) {
    const m = model(opts);
    const k = px / 200;
    const mk = () => { const c = document.createElement('canvas'); c.width = c.height = Math.max(1, Math.ceil(px)); const x = c.getContext('2d'); x.setTransform(k, 0, 0, k, 100 * k, 100 * k); return [c, x]; };
    const [la, a] = mk();
    a.fillStyle = m.ink; a.strokeStyle = m.ink;
    a.fill(new Path2D(m.ring1), 'evenodd');
    a.fill(new Path2D(m.ring2), 'evenodd');
    arcLabel(a, m.top, 67, true, 'GothamBlack', m.fsTop, 1.3, k);
    arcLabel(a, m.bottom, 79, false, 'GothamBlack', m.fsBot, 1.6, k);
    a.fill(new Path2D(`${star(-73, 0, 5.2, 2.2)} ${star(73, 0, 5.2, 2.2)}`));
    if (m.icon) {
      a.save();
      a.translate(0, opts.sub ? -9 : 0);
      const sc = opts.sub ? 0.95 : 1.15;
      a.scale(sc, sc);
      for (const sh of iconShapes(opts.icon)) {
        if (sh.fill !== 'none') { a.fillStyle = sh.fill === 'ink' ? m.ink : sh.fill; a.fill(sh.p); }
        if (sh.stroke !== 'none' && sh.sw > 0) {
          a.strokeStyle = sh.stroke === 'ink' ? m.ink : sh.stroke; a.lineWidth = sh.sw; a.lineCap = sh.cap; a.lineJoin = sh.join;
          a.stroke(sh.p);
        }
      }
      a.restore();
      a.fillStyle = m.ink;
    }
    if (!m.icon && m.sub) centerLabel(a, m.sub, 9, 'GothamBlack', 25, 0.6, k);
    else if (m.sub) centerLabel(a, m.sub, 38, 'GothamBlack', 11.5, 1.4, k);
    // maschera: la striscia toglie il 32% dell'inchiostro, i puntini tutto
    a.globalCompositeOperation = 'destination-out';
    a.globalAlpha = 0.32;
    a.fillStyle = '#000';
    a.fill(new Path2D(m.streak));
    a.globalAlpha = 1;
    a.beginPath();
    for (const [x, y, r] of m.dots) { a.moveTo(x + r, y); a.arc(x, y, r, 0, Math.PI * 2); }
    a.fill();
    // opacita` di gruppo 0,9
    const [lb, b] = mk();
    b.setTransform(1, 0, 0, 1, 0, 0);
    b.globalAlpha = 0.9;
    b.drawImage(la, 0, 0);
    return lb;
  }

  return { svg, canvas, arcLabel, centerLabel, INK, hash, rng };
})();
