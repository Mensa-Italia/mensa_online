/* Recap — motore del lettore della pagina "Recap" della dashboard.

   Portato dal prototipo approvato (recap2026/prototype/src/recap.js): aspetto,
   testi, ritmo, passaggi e trama sono quelli, non vanno ridisegnati qui.
   Una sola timeline posizionabile: seekTo(t) disegna esattamente il
   fotogramma del tempo t; il lettore in tempo reale (player.js) la fa
   avanzare. Nessun Math.random non seminato.

   Differenze dal prototipo:
   - Il lettore non decide e non ricalcola: riceve il JSON del contratto
     (tools/recap/types.go). Le slide e il loro ordine sono recap.slides, i
     numeri sono i campi del contratto. adapt() traduce il contratto nei dati
     che le slide del prototipo gia` usavano (al posto di derive()).
   - Una slide con dati mancanti in modo inatteso non ferma il lettore: si
     salta e si segnala a chi lo ospita (skipped).
   - I timbri mostrano l'immagine vera; il timbro disegnato resta come ripiego.
   - Tutti e cinque i profili; griglia dei timbri che regge da 1 a 40 e oltre;
     sagoma del gruppo locale con le regioni accorpate; testi lunghi ristretti.
   - Niente render video, niente musica. */
(() => {
  'use strict';
  const W = 1080, H = 1920;
  const C = {
    brand: '#184295', bg: '#2949A5', deep: '#10307A', white: '#FFFFFF',
    accent: '#70D1F2', lav: '#93A3D1', paper: '#F4F1EA',
  };
  // Toni di fondo: blu del brand book, blu del marchio, blu scuro derivato.
  const TONE = { t1: C.bg, t2: C.brand, t3: '#11337E', paper: C.paper };
  const SAFE_TOP = 200, SAFE_BOTTOM = H - 260;
  let YEAR = 2026; // dal contratto, a ogni load()
  const X0 = 90, XW = 900;

  /* ---------- matematica ---------- */
  const clamp = (v, a = 0, b = 1) => Math.min(b, Math.max(a, v));
  const lerp = (a, b, t) => a + (b - a) * t;
  const prog = (t, a, b) => clamp((t - a) / (b - a));
  const E = {
    linear: (t) => t,
    outCubic: (t) => 1 - Math.pow(1 - t, 3),
    outQuart: (t) => 1 - Math.pow(1 - t, 4),
    outQuint: (t) => 1 - Math.pow(1 - t, 5),
    inCubic: (t) => t * t * t,
    inOutCubic: (t) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2),
    inOutSine: (t) => -(Math.cos(Math.PI * t) - 1) / 2,
    outExpo: (t) => (t >= 1 ? 1 : 1 - Math.pow(2, -10 * t)),
  };
  /** Molla smorzata (come .spring(response:dampingFraction:) di SwiftUI): 0→1 con rimbalzo. */
  function spring(t, response = 0.32, damping = 0.55) {
    if (t <= 0) return 0;
    const w = (2 * Math.PI) / response, z = damping;
    if (z < 1) {
      const wd = w * Math.sqrt(1 - z * z);
      return 1 - Math.exp(-z * w * t) * (Math.cos(wd * t) + ((z * w) / wd) * Math.sin(wd * t));
    }
    return 1 - Math.exp(-w * t) * (1 + w * t);
  }
  const hex = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16));
  const mix = (a, b, t) => { const x = hex(a), y = hex(b); return `rgb(${x.map((v, i) => Math.round(lerp(v, y[i], t))).join(',')})`; };

  /* ---------- testi italiani ---------- */
  const MESI = ['gennaio', 'febbraio', 'marzo', 'aprile', 'maggio', 'giugno', 'luglio', 'agosto', 'settembre', 'ottobre', 'novembre', 'dicembre'];
  const MESI_INIZIALI = ['G', 'F', 'M', 'A', 'M', 'G', 'L', 'A', 'S', 'O', 'N', 'D'];
  const MESI_BREVI = ['GEN', 'FEB', 'MAR', 'APR', 'MAG', 'GIU', 'LUG', 'AGO', 'SET', 'OTT', 'NOV', 'DIC'];
  const GIORNI = ['domenica', 'lunedì', 'martedì', 'mercoledì', 'giovedì', 'venerdì', 'sabato'];
  const ymd = (s) => s.slice(0, 10).split('-').map(Number);
  const dataLunga = (s) => { const [, m, d] = ymd(s); return `${d} ${MESI[m - 1]}`; };
  const giorno = (s) => { const [y, m, d] = ymd(s); return GIORNI[new Date(Date.UTC(y, m - 1, d)).getUTCDay()]; };
  const pl = (n, uno, molti) => (n === 1 ? uno : molti);
  const ty = (s) => s.replace(/'/g, '’'); // apostrofo tipografico
  // "in Toscana", ma "nelle Marche" e "nel Lazio"
  const PREP = { Marche: 'nelle', Lazio: 'nel' };
  const inReg = (r, cap) => { const p = PREP[String(r).split('/')[0].trim()] || 'in'; return (cap ? p[0].toUpperCase() + p.slice(1) : p) + ' ' + esc(r); };
  const q = (s) => `«${esc(ty(String(s ?? '')))}»`;
  const esc = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;');
  // accorcia un testo lungo all'ultima parola intera (nomi di eventi nelle righe)
  function short(s, max) {
    s = String(s || '').trim();
    if (s.length <= max) return s;
    const cut = s.slice(0, max - 1), sp = cut.lastIndexOf(' ');
    return (sp > max * 0.6 ? cut.slice(0, sp) : cut).replace(/[\s·,.;:–-]+$/, '') + '…';
  }

  function km(a, b) {
    const R = 6371.0088, r = Math.PI / 180;
    const dp = (b.lat - a.lat) * r, dl = (b.lon - a.lon) * r;
    const h = Math.sin(dp / 2) ** 2 + Math.cos(a.lat * r) * Math.cos(b.lat * r) * Math.sin(dl / 2) ** 2;
    return 2 * R * Math.asin(Math.sqrt(h));
  }

  /* ---------- regioni: nomi del contratto -> sagome di data/italy.json ---------- */
  // Il contratto usa i nomi del geojson del backend ("Trentino-Alto Adige/Südtirol",
  // "Valle d'Aosta/Vallée d'Aoste"); italy.json quelli corti. Si accettano anche le
  // grafie delle sedi ("Emilia Romagna", "Friuli Venezia Giulia", ...).
  const REGION_ALIAS = {
    'emilia romagna': 'Emilia-Romagna', 'friuli venezia giulia': 'Friuli-Venezia Giulia',
    'trentino alto adige': 'Trentino-Alto Adige', "val d'aosta": "Valle d'Aosta", 'valle d’aosta': "Valle d'Aosta",
  };
  // accorpamenti dei gruppi locali (tools/regionkey): la sagoma e` l'unione
  const REGION_GROUP = { Piemonte: ['Piemonte', "Valle d'Aosta"], Puglia: ['Puglia', 'Basilicata'] };
  let GEO = null;
  function regionName(name) {
    const base = String(name || '').split('/')[0].trim();
    if (!base || !GEO) return null;
    const hit = GEO.regions.find((r) => r.name.toLowerCase() === base.toLowerCase());
    if (hit) return hit.name;
    const alias = REGION_ALIAS[base.toLowerCase()];
    return alias || null;
  }

  /* ---------- dati: dal contratto ai dati che le slide del prototipo usano ---------- */
  // Nomi senza genere: l'app non sa se parla a un socio o a una socia (SPEC §3.5, §4).
  // Numeri e righe vengono da recap.profile (Value, Total, Regions): niente ricalcoli.
  const PROFILI = {
    giramondo: { nome: 'Giramondo', icon: 'bussola', sigla: (p) => `${p.value} ${pl(p.value, 'REGIONE', 'REGIONI')}`, riga: (p) => `${p.value} ${pl(p.value, 'regione', 'regioni')} in un anno.`, elenco: (p) => p.regions },
    di_casa_ai_nazionali: { nome: 'Di casa ai nazionali', icon: 'stella', sigla: (p) => `${p.value} ${pl(p.value, 'NAZIONALE', 'NAZIONALI')}`, riga: (p, d) => `${p.value} ${pl(p.value, 'evento nazionale', 'eventi nazionali')} nel ${d.year}.`, elenco: (p, d) => [...new Set(d.stamps.filter((s) => s.national && s.city).map((s) => s.city))] },
    presenza_fissa: { nome: 'Presenza fissa', icon: 'calendario', sigla: (p) => `${p.value} ${pl(p.value, 'MESE', 'MESI')} SU 12`, riga: (p) => `${p.value} ${pl(p.value, 'mese', 'mesi')} su 12 con almeno un timbro.`, elenco: (p, d) => (d.months ? d.months.map((c, i) => (c ? MESI[i] : null)).filter(Boolean) : []) },
    colonna_del_gruppo: { nome: 'Colonna del gruppo', icon: 'colonne', sigla: (p, d) => (d.member.region || 'IL TUO GRUPPO').toUpperCase(), riga: (p) => `${p.value} ${pl(p.value, 'evento', 'eventi')} su ${p.total} nella tua regione.`, elenco: () => [] },
    nuova_leva: { nome: 'Nuova leva', icon: 'germoglio', sigla: (p, d) => `RECAP ${d.year}`, riga: () => 'Il primo anno di timbri.', elenco: () => [] },
  };
  const INK_SCOPE = { black: 'locale', red: 'nazionale', gold: 'internazionale', blue: 'riconoscimento' };
  const num = (v) => (typeof v === 'number' && isFinite(v) ? v : 0);
  const pt = (p) => (p && typeof p.lat === 'number' && typeof p.lon === 'number' && (p.lat || p.lon) ? { lat: p.lat, lon: p.lon } : null);

  /** adapt traduce il JSON del contratto (recap.Recap) nei dati delle slide.
      images: path dell'immagine (Stamp.Image) -> URL gia` scaricato (blob). */
  function adapt(r, images = {}) {
    const year = r.year || 2026;
    const m = r.member || {};
    const stamps = (r.stamps || []).map((s, i) => {
      const at = String(s.redeemed_at || '');
      const p = pt(s.position);
      return {
        id: s.id || String(i), label: s.label || 'Timbro', event: s.label || 'Timbro', date: at.slice(0, 10) || `${year}-01-01`,
        city: s.city || '', region: regionName(s.region), lat: p ? p.lat : null, lon: p ? p.lon : null,
        scope: INK_SCOPE[s.ink] || (s.is_national ? 'nazionale' : 'locale'), national: !!s.is_national,
        image: s.image ? images[s.image] || null : null, imagePath: s.image || '', redemptions: num(s.redemptions),
      };
    });
    const d = {
      year, slides: r.slides || [], member: { id: m.id || '', region: m.region || '', home: pt(m.home), hidden: !!m.hidden_from_leaderboard },
      name: m.name || '', stamps, n: stamps.length, assoc: null,
    };
    if (r.map) {
      const raw = r.map.regions || [];
      d.mapRegions = raw.map(regionName).filter(Boolean);
      d.mapUnknown = raw.filter((x) => !regionName(x));
      d.regionCount = raw.length;
      d.withPos = stamps.filter((s) => s.lat != null);
      const f = r.map.farthest;
      d.far = f && pt(f.position) ? { event: f.label || f.city || '', city: f.city || '', lat: f.position.lat, lon: f.position.lon, km10: num(f.km) } : null;
    }
    if (r.month) {
      const c = Array.isArray(r.month.counts) ? r.month.counts.map(num) : [];
      d.months = c.length === 12 ? c : null;
      d.best = num(r.month.best) - 1;
      d.activeMonths = num(r.month.active_months);
      const night = num(r.month.night_stamps), dawn = num(r.month.morning_stamps);
      d.curiosity = night >= 2 ? `${night} timbri inseriti dopo mezzanotte` : dawn >= 2 ? `${dawn} timbri inseriti all’alba` : null;
    }
    if (r.profile) {
      const def = PROFILI[r.profile.key];
      if (def) {
        const p = { key: r.profile.key, value: num(r.profile.value), total: num(r.profile.total), regions: (r.profile.regions || []).map((x) => regionName(x) || String(x).split('/')[0]) };
        d.profile = { key: p.key, nome: def.nome, icon: def.icon, sigla: () => def.sigla(p, d), riga: () => def.riga(p, d), elenco: () => def.elenco(p, d) };
      } else d.profileUnknown = r.profile.key;
    }
    if (r.company) d.company = { members: num(r.company.members), busiest: r.company.busiest_label ? { event: r.company.busiest_label, redemptions: num(r.company.busiest_people) } : null };
    if (r.organizer) {
      const top = (r.organizer.top || []).map((e) => ({ event: e.label || '', people: num(e.people) }));
      d.org = { events: num(r.organizer.events), people: num(r.organizer.people), top, best: top[0] || null };
    }
    if (r.local_group) {
      const lg = r.local_group;
      d.local = {
        region: lg.region || '', shape: REGION_GROUP[regionName(lg.region)] || [regionName(lg.region)].filter(Boolean),
        events: num(lg.events), attended: num(lg.attended), tier: num(lg.top_percent),
        cities: (lg.cities || []).map((c) => { const p = pt(c.position); return { city: c.city || '', lat: p ? p.lat : null, lon: p ? p.lon : null, events: num(c.events), mine: num(c.attended) }; }),
      };
    }
    if (r.association) {
      const a = r.association;
      d.assoc = { events: num(a.events), stamps: num(a.stamps), attendances: num(a.attendances), regions: num(a.regions), topRegion: a.top_region || '' };
    }
    if (r.next_event && r.next_event.when_start) {
      const w = String(r.next_event.when_start);
      d.next = { event: r.next_event.label || '', city: r.next_event.city || '', date: w.slice(0, 10), time: w.slice(11, 16) };
    }
    return d;
  }

  /* ---------- DOM ---------- */
  const $ = (s) => document.querySelector(s);
  const NS = 'http://www.w3.org/2000/svg';
  function div(parent, cls, style = {}, html = '') {
    const d = document.createElement('div');
    if (cls) d.className = cls;
    Object.assign(d.style, style);
    if (html) d.innerHTML = html;
    parent.appendChild(d);
    return d;
  }
  /** Testo assoluto. o: x,y,s(corpo),f('m'|'b'),c,ls,w,a(lign),lh */
  function T(parent, html, o) {
    const st = { left: (o.x ?? X0) + 'px', top: o.y + 'px', fontSize: o.s + 'px' };
    if (o.c) st.color = o.c;
    if (o.ls) st.letterSpacing = o.ls;
    if (o.w) st.width = o.w + 'px';
    if (o.a) st.textAlign = o.a;
    if (o.lh) st.lineHeight = o.lh;
    return div(parent, 't ' + (o.f || 'm') + (o.cls ? ' ' + o.cls : ''), st, html);
  }
  /** Riga con maschera: il testo sale da sotto il suo bordo. */
  function M(parent, html, o) {
    const wrap = div(parent, 'mask', { left: (o.x ?? X0) + 'px', top: o.y + 'px', width: (o.w ?? XW) + 'px', fontSize: o.s + 'px' });
    const inner = T(wrap, html, { ...o, x: 0, y: 0 });
    inner.style.position = 'relative';
    inner.classList.add('in');
    if (o.a) inner.style.width = '100%';
    return { wrap, inner };
  }
  // riduce il corpo finché la riga sta in maxW (misura il testo, non il box)
  // Nel lettore lo stage e` scalato per entrare nella finestra: le misure
  // vanno riportate alle coordinate dello stage (1080 di larghezza).
  function stageScale() { const st = document.getElementById('stage'); const w = st ? st.getBoundingClientRect().width : W; return w > 0 ? w / W : 1; }
  function fit(el, maxW, minS = 20) {
    let s = parseFloat(el.style.fontSize);
    const r = document.createRange(), k = stageScale();
    const width = () => { r.selectNodeContents(el); return r.getBoundingClientRect().width / k; };
    while (width() > maxW && s > minS) { s -= 2; el.style.fontSize = s + 'px'; }
    // al corpo minimo ancora troppo largo (solo testo semplice): si taglia, con i puntini
    if (width() > maxW && el.children.length === 0) {
      let t = el.textContent;
      while (t.length > 4 && width() > maxW) { t = t.slice(0, -2); el.textContent = t.replace(/[\s·,.;:–-]+$/, '') + '…'; }
    }
    return s;
  }
  function eyebrow(parent, section, y = 252) {
    const e = div(parent, 'eyebrow', { top: y + 'px' }, `<i class="dash"></i>RECAP ${YEAR} <span class="lav">|&nbsp;${section}</span>`);
    return e;
  }
  function svgEl(tag, attrs = {}, parent) {
    const e = document.createElementNS(NS, tag);
    for (const k in attrs) e.setAttribute(k, attrs[k]);
    if (parent) parent.appendChild(e);
    return e;
  }

  /* ---------- animazioni per slide: entrata, regime, uscita ---------- */
  class Anim {
    constructor() { this.items = []; this.custom = []; }
    /** type: rise | fade | mask | pop | drop | none. at = inizio entrata (s, tempo locale) */
    add(el, o = {}) { this.items.push({ el, type: 'rise', dur: 0.75, dy: 46, ...o, i: this.items.length }); return el; }
    on(fn) { this.custom.push(fn); }
    update(lt) {
      for (const it of this.items) {
        let ty = 0, op = 1, s = 1, extra = '';
        const e = (it.ease || E.outCubic)(prog(lt, it.at, it.at + it.dur));
        switch (it.type) {
          case 'rise': ty = (1 - e) * it.dy; op = e; break;
          case 'fade': op = e; break;
          case 'mask': it.el.inner.style.transform = `translate3d(0,${((1 - e) * 112).toFixed(2)}%,0)`; op = e > 0 ? 1 : 0; break;
          case 'pop': { const p = lt - it.at; s = lerp(it.from ?? 0.7, 1, spring(p, it.resp ?? 0.42, it.damp ?? 0.62)); op = clamp(p / 0.14); break; }
          case 'drop': { const p = lt - it.at; ty = lerp(-(it.dy), 0, spring(p, 0.5, 0.58)); op = clamp(p / 0.16); break; }
          case 'scaleIn': { s = lerp(it.from ?? 0.94, 1, e); op = it.fadeDur ? E.outCubic(prog(lt, it.at, it.at + it.fadeDur)) : e; break; }
          case 'none': break;
        }
        if (it.thump != null) { const p = lt - it.thump; if (p > 0 && p < 0.5) s *= 1 - 0.035 * Math.sin(Math.PI * clamp(p / 0.32)) * (p < 0.32 ? 1 : 0); }
        if (it.extra) extra = it.extra(lt);
        const target = it.type === 'mask' ? it.el.wrap : it.el;
        target.style.opacity = op.toFixed(3);
        target.style.transform = `translate3d(0,${ty.toFixed(2)}px,0)` + (s !== 1 ? ` scale(${s.toFixed(4)})` : '') + extra;
        target.style.visibility = op <= 0.001 ? 'hidden' : 'visible';
      }
      for (const fn of this.custom) fn(lt, 0);
    }
  }

  /** Il gesto del timbro: da grande a 1 con molla e rimbalzo, piccola rotazione che si assesta. */
  function stampTransform(lt, at, rot) {
    const p = lt - at;
    if (p <= 0) return { op: 0, tf: `scale(1.9) rotate(${rot + 14}deg)` };
    const k = spring(p, 0.34, 0.58);
    return { op: clamp(p / 0.07), tf: `scale(${lerp(1.9, 1, k).toFixed(4)}) rotate(${lerp(rot + 14, rot, k).toFixed(2)}deg)` };
  }
  /** Il timbro disegnato (ripiego senza immagine): scritta in tondo col nome, la data al centro. */
  function stampFor(s) {
    const [, m, d] = ymd(s.date);
    const bottom = `${s.city || 'Mensa Italia'} · ${MESI_BREVI[m - 1] || ''} ${String(s.date).slice(0, 4)}`;
    return Stamps.svg({ ink: s.scope, top: s.label, bottom, icon: s.national ? 'stella' : null, sub: `${String(d).padStart(2, '0')}.${String(m).padStart(2, '0')}`, seed: Stamps.hash(s.event + s.id) });
  }
  /** Mette il timbro in parent: l'immagine vera se c'e`, altrimenti (o se non si carica) quello disegnato. */
  function stampNode(parent, s) {
    const drawn = () => { parent.innerHTML = stampFor(s); parent.firstChild.style.cssText = 'width:100%;height:100%;overflow:visible'; };
    if (!s.image) { drawn(); return; }
    const img = document.createElement('img');
    img.className = 'stamp-img';
    img.alt = '';
    img.decoding = 'async';
    img.onerror = drawn;
    img.src = s.image;
    parent.appendChild(img);
  }

  /* ---------- risorse: file statici dell'estensione (la pagina ha il <base> giusto) ---------- */
  const asset = (name) => name;
  async function loadJSON(name) { const r = await fetch(name); if (!r.ok) throw new Error(name + ': ' + r.status); return r.json(); }

  /* ---------- logo Mensa Italia (vettoriale dal brand book, pag. 1) ---------- */
  // Il globo è il 30,5% della larghezza del logo: è l'area di rispetto su ogni lato.
  const LOGO_GLOBE = 46.69 / 153.33;
  function logoItalia(parent, x, y, w) {
    const img = document.createElement('img');
    img.src = asset('img/logo_mensa_italia.svg');
    Object.assign(img.style, { position: 'absolute', left: x + 'px', top: y + 'px', width: w + 'px' });
    parent.appendChild(img);
    const h = w * 211.71 / 153.33, m = w * LOGO_GLOBE;
    return { el: img, clear: [x - m, y - m, x + w + m, y + h + m], h };
  }

  /* ============================================================
     SLIDE
     Ogni slide: key (chiave del contratto), id (paragrafo della specifica),
     check(d) (null, o cosa manca nei dati per disegnarla), dur, tone
     (fondo), field (trama), trans (come si entra), build.
     Quali slide e in che ordine lo dice recap.slides, non il lettore.
     ============================================================ */
  const SLIDES = [];
  const def = (o) => SLIDES.push(o);

  // 3.1 Apertura — sempre
  def({
    key: 'apertura', id: '3.1', slug: 'apertura', check: () => null, dur: 4.5, tone: 't1', trans: 'open',
    field: { c1: [1080, 1920, 1250], c2: [0, 0, 700], dir: -0.5 },
    build(root, d, A) {
      const lw = 236, lx = (W - lw) / 2, ly = 286;
      const logo = logoItalia(root, lx, ly, lw);
      A.add(logo.el, { type: 'scaleIn', at: 0.05, dur: 0.9, from: 0.9, ease: E.outQuart });
      const mid = d.n > 0 ? ['Il tuo', 'in Mensa'] : ['Il', 'di Mensa Italia'];
      const l1 = M(root, mid[0], { x: 0, w: W, y: 770, s: 70, a: 'center' });
      A.add(l1, { type: 'mask', at: 0.3, dur: 0.7 });
      // le quattro cifre "atterrano" una dopo l'altra
      const yr = div(root, 'abs', { left: '0', top: '858px', width: W + 'px', display: 'flex', justifyContent: 'center' });
      [...String(YEAR)].forEach((ch, i) => {
        const c = T(yr, ch, { x: 0, y: 0, s: 330, f: 'b', cls: 'num' });
        c.style.position = 'relative';
        A.add(c, { type: 'drop', at: 0.42 + i * 0.1, dy: 150 });
      });
      const l3 = M(root, mid[1], { x: 0, w: W, y: 1160, s: 70, a: 'center' });
      A.add(l3, { type: 'mask', at: 0.8, dur: 0.7 });
      const dash = div(root, 'abs', { left: (W / 2 - 30) + 'px', top: '1318px', width: '60px', height: '5px', background: C.accent, transformOrigin: '50% 50%' });
      A.add(dash, { type: 'fade', at: 1.05, dur: 0.5, extra: (lt) => ` scaleX(${E.outCubic(prog(lt, 1.05, 1.65)).toFixed(3)})` });
      const nm = T(root, esc(d.name).toUpperCase(), { x: 0, w: W, y: 1362, s: 40, f: 'm', a: 'center', ls: '0.22em', cls: '' });
      fit(nm, W - 2 * X0, 24);
      A.add(nm, { type: 'rise', at: 1.15, dy: 30 });
      return { clear: [logo.clear] };
    },
  });

  /* Griglia dei timbri. Regola: fino a 2 timbri tasselli grandi in una riga;
     fino a 9 la griglia 3x3 del prototipo; poi colonne (fino a 6) e righe in
     piu`, con tasselli che si rimpiccioliscono per stare nel riquadro; oltre
     36 caselle, 35 timbri e l'ultima casella "+N". Il riquadro e` quello del
     prototipo (900 x 760 sotto il numero), la griglia vi sta centrata. */
  const GRID_MAX = 36, GRID_COLS = 6;
  function stampGrid(n, box) {
    const cells = Math.min(n, GRID_MAX), shown = n > GRID_MAX ? GRID_MAX - 1 : n;
    const cols = cells <= 2 ? Math.max(1, cells) : cells <= 9 ? 3 : Math.min(GRID_COLS, Math.ceil(Math.sqrt(cells)));
    const rows = Math.ceil(cells / cols), gk = 30 / 228;
    const tile = Math.min(cells === 1 ? 340 : cells === 2 ? 300 : 228, box.w / (cols + (cols - 1) * gk), box.h / (rows + (rows - 1) * gk));
    const gap = tile * gk;
    const gw = cols * tile + (cols - 1) * gap, gh = rows * tile + (rows - 1) * gap;
    const x0 = box.x + (box.w - gw) / 2, y0 = box.y + (box.h - gh) / 2;
    return { cells, shown, more: n - shown, cols, rows, tile, gap, pos: (i) => [x0 + (i % cols) * (tile + gap), y0 + Math.floor(i / cols) * (tile + gap)] };
  }

  // 3.2 I tuoi timbri — almeno 1 timbro
  def({
    key: 'timbri', id: '3.2', slug: 'timbri', check: (d) => (d.n >= 1 ? null : 'nessun timbro nei dati'), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 300, 900], c2: [0, 1920, 900], dir: 0.6 },
    build(root, d, A) {
      eyebrow(root, 'I TUOI TIMBRI'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      A.add(M(root, 'Quest’anno hai raccolto', { y: 306, s: 50 }), { type: 'mask', at: 0.3 });
      const row = div(root, 'abs row', { left: X0 + 'px', top: '378px' });
      const num = T(row, '0', { x: 0, y: 0, s: 300, f: 'b', cls: 'num' }); num.style.position = 'relative';
      const lab = T(row, pl(d.n, 'timbro.', 'timbri.'), { x: 0, y: 0, s: 100, f: 'b' }); Object.assign(lab.style, { position: 'relative', marginLeft: '26px' });
      // con tre cifre ("120 timbri.") la riga resta nello schermo
      { const k = stageScale(); num.textContent = String(d.n); let ns = 300; while (row.getBoundingClientRect().width / k > XW && ns > 160) { ns -= 20; num.style.fontSize = ns + 'px'; lab.style.fontSize = Math.round(ns / 3) + 'px'; } num.textContent = '0'; }
      // contatore legato ai timbri: sale a ogni timbro battuto (e compare col primo, mai "0 timbri")
      const g = stampGrid(d.n, { x: X0, y: 690, w: XW, h: 760 });
      const tile = g.tile;
      const shown = d.stamps.slice(0, g.shown);
      // con tanti timbri il battito accelera: tutti battuti entro ~3 s, come i 9 del prototipo
      const step = shown.length > 1 ? Math.min(0.27, 2.2 / (shown.length - 1)) : 0;
      const times = shown.map((_, i) => 0.85 + i * step);
      const riseStep = Math.min(0.05, 1.2 / g.cells);
      A.add(row, { type: 'pop', at: times[0] + 0.04, from: 0.86, resp: 0.4, damp: 0.6 });
      // il nome segue il numero mentre conta: mai "1 timbri."
      A.on((lt) => { const v = Math.max(1, Math.round(lerp(0, d.n, clamp(times.filter((t) => lt >= t).length / shown.length)))); num.textContent = String(v); lab.textContent = pl(v, 'timbro.', 'timbri.'); });
      shown.forEach((s, i) => {
        const [x, y] = g.pos(i);
        const t = div(root, 'tile', { left: x + 'px', top: y + 'px', width: tile + 'px', height: tile + 'px' });
        const rnd = Stamps.rng(Stamps.hash(s.event + s.id) + 7);
        const tileRot = (rnd() - 0.5) * 5;
        t.style.rotate = tileRot.toFixed(2) + 'deg';
        const sw = div(t, 'abs', { left: '7%', top: '7%', width: '86%', height: '86%' });
        stampNode(sw, s);
        const rot = (rnd() - 0.5) * 30;
        A.add(t, { type: 'rise', at: 0.4 + i * riseStep, dy: 40, thump: times[i] + 0.05 });
        A.on((lt) => { const k = stampTransform(lt, times[i], rot); sw.style.opacity = k.op; sw.style.transform = k.tf; });
      });
      const last = times[times.length - 1];
      if (g.more > 0) {
        // l'ultima casella: quanti timbri non stanno nella griglia
        const [x, y] = g.pos(g.shown);
        const t = div(root, 'tile', { left: x + 'px', top: y + 'px', width: tile + 'px', height: tile + 'px', display: 'flex', alignItems: 'center', justifyContent: 'center', color: C.brand, fontFamily: 'GothamBlack', fontSize: (tile * 0.3).toFixed(0) + 'px', letterSpacing: '-0.02em' }, '+' + g.more);
        A.add(t, { type: 'pop', at: last + 0.25, from: 0.6 });
      }
      const f = d.stamps[0];
      const sub = T(root, `Il primo il ${dataLunga(f.date)}, a ${q(short(f.event, 70))}.`, { y: 1494, s: 38, w: XW, cls: 'wrap', lh: 1.3 });
      A.add(sub, { at: last + 0.3, dy: 30 });
      const amp = 0.55 * Math.min(1, tile / 228);
      return { pulses: times.map((t, i) => { const [x, y] = g.pos(i); return { t: t + 0.05, x: x + tile / 2, y: y + tile / 2, amp }; }) };
    },
  });

  // 3.3 Dove sei stato — almeno 1 timbro con posizione
  def({
    key: 'mappa', id: '3.3', slug: 'mappa', check: (d) => (!d.mapRegions ? 'manca map' : !d.mapRegions.length ? 'nessuna regione riconoscibile in map.regions' : null), dur: 6.5, tone: 't3', trans: 'push',
    field: { c1: [0, 700, 800], c2: [1080, 1920, 600], dir: 2.2 },
    build(root, d, A, geo) {
      eyebrow(root, 'DOVE SEI STATO'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      const one = d.regionCount === 1;
      // mappa
      const mw = 720, sc = mw / geo.width, mh = geo.height * sc, mx = 278, my = 548;
      const svg = svgEl('svg', { viewBox: `0 0 ${geo.width} ${geo.height}`, width: mw, height: mh.toFixed(0) });
      Object.assign(svg.style, { position: 'absolute', left: mx + 'px', top: my + 'px', overflow: 'visible' });
      root.appendChild(svg);
      const P = (lat, lon) => [(lon - geo.proj.minLon) * geo.proj.kx * geo.proj.scale, (geo.proj.maxLat - lat) * geo.proj.scale];
      const gBase = svgEl('g', {}, svg), gLit = svgEl('g', {}, svg);
      const lit = {};
      for (const r of geo.regions) {
        svgEl('path', { d: r.d, fill: 'rgba(255,255,255,0.07)', stroke: 'rgba(147,163,209,0.75)', 'stroke-width': 1.6, 'stroke-linejoin': 'round', 'fill-rule': 'evenodd' }, gBase);
        if (d.mapRegions.includes(r.name)) lit[r.name] = svgEl('path', { d: r.d, fill: '#FFFFFF', stroke: '#FFFFFF', 'stroke-width': 1.6, 'stroke-linejoin': 'round', 'fill-rule': 'evenodd', opacity: 0 }, gLit);
      }
      A.add(svg, { type: 'rise', at: 0.35, dur: 0.9, dy: 40 });
      const litAt = d.mapRegions.map((_, i) => 1.0 + i * 0.32);
      A.on((lt) => d.mapRegions.forEach((n, i) => lit[n] && lit[n].setAttribute('opacity', E.outCubic(prog(lt, litAt[i], litAt[i] + 0.35)).toFixed(3))));
      // numero che conta con le regioni che si accendono
      const row = div(root, 'abs row', { left: X0 + 'px', top: '318px' });
      const num = T(row, '0', { x: 0, y: 0, s: 300, f: 'b', cls: 'num' }); num.style.position = 'relative';
      const lab = T(row, one ? 'regione.' : 'regioni.', { x: 0, y: 0, s: 100, f: 'b' }); Object.assign(lab.style, { position: 'relative', marginLeft: '26px' });
      A.add(row, { type: 'pop', at: litAt[0], from: 0.86, resp: 0.4, damp: 0.6 });
      A.on((lt) => { const v = Math.max(1, Math.round(d.regionCount * litAt.filter((t) => lt >= t).length / litAt.length)); num.textContent = String(v); lab.textContent = pl(v, 'regione.', 'regioni.'); });
      // casa, città, linea verso l'evento più lontano
      // senza punto casa niente etichetta CASA e niente linea
      const home = d.member.home ? P(d.member.home.lat, d.member.home.lon) : null;
      const gTop = svgEl('g', {}, svg);
      const cities = [];
      d.withPos.forEach((s) => { if (!cities.find((c) => (c.city || c.id) === (s.city || s.id))) cities.push(s); });
      const dots = cities.map((s) => {
        const [x, y] = P(s.lat, s.lon);
        const isHome = !!d.member.home && km(d.member.home, s) < 5;
        const g = svgEl('g', { transform: `translate(${x.toFixed(1)} ${y.toFixed(1)})` }, gTop);
        const inner = svgEl('g', {}, g);
        svgEl('circle', { r: isHome ? 13 : 10, fill: C.brand, stroke: isHome ? C.accent : C.brand, 'stroke-width': 4 }, inner);
        svgEl('circle', { r: 4.5, fill: isHome ? C.accent : '#FFFFFF' }, inner);
        return { inner, at: (litAt[d.mapRegions.indexOf(s.region)] ?? litAt[0]) + 0.1 };
      });
      A.on((lt) => dots.forEach((o) => { const p = lt - o.at; o.inner.setAttribute('transform', `scale(${p <= 0 ? 0 : lerp(0.2, 1, spring(p, 0.4, 0.55)).toFixed(3)})`); }));
      // etichetta CASA
      if (home) {
        const lh = div(root, 'abs', { left: mx + home[0] * sc - 150 + 'px', top: my + home[1] * sc - 78 + 'px', padding: '10px 16px 9px 20px', borderRadius: '10px', background: C.deep, color: C.accent, fontFamily: 'GothamBlack', fontSize: '22px', letterSpacing: '0.24em' }, 'CASA');
        A.add(lh, { type: 'fade', at: 1.2, dur: 0.5 });
      }
      const extra = {};
      if (!one && d.far && home) {
        const [fx, fy] = P(d.far.lat, d.far.lon);
        const cx = (home[0] + fx) / 2 + (fy - home[1]) * 0.28, cy = (home[1] + fy) / 2 - (fx - home[0]) * 0.28;
        const dPath = `M${home[0]} ${home[1]} Q${cx} ${cy} ${fx} ${fy}`;
        const path = svgEl('path', { d: dPath, fill: 'none', stroke: C.accent, 'stroke-width': 5.5, 'stroke-linecap': 'round' });
        gTop.insertBefore(path, gTop.firstChild);
        const len = path.getTotalLength();
        path.setAttribute('stroke-dasharray', `${len} ${len}`);
        const comet = svgEl('circle', { r: 7, fill: '#FFFFFF' }, gTop);
        const t0 = litAt[litAt.length - 1] + 0.35;
        A.on((lt) => {
          const k = E.inOutCubic(prog(lt, t0, t0 + 1.0));
          path.setAttribute('stroke-dashoffset', ((1 - k) * len).toFixed(1));
          // a regime una cometa percorre lenta la linea, da casa all'evento
          const c = lt - (t0 + 1.0);
          if (c > 0) { const u = (c % 2.6) / 2.6, pt = path.getPointAtLength(E.inOutSine(u) * len); comet.setAttribute('cx', pt.x); comet.setAttribute('cy', pt.y); comet.setAttribute('opacity', (Math.sin(Math.PI * u) * 0.9).toFixed(3)); }
          else comet.setAttribute('opacity', 0);
        });
        const mid = path.getPointAtLength(len * 0.5);
        const kmLab = T(root, `${d.far.km10} km`, { x: mx + mid.x * sc + 18, y: my + mid.y * sc - 52, s: 40, f: 'b', c: C.accent });
        // l'etichetta resta dentro lo schermo anche con la linea sul bordo
        const kw = kmLab.getBoundingClientRect().width / stageScale();
        if (mx + mid.x * sc + 18 + kw > W - 40) kmLab.style.left = (W - 40 - kw) + 'px';
        A.add(kmLab, { type: 'pop', at: t0 + 0.9, from: 0.6 });
        extra.sub = `Il più lontano da casa: ${q(short(d.far.event, 60))}, a ${d.far.km10} km.`;
        extra.subAt = t0 + 0.4;
      } else if (one) {
        extra.sub = `Hai giocato in casa: tutto ${inReg(d.mapRegions[0])}.`;
        extra.subAt = 1.6;
      }
      // piu` regioni ma senza il piu` lontano (niente casa): nessuna riga sotto
      if (extra.sub) {
        const sub = T(root, extra.sub, { y: 1530, s: 38, w: XW, cls: 'wrap', lh: 1.3 });
        A.add(sub, { at: extra.subAt, dy: 30 });
      }
      return {};
    },
  });

  // 3.4 Il tuo mese — almeno 3 timbri
  def({
    key: 'mese', id: '3.4', slug: 'mese', check: (d) => (!d.months ? 'manca month o month.counts non ha 12 mesi' : !(d.best >= 0 && d.best < 12) ? 'month.best fuori da 1-12' : Math.max(...d.months) <= 0 ? 'month.counts tutti a zero' : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 0, 900], c2: [0, 1920, 1000], dir: 1.0 },
    build(root, d, A) {
      eyebrow(root, 'IL TUO MESE'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      A.add(M(root, 'Il tuo mese è stato', { y: 306, s: 56 }), { type: 'mask', at: 0.3 });
      const big = M(root, MESI[d.best] + '.', { y: 386, s: 190, f: 'b', w: 960 });
      fit(big.inner, XW, 80);
      A.add(big, { type: 'mask', at: 0.5, dur: 0.8, ease: E.outQuart });
      const max = Math.max(...d.months), bw = 54, gap = (XW - 12 * bw) / 11, base = 1290, hMax = 470;
      // primo tempo: le barre crescono e il mese vincente si accende
      // secondo tempo (≈2,5 s): ogni mese riceve il suo numero, poi la riga dei mesi attivi
      const bestAt = 1.75, numsAt = 2.5;
      let k = 0;
      const bars = d.months.map((c, i) => {
        const x = X0 + i * (bw + gap);
        const h = c ? (c / max) * hMax : 10;
        const b = div(root, 'abs', { left: x + 'px', top: base - h + 'px', width: bw + 'px', height: h + 'px', borderRadius: '10px 10px 4px 4px', background: c ? C.lav : 'rgba(147,163,209,0.3)', transformOrigin: '50% 100%' });
        const lab = T(root, MESI_INIZIALI[i], { x, y: base + 22, s: 28, w: bw, a: 'center', c: C.lav, f: i === d.best ? 'b' : 'm' });
        A.add(lab, { type: 'fade', at: 0.7 + i * 0.04, dur: 0.4 });
        let val = null, valAt = 0;
        if (c) {
          valAt = i === d.best ? bestAt + 0.1 : numsAt + (k++) * 0.09;
          val = T(root, String(c), { x, y: base - h - (i === d.best ? 62 : 48), w: bw, a: 'center', s: i === d.best ? 44 : 34, f: 'b', c: i === d.best ? '#fff' : C.lav });
          A.add(val, { type: 'pop', at: valAt, from: 0.4 });
        }
        return { b, c, lab, at: 0.8 + i * 0.07, valAt };
      });
      A.on((lt) => bars.forEach((o, i) => {
        const p = lt - o.at;
        o.b.style.transform = `scaleY(${p <= 0 ? 0 : spring(p, 0.5, 0.68).toFixed(4)})`;
        if (i === d.best) o.b.style.background = mix(C.lav, '#FFFFFF', E.outCubic(prog(lt, bestAt, bestAt + 0.4)));
        // le iniziali dei mesi con almeno un timbro diventano bianche quando arriva il loro numero
        o.lab.style.color = o.c ? mix(C.lav, '#FFFFFF', E.outCubic(prog(lt, o.valAt, o.valAt + 0.3))) : C.lav;
      }));
      bars.forEach((o) => A.add(o.b, { type: 'none' }));
      const sub = T(root, `${d.activeMonths} ${pl(d.activeMonths, 'mese', 'mesi')} su 12 con almeno un timbro.`, { y: 1402, s: 44, w: XW, cls: 'wrap' });
      A.add(sub, { at: numsAt + k * 0.09 + 0.15, dy: 30 });
      if (d.curiosity) {
        const pill = div(root, 'pill', { left: X0 + 'px', top: '1490px', height: '78px', padding: '0 34px 0 28px', fontSize: '32px' }, `<i class="dot"></i>${d.curiosity}`);
        A.add(pill, { at: numsAt + k * 0.09 + 0.7, dy: 24 });
      }
      return {};
    },
  });

  // 3.5 Che socio sei — almeno 3 timbri. L'unica slide a fondo chiaro: la pagina di carta.
  def({
    key: 'profilo', id: '3.5', slug: 'profilo', check: (d) => (d.profileUnknown ? `profilo sconosciuto «${d.profileUnknown}»` : !d.profile ? 'manca profile' : null), dur: 6.5, tone: 'paper', light: true, trans: 'cornice',
    field: { c1: [0, 1920, 760], c2: [1080, 120, 520], dir: 0.4 },
    build(root, d, A) {
      const blue = C.brand, soft = '#6B7DB8';
      const ey = eyebrow(root, 'CHE SOCIO SEI');
      ey.style.color = blue; ey.querySelector('.lav').style.color = soft; ey.querySelector('.dash').style.background = blue;
      A.add(ey, { at: 0.25, dy: 20 });
      A.add(M(root, 'Il tuo profilo:', { y: 306, s: 60, c: blue }), { type: 'mask', at: 0.35 });
      const big = M(root, d.profile.nome + '.', { y: 382, s: 150, f: 'b', w: 960, c: blue });
      fit(big.inner, XW, 60);
      A.add(big, { type: 'mask', at: 0.5, dur: 0.8, ease: E.outQuart });
      // il timbro battuto grande direttamente sulla pagina (≈78% della larghezza)
      const R = 420, cx = 540, cy = 990;
      const sw = div(root, 'abs', { left: cx - R + 'px', top: cy - R + 'px', width: 2 * R + 'px', height: 2 * R + 'px' },
        Stamps.svg({ ink: 'riconoscimento', top: d.profile.nome, bottom: `Mensa Italia · Recap ${YEAR}`, icon: d.profile.icon, sub: d.profile.sigla(d), seed: 2026 }));
      sw.firstChild.style.cssText = 'width:100%;height:100%;overflow:visible';
      const at = 1.25;
      A.on((lt) => { const k = stampTransform(lt, at, -8); sw.style.opacity = k.op; sw.style.transform = k.tf; });
      A.add(sw, { type: 'none' });
      const sub = T(root, esc(d.profile.riga(d)), { y: 1428, s: 52, w: XW, cls: 'wrap', lh: 1.2, c: blue });
      A.add(sub, { at: 1.9, dy: 30 });
      // secondo tempo: il dettaglio che giustifica il profilo, una voce alla volta.
      // Le voci vanno sotto la riga (che puo` andare a capo); oltre 8 si
      // rimpiccioliscono, oltre 12 l'ultima diventa "+N".
      let items = d.profile.elenco(d).filter(Boolean);
      if (items.length > 12) items = [...items.slice(0, 11), `+${items.length - 11}`];
      if (items.length) {
        const top = 1428 + sub.getBoundingClientRect().height / stageScale() + 22;
        const small = items.length > 8;
        const list = div(root, 'abs', { left: X0 + 'px', top: top + 'px', width: XW + 'px', display: 'flex', flexWrap: 'wrap', gap: small ? '10px 12px' : '12px 14px' });
        const step = Math.min(0.22, 1.8 / items.length);
        items.forEach((name, i) => {
          const chip = div(list, '', { position: 'relative', padding: small ? '9px 16px 7px' : '11px 20px 9px', borderRadius: '999px', border: `2.5px solid ${blue}`, color: blue, fontFamily: 'GothamMedium', fontSize: small ? '23px' : '27px', letterSpacing: '0.12em', whiteSpace: 'nowrap' }, esc(name).toUpperCase());
          A.add(chip, { type: 'pop', at: 2.6 + i * step, from: 0.6 });
        });
      }
      return { pulses: [{ t: at + 0.05, x: cx, y: cy, amp: 1.1 }], clear: [[cx - R + 10, cy - R + 10, cx + R - 10, cy + R - 10]] };
    },
  });

  // 3.6 In compagnia — almeno 1 timbro
  def({
    key: 'compagnia', id: '3.6', slug: 'compagnia', check: (d) => (!d.company ? 'manca company' : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [0, 1920, 1100], c2: [1080, 0, 500], dir: -0.9 },
    build(root, d, A) {
      eyebrow(root, 'IN COMPAGNIA'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      const N = d.company.members;
      A.add(M(root, 'Hai condiviso un evento con', { y: 306, s: 50 }), { type: 'mask', at: 0.3 });
      const num = T(root, '0', { y: 380, s: 300, f: 'b', cls: 'num' });
      A.add(num, { type: 'rise', at: 0.62, dy: 60 });
      const lab = M(root, `${pl(N, 'socio diverso.', 'soci diversi.')}`, { y: 614, s: 84, f: 'b' });
      A.add(lab, { type: 'mask', at: 0.72 });
      // un globo per socio: la trama del marchio diventa le persone.
      // 18 colonne come nel prototipo finche` i globi stanno nei 640 px sotto
      // il numero (216 soci); oltre, piu` colonne e globi piu` piccoli.
      // Oltre 3000 si disegnano 3000 globi e il numero arriva comunque a N.
      const G = Math.min(N, 3000), gy = 820, hBox = 640;
      let cols = 18;
      while (Math.ceil(G / cols) * (XW / cols) > hBox && cols < 90) cols++;
      const pitch = XW / cols, rad = 15.5 * pitch / 50, sw = pitch / 50;
      const svg = svgEl('svg', { width: XW, height: Math.ceil(G / cols) * pitch, viewBox: `0 0 ${XW} ${Math.ceil(G / cols) * pitch}` });
      Object.assign(svg.style, { position: 'absolute', left: X0 + 'px', top: gy + 'px', overflow: 'visible' });
      root.appendChild(svg);
      const K = d.company.busiest ? d.company.busiest.redemptions : 0;
      const rnd = Stamps.rng(212);
      const idx = [...Array(G).keys()];
      for (let i = G - 1; i > 0; i--) { const j = Math.floor(rnd() * (i + 1)); [idx[i], idx[j]] = [idx[j], idx[i]]; }
      const hot = new Set(idx.slice(0, Math.min(K, G)));
      const c0 = 0.65, c1 = 2.25;
      const inv = (y) => 1 - Math.cbrt(1 - y); // inversa di outCubic
      const globes = [];
      for (let i = 0; i < G; i++) {
        const x = (i % cols) * pitch + pitch / 2, y = Math.floor(i / cols) * pitch + pitch / 2;
        const g = svgEl('g', { transform: `translate(${x.toFixed(1)} ${y.toFixed(1)}) scale(0)` }, svg);
        const ring = svgEl('circle', { r: rad, fill: 'none', stroke: C.lav, 'stroke-width': 3.2 * sw }, g);
        const inner = svgEl('path', { d: `M0 ${-rad}A${rad * 0.48} ${rad} 0 0 0 0 ${rad}A${rad * 0.48} ${rad} 0 0 0 0 ${-rad}M${-rad} 0L${rad} 0M0 ${-rad}L0 ${rad}`, fill: 'none', stroke: C.lav, 'stroke-width': 1.6 * sw }, g);
        globes.push({ g, ring, inner, x, y, at: c0 + (c1 - c0) * inv((i + 1) / G), hot: hot.has(i) });
      }
      const hotAt = c1 + 0.4;
      A.on((lt, x) => {
        let count = 0;
        for (const o of globes) {
          const p = lt - o.at;
          if (p >= 0) count++;
          const s = p <= 0 ? 0 : lerp(0.3, 1, spring(p, 0.36, 0.6));
          o.g.setAttribute('transform', `translate(${o.x.toFixed(1)} ${o.y.toFixed(1)}) scale(${s.toFixed(3)})`);
          if (o.hot) {
            const hp = clamp((lt - hotAt - (o.x + o.y) * 0.0009) / 0.3);
            const col = mix(C.lav, C.accent, hp);
            o.ring.setAttribute('stroke', col); o.inner.setAttribute('stroke', col);
            o.ring.setAttribute('fill', hp > 0 ? `rgba(112,209,242,${(0.22 * hp).toFixed(3)})` : 'none');
          }
        }
        const v = G ? Math.min(N, Math.round(N * count / G)) : N;
        num.textContent = String(v);
        lab.inner.textContent = pl(v, 'socio diverso.', 'soci diversi.');
      });
      A.add(svg, { type: 'none' });
      if (d.company.busiest) {
        const sub = T(root, `Il più affollato: ${q(short(d.company.busiest.event, 70))}, eravate in <span class="b acc">${K}</span>.`, { y: 1496, s: 38, w: XW, cls: 'wrap', lh: 1.3 });
        A.add(sub, { at: hotAt + 0.1, dy: 30 });
      }
      return {};
    },
  });

  // 3.7 Per chi organizza — almeno 1 evento organizzato
  def({
    key: 'organizza', id: '3.7', slug: 'organizza', check: (d) => (!d.org ? 'manca organizer' : d.org.events < 1 ? 'organizer.events è zero' : null), dur: 6.5, tone: 't3', trans: 'push',
    field: { c1: [1080, 1200, 900], c2: [0, 200, 500], dir: 2.6 },
    build(root, d, A) {
      eyebrow(root, 'PER CHI ORGANIZZA'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      const ne = d.org.events, people = d.org.people;
      A.add(M(root, `Hai organizzato <span class="b">${ne} ${pl(ne, 'evento', 'eventi')}</span>`, { y: 306, s: 56 }), { type: 'mask', at: 0.3 });
      A.add(M(root, 'e portato', { y: 380, s: 56 }), { type: 'mask', at: 0.4 });
      const row = div(root, 'abs row', { left: X0 + 'px', top: '462px' });
      const num = T(row, people > 0 ? '1' : '0', { x: 0, y: 0, s: 320, f: 'b', cls: 'num' }); num.style.position = 'relative';
      const lab = T(row, pl(people, 'persona.', 'persone.'), { x: 0, y: 0, s: 104, f: 'b' }); Object.assign(lab.style, { position: 'relative', marginLeft: '26px' });
      A.add(row, { type: 'rise', at: 0.5, dy: 60 });
      // "254 persone." non deve uscire dallo schermo: si stringe il numero
      { const k = stageScale(), was = num.textContent; num.textContent = String(people); let ns = 320; while (row.getBoundingClientRect().width / k > XW && ns > 180) { ns -= 20; num.style.fontSize = ns + 'px'; lab.style.fontSize = Math.round(ns * 104 / 320) + 'px'; } num.textContent = was; }
      // una persona = un globo (la trama del marchio), raggruppati per evento
      // (i piu` partecipati, al massimo 3): il contatore sale con i globi che
      // compaiono e arriva alle persone di tutti gli eventi. I gruppi stanno
      // tra 870 e 1430: 10 colonne come nel prototipo, poi piu` colonne e globi
      // piu` piccoli; se non basta, ogni evento mostra al massimo le righe che
      // gli spettano (il numero accanto al nome resta quello vero).
      const top = d.org.top.slice(0, 3);
      const yTop = 870, hBox = 560, head = 62, after = 40;
      let cols = 10;
      const need = (c) => top.reduce((a, e) => a + head + Math.ceil(e.people / c) * (XW / c) + after, 0) - after;
      while (need(cols) > hBox && cols < 36) cols++;
      const pitch = XW / cols, rad = 30 * pitch / 88, sw = pitch / 88;
      const maxRows = top.length ? Math.max(1, Math.floor((hBox - top.length * (head + after) + after) / top.length / pitch)) : 0;
      let y = yTop, idx = 0;
      const shownOf = (e) => (need(cols) > hBox ? Math.min(e.people, cols * maxRows) : e.people);
      const total = top.reduce((a, e) => a + shownOf(e), 0);
      const t0 = 0.75, t1 = 2.0, hotAt = 2.6;
      const globes = [];
      top.forEach((e, i) => {
        const isTop = i === 0;
        const name = T(root, `${q(short(e.event, 44))} <span class="b">· ${e.people}</span>`, { y, s: 38, c: C.lav });
        fit(name, XW, 28);
        A.add(name, { at: 0.7 + i * 0.15, dy: 24 });
        const n = shownOf(e), rowsN = Math.ceil(n / cols);
        const svg = svgEl('svg', { width: XW, height: rowsN * pitch, viewBox: `0 0 ${XW} ${rowsN * pitch}` });
        Object.assign(svg.style, { position: 'absolute', left: X0 + 'px', top: y + head + 'px', overflow: 'visible' });
        root.appendChild(svg);
        A.add(svg, { type: 'none' });
        for (let j = 0; j < n; j++) {
          const x = (j % cols) * pitch + pitch / 2, yy = Math.floor(j / cols) * pitch + pitch / 2;
          const g = svgEl('g', {}, svg);
          const ring = svgEl('circle', { r: rad, fill: 'none', stroke: C.lav, 'stroke-width': 4 * sw }, g);
          const inner = svgEl('path', { d: `M0 ${-rad}A${rad * 0.48} ${rad} 0 0 0 0 ${rad}A${rad * 0.48} ${rad} 0 0 0 0 ${-rad}M${-rad} 0L${rad} 0`, fill: 'none', stroke: C.lav, 'stroke-width': 2 * sw }, g);
          globes.push({ g, ring, inner, x, y: yy, at: t0 + (t1 - t0) * (1 - Math.cbrt(1 - (idx + 1) / total)), hot: isTop, name });
          idx++;
        }
        y += head + rowsN * pitch + after;
      });
      A.on((lt) => {
        let c = 0;
        for (const o of globes) {
          const p = lt - o.at; if (p >= 0) c++;
          o.g.setAttribute('transform', `translate(${o.x} ${o.y}) scale(${(p <= 0 ? 0 : lerp(0.3, 1, spring(p, 0.36, 0.6))).toFixed(3)})`);
          if (o.hot) { const h = E.outCubic(prog(lt, hotAt, hotAt + 0.35)); const col = mix(C.lav, '#FFFFFF', h); o.ring.setAttribute('stroke', col); o.inner.setAttribute('stroke', col); o.ring.setAttribute('fill', `rgba(255,255,255,${(0.16 * h).toFixed(3)})`); }
        }
        const v = globes.length ? Math.max(people > 0 ? 1 : 0, Math.round(people * c / globes.length)) : people;
        num.textContent = String(v); lab.textContent = pl(v, 'persona.', 'persone.');
      });
      // secondo tempo: l'evento più partecipato si accende e arriva la riga
      if (d.org.best) {
        const sub = T(root, `Il più partecipato: <span class="b">${q(short(d.org.best.event, 70))}</span>.`, { y: Math.max(y + 10, 1440), s: 46, w: XW, cls: 'wrap', lh: 1.3 });
        A.add(sub, { at: hotAt + 0.2, dy: 30 });
      }
      return {};
    },
  });

  // 3.8 Il tuo gruppo locale — sempre, se c'è una regione in anagrafica.
  // La sagoma della regione, un punto per evento raggruppato nella sua città.
  // Regioni accorpate (Piemonte con la Valle d'Aosta, Puglia con la
  // Basilicata): la sagoma e` l'unione, col solo contorno esterno.
  let maskUid = 0;
  def({
    key: 'gruppo_locale', id: '3.8', slug: 'gruppo-locale', check: (d) => (!d.local ? 'manca local_group' : !d.local.shape.length ? `regione «${d.local.region}» senza sagoma sulla mappa` : null), dur: 6.5, tone: 't2', trans: 'tende',
    field: { c1: [1080, 1920, 1000], c2: [0, 500, 600], dir: -1.6 },
    build(root, d, A, geo) {
      const N = d.local.events, mine = d.n > 0;
      const cities = d.local.cities.filter((c) => c.lat != null && c.events > 0).map((c) => ({ ...c }));
      eyebrow(root, mine ? 'IL TUO GRUPPO LOCALE' : 'VICINO A TE'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      const head = M(root, inReg(d.local.region, true), { y: 306, s: 60 });
      fit(head.inner, XW, 36);
      A.add(head, { type: 'mask', at: 0.3 });
      const num = T(root, N > 0 ? '1' : '0', { y: 384, s: 300, f: 'b', cls: 'num' });
      A.add(num, { type: 'rise', at: 0.68, dy: 60 });
      // senza citta` (eventi senza posizione) niente "in 0 citta`": la frase finisce qui
      const withCities = mine || d.local.cities.length > 0;
      const evl = M(root, `${pl(N, 'evento', 'eventi')} nel ${YEAR}${withCities && !mine ? ',' : '.'}`, { y: 618, s: 84, f: 'b' });
      A.add(evl, { type: 'mask', at: 0.75 });
      const beat2 = 2.5;
      if (!mine && withCities) {
        const nc = d.local.cities.length;
        A.add(M(root, `in <span class="acc">${nc}</span> ${pl(nc, 'città', 'città')}.`, { y: 716, s: 84, f: 'b' }), { type: 'mask', at: beat2 });
      }
      // sagoma della regione (o delle regioni accorpate): si adatta al riquadro libero
      const regs = d.local.shape.map((n) => geo.regions.find((r) => r.name === n)).filter(Boolean);
      let x0 = 1e9, y0 = 1e9, x1 = -1e9, y1 = -1e9;
      for (const reg of regs) {
        const nums = reg.d.match(/-?\d+(\.\d+)?/g).map(Number);
        for (let i = 0; i < nums.length; i += 2) { x0 = Math.min(x0, nums[i]); x1 = Math.max(x1, nums[i]); y0 = Math.min(y0, nums[i + 1]); y1 = Math.max(y1, nums[i + 1]); }
      }
      const box = mine ? { x: 110, y: 742, w: 860, h: 630 } : { x: 150, y: 880, w: 780, h: 640 };
      const sc = Math.min(box.w / (x1 - x0), box.h / (y1 - y0));
      const ox = box.x + (box.w - (x1 - x0) * sc) / 2 - x0 * sc, oy = box.y + (box.h - (y1 - y0) * sc) / 2 - y0 * sc;
      const svg = svgEl('svg', { width: W, height: H, viewBox: `0 0 ${W} ${H}` });
      Object.assign(svg.style, { position: 'absolute', left: 0, top: 0, overflow: 'visible' });
      root.appendChild(svg);
      const tf = `translate(${ox.toFixed(1)} ${oy.toFixed(1)}) scale(${sc.toFixed(4)})`;
      const shapeAttrs = { 'stroke-linejoin': 'round', 'fill-rule': 'evenodd' };
      if (regs.length === 1) {
        svgEl('path', { d: regs[0].d, transform: tf, fill: 'rgba(255,255,255,0.08)', stroke: C.lav, 'stroke-width': 3, 'vector-effect': 'non-scaling-stroke', ...shapeAttrs }, svg);
      } else {
        // unione: il riempimento di tutte, e un tratto doppio mascherato
        // dall'interno dell'unione (resta solo la meta` esterna del bordo)
        const id = 'lgm' + (maskUid++);
        const mask = svgEl('mask', { id, maskUnits: 'userSpaceOnUse', x: 0, y: 0, width: W, height: H }, svgEl('defs', {}, svg));
        svgEl('rect', { width: W, height: H, fill: '#fff' }, mask);
        const mg = svgEl('g', { transform: tf }, mask);
        regs.forEach((r) => svgEl('path', { d: r.d, fill: '#000', ...shapeAttrs }, mg));
        const fg = svgEl('g', { transform: tf }, svg);
        regs.forEach((r) => svgEl('path', { d: r.d, fill: 'rgba(255,255,255,0.08)', stroke: 'rgba(255,255,255,0.08)', 'stroke-width': 0.6, 'vector-effect': 'non-scaling-stroke', ...shapeAttrs }, fg));
        const og = svgEl('g', { mask: `url(#${id})` }, svg);
        const sg = svgEl('g', { transform: tf }, og);
        regs.forEach((r) => svgEl('path', { d: r.d, fill: 'none', stroke: C.lav, 'stroke-width': 6, 'vector-effect': 'non-scaling-stroke', ...shapeAttrs }, sg));
      }
      A.add(svg, { type: 'rise', at: 0.45, dur: 0.9, dy: 40 });
      const P = (lat, lon) => [ox + (lon - geo.proj.minLon) * geo.proj.kx * geo.proj.scale * sc, oy + (geo.proj.maxLat - lat) * geo.proj.scale * sc];
      // punti: a girasole attorno alla città, quelli del socio al centro.
      // Con tanti eventi i punti si rimpiccioliscono.
      const dr = N > 120 ? 6 : N > 60 ? 7.5 : N > 20 ? 9.5 : 13, sp = dr * 1.42, t0 = 0.75, t1 = 1.95;
      const nDots = cities.reduce((a, c) => a + c.events, 0);
      const dots = [];
      let idx = 0;
      // gruppi vicini (Milano e Pavia) non si sovrappongono: li si scosta appena
      cities.forEach((c) => { [c._x, c._y] = P(c.lat, c.lon); c._r = sp * Math.sqrt(c.events) + dr; });
      for (let it = 0; it < 40; it++) for (const a of cities) for (const b of cities) {
        if (a === b) continue;
        const dx = b._x - a._x, dy = b._y - a._y, dd = Math.hypot(dx, dy) || 1, need = a._r + b._r + 14;
        if (dd < need) { const push = (need - dd) / 2, wa = b._r / (a._r + b._r), wb = 1 - wa; a._x -= (dx / dd) * push * wa * 2; a._y -= (dy / dd) * push * wa * 2; b._x += (dx / dd) * push * wb * 2; b._y += (dy / dd) * push * wb * 2; }
      }
      cities.forEach((c) => {
        const cx = c._x, cy = c._y;
        const g = svgEl('g', {}, svg);
        for (let k = 0; k < c.events; k++) {
          const r = sp * Math.sqrt(k + 0.4), a = k * 2.39996;
          const e = svgEl('circle', { cx: (cx + Math.cos(a) * r).toFixed(1), cy: (cy + Math.sin(a) * r).toFixed(1), r: dr, fill: mine ? C.lav : '#FFFFFF' }, g);
          dots.push({ e, cx: cx + Math.cos(a) * r, cy: cy + Math.sin(a) * r, at: t0 + (t1 - t0) * (idx / Math.max(1, nDots - 1)), mine: k < c.mine });
          idx++;
        }
        c._at = dots[dots.length - c.events].at;
      });
      // nomi delle città accanto ai punti. Il prototipo li metteva a mano; qui
      // si prova a destra, a sinistra, sopra, sotto, e si tiene il primo posto
      // dentro lo schermo che non copre altri punti o nomi. Al massimo 8 nomi,
      // dalle città più attive; chi non trova posto resta solo punti.
      const k = stageScale(), taken = [];
      const hits = (b) => taken.some((o) => b.x0 < o.x1 && b.x1 > o.x0 && b.y0 < o.y1 && b.y1 > o.y0)
        || cities.some((c) => { const nx = clamp(c._x, b.x0, b.x1), ny = clamp(c._y, b.y0, b.y1); return Math.hypot(nx - c._x, ny - c._y) < c._r + 4; });
      let labelled = 0;
      cities.forEach((c, i) => {
        if (labelled >= 8) return;
        const el = T(root, esc(c.city).toUpperCase(), { s: 28, ls: '0.14em', f: 'm', x: 0, y: 0 });
        const rc = el.getBoundingClientRect(), w = rc.width / k, h = rc.height / k;
        const cand = [
          [c._x + c._r + 16, c._y - h / 2], [c._x - c._r - 16 - w, c._y - h / 2],
          [c._x - w / 2, c._y - c._r - 10 - h], [c._x - w / 2, c._y + c._r + 10],
          // poi in diagonale, un poco piu` in la`
          [c._x + c._r + 10, c._y - c._r - h], [c._x - c._r - 10 - w, c._y - c._r - h],
          [c._x + c._r + 10, c._y + c._r], [c._x - c._r - 10 - w, c._y + c._r],
        ];
        const ok = cand.map(([x, y]) => ({ x0: x, y0: y, x1: x + w, y1: y + h })).find((b) => b.x0 >= 40 && b.x1 <= W - 40 && b.y0 >= box.y - 30 && b.y1 <= box.y + box.h + 20 && !hits(b));
        if (!ok) { el.remove(); return; }
        taken.push(ok);
        labelled++;
        el.style.left = ok.x0 + 'px'; el.style.top = ok.y0 + 'px';
        A.add(el, { type: 'rise', dy: 16, at: mine ? c._at + 0.1 : beat2 + 0.15 + i * 0.18, dur: 0.5 });
      });
      const mineAt = beat2;
      let mk = 0;
      dots.forEach((o) => { if (o.mine) o.mineAt = mineAt + (mk++) * 0.12; });
      A.on((lt) => {
        let count = 0;
        for (const o of dots) {
          const p = lt - o.at; if (p >= 0) count++;
          let s = p <= 0 ? 0 : lerp(0.2, 1, spring(p, 0.36, 0.6));
          if (o.mine) {
            const mp = lt - o.mineAt;
            if (mp > 0) { s *= lerp(1.8, 1, spring(mp, 0.34, 0.5)); o.e.setAttribute('fill', C.accent); } else o.e.setAttribute('fill', C.lav);
          }
          o.e.setAttribute('r', (dr * s).toFixed(2));
        }
        // il numero arriva agli eventi della regione anche se qualche evento non ha posizione
        const v = dots.length ? Math.max(N > 0 ? 1 : 0, Math.min(N, Math.round(N * count / dots.length))) : N;
        num.textContent = String(v);
        evl.inner.textContent = `${pl(v, 'evento', 'eventi')} nel ${YEAR}${withCities && !mine ? ',' : '.'}`;
      });
      if (mine) {
        const yy = box.y + box.h + 40;
        const t = T(root, `Tu c’eri a <span class="acc">${d.local.attended}</span>.`, { y: yy, s: 64, f: 'b' });
        A.add(t, { at: mineAt + 0.1, dy: 30 });
        // il gradino lo decide il calcolo (zero sotto i 3 timbri o per chi si e` nascosto)
        if (d.local.tier > 0) {
          const pill = div(root, 'pill', { left: X0 + 'px', top: yy + 104 + 'px', height: '78px', padding: '0 34px 0 28px', fontSize: '32px' }, `<i class="dot"></i>Sei tra il ${d.local.tier}% dei soci più presenti`);
          A.add(pill, { at: mineAt + 0.9, dy: 24 });
        }
      }
      return {};
    },
  });

  // 3.9 Il 2026 di Mensa Italia — sempre. Senza timbri arriva subito dopo l'apertura.
  def({
    key: 'mensa_italia', id: '3.9', slug: 'mensa-italia', check: (d) => (!d.assoc ? 'manca association' : null), dur: 6.5, tone: 't1', trans: (d) => (d.n > 0 ? 'cornice' : 'tende'),
    field: { c1: [1080, 1920, 1200], c2: [0, 1920, 500], dir: -0.3 },
    build(root, d, A) {
      const lw = 150, lx = X0, ly = 268;
      const logo = logoItalia(root, lx, ly, lw);
      A.add(logo.el, { type: 'scaleIn', at: 0.75, dur: 0.8, from: 0.92, ease: E.outQuart }); // dopo che il passaggio l'ha scoperto tutto
      const ey = div(root, 'eyebrow', { top: '598px' }, `<i class="dash"></i>RECAP ${YEAR} <span class="lav">|&nbsp;IL ${YEAR} DI MENSA ITALIA</span>`);
      A.add(ey, { at: 0.35, dy: 20 });
      const a = d.assoc;
      const rows = [[a.events, 'eventi,'], [a.stamps, 'timbri,'], [a.attendances, 'presenze<br>registrate,'], [a.regions, 'regioni.']];
      rows.forEach(([v, l], i) => {
        const y = 662 + i * 212;
        const r = div(root, 'abs', { left: X0 + 'px', top: y + 'px', display: 'flex', alignItems: 'last baseline', gap: '28px' });
        const n = T(r, '0', { x: 0, y: 0, s: 196, f: 'b', cls: 'num' }); n.style.position = 'relative';
        const t = T(r, l, { x: 0, y: 0, s: 52, lh: 1.08 }); t.style.position = 'relative';
        const at = 0.55 + i * 0.22;
        A.add(r, { at, dy: 50 });
        A.on((lt) => { n.textContent = String(Math.max(1, Math.round(v * E.outExpo(prog(lt, at - 0.1, at + 1.3))))); });
      });
      // secondo tempo: la regione più attiva, col suo pin
      if (a.topRegion) {
        // una regione lunga ("Friuli-Venezia Giulia") manda a capo la riga, il pin resta sulla prima
        const sub = div(root, 'abs', { left: X0 + 'px', top: '1528px', width: XW + 'px', display: 'flex', alignItems: 'flex-start', gap: '22px' });
        div(sub, '', { flex: 'none', marginTop: '17px', width: '22px', height: '22px', borderRadius: '50%', background: C.accent, boxShadow: `0 0 0 8px rgba(112,209,242,0.25)` });
        const tl = T(sub, `La regione più attiva: <span class="b">${esc(a.topRegion)}</span>.`, { x: 0, y: 0, s: 48, cls: 'wrap', lh: 1.2 });
        Object.assign(tl.style, { position: 'relative', flex: '1', textWrap: 'pretty' });
        A.add(sub, { at: 2.6, dy: 30 });
      }
      return { clear: [logo.clear] };
    },
  });

  // 3.10 Chiusura — card da condividere (con timbri) o invito (senza)
  def({
    key: 'card', id: '3.10', slug: 'card', check: (d) => (d.n >= 1 ? null : 'nessun timbro nei dati'), dur: 8, tone: 't3', trans: 'cornice', lead: 0,
    field: { c1: [0, 1920, 900], c2: [1080, 0, 700], dir: 0.8 },
    build(root, d, A) {
      const cx = 130, cy = 236, cw = 820, ch = 1250;
      const card = div(root, 'card', { left: cx + 'px', top: cy + 'px', width: cw + 'px', height: ch + 'px' });
      // logo Mensa Member 2026, versione positiva su bianco pieno
      const lw = 184, lh = lw * 2000 / 1174, ly = 64;
      const logo = document.createElement('img');
      logo.src = asset('img/member2026_positivo.webp');
      Object.assign(logo.style, { position: 'absolute', left: (cw - lw) / 2 + 'px', top: ly + 'px', width: lw + 'px' });
      card.appendChild(logo);
      const blue = C.brand;
      let y = ly + lh + 66;
      const ey = T(card, `IL MIO ${YEAR} IN MENSA`, { x: 0, w: cw, a: 'center', y, s: 24, ls: '0.3em', c: '#6B7DB8' });
      const nm = T(card, esc(d.name), { x: 0, w: cw, a: 'center', y: y + 40, s: 54, f: 'b', c: blue });
      fit(nm, cw - 100, 30);
      y += 140;
      const rule = div(card, 'abs', { left: '70px', top: y + 'px', width: cw - 140 + 'px', height: '4px', background: C.accent, transformOrigin: '50% 50%' });
      const stats = [
        ['TIMBRI', String(d.n)],
        [pl(d.regionCount, 'REGIONE', 'REGIONI'), d.regionCount ? String(d.regionCount) : '—'],
        ['PROFILO', d.profile ? d.profile.nome : '—'],
        ['IL MIO MESE', d.months && d.best >= 0 && d.best < 12 ? MESI[d.best] : '—'],
      ].filter((r) => r[1] !== '—');
      const rowsEl = stats.map(([k, v], i) => {
        const ry = y + 28 + i * 86;
        const r = div(card, 'abs', { left: '70px', top: ry + 'px', width: cw - 140 + 'px', height: '86px', borderBottom: i < stats.length - 1 ? '2px solid #E3E7F2' : 'none' });
        const kk = T(r, k, { x: 0, y: 30, s: 22, ls: '0.26em', c: '#6B7DB8' });
        const vv = T(r, ty(v), { x: 0, y: 14, s: 50, f: 'b', c: blue, w: cw - 140, a: 'right' });
        // "Di casa ai nazionali" non deve coprire l'etichetta a sinistra
        fit(vv, cw - 140 - kk.getBoundingClientRect().width / stageScale() - 30, 30);
        return r;
      });
      y += 28 + stats.length * 86 + 24;
      // i timbri veri, in piccolo, e il timbro del profilo battuto sulla card
      const mini = 66, mg = 10, perRow = 5;
      // al massimo 10 caselle: oltre, 9 timbri e "+N"
      const ms = d.stamps.length > 10 ? d.stamps.slice(0, 9) : d.stamps;
      const minis = ms.map((s, i) => {
        const m = div(card, 'abs', { left: 70 + (i % perRow) * (mini + mg) + 'px', top: y + Math.floor(i / perRow) * (mini + mg) + 'px', width: mini + 'px', height: mini + 'px' });
        stampNode(m, s);
        m.style.rotate = (((Stamps.hash(s.event + s.id) % 21) - 10)) + 'deg';
        return m;
      });
      if (d.stamps.length > 10) {
        div(card, 'abs', { left: 70 + 4 * (mini + mg) + 'px', top: y + (mini + mg) + 'px', width: mini + 'px', height: mini + 'px', borderRadius: '50%', border: `2.5px solid ${blue}`, color: blue, display: 'flex', alignItems: 'center', justifyContent: 'center', fontFamily: 'GothamBlack', fontSize: '22px' }, '+' + (d.stamps.length - 9));
      }
      const ps = 250, psx = cw - 70 - ps + 18, psy = y - 26;
      // con pochi dati (1-2 timbri: niente profilo ne' mese) la card si accorcia
      // e resta centrata nello spazio del prototipo, senza un bianco vuoto in fondo
      const need = Math.max(y + 2 * (mini + mg), d.profile ? psy + ps : 0) + 64;
      let top = cy, hh = ch;
      if (need < ch) { hh = need; top = cy + (ch - need) / 2; card.style.height = hh + 'px'; card.style.top = top + 'px'; }
      const pst = div(card, 'abs', { left: psx + 'px', top: psy + 'px', width: ps + 'px', height: ps + 'px' },
        d.profile ? Stamps.svg({ ink: 'riconoscimento', top: d.profile.nome, bottom: `Mensa Italia · Recap ${YEAR}`, icon: d.profile.icon, sub: d.profile.sigla(d), seed: 2026 }) : '');
      if (pst.firstChild) pst.firstChild.style.cssText = 'width:100%;height:100%;overflow:visible';
      const stampAt = 2.2;
      A.add(card, { type: 'scaleIn', at: 0.15, dur: 0.95, fadeDur: 0.3, from: 0.9, ease: E.outQuart, thump: stampAt + 0.05, extra: (lt) => ` translateY(${((1 - E.outQuart(prog(lt, 0.15, 1.1))) * 140).toFixed(1)}px)` });
      // la card entra già composta (logo, nome, dati, timbri): mai il logo da solo su fondo vuoto.
      // Secondo tempo: il timbro del profilo viene battuto sulla card.
      A.on((lt) => { const k = stampTransform(lt, stampAt, -12); pst.style.opacity = k.op; pst.style.transform = k.tf; });
      const btn = div(root, 'btn', { left: '300px', top: '1546px', width: '480px', height: '96px', fontSize: '34px', border: '3px solid #fff', color: '#fff' }, 'Condividi la card');
      A.add(btn, { at: 2.9, dy: 24 });
      return { pulses: d.profile ? [{ t: stampAt + 0.05, x: cx + psx + ps / 2, y: top + psy + ps / 2, amp: 0.9 }] : [], clear: [[cx - 40, top - 40, cx + cw + 40, top + hh + 40]] };
    },
  });

  // 3.10 Chiusura senza timbri — "Nel 2027 il primo timbro?"
  def({
    key: 'invito', id: '3.10', slug: 'invito', check: () => null, dur: 7.5, tone: 't3', trans: 'cornice',
    field: { c1: [1080, 300, 800], c2: [0, 1920, 700], dir: 0.3 },
    build(root, d, A) {
      eyebrow(root, 'E ORA'); A.add(root.lastChild, { at: 0.2, dy: 20 });
      // il posto vuoto del primo timbro: due anelli tratteggiati, la scritta in tondo
      const R = 220, cxp = 540, cyp = 590;
      const slot = div(root, 'abs', { left: cxp - R + 'px', top: cyp - R + 'px', width: 2 * R + 'px', height: 2 * R + 'px' }, `
        <svg viewBox="-100 -100 200 200" style="width:100%;height:100%;overflow:visible">
          <defs><path id="slotT" d="M -67 0 A 67 67 0 0 1 67 0"/><path id="slotB" d="M -79 0 A 79 79 0 0 0 79 0"/></defs>
          <g class="ring"><circle r="89" fill="none" stroke="#fff" stroke-width="3" stroke-dasharray="7 7.5"/></g>
          <circle r="59" fill="none" stroke="${C.lav}" stroke-width="1.6" stroke-dasharray="3 4"/>
          <text font-family="GothamBlack" font-size="13" letter-spacing="2.2" text-anchor="middle" fill="#fff"><textPath href="#slotT" startOffset="50%">IL TUO PRIMO TIMBRO</textPath></text>
          <text font-family="GothamMedium" font-size="11" letter-spacing="2.4" text-anchor="middle" fill="${C.lav}"><textPath href="#slotB" startOffset="50%">MENSA ITALIA</textPath></text>
          <text y="14" font-family="GothamBlack" font-size="40" text-anchor="middle" fill="#fff">${YEAR + 1}</text>
        </svg>`);
      const ring = slot.querySelector('.ring');
      A.add(slot, { type: 'pop', at: 0.35, from: 0.8, resp: 0.5, damp: 0.7 });
      A.on((lt) => { ring.setAttribute('transform', `rotate(${(lt * 6).toFixed(2)})`); });
      A.add(M(root, `Nel ${YEAR + 1}`, { y: 868, s: 80 }), { type: 'mask', at: 0.6 });
      const big = M(root, 'il primo timbro?', { y: 958, s: 120, f: 'b', w: 960 });
      fit(big.inner, XW, 60);
      A.add(big, { type: 'mask', at: 0.75, dur: 0.8, ease: E.outQuart });
      if (d.next) {
        const card = div(root, 'abs', { left: X0 + 'px', top: '1150px', width: XW + 'px', height: '300px', borderRadius: '44px', background: '#fff' });
        const [, m, dd] = ymd(d.next.date);
        const db = div(card, 'abs', { left: '34px', top: '34px', width: '200px', height: '232px', borderRadius: '30px', background: C.brand });
        T(db, giorno(d.next.date).slice(0, 3).toUpperCase(), { x: 0, y: 30, w: 200, a: 'center', s: 26, ls: '0.2em', c: C.lav });
        T(db, String(dd), { x: 0, y: 68, w: 200, a: 'center', s: 104, f: 'b', cls: 'num' });
        T(db, MESI_BREVI[m - 1], { x: 0, y: 172, w: 200, a: 'center', s: 30, ls: '0.2em' });
        T(card, 'Il prossimo vicino a te', { x: 270, y: 50, s: 30, c: C.brand });
        const ev = T(card, q(d.next.event), { x: 270, y: 98, s: 50, f: 'b', c: C.brand }); fit(ev, 600, 30);
        // la citta` puo` mancare (evento senza posizione): allora solo l'ora
        const where = [esc(d.next.city), d.next.time ? `ore ${d.next.time}` : ''].filter(Boolean).join(', ');
        const wh = T(card, `${giorno(d.next.date)} ${dataLunga(d.next.date)}${where ? `,<br>${where}` : ''}`, { x: 270, y: 172, s: 34, c: C.brand, lh: 1.3 });
        fit(wh, 600, 24);
        A.add(card, { at: 1.4, dy: 50 });
      } else {
        // nessun evento in calendario nella sua regione: l'invito non resta
        // monco, rimanda all'elenco degli eventi dell'app
        const t = T(root, 'Nella tua regione non ci sono ancora eventi in calendario: nell’app trovi tutti gli altri, anche quelli nazionali.', { y: 1180, s: 42, w: XW, cls: 'wrap', lh: 1.3, c: C.lav });
        A.add(t, { at: 1.4, dy: 40 });
      }
      {
        const btn = div(root, 'btn', { left: '300px', top: '1500px', width: '480px', height: '104px', fontSize: '36px', background: '#fff', color: C.brand }, d.next ? 'Apri l’evento' : 'Guarda gli eventi');
        const halo = div(root, 'btn', { left: '300px', top: '1500px', width: '480px', height: '104px', border: `3px solid ${C.accent}` });
        A.add(btn, { at: 1.9, dy: 24 });
        A.add(halo, { type: 'none' });
        // a regime un alone lento invita al tocco
        A.on((lt, x) => { const u = lt < 2.8 ? -1 : ((lt - 2.8) % 1.8) / 1.8; halo.style.opacity = u < 0 ? 0 : ((1 - u) * 0.9 * (1 - x)).toFixed(3); halo.style.transform = `scale(${u < 0 ? 1 : (1 + u * 0.16).toFixed(3)}, ${u < 0 ? 1 : (1 + u * 0.5).toFixed(3)})`; });
      }
      return { clear: [[cxp - R - 20, cyp - R - 20, cxp + R + 20, cyp + R + 20]] };
    },
  });

  /* ============================================================
     PASSAGGI TRA SLIDE
     Tre gesti: "tende" (taglio diagonale della M che scende e svela la
     slide nuova), "cornice" (il quadrato stondato del logo che si apre dal
     centro), "push" (le due slide scorrono insieme verso l'alto).
     La slide nuova è ritagliata dentro la forma, la vecchia fuori:
     lo schermo è sempre pieno, nessun fotogramma vuoto.
     ============================================================ */
  const TAN = Math.tan((28 * Math.PI) / 180); // la pendenza dei tagli della M
  const TR = { tende: [0.1, 0.9], cornice: [0.15, 0.8], push: [0.15, 0.9], open: [0, 0.95] };
  const pushE = E.inOutSine; // curva morbida per lo scorrimento (1,05 s)
  const tendeC = (p, sign) => { const a = 540 * TAN + 220; return -a + E.inOutCubic(p) * (H + 2 * a); };
  const tendeY = (c, sign, x) => c + sign * (x - 540) * TAN;
  // all'apertura la cornice parte già visibile al centro: il primo fotogramma non è vuoto
  const frameS = (p, kind) => (kind === 'open' ? 0.2 + 0.8 * E.outCubic(p) : E.inOutCubic(p)) * 3300;
  function rrPath(cx, cy, S) {
    const r = S * 0.23, x = cx - S / 2, y = cy - S / 2;
    return `M${x + r} ${y}H${x + S - r}A${r} ${r} 0 0 1 ${x + S} ${y + r}V${y + S - r}A${r} ${r} 0 0 1 ${x + S - r} ${y + S}H${x + r}A${r} ${r} 0 0 1 ${x} ${y + S - r}V${y + r}A${r} ${r} 0 0 1 ${x + r} ${y}Z`;
  }
  /** Ritaglio della slide che entra (side='in') o che esce (side='out'). */
  function clipFor(kind, p, sign, side) {
    if (kind === 'tende') {
      const c = tendeC(p, sign), yl = tendeY(c, sign, 0), yr = tendeY(c, sign, W);
      return side === 'in' ? `polygon(0 -10px, ${W}px -10px, ${W}px ${yr}px, 0 ${yl}px)` : `polygon(0 ${yl}px, ${W}px ${yr}px, ${W}px ${H + 10}px, 0 ${H + 10}px)`;
    }
    if (kind === 'cornice' || kind === 'open') {
      const S = Math.max(0.01, frameS(p, kind));
      const rr = rrPath(540, 960, S);
      return side === 'in' ? `path('${rr}')` : `path(evenodd, 'M-10 -10H${W + 10}V${H + 10}H-10Z${rr}')`;
    }
    return 'none';
  }
  function drawBg(svg, from, to, kind, p, sign) {
    let html = `<rect width="${W}" height="${H}" fill="${from}"/>`;
    if (kind === 'tende') {
      const c = tendeC(p, sign);
      const poly = (c0, c1) => `0,${tendeY(c0, sign, 0)} ${W},${tendeY(c0, sign, W)} ${W},${tendeY(c1, sign, W)} 0,${tendeY(c1, sign, 0)}`;
      html += `<polygon points="${poly(-2000, c)}" fill="${to}"/>`;
      html += `<polygon points="${poly(c - 100, c - 18)}" fill="${C.deep}" opacity="0.8"/>`;
      html += `<polygon points="${poly(c - 178, c - 146)}" fill="${C.deep}" opacity="0.55"/>`;
      html += `<polygon points="${poly(c - 9, c + 1)}" fill="${C.accent}"/>`;
    } else if (kind === 'cornice' || kind === 'open') {
      const S = frameS(p, kind);
      html += `<path d="${rrPath(540, 960, S)}" fill="${to}"/>`;
      if (S > 8) {
        html += `<path d="${rrPath(540, 960, S)}" fill="none" stroke="${C.accent}" stroke-width="8"/>`;
        if (S > 80) html += `<path d="${rrPath(540, 960, S - 60)}" fill="none" stroke="#fff" stroke-opacity="0.5" stroke-width="3"/>`;
      }
    } else if (kind === 'push') {
      const off = pushE(p) * H;
      html += `<rect y="${H - off}" width="${W}" height="${off + 2}" fill="${to}"/><rect y="${H - off - 3}" width="${W}" height="6" fill="${C.accent}"/>`;
    }
    svg.innerHTML = html;
  }

  /* ============================================================
     TRAMA A MEZZATINTA: piccoli globi di grandezza variabile
     ============================================================ */
  const GRID = 40, RMAX = 14.5;
  function drawHalftone(ctx, t, fA, fB, m, pulses, clears, trans, light = 0) {
    ctx.clearRect(0, 0, W, H);
    const F = {
      c1: fA.c1.map((v, i) => lerp(v, fB.c1[i], m)), c2: fA.c2.map((v, i) => lerp(v, fB.c2[i], m)), dir: lerp(fA.dir, fB.dir, m),
    };
    const cd = Math.cos(F.dir), sd = Math.sin(F.dir);
    const gc = `rgba(${Math.round(lerp(255, 24, light))},${Math.round(lerp(255, 66, light))},${Math.round(lerp(255, 149, light))},${lerp(0.16, 0.13, light).toFixed(3)})`;
    ctx.strokeStyle = gc;
    ctx.fillStyle = gc;
    for (let gy = GRID / 2; gy < H; gy += GRID) {
      for (let gx = GRID / 2; gx < W; gx += GRID) {
        const d1 = Math.hypot(gx - F.c1[0], gy - F.c1[1]) / F.c1[2], d2 = Math.hypot(gx - F.c2[0], gy - F.c2[1]) / F.c2[2];
        const cloud = Math.max(Math.pow(clamp(1 - d1), 1.25), 0.8 * Math.pow(clamp(1 - d2), 1.25));
        const w1 = 0.5 + 0.5 * Math.sin((gx * cd + gy * sd) * 0.011 - t * 1.1);
        const w2 = 0.5 + 0.5 * Math.sin(gx * 0.0047 - gy * 0.0068 + t * 0.55);
        let s = cloud * (0.25 + 0.75 * (0.65 * w1 + 0.35 * w2));
        for (const p of pulses) {
          const dt = t - p.t;
          if (dt < 0 || dt > 1.4) continue;
          const rr = dt * 900, dd = Math.hypot(gx - p.x, gy - p.y) - rr;
          s += p.amp * Math.exp(-(dd * dd) / (2 * 70 * 70)) * (1 - dt / 1.4);
        }
        if (trans) s += trans(gx, gy);
        for (const [x0, y0, x1, y1, wt] of clears) {
          if (wt <= 0) continue;
          const dx = Math.max(x0 - gx, 0, gx - x1), dy = Math.max(y0 - gy, 0, gy - y1);
          const k = clamp(Math.hypot(dx, dy) / 40);
          s *= 1 - wt * (1 - k);
        }
        const r = clamp(s, 0, 1.15) * RMAX;
        if (r < 1.1) continue;
        if (r < 4.2) { ctx.beginPath(); ctx.arc(gx, gy, r, 0, Math.PI * 2); ctx.fill(); continue; }
        const lw = Math.max(1.2, r * 0.2);
        ctx.lineWidth = lw;
        ctx.beginPath(); ctx.arc(gx, gy, r - lw / 2, 0, Math.PI * 2); ctx.stroke();
        ctx.lineWidth = Math.max(0.9, lw * 0.55);
        ctx.beginPath();
        ctx.ellipse(gx, gy, (r - lw) * 0.46, r - lw, 0, 0, Math.PI * 2);
        ctx.moveTo(gx - r + lw, gy); ctx.lineTo(gx + r - lw, gy);
        ctx.stroke();
      }
    }
  }

  /* ============================================================
     TIMELINE
     ============================================================ */
  let state = null;
  let geoP = null;
  const BY_KEY = Object.fromEntries(SLIDES.map((s) => [s.key, s]));

  /** Prepara il recap: costruisce le slide di recap.slides, nell'ordine dato.
      Una slide sconosciuta, con dati mancanti o che si rompe mentre si
      costruisce viene saltata: il resto del recap si vede comunque.
      Ritorna { slides, skipped } per la pagina che ospita il lettore. */
  async function init(recap, images) {
    geoP = geoP || loadJSON('data/italy.json');
    GEO = await geoP;
    const geo = GEO;
    await document.fonts.load('100px GothamBlack');
    await document.fonts.load('100px GothamMedium');
    await document.fonts.ready;
    const d = adapt(recap || {}, images || {});
    YEAR = d.year;
    const skipped = [];
    const keys = Array.isArray(d.slides) ? d.slides : [];
    if (!keys.length) skipped.push({ key: '', reason: 'il recap non ha slide (slides vuoto)' });
    if (d.mapUnknown && d.mapUnknown.length) skipped.push({ key: 'mappa', partial: true, reason: `regioni non riconosciute sulla mappa: ${d.mapUnknown.join(', ')}` });
    const host = $('#slides');
    host.innerHTML = '';
    let t = 0;
    const slides = [];
    keys.forEach((key) => {
      const s = BY_KEY[key];
      if (!s) { skipped.push({ key, reason: 'slide sconosciuta al lettore' }); return; }
      const why = s.check(d);
      if (why) { skipped.push({ key, reason: why }); return; }
      const i = slides.length;
      const root = div(host, 'slide');
      root.dataset.id = s.id;
      root.dataset.key = s.key;
      const inner = div(root, 'inner');
      root.style.display = 'block'; // visibile durante la costruzione, per misurare i testi
      const A = new Anim();
      let extra;
      try {
        extra = s.build(inner, d, A, geo) || {};
      } catch (err) {
        root.remove();
        skipped.push({ key, reason: 'errore nel disegnarla: ' + (err && err.message ? err.message : String(err)) });
        return;
      }
      root.style.display = 'none';
      const trans = i === 0 ? 'open' : typeof s.trans === 'function' ? s.trans(d) : s.trans;
      // con cornice e push la slide nuova si vede presto: la si fa partire un poco prima
      const lead = s.lead ?? ({ tende: 0.3, cornice: 0.35, push: 0.4 }[trans] || 0);
      slides.push({ def: s, root, inner, A, lead, light: !!s.light, start: t, dur: s.dur, tone: TONE[s.tone], field: s.field, trans, sign: i % 2 ? 1 : -1, pulses: extra.pulses || [], clear: extra.clear || [] });
      t += s.dur;
    });
    // le immagini (loghi, timbri) devono essere pronte prima del primo fotogramma
    const imgs = [...document.images];
    await Promise.all(imgs.map((im) => (im.complete ? 0 : new Promise((r) => { im.addEventListener('load', r, { once: true }); im.addEventListener('error', r, { once: true }); }))));
    await Promise.all(imgs.map((im) => (im.isConnected && im.decode ? im.decode().catch(() => 0) : 0)));
    const pbar = $('#progress');
    pbar.innerHTML = slides.map(() => '<div><i></i></div>').join('');
    const pulses = [];
    slides.forEach((s) => s.pulses.forEach((p) => pulses.push({ ...p, t: s.start + p.t - s.lead })));
    state = slides.length ? { d, slides, total: t, pulses, bars: [...pbar.querySelectorAll('i')], ctx: $('#ht').getContext('2d'), bg: $('#bg') } : null;
    if (state) seekTo(0);
    else { $('#ht').getContext('2d').clearRect(0, 0, W, H); $('#bg').innerHTML = ''; }
    return {
      total: t, skipped,
      slides: slides.map((s, i) => ({ index: i, key: s.def.key, id: s.def.id, start: s.start, dur: s.dur })),
    };
  }

  /** Avanzamento della transizione d'entrata della slide k al tempo t (null se fuori). */
  function transAt(slides, k, t) {
    const s = slides[k];
    const [pre, post] = TR[s.trans];
    if (t < s.start - pre || t > s.start + post) return null;
    return prog(t, s.start - pre, s.start + post);
  }

  function seekTo(tAbs) {
    if (!state) return;
    const { slides, total } = state;
    const t = clamp(tAbs, 0, total - 1e-6);
    let i = slides.findIndex((s) => t >= s.start && t < s.start + s.dur);
    if (i < 0) i = slides.length - 1;
    // transizione in corso: quella d'entrata della corrente o della successiva
    let k = -1, p = 1;
    for (const j of [i, i + 1]) { if (j < slides.length) { const q = transAt(slides, j, t); if (q !== null && q < 1) { k = j; p = q; break; } } }
    const cur = slides[i];
    let from = cur.tone, to = cur.tone, kind = 'none', sign = 1, fieldA = cur.field, fieldB = cur.field, m = 1;
    if (k >= 0) {
      const nx = slides[k], pv = slides[k - 1];
      kind = nx.trans; sign = nx.sign; to = nx.tone; from = pv ? pv.tone : C.deep;
      fieldA = pv ? pv.field : nx.field; fieldB = nx.field; m = pv ? E.inOutSine(p) : 1;
    }
    drawBg(state.bg, from, to, kind, p, sign);
    // slide: la corrente, più quella che esce o entra durante il passaggio
    slides.forEach((s, j) => {
      const lt = t - s.start;
      let vis = j === i, clip = 'none', tf = '', op = 1;
      if (k >= 0 && j === k) { vis = true; clip = clipFor(kind, p, sign, 'in'); if (kind === 'push') tf = `translate3d(0,${((1 - pushE(p)) * H).toFixed(1)}px,0)`; }
      if (k >= 0 && j === k - 1) {
        vis = true;
        const x = E.inOutSine(p);
        if (kind === 'tende') { clip = clipFor(kind, p, sign, 'out'); s.inner.style.transform = `translate3d(0,${(x * 70).toFixed(1)}px,0)`; op = 1 - 0.45 * x; }
        else if (kind === 'cornice') { clip = clipFor(kind, p, sign, 'out'); s.inner.style.transform = `scale(${(1 - 0.07 * x).toFixed(4)})`; op = 1 - 0.5 * x; }
        else if (kind === 'push') { tf = `translate3d(0,${(-pushE(p) * H).toFixed(1)}px,0)`; s.inner.style.transform = ''; }
      } else s.inner.style.transform = '';
      s.root.style.display = vis ? 'block' : 'none';
      if (!vis) return;
      s.root.style.clipPath = clip;
      s.root.style.transform = tf;
      s.inner.style.opacity = op.toFixed(3);
      s.A.update(lt + s.lead);
    });
    // zone senza trama (area di rispetto dei loghi), pesate sulla presenza della slide
    const clears = [];
    let light = 0;
    slides.forEach((s, j) => {
      let w = j === i ? 1 : 0;
      if (k >= 0 && j === k) w = s.trans === 'open' ? 1 : p;
      if (k >= 0 && j === k - 1) w = 1 - p;
      for (const c of s.clear) clears.push([...c, w]);
      if (s.light) light = Math.max(light, w);
    });
    // fondo chiaro (pagina di carta): barra e trama passano al blu del marchio
    const barFill = mix('#FFFFFF', C.brand, light);
    state.bars.forEach((b) => { b.style.background = barFill; b.parentNode.style.background = light > 0 ? `rgba(${Math.round(lerp(255, 24, light))},${Math.round(lerp(255, 66, light))},${Math.round(lerp(255, 149, light))},${lerp(0.28, 0.18, light).toFixed(3)})` : ''; });
    // la trama reagisce al passaggio: un'onda lungo la tenda, la cornice o la giuntura
    let trans = null;
    if (k >= 0 && p > 0 && p < 1) {
      const env = Math.sin(Math.PI * p);
      if (kind === 'tende') {
        const c = tendeC(p, sign);
        trans = (x, y) => { const dd = y - tendeY(c, sign, x) + 90; return 0.9 * env * Math.exp(-(dd * dd) / (2 * 120 * 120)); };
      } else if (kind === 'cornice' || kind === 'open') {
        const R = frameS(p, kind) / 2;
        trans = (x, y) => { const dd = Math.max(Math.abs(x - 540), Math.abs(y - 960)) - R + 50; return 0.85 * env * Math.exp(-(dd * dd) / (2 * 100 * 100)); };
      } else {
        const yy = H - pushE(p) * H;
        trans = (x, y) => { const dd = y - yy; return 0.7 * env * Math.exp(-(dd * dd) / (2 * 170 * 170)); };
      }
    }
    drawHalftone(state.ctx, t, fieldA, fieldB, m, state.pulses, clears, trans, light);
    // barra di avanzamento a segmenti
    state.bars.forEach((b, j) => {
      const s = slides[j];
      const f = j < i ? 1 : j > i ? 0 : clamp((t - s.start) / s.dur);
      b.style.transform = `scaleX(${f.toFixed(4)})`;
    });
  }

  // per player.js
  window.RecapEngine = { init, seekTo, total: () => (state ? state.total : 0) };
})();
