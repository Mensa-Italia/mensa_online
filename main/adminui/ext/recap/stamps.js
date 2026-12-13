/* Timbri di gomma in SVG: due anelli, scritta in tondo, simbolo al centro,
   inchiostro consumato in modo sempre uguale per lo stesso seme.

   Portato dal prototipo approvato (recap2026/prototype/src/stamps.js). Nel
   recap vero i timbri hanno la loro immagine: questo disegno serve al timbro
   del profilo e, come ripiego, ai timbri senza immagine. Differenze dal
   prototipo: gli inchiostri del contratto (black, red, gold, blue), il
   simbolo della "Nuova leva", la data grande al centro quando manca il
   simbolo, i testi in tondo accorciati e con l'escape per l'SVG. */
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

  let uid = 0;
  /** opts: ink (chiave di INK), top, bottom, icon, sub (testo sotto il simbolo), seed */
  function svg(opts) {
    const id = 'st' + (uid++);
    const seed = opts.seed ?? hash(String(opts.top) + opts.bottom);
    const rnd = rng(seed);
    const ink = INK[opts.ink] || opts.ink;
    const top = arcText(opts.top, 30), bottom = arcText(opts.bottom, 30);
    // corpo del testo in tondo che si adatta alla lunghezza dell'arco
    const fsTop = Math.min(15, 222 / (top.length * 0.82));
    const fsBot = Math.min(12.5, 190 / (bottom.length * 0.8));
    let dots = '';
    for (let i = 0; i < 130; i++) {
      const a = rnd() * Math.PI * 2, d = Math.sqrt(rnd()) * 98, r = 0.45 + rnd() * rnd() * 1.5;
      dots += `<circle cx="${(Math.cos(a) * d).toFixed(1)}" cy="${(Math.sin(a) * d).toFixed(1)}" r="${r.toFixed(2)}"/>`;
    }
    const s0 = rnd() * Math.PI * 2, s1 = s0 + 1.25;
    const streak = `M0 0 L${(Math.cos(s0) * 110).toFixed(1)} ${(Math.sin(s0) * 110).toFixed(1)} A110 110 0 0 1 ${(Math.cos(s1) * 110).toFixed(1)} ${(Math.sin(s1) * 110).toFixed(1)} Z`;
    const icon = ICONS[opts.icon] || '';
    const iconY = opts.sub ? -9 : 0;
    // senza simbolo la data (sub) prende il centro, in grande
    const bigSub = !icon && opts.sub;
    return `<svg viewBox="-100 -100 200 200" xmlns="http://www.w3.org/2000/svg">
<defs>
  <path id="${id}t" d="M -67 0 A 67 67 0 0 1 67 0"/>
  <path id="${id}b" d="M -79 0 A 79 79 0 0 0 79 0"/>
  <mask id="${id}m" maskUnits="userSpaceOnUse" x="-110" y="-110" width="220" height="220">
    <rect x="-110" y="-110" width="220" height="220" fill="#fff"/>
    <path d="${streak}" fill="#000" opacity="0.32"/>
    <g fill="#000">${dots}</g>
  </mask>
</defs>
<g mask="url(#${id}m)" fill="${ink}" stroke="${ink}" opacity="0.9">
  <path d="${ring(89, 8.5, rnd)}" stroke="none" fill-rule="evenodd"/>
  <path d="${ring(59, 2.6, rnd)}" stroke="none" fill-rule="evenodd"/>
  <text font-family="GothamBlack" font-size="${fsTop.toFixed(2)}" letter-spacing="1.3" text-anchor="middle" stroke="none"><textPath href="#${id}t" startOffset="50%">${xml(top)}</textPath></text>
  <text font-family="GothamBlack" font-size="${fsBot.toFixed(2)}" letter-spacing="1.6" text-anchor="middle" stroke="none"><textPath href="#${id}b" startOffset="50%">${xml(bottom)}</textPath></text>
  <path d="${star(-73, 0, 5.2, 2.2)} ${star(73, 0, 5.2, 2.2)}" stroke="none"/>
  ${icon ? `<g transform="translate(0 ${iconY}) scale(${opts.sub ? 0.95 : 1.15})">${icon}</g>` : ''}
  ${bigSub ? `<text y="9" font-family="GothamBlack" font-size="25" letter-spacing="0.6" text-anchor="middle" stroke="none">${xml(opts.sub)}</text>`
    : opts.sub ? `<text y="38" font-family="GothamBlack" font-size="11.5" letter-spacing="1.4" text-anchor="middle" stroke="none">${xml(opts.sub)}</text>` : ''}
</g>
</svg>`;
  }

  return { svg, INK, hash, rng };
})();
