/* Lettore in tempo reale del recap, dentro l'iframe della pagina "Recap".
   Portato da recap2026/prototype/src/player.js: tocco a destra avanti, nel
   terzo sinistro indietro, tenere premuto per la pausa; frecce e barra
   spaziatrice da tastiera.

   Parla solo con la pagina che lo ospita (window.parent), con postMessage:
   - riceve { ns, type: 'load', recap, images } e { ns, type: 'cmd', cmd, index };
   - manda { ns, type: 'ready' }, { ns, type: 'loaded', slides, skipped, total },
     { ns, type: 'error', message } e { ns, type: 'state', index, paused, ended }.

   Il motore disegna su un canvas 1080x1920 (RecapEngine.canvas). Chi
   registra il video lo pilota da se': RecapPlayer.suspend() ferma il ciclo
   in tempo reale (nessun seekTo da requestAnimationFrame) e ignora tocchi,
   tasti e comandi della pagina; RecapPlayer.resume() riprende dal punto in
   cui era, ridisegnando quel fotogramma. */
(() => {
  'use strict';
  const NS = 'mensa-recap';
  const stage = document.getElementById('stage');
  const post = (msg) => window.parent.postMessage({ ns: NS, ...msg }, window.origin);

  // Il canvas del motore e` 1080x1920 e il browser, rimpicciolendolo via CSS
  // fino a 258-456 px, lo campiona male (lettere piccole spezzate). Qui sopra
  // il palco si mostra quindi una copia ai pixel veri dello schermo, ridotta
  // a passi di meta` (ogni passo fa la media di 2x2 pixel) e poi al lato
  // giusto. Il canvas del motore resta nel palco, sotto: e` quello che si
  // registra. La copia non prende i tocchi (pointer-events: none).
  const view = document.createElement('canvas');
  view.id = 'recap-view';
  Object.assign(view.style, { position: 'absolute', left: '0', top: '0', pointerEvents: 'none' });
  document.body.appendChild(view);
  const vctx = view.getContext('2d');
  let chain = [];
  function present() {
    if (!view.width || typeof RecapEngine === 'undefined' || !RecapEngine.canvas) return;
    let src = RecapEngine.canvas;
    for (const c of chain) { c.x.drawImage(src, 0, 0, c.cv.width, c.cv.height); src = c.cv; }
    vctx.imageSmoothingEnabled = true;
    vctx.imageSmoothingQuality = 'high';
    vctx.drawImage(src, 0, 0, view.width, view.height);
  }
  function layout() {
    // Finche' la pagina tiene nascosto il lettore (mentre carica il recap di
    // un socio) l'iframe non ha dimensioni: non c'e` niente da disporre, e
    // la catena qui sotto, con un lato di 1 px, non finirebbe mai (540, 270,
    // ... 2, 1, 1, 1: bloccava la pagina). Si rifa` tutto al primo resize.
    if (window.innerWidth < 2 || window.innerHeight < 2) return;
    const s = Math.min(window.innerWidth / 1080, window.innerHeight / 1920);
    const x = (window.innerWidth - 1080 * s) / 2, y = (window.innerHeight - 1920 * s) / 2;
    stage.style.transform = `translate(${x}px, ${y}px) scale(${s})`;
    const dpr = window.devicePixelRatio || 1, w = Math.max(1, Math.round(1080 * s * dpr)), h = Math.max(1, Math.round(1920 * s * dpr));
    Object.assign(view.style, { left: x + 'px', top: y + 'px', width: 1080 * s + 'px', height: 1920 * s + 'px' });
    if (view.width !== w || view.height !== h) {
      view.width = w; view.height = h;
      chain = [];
      for (let cw = 540, ch = 960; cw >= w && cw >= 2; cw = Math.round(cw / 2), ch = Math.round(ch / 2)) {
        const cv = document.createElement('canvas');
        cv.width = cw; cv.height = ch;
        chain.push({ cv, x: cv.getContext('2d') });
      }
    }
    present();
  }
  window.addEventListener('resize', layout);
  layout();

  let slides = [], total = 0, t = 0, last = null, held = false, paused = false, ended = true, loadSeq = 0;
  let holdTimer = null, downAt = 0, lastSent = '', suspended = false;

  const curIndex = () => { const i = slides.findIndex((s) => t >= s.start && t < s.start + s.dur); return i < 0 ? slides.length - 1 : i; };
  function report() {
    const st = { index: slides.length ? curIndex() : -1, paused: paused || held, ended };
    const k = JSON.stringify(st);
    if (k !== lastSent) { lastSent = k; post({ type: 'state', ...st }); }
  }
  function go(to) {
    if (!slides.length) return;
    t = Math.max(0, Math.min(total - 0.001, to));
    ended = false;
    RecapEngine.seekTo(t);
    report();
  }
  function next() { if (!slides.length) return; const i = curIndex(); if (i + 1 < slides.length) go(slides[i + 1].start); else go(total - 0.001); }
  function prev() { if (!slides.length) return; const i = curIndex(); if (t - slides[i].start > 0.8 || i === 0) go(slides[i].start); else go(slides[i - 1].start); }
  function setPaused(v) { paused = v; stage.classList.toggle('paused', paused); report(); }

  // ogni seekTo (del lettore, della pagina o di chi prova dalla console)
  // segna la copia da rifare; la si rifa` una volta per fotogramma dello
  // schermo. Da sospeso no: chi registra pilota il canvas e lo schermo resta
  // sull'ultimo fotogramma del lettore.
  let dirty = true;
  const engineSeek = RecapEngine.seekTo;
  RecapEngine.seekTo = (x) => { engineSeek(x); dirty = true; };

  function frame(now) {
    if (suspended) { last = null; requestAnimationFrame(frame); return; }
    if (last !== null && !held && !paused && !ended && slides.length) {
      t += Math.min(0.1, (now - last) / 1000);
      if (t >= total) { t = total - 0.001; ended = true; }
      RecapEngine.seekTo(t);
      report();
    }
    last = now;
    if (dirty) { dirty = false; present(); }
    requestAnimationFrame(frame);
  }
  requestAnimationFrame(frame);

  stage.addEventListener('pointerdown', (e) => {
    if (e.button > 0 || suspended) return;
    downAt = performance.now();
    holdTimer = setTimeout(() => { held = true; stage.classList.add('held'); report(); }, 200);
  });
  const release = (e) => {
    clearTimeout(holdTimer);
    if (suspended) return;
    if (held) { held = false; stage.classList.remove('held'); report(); return; }
    if (performance.now() - downAt > 600) return;
    const r = stage.getBoundingClientRect();
    ((e.clientX - r.left) / r.width < 1 / 3 ? prev : next)();
  };
  stage.addEventListener('pointerup', release);
  stage.addEventListener('pointercancel', () => { clearTimeout(holdTimer); held = false; stage.classList.remove('held'); report(); });
  stage.addEventListener('contextmenu', (e) => e.preventDefault());

  function command(cmd, index) {
    if (cmd === 'next') next();
    else if (cmd === 'prev') prev();
    else if (cmd === 'toggle') { if (ended) { setPaused(false); go(0); } else setPaused(!paused); }
    else if (cmd === 'pause') setPaused(true);
    else if (cmd === 'play') setPaused(false);
    else if (cmd === 'restart') { setPaused(false); go(0); }
    else if (cmd === 'goto' && slides[index]) go(slides[index].start);
  }
  window.addEventListener('keydown', (e) => {
    if (suspended) return;
    if (e.key === 'ArrowRight') next();
    else if (e.key === 'ArrowLeft') prev();
    else if (e.key === ' ') { command('toggle'); e.preventDefault(); }
  });

  window.addEventListener('message', async (e) => {
    if (e.source !== window.parent || !e.data || e.data.ns !== NS) return;
    const m = e.data;
    if (m.type === 'cmd') { if (!suspended) command(m.cmd, m.index); return; }
    if (m.type !== 'load') return;
    const seq = ++loadSeq;
    slides = []; total = 0; t = 0; ended = true; lastSent = '';
    layout();
    try {
      const res = await RecapEngine.init(m.recap, m.images);
      if (seq !== loadSeq) return; // nel frattempo e` arrivato un altro recap
      slides = res.slides; total = res.total; t = 0; ended = !slides.length;
      dirty = true; // init ha disegnato il primo fotogramma
      setPaused(!!m.paused);
      post({ type: 'loaded', slides: res.slides, skipped: res.skipped, total: res.total });
      report();
    } catch (err) {
      post({ type: 'error', message: err && err.message ? err.message : String(err) });
    }
  });

  window.RecapPlayer = {
    suspend() {
      if (suspended) return;
      suspended = true;
      clearTimeout(holdTimer);
      held = false;
      stage.classList.remove('held');
    },
    resume() {
      if (!suspended) return;
      suspended = false;
      last = null; // il tempo passato da sospeso non conta
      if (slides.length) RecapEngine.seekTo(t); // il canvas l'ha usato chi registrava
      else present();
      report();
    },
    isSuspended: () => suspended,
  };

  post({ type: 'ready' });
})();
