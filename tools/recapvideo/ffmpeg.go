package recapvideo

import (
	"strconv"
)

// Parametri dell'audio, gli stessi con cui e` stata montata la musica sui
// video approvati: dissolvenza in entrata brevissima (toglie lo scatto del
// primo campione), in chiusura di 1,8 s, loudnorm al livello delle
// piattaforme social, AAC a 192k.
const (
	audioFadeIn   = 0.15
	audioFadeOut  = 1.8
	audioLoudnorm = "loudnorm=I=-16:TP=-1.5:LRA=11"
	audioBitrate  = "192k"
	// loudnorm lavora a 192 kHz e lascia l'audio a quella frequenza; AAC
	// la porterebbe a 96 kHz, che alcuni lettori e social digeriscono
	// male. 48 kHz e` la frequenza standard dei video.
	audioRate = "48000"
)

// Parametri del video: H.264 in yuv420p (si apre ovunque, anche su iOS e
// nei social), +faststart perche` il file parta prima di essere scaricato
// tutto. crf 17 e` quello del video approvato: sui fondi blu pieni e sulla
// trama a mezzatinta valori piu` alti fanno vedere le bande.
const (
	videoCodec = "libx264"
	videoCRF   = "17"
	// videoPreset: medium invece dello slow del prototipo. Sugli stessi
	// fotogrammi slow da` lo 0,1 dB in piu` e il 2% di file in meno, e costa
	// circa il 30% di CPU in piu`, che sul server toglie all'app dei soci.
	// x264 comunque non e` il collo di bottiglia: lo e` Chromium.
	videoPreset = "medium"
)

// ffmpegJob descrive il video da scrivere.
type ffmpegJob struct {
	Frames int    // fotogrammi che arriveranno su stdin
	FPS    int    // fotogrammi al secondo
	Codec  string // codec delle immagini su stdin: "png" o "mjpeg"
	Music  string // file della musica, "" per un video muto
	Output string // file MP4 da scrivere
}

// duration e` la durata del video in secondi.
func (j ffmpegJob) duration() float64 {
	return float64(j.Frames) / float64(j.FPS)
}

// fmtSeconds scrive i secondi con tre decimali, il formato che ffmpeg legge
// nei filtri senza ambiguita`.
func fmtSeconds(s float64) string {
	return strconv.FormatFloat(s, 'f', 3, 64)
}

// audioFilter porta la musica alla durata del video: apad la allunga con
// silenzio se e` piu` corta, atrim la taglia, poi dissolvenze e loudnorm,
// come in recap2026/prototype/musica/mix.sh.
func audioFilter(duration float64) string {
	fadeOut := duration - audioFadeOut
	if fadeOut < 0 {
		fadeOut = 0
	}
	d := fmtSeconds(duration)
	return "[1:a]apad,atrim=0:" + d + ",asetpts=PTS-STARTPTS," +
		"afade=t=in:st=0:d=" + fmtSeconds(audioFadeIn) + "," +
		"afade=t=out:st=" + fmtSeconds(fadeOut) + ":d=" + fmtSeconds(audioFadeOut) + "," +
		audioLoudnorm + ",aresample=" + audioRate + "[a]"
}

// ffmpegArgs sono gli argomenti di ffmpeg (senza il nome del programma):
// i fotogrammi arrivano uno dopo l'altro su stdin (image2pipe), la musica da
// file, e si scrive un solo MP4 in un passaggio, senza file intermedi.
func ffmpegArgs(j ffmpegJob) []string {
	fps := strconv.Itoa(j.FPS)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "image2pipe", "-framerate", fps, "-c:v", j.Codec, "-i", "pipe:0",
	}
	if j.Music != "" {
		args = append(args, "-i", j.Music, "-filter_complex", audioFilter(j.duration()), "-map", "0:v", "-map", "[a]")
	} else {
		args = append(args, "-map", "0:v")
	}
	args = append(args,
		"-c:v", videoCodec, "-preset", videoPreset, "-crf", videoCRF,
		"-pix_fmt", "yuv420p", "-r", fps,
	)
	if j.Music != "" {
		args = append(args, "-c:a", "aac", "-b:a", audioBitrate)
	} else {
		args = append(args, "-an")
	}
	// -f mp4 esplicito: il file si scrive con un nome provvisorio, da cui
	// ffmpeg non capirebbe il formato
	return append(args, "-movflags", "+faststart", "-f", "mp4", j.Output)
}
