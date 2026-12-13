/* Lettore in tempo reale del recap, dentro l'iframe della pagina "Recap".
   Portato da recap2026/prototype/src/player.js: tocco a destra avanti, nel
   terzo sinistro indietro, tenere premuto per la pausa; frecce e barra
   spaziatrice da tastiera.

   Parla solo con la pagina che lo ospita (window.parent), con postMessage:
   - riceve { ns, type: 'load', recap, images } e { ns, type: 'cmd', cmd, index };
   - manda { ns, type: 'ready' }, { ns, type: 'loaded', slides, skipped, total },
     { ns, type: 'error', message } e { ns, type: 'state', index, paused, ended }. */
(() => {
  'use strict';
  const NS = 'mensa-recap';
  const stage = document.getElementById('stage');
  const post = (msg) => window.parent.postMessage({ ns: NS, ...msg }, window.origin);

  function layout() {
    const s = Math.min(window.innerWidth / 1080, window.innerHeight / 1920);
    stage.style.transform = `translate(${(window.innerWidth - 1080 * s) / 2}px, ${(window.innerHeight - 1920 * s) / 2}px) scale(${s})`;
  }
  window.addEventListener('resize', layout);
  layout();

  let slides = [], total = 0, t = 0, last = null, held = false, paused = false, ended = true, loadSeq = 0;
  let holdTimer = null, downAt = 0, lastSent = '';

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

  function frame(now) {
    if (last !== null && !held && !paused && !ended && slides.length) {
      t += Math.min(0.1, (now - last) / 1000);
      if (t >= total) { t = total - 0.001; ended = true; }
      RecapEngine.seekTo(t);
      report();
    }
    last = now;
    requestAnimationFrame(frame);
  }
  requestAnimationFrame(frame);

  stage.addEventListener('pointerdown', (e) => {
    if (e.button > 0) return;
    downAt = performance.now();
    holdTimer = setTimeout(() => { held = true; stage.classList.add('held'); report(); }, 200);
  });
  const release = (e) => {
    clearTimeout(holdTimer);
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
    if (e.key === 'ArrowRight') next();
    else if (e.key === 'ArrowLeft') prev();
    else if (e.key === ' ') { command('toggle'); e.preventDefault(); }
  });

  window.addEventListener('message', async (e) => {
    if (e.source !== window.parent || !e.data || e.data.ns !== NS) return;
    const m = e.data;
    if (m.type === 'cmd') { command(m.cmd, m.index); return; }
    if (m.type !== 'load') return;
    const seq = ++loadSeq;
    slides = []; total = 0; t = 0; ended = true; lastSent = '';
    layout();
    try {
      const res = await RecapEngine.init(m.recap, m.images);
      if (seq !== loadSeq) return; // nel frattempo e` arrivato un altro recap
      slides = res.slides; total = res.total; t = 0; ended = !slides.length;
      setPaused(!!m.paused);
      post({ type: 'loaded', slides: res.slides, skipped: res.skipped, total: res.total });
      report();
    } catch (err) {
      post({ type: 'error', message: err && err.message ? err.message : String(err) });
    }
  });

  post({ type: 'ready' });
})();
