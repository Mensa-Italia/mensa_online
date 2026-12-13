/* Pagina di render del video del recap: carica il recap congelato e le
   immagini dei timbri dal server interno di tools/recapvideo, prepara il
   motore (RecapEngine, lo stesso del lettore della dashboard) e lo dice a Go
   con window.recapReady. Poi Go porta il motore su ogni fotogramma con
   RecapEngine.seekTo(t) e fotografa la pagina: qui non c'e` nessun orologio. */
(() => {
  'use strict';
  // Il palco e` 1080x1920: lo si riduce alla finestra (540x960), e Chromium
  // lo fotografa con fattore di scala 2, cioe` a 1080x1920 pixel veri.
  document.getElementById('stage').style.transform = `scale(${window.innerWidth / 1080})`;

  const ready = (async () => {
    const res = await fetch('../recap.json');
    if (!res.ok) throw new Error('recap.json: ' + res.status);
    const recap = await res.json();
    // Le immagini dei timbri dal server interno, come URL (non blob): il
    // motore aspetta che siano caricate e decodificate prima di disegnare.
    const images = {};
    for (const s of recap.stamps || []) {
      if (s.image) images[s.image] = new URL('../image?path=' + encodeURIComponent(s.image), document.baseURI).href;
    }
    const out = await RecapEngine.init(recap, images);
    await document.fonts.ready;
    // per sicurezza anche le immagini aggiunte dopo (loghi): tutte complete
    await Promise.all([...document.images].map((im) => (im.complete ? 0 : new Promise((r) => { im.addEventListener('load', r, { once: true }); im.addEventListener('error', r, { once: true }); }))));
    return {
      total: out.total,
      slides: out.slides.map((s) => s.key),
      skipped: out.skipped.map((s) => (s.key ? s.key + ': ' : '') + s.reason),
      // Go rifiuta un video con un carattere di ripiego al posto di Gotham.
      // Non basta document.fonts.check: senza nessun @font-face (CSS non
      // arrivato) risponde true.
      fonts: ['GothamBlack', 'GothamMedium'].every((f) => [...document.fonts].some((ff) => ff.family.replace(/["']/g, '') === f && ff.status === 'loaded')),
      brokenImages: [...document.images].filter((im) => !im.naturalWidth).map((im) => im.src),
    };
  })();
  // l'errore arriva a Go quando aspetta recapReady, non come errore non gestito
  ready.catch(() => {});
  window.recapReady = ready;
})();
