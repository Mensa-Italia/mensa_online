/* Esportazione del video del recap nel browser, dentro l'iframe del lettore.

   Il video lo fa il browser del super amministratore (anche Safari su
   iPhone), non il server: il motore del lettore disegna ogni fotogramma su
   un <canvas> 1080x1920 (RecapEngine.seekTo(t), sincrono), e qui lo si
   codifica e lo si mette in un MP4 con la musica.

   Tre strade, scelte guardando cosa sa fare il browser:
   1. "webcodecs", non in tempo reale: per ogni fotogramma seekTo(f/30),
      VideoFrame dal canvas, VideoEncoder (H.264; VP9 o AV1 se H.264 manca),
      AudioEncoder AAC per la musica, multiplexer MP4 con il moov in testa
      (vendor/mp4-muxer.js). Il fotogramma f ha esattamente il tempo f/30:
      nessun salto e nessun doppione, comunque vada veloce il dispositivo.
   2. "realtime": canvas.captureStream(30) piu` la musica da WebAudio dentro
      MediaRecorder, con il recap che scorre in tempo reale dall'inizio alla
      fine. Dura quanto il video e la pagina deve restare in primo piano.
      Serve dove manca WebCodecs, o dove manca il codificatore AAC e il
      video deve avere la musica (su un iPhone l'AAC e` l'audio che si apre
      ovunque, Foto e WhatsApp compresi).
   3. Nessuna delle due: si risponde con fallback: true e la pagina chiede
      il video al server, come prima.

   Messaggi con la pagina (window.parent), come player.js:
   - riceve { ns, type: 'export', music, musicUrl, auth } e
     { ns, type: 'export-cancel' }; per le prove anche force ('webcodecs' o
     'realtime') e allowOpus;
   - manda { ns, type: 'export-progress', phase, done, total, mode, reason,
     paused } (phase: prepare, audio, frames, realtime, finish),
     { ns, type: 'export-done', blob, mime, ext, mode, reason, seconds,
     frames, elapsed } e { ns, type: 'export-error', message, fallback,
     cancelled, noEngine } (fallback: il video lo faccia il server;
     noEngine: perche' il lettore non ha il motore su canvas).

   window.RecapExport.prime(music), chiamata dalla pagina dentro il clic su
   "Scarica video" (stesso dominio: la pagina vede questa finestra), apre
   l'AudioContext mentre il gesto dell'utente e` ancora valido: Safari non
   lascia partire l'audio di un AudioContext aperto piu` tardi, e la strada
   in tempo reale registrerebbe un video muto. */
(() => {
    'use strict';
    const NS = 'mensa-recap';
    const post = (msg) => window.parent.postMessage({ ns: NS, ...msg }, window.origin);

    const W = 1080, H = 1920, FPS = 30;

    // Video. Un fotogramma chiave ogni 2 s. Il bitrate tiene il file
    // sull'ordine di grandezza di quello del server (circa 18 MB per 64 s,
    // x264 crf 17): i codificatori dei browser, spesso hardware, rendono un
    // po' meno di x264 a parita` di bitrate, quindi si sta un po' sopra.
    const KEY_EVERY = 2 * FPS;
    const VIDEO_BITRATE = 2_500_000;
    // H.264 per 1080x1920 a 30 fps: 68x120 = 8160 macroblocchi, 244.800 al
    // secondo, sta nel livello 4.0 (8192 e 245.760). High, poi Main, poi
    // Constrained Baseline; 4.1 e 4.2 per i codificatori che dichiarano solo
    // quelli. Poi VP9 e AV1 nell'MP4, se di H.264 non ce n'e`.
    const VIDEO_CODECS = [
        { codec: 'avc1.640028', mux: 'avc' },
        { codec: 'avc1.4d0028', mux: 'avc' },
        { codec: 'avc1.42e028', mux: 'avc' },
        { codec: 'avc1.640029', mux: 'avc' },
        { codec: 'avc1.64002a', mux: 'avc' },
        { codec: 'vp09.00.40.08', mux: 'vp9' },
        { codec: 'av01.0.08M.08', mux: 'av1' },
    ];
    // Fotogrammi in attesa nel codificatore oltre i quali si aspetta: ogni
    // VideoFrame 1080x1920 occupa 8 MB, un telefono non ne regge tanti.
    const MAX_QUEUE = 4;

    // Audio: gli stessi parametri del render lato server
    // (tools/recapvideo/ffmpeg.go): dissolvenza in apertura di 0,15 s, in
    // chiusura di 1,8 s, taglio alla durata del video. Il server porta la
    // musica a -16 LUFS con loudnorm; il file sorgente e` a circa -13, quindi
    // qui basta un guadagno fisso di -3 dB.
    const AUDIO_RATE = 48000, AUDIO_CHANNELS = 2, AUDIO_BITRATE = 160_000;
    const AUDIO_FADE_IN = 0.15, AUDIO_FADE_OUT = 1.8, AUDIO_GAIN_DB = -3;
    const AUDIO_CHUNK = 4096; // campioni per AudioData

    // Tipi per MediaRecorder, in ordine di preferenza: l'MP4 con H.264 e AAC
    // e` quello di Safari e si apre ovunque; WebM solo se l'MP4 non c'e`.
    const RECORDER_TYPES = [
        'video/mp4;codecs=avc1.640028,mp4a.40.2',
        'video/mp4;codecs=avc1,mp4a.40.2',
        'video/mp4;codecs=avc1',
        'video/mp4',
        'video/webm;codecs=vp9,opus',
        'video/webm;codecs=vp8,opus',
        'video/webm',
    ];

    // Anticipo del disegno nella strada in tempo reale (vedi runRealtime).
    const REALTIME_LEAD = 1 / FPS;

    let job = null; // l'esportazione in corso
    let audioCtx = null; // aperto da prime(), dentro il gesto dell'utente

    class Cancelled extends Error {}

    const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

    // AudioContext a 48 kHz dove si puo` chiedere (i vecchi Safari non
    // accettano opzioni: li` la frequenza la sceglie il browser, e il buffer
    // viene ricampionato da se')
    function newAudioContext() {
        const AC = window.AudioContext || window.webkitAudioContext;
        try {
            return new AC({ sampleRate: AUDIO_RATE });
        } catch {
            return new AC();
        }
    }
    const msgOf = (err) => (err && err.message ? err.message : String(err));

    // ------------------------------------------------------------------
    // Cosa sa fare questo browser

    // Il lettore su canvas: senza, si fa fare il video al server.
    function engineReady() {
        const E = window.RecapEngine, P = window.RecapPlayer;
        return !!(E && typeof E.seekTo === 'function' && typeof E.total === 'function'
            && E.canvas && typeof E.canvas.getContext === 'function'
            && P && typeof P.suspend === 'function' && typeof P.resume === 'function');
    }

    async function pickVideoConfig() {
        if (typeof VideoEncoder !== 'function' || typeof VideoFrame !== 'function' || typeof EncodedVideoChunk !== 'function') {
            return null;
        }
        for (const c of VIDEO_CODECS) {
            // prima l'accelerazione hardware (piu` veloce, e sui telefoni
            // scalda meno), poi qualunque
            for (const hw of ['prefer-hardware', 'no-preference']) {
                const config = {
                    codec: c.codec, width: W, height: H,
                    bitrate: VIDEO_BITRATE, bitrateMode: 'variable', framerate: FPS,
                    hardwareAcceleration: hw,
                };
                if (c.mux === 'avc') {
                    config.avc = { format: 'avc' }; // avcC nel moov, come vuole l'MP4
                }
                try {
                    const s = await VideoEncoder.isConfigSupported(config);
                    if (s && s.supported) {
                        return { config, mux: c.mux, hw };
                    }
                } catch {
                    // configurazione rifiutata: si prova la prossima
                }
            }
        }
        return null;
    }

    // La descrizione dell'AAC che il codificatore da` con il primo pacchetto
    // (decoderConfig.description) dovrebbe essere l'AudioSpecificConfig, due
    // byte per l'AAC-LC. Safari da` invece l'intero descrittore ES, quello
    // che sta dentro la scatola esds (tag 0x03 > 0x04 > 0x05, e solo dentro
    // lo 0x05 l'AudioSpecificConfig). Il multiplexer lo metteva cosi` com'e`
    // nella sua esds, un descrittore dentro l'altro: il file dichiarava un
    // audio "di tipo 0" che nessun lettore sa aprire, e il video fatto su
    // iPhone risultava muto pur avendo dentro la musica. Qui si estrae
    // l'AudioSpecificConfig vero; se la descrizione manca o non e` leggibile
    // lo si ricostruisce da frequenza e canali (AAC-LC).
    const AAC_RATES = [96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350];
    function aacSpecificConfig(description, sampleRate, channels) {
        let b = null;
        if (description) {
            b = description instanceof ArrayBuffer
                ? new Uint8Array(description)
                : new Uint8Array(description.buffer, description.byteOffset, description.byteLength);
        }
        // un descrittore MPEG-4: tag, lunghezza a 7 bit per byte, contenuto
        const read = (p) => {
            const tag = b[p++];
            let len = 0, c;
            do { c = b[p++]; len = (len << 7) | (c & 0x7f); } while (c & 0x80 && p < b.length);
            return { tag, len, at: p };
        };
        if (b && b.length > 5 && b[0] === 0x03) {
            try {
                const es = read(0);
                let p = es.at + 2;                 // ES_ID
                const flags = b[p++];
                if (flags & 0x80) p += 2;          // dependsOn_ES_ID
                if (flags & 0x40) p += 1 + b[p];   // URL
                if (flags & 0x20) p += 2;          // OCR_ES_ID
                const dc = read(p);
                const ds = dc.tag === 0x04 ? read(dc.at + 13) : null;
                b = ds && ds.tag === 0x05 && ds.len >= 2 ? b.slice(ds.at, ds.at + ds.len) : null;
            } catch (err) {
                b = null;
            }
        }
        // audioObjectType zero non esiste: e` una descrizione che non si sa leggere
        if (b && b.length >= 2 && (b[0] >> 3) !== 0) {
            return b;
        }
        const idx = Math.max(0, AAC_RATES.indexOf(sampleRate || AUDIO_RATE));
        const ch = channels || AUDIO_CHANNELS;
        return new Uint8Array([(2 << 3) | (idx >> 1), ((idx & 1) << 7) | (ch << 3)]);
    }
    function withAacConfig(meta) {
        const dc = meta && meta.decoderConfig;
        if (!dc || !/^mp4a/.test(dc.codec || 'mp4a')) {
            return meta;
        }
        return { ...meta, decoderConfig: {
            codec: dc.codec, sampleRate: dc.sampleRate, numberOfChannels: dc.numberOfChannels,
            description: aacSpecificConfig(dc.description, dc.sampleRate, dc.numberOfChannels),
        } };
    }

    async function pickAudioConfig(allowOpus) {
        if (typeof AudioEncoder !== 'function' || typeof AudioData !== 'function') {
            return null;
        }
        const list = [{ codec: 'mp4a.40.2', mux: 'aac' }];
        if (allowOpus) {
            list.push({ codec: 'opus', mux: 'opus' });
        }
        for (const c of list) {
            const config = { codec: c.codec, sampleRate: AUDIO_RATE, numberOfChannels: AUDIO_CHANNELS, bitrate: AUDIO_BITRATE };
            try {
                const s = await AudioEncoder.isConfigSupported(config);
                if (s && s.supported) {
                    return { config, mux: c.mux };
                }
            } catch {
                // non supportato
            }
        }
        return null;
    }

    function pickRecorderType(canvas, music) {
        if (typeof MediaRecorder !== 'function' || typeof canvas.captureStream !== 'function') {
            return null;
        }
        if (music && typeof (window.AudioContext || window.webkitAudioContext) !== 'function') {
            return null;
        }
        if (typeof MediaRecorder.isTypeSupported !== 'function') {
            return ''; // vecchi Safari: si lascia scegliere al browser
        }
        return RECORDER_TYPES.find((t) => MediaRecorder.isTypeSupported(t)) ?? null;
    }

    // Sceglie la strada. force serve alle prove: obbliga una strada, se c'e`.
    async function choose(canvas, music, force, allowOpus) {
        const video = force === 'realtime' ? null : await pickVideoConfig();
        const audio = video && music ? await pickAudioConfig(allowOpus) : null;
        const recType = force === 'webcodecs' ? null : pickRecorderType(canvas, music);
        const hasRec = recType !== null;
        const vname = video ? (video.mux === 'avc' ? 'H.264' : video.mux.toUpperCase()) : '';

        if (video && (!music || (audio && (audio.mux === 'aac' || allowOpus)))) {
            return {
                mode: 'webcodecs', video, audio,
                reason: `codifica fotogramma per fotogramma, ${vname}` + (audio ? ` con audio ${audio.mux === 'aac' ? 'AAC' : 'Opus'}` : ', senza musica'),
            };
        }
        if (hasRec) {
            const why = !video
                ? (force === 'realtime' ? 'richiesta' : 'questo browser non ha il codificatore video di WebCodecs')
                : 'questo browser non sa codificare la musica in AAC';
            return { mode: 'realtime', recType, reason: `registrazione in tempo reale (${why})` };
        }
        if (video && music) {
            // niente AAC e niente MediaRecorder: meglio Opus che il server
            const opus = await pickAudioConfig(true);
            if (opus) {
                return { mode: 'webcodecs', video, audio: opus, reason: `codifica fotogramma per fotogramma, ${vname} con audio Opus (AAC non disponibile)` };
            }
        }
        return null;
    }

    // ------------------------------------------------------------------
    // Musica: scaricata dal server, decodificata, tagliata alla durata del
    // video, con dissolvenze e guadagno. Lo stesso AudioBuffer serve a
    // entrambe le strade.

    async function renderMusic(url, auth, seconds, signal) {
        const res = await fetch(url, { headers: auth ? { Authorization: auth } : {}, signal, credentials: 'same-origin' });
        if (!res.ok) {
            throw new Error(`musica non scaricata (${res.status})`);
        }
        const bytes = await res.arrayBuffer();
        const length = Math.round(seconds * AUDIO_RATE);
        const Offline = window.OfflineAudioContext || window.webkitOfflineAudioContext;
        const ctx = new Offline(AUDIO_CHANNELS, length, AUDIO_RATE);
        // decodeAudioData con la promessa non c'e` sui vecchi Safari: si usano
        // le callback, che vanno ovunque
        const src = await new Promise((resolve, reject) => {
            const p = ctx.decodeAudioData(bytes, resolve, (e) => reject(new Error('musica non decodificata' + (e && e.message ? ': ' + e.message : ''))));
            if (p && typeof p.catch === 'function') {
                p.catch(() => {}); // l'errore arriva gia` dalla callback
            }
        });
        const node = ctx.createBufferSource();
        node.buffer = src;
        const gain = ctx.createGain();
        const g = Math.pow(10, AUDIO_GAIN_DB / 20);
        // dissolvenze lineari, come afade di ffmpeg
        const fadeOutAt = Math.max(AUDIO_FADE_IN, seconds - AUDIO_FADE_OUT);
        gain.gain.setValueAtTime(0, 0);
        gain.gain.linearRampToValueAtTime(g, Math.min(AUDIO_FADE_IN, seconds));
        gain.gain.setValueAtTime(g, fadeOutAt);
        gain.gain.linearRampToValueAtTime(0, seconds);
        node.connect(gain).connect(ctx.destination);
        node.start(0);
        // se la musica e` piu` corta del video, il resto e` silenzio; se e`
        // piu` lunga, l'OfflineAudioContext la taglia alla sua lunghezza
        return await ctx.startRendering();
    }

    // ------------------------------------------------------------------
    // Contorno: lettore fermo, schermo acceso, pagina in primo piano

    async function holdWakeLock(j) {
        if (!navigator.wakeLock || document.hidden) {
            return;
        }
        try {
            j.wakeLock = await navigator.wakeLock.request('screen');
        } catch {
            // non concesso (batteria scarica, permessi): si va avanti
        }
    }

    function releaseWakeLock(j) {
        try {
            j.wakeLock?.release();
        } catch {
            // gia` rilasciato
        }
        j.wakeLock = null;
    }

    // Aspetta che la pagina torni in primo piano (strada non in tempo reale).
    async function whileHidden(j) {
        if (!document.hidden) {
            return;
        }
        j.paused = true;
        sendProgress(j, true);
        while (document.hidden && !j.cancelled) {
            await new Promise((r) => {
                const on = () => { document.removeEventListener('visibilitychange', on); r(); };
                document.addEventListener('visibilitychange', on);
                setTimeout(on, 1000);
            });
        }
        j.paused = false;
        if (!j.cancelled) {
            await holdWakeLock(j);
        }
        sendProgress(j, true);
    }

    function sendProgress(j, force) {
        const now = performance.now();
        if (!force && now - j.lastProgress < 200) {
            return;
        }
        j.lastProgress = now;
        post({ type: 'export-progress', phase: j.phase, done: j.done, total: j.frames, mode: j.mode, reason: j.reason, paused: !!j.paused });
    }

    function checkCancel(j) {
        if (j.cancelled) {
            throw new Cancelled('annullato');
        }
        if (j.error) {
            throw j.error;
        }
    }

    // ------------------------------------------------------------------
    // Strada 1: WebCodecs, fotogramma per fotogramma

    async function runWebCodecs(j, plan, music) {
        const E = window.RecapEngine;
        const canvas = E.canvas;
        const { frames } = j;
        const seconds = frames / FPS;
        const Mux = window.Mp4Muxer;
        if (!Mux) {
            throw new Error('multiplexer MP4 non caricato');
        }

        const target = new Mux.ArrayBufferTarget();
        const muxer = new Mux.Muxer({
            target,
            video: { codec: plan.video.mux, width: W, height: H, frameRate: FPS },
            audio: plan.audio && music ? { codec: plan.audio.mux, numberOfChannels: AUDIO_CHANNELS, sampleRate: AUDIO_RATE } : undefined,
            // moov in testa: il file si apre subito ovunque, anche in Foto
            fastStart: 'in-memory',
            firstTimestampBehavior: 'strict',
        });

        let lastVideoTs = -1;
        const venc = new VideoEncoder({
            output: (chunk, meta) => {
                // con i B-frame i tempi non arrivano in ordine: il
                // multiplexer non li gestisce, e si riprova senza (vedi sotto)
                if (chunk.timestamp < lastVideoTs) {
                    j.error = j.error || Object.assign(new Error('il codificatore riordina i fotogrammi'), { reorder: true });
                    return;
                }
                lastVideoTs = chunk.timestamp;
                try {
                    muxer.addVideoChunk(chunk, meta);
                } catch (err) {
                    j.error = j.error || err;
                }
            },
            error: (err) => { j.error = j.error || err; },
        });
        j.encoders.push(venc);
        venc.configure(j.realtimeLatency ? { ...plan.video.config, latencyMode: 'realtime' } : plan.video.config);

        // audio: si codifica a pezzi insieme al video, cosi` nell'MP4 audio e
        // video stanno vicini (file interfogliato)
        let aenc = null, audioPos = 0, firstAudioTs = null;
        const pcm = music;
        if (pcm) {
            aenc = new AudioEncoder({
                output: (chunk, meta) => {
                    // alcuni codificatori AAC partono da un tempo negativo
                    // (priming): si porta il primo pacchetto a zero
                    if (firstAudioTs === null) {
                        firstAudioTs = chunk.timestamp;
                    }
                    try {
                        muxer.addAudioChunk(chunk, plan.audio.mux === 'aac' ? withAacConfig(meta) : meta, Math.max(0, chunk.timestamp - firstAudioTs));
                    } catch (err) {
                        j.error = j.error || err;
                    }
                },
                error: (err) => { j.error = j.error || err; },
            });
            j.encoders.push(aenc);
            aenc.configure(plan.audio.config);
        }
        const planes = pcm ? Array.from({ length: AUDIO_CHANNELS }, (_, c) => pcm.getChannelData(Math.min(c, pcm.numberOfChannels - 1))) : [];
        const feedAudio = (untilSeconds) => {
            if (!aenc) {
                return;
            }
            const until = Math.min(pcm.length, Math.round(untilSeconds * AUDIO_RATE));
            while (audioPos < until) {
                const n = Math.min(AUDIO_CHUNK, until - audioPos);
                const data = new Float32Array(n * AUDIO_CHANNELS);
                for (let c = 0; c < AUDIO_CHANNELS; c++) {
                    data.set(planes[c].subarray(audioPos, audioPos + n), c * n);
                }
                const ad = new AudioData({
                    format: 'f32-planar', sampleRate: AUDIO_RATE, numberOfFrames: n, numberOfChannels: AUDIO_CHANNELS,
                    timestamp: Math.round((audioPos / AUDIO_RATE) * 1e6), data,
                });
                aenc.encode(ad);
                ad.close();
                audioPos += n;
            }
        };

        // contropressione: niente accumulo di fotogrammi nel codificatore
        const drain = async () => {
            while (venc.encodeQueueSize > MAX_QUEUE) {
                checkCancel(j);
                await new Promise((r) => {
                    let done = false;
                    const fin = () => { if (!done) { done = true; venc.removeEventListener?.('dequeue', fin); r(); } };
                    venc.addEventListener?.('dequeue', fin);
                    setTimeout(fin, 15);
                });
            }
        };

        j.phase = 'frames';
        let lastYield = performance.now();
        for (let f = 0; f < frames; f++) {
            checkCancel(j);
            await whileHidden(j);
            checkCancel(j);
            await drain();
            E.seekTo(f / FPS);
            const ts = Math.round((f * 1e6) / FPS);
            const frame = new VideoFrame(canvas, { timestamp: ts, duration: Math.round(((f + 1) * 1e6) / FPS) - ts });
            try {
                venc.encode(frame, { keyFrame: f % KEY_EVERY === 0 });
            } finally {
                frame.close();
            }
            feedAudio((f + 1) / FPS + 0.5);
            j.done = f + 1;
            sendProgress(j);
            // si cede il controllo ogni tanto: la pagina resta viva e
            // l'annullamento arriva
            if (performance.now() - lastYield > 40) {
                await sleep(0);
                lastYield = performance.now();
            }
        }
        feedAudio(seconds);

        j.phase = 'finish';
        sendProgress(j, true);
        await venc.flush();
        if (aenc) {
            await aenc.flush();
        }
        checkCancel(j);
        venc.close();
        aenc?.close();
        j.encoders = [];
        muxer.finalize();
        return { blob: new Blob([target.buffer], { type: 'video/mp4' }), mime: 'video/mp4', ext: 'mp4' };
    }

    // ------------------------------------------------------------------
    // Strada 2: MediaRecorder, in tempo reale

    async function runRealtime(j, plan, music) {
        const E = window.RecapEngine;
        const canvas = E.canvas;
        const seconds = j.frames / FPS;

        let ctx = null, src = null;
        // Dove si puo`, captureStream(0) e requestFrame(): ogni fotogramma
        // entra nella registrazione una volta sola, appena disegnato. Con
        // captureStream(30) il campionamento del browser e il ciclo di disegno
        // vanno ognuno per conto suo, e un fotogramma su tre veniva doppio o
        // saltato.
        let stream = canvas.captureStream(0);
        let vtrack = stream.getVideoTracks()[0];
        if (!vtrack || typeof vtrack.requestFrame !== 'function') {
            stream.getTracks().forEach((t) => t.stop());
            stream = canvas.captureStream(FPS);
            vtrack = null;
        }
        j.cleanup.push(() => stream.getTracks().forEach((t) => t.stop()));
        if (music) {
            ctx = audioCtx && audioCtx.state !== 'closed' ? audioCtx : newAudioContext();
            if (ctx.state !== 'running') {
                try {
                    await Promise.race([ctx.resume(), sleep(1500)]);
                } catch {
                    // vedi sotto
                }
            }
            if (ctx.state !== 'running') {
                throw Object.assign(new Error('il browser non lascia partire l\'audio senza un tocco'), { fallback: true });
            }
            const dest = ctx.createMediaStreamDestination();
            src = ctx.createBufferSource();
            src.buffer = music;
            src.connect(dest);
            dest.stream.getAudioTracks().forEach((t) => stream.addTrack(t));
            j.cleanup.push(() => { try { src.stop(); } catch { /* gia` fermo */ } src.disconnect(); });
        }

        const opts = { videoBitsPerSecond: VIDEO_BITRATE };
        if (music) {
            opts.audioBitsPerSecond = AUDIO_BITRATE;
        }
        if (plan.recType) {
            opts.mimeType = plan.recType;
        }
        const rec = new MediaRecorder(stream, opts);
        const parts = [];
        rec.ondataavailable = (e) => { if (e.data && e.data.size) parts.push(e.data); };
        const stopped = new Promise((resolve) => { rec.onstop = resolve; });
        rec.onerror = (e) => { j.error = j.error || new Error('MediaRecorder: ' + msgOf(e.error || e)); };
        j.cleanup.push(() => { if (rec.state !== 'inactive') rec.stop(); });

        // la registrazione rovinata da una pagina in secondo piano non si
        // recupera (requestAnimationFrame si ferma, il video salterebbe):
        // si annulla e lo si dice
        const onHidden = () => {
            if (document.hidden && !j.error) {
                j.error = Object.assign(new Error('la pagina è andata in secondo piano durante la registrazione in tempo reale: il video sarebbe venuto a scatti. Riprova tenendo la pagina aperta e lo schermo acceso'), { fallback: false });
            }
        };
        document.addEventListener('visibilitychange', onHidden);
        j.cleanup.push(() => document.removeEventListener('visibilitychange', onHidden));
        if (document.hidden) {
            onHidden();
        }
        checkCancel(j);

        E.seekTo(0);
        vtrack?.requestFrame();
        j.phase = 'realtime';
        await new Promise((resolve) => {
            rec.onstart = resolve;
            rec.start(1000);
        });
        // l'orologio dell'audio, se c'e`, e` quello che conta: il video gli
        // va dietro, cosi` restano allineati anche se un fotogramma tarda
        const t0 = ctx ? ctx.currentTime : 0;
        const p0 = performance.now();
        if (src) {
            src.start(t0);
        }
        const clock = () => (ctx ? ctx.currentTime - t0 : (performance.now() - p0) / 1000);
        let lastFrame = 0;

        await new Promise((resolve, reject) => {
            const tick = () => {
                try {
                    checkCancel(j);
                } catch (err) {
                    reject(err);
                    return;
                }
                const t = clock();
                if (t >= seconds) {
                    E.seekTo((j.frames - 1) / FPS);
                    vtrack?.requestFrame();
                    j.done = j.frames;
                    resolve();
                    return;
                }
                // il canvas finisce nella registrazione al disegno successivo
                // della pagina, l'audio subito: misurato in Chromium, senza
                // anticipo il video restava indietro di circa 50 ms. Si
                // disegna sempre il tempo esatto di un fotogramma.
                const f = Math.min(j.frames - 1, Math.floor((t + REALTIME_LEAD) * FPS));
                if (f !== lastFrame) {
                    lastFrame = f;
                    E.seekTo(f / FPS);
                    vtrack?.requestFrame();
                }
                j.done = Math.min(j.frames, Math.floor(t * FPS) + 1);
                sendProgress(j);
                requestAnimationFrame(tick);
            };
            requestAnimationFrame(tick);
        });
        // l'ultimo fotogramma resta a schermo un attimo, poi si chiude
        await sleep(1000 / FPS + 20);
        j.phase = 'finish';
        sendProgress(j, true);
        rec.stop();
        await stopped;
        checkCancel(j);
        const mime = (rec.mimeType || plan.recType || 'video/webm').split(';')[0];
        return { blob: new Blob(parts, { type: mime }), mime, ext: mime.includes('mp4') ? 'mp4' : 'webm' };
    }

    // ------------------------------------------------------------------

    async function start(m) {
        if (job) {
            return; // ce n'e` gia` una
        }
        if (!engineReady()) {
            post({ type: 'export-error', fallback: true, noEngine: true, message: 'Il lettore di questa pagina non sa disegnare il video da solo.' });
            return;
        }
        const E = window.RecapEngine;
        const total = Number(E.total()) || 0;
        if (total <= 0) {
            post({ type: 'export-error', fallback: false, message: 'Il recap non è ancora caricato.' });
            return;
        }
        const wantMusic = !!m.music;
        const j = job = {
            frames: Math.round(total * FPS), done: 0, phase: 'prepare', mode: '', reason: '',
            cancelled: false, error: null, encoders: [], cleanup: [], lastProgress: 0, wakeLock: null,
            abort: typeof AbortController === 'function' ? new AbortController() : null,
        };
        const t0 = performance.now();
        sendProgress(j, true);
        window.RecapPlayer.suspend();
        await holdWakeLock(j);
        const onVisible = () => { if (!document.hidden && !j.wakeLock && job === j) holdWakeLock(j); };
        document.addEventListener('visibilitychange', onVisible);

        try {
            let plan = await choose(E.canvas, wantMusic, m.force, !!m.allowOpus);
            if (!plan) {
                throw Object.assign(new Error('Questo browser non ha né WebCodecs né MediaRecorder per il video.'), { fallback: true });
            }
            j.mode = plan.mode;
            j.reason = plan.reason;
            sendProgress(j, true);

            let music = null;
            if (wantMusic) {
                j.phase = 'audio';
                sendProgress(j, true);
                music = await renderMusic(m.musicUrl, m.auth, j.frames / FPS, j.abort?.signal);
                checkCancel(j);
            }

            let out;
            if (plan.mode === 'webcodecs') {
                try {
                    out = await runWebCodecs(j, plan, music);
                } catch (err) {
                    if (err instanceof Cancelled || j.cancelled) {
                        throw err;
                    }
                    closeEncoders(j);
                    j.error = null;
                    j.done = 0;
                    if (err && err.reorder && !j.realtimeLatency) {
                        // B-frame: si rifa` tutto chiedendo al codificatore di
                        // non riordinare
                        j.realtimeLatency = true;
                        out = await runWebCodecs(j, plan, music);
                    } else {
                        // il codificatore si e` rotto: si prova la registrazione
                        // in tempo reale, se c'e`, prima di chiamare il server
                        const recType = pickRecorderType(E.canvas, wantMusic);
                        if (recType === null) {
                            throw Object.assign(new Error('Codifica del video non riuscita: ' + msgOf(err)), { fallback: true });
                        }
                        plan = { mode: 'realtime', recType, reason: `registrazione in tempo reale (la codifica fotogramma per fotogramma non è riuscita: ${msgOf(err)})` };
                        j.mode = plan.mode;
                        j.reason = plan.reason;
                        sendProgress(j, true);
                        out = await runRealtime(j, plan, music);
                    }
                }
            } else {
                out = await runRealtime(j, plan, music);
            }
            post({
                type: 'export-done', blob: out.blob, mime: out.mime, ext: out.ext, mode: j.mode, reason: j.reason,
                seconds: j.frames / FPS, frames: j.frames, elapsed: (performance.now() - t0) / 1000,
            });
        } catch (err) {
            if (err instanceof Cancelled || j.cancelled) {
                post({ type: 'export-error', cancelled: true, fallback: false, message: 'Video annullato.' });
            } else {
                post({ type: 'export-error', fallback: !!(err && err.fallback), message: msgOf(err) });
            }
        } finally {
            closeEncoders(j);
            for (const f of j.cleanup.splice(0)) {
                try { f(); } catch { /* si pulisce il resto */ }
            }
            document.removeEventListener('visibilitychange', onVisible);
            releaseWakeLock(j);
            // l'AudioContext aperto da prime() non serve piu`: chiuso, su
            // iPhone non tiene occupato l'audio del telefono
            if (audioCtx) {
                audioCtx.close().catch(() => {});
                audioCtx = null;
            }
            job = null;
            try {
                window.RecapPlayer.resume();
            } catch {
                // il lettore si riprende da solo al prossimo comando
            }
        }
    }

    function closeEncoders(j) {
        for (const enc of j.encoders.splice(0)) {
            try {
                if (enc.state !== 'closed') enc.close();
            } catch {
                // gia` chiuso
            }
        }
    }

    function cancel() {
        if (!job) {
            return;
        }
        job.cancelled = true;
        job.abort?.abort();
        // i codificatori si chiudono subito: niente lavoro in sospeso
        closeEncoders(job);
    }

    window.addEventListener('message', (e) => {
        if (e.source !== window.parent || !e.data || e.data.ns !== NS) {
            return;
        }
        if (e.data.type === 'export') {
            start(e.data);
        } else if (e.data.type === 'export-cancel') {
            cancel();
        }
    });

    window.RecapExport = {
        // esposta per le prove: vedi aacSpecificConfig
        aacSpecificConfig,
        // dentro il gesto dell'utente: vedi in cima
        prime(music) {
            if (!music) {
                return;
            }
            try {
                if (!window.AudioContext && !window.webkitAudioContext) {
                    return;
                }
                if (!audioCtx || audioCtx.state === 'closed') {
                    audioCtx = newAudioContext();
                }
                if (audioCtx.state !== 'running') {
                    audioCtx.resume().catch(() => {});
                }
            } catch {
                // niente audio dal vivo: la strada in tempo reale lo dira`
            }
        },
        busy: () => !!job,
    };
})();
