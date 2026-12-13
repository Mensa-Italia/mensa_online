package env

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

type config struct {
	PasswordUUID           string `env:"PASSWORD_UUID"`
	DocsUUID               string `env:"DOCS_UUID" envDefault:"f55bb831-1cbc-4af0-a243-74c974c41c36"`
	PasswordSalt           string `env:"PASSWORD_SALT"`
	EmailProviderPassword  string `env:"EMAIL_PROVIDER_PASSWORD" envDefault:""`
	FirebaseAuthKey        string `env:"FIREBASE_AUTH_KEY"`
	StripeSecret           string `env:"STRIPE_SECRET"`
	StripeWebhookSignature string `env:"STRIPE_WEBHOOK_SIGNATURE"`
	Area32InternalEmail    string `env:"AREA32_INTERNAL_EMAIL"`
	Area32InternalPassword string `env:"AREA32_INTERNAL_PASSWORD"`
	GeminiKey              string `env:"GEMINI_KEY"`
	// Modelli Gemini per testo e immagini. Stanno in env e non nel codice
	// perche` Google ritira gli id con un preavviso che non controlliamo:
	// la famiglia imagen-* e` sparita dalla Gemini API (404 NOT_FOUND su
	// models/imagen-4.0-generate-001) e ha fermato timbri e copertine AI.
	// Con questi in env il prossimo ritiro e` una variabile, non una release.
	GeminiTextModel        string `env:"GEMINI_TEXT_MODEL" envDefault:"gemini-3-flash-preview"`
	GeminiImageModel       string `env:"GEMINI_IMAGE_MODEL" envDefault:"gemini-3.1-flash-image"`
	GeminiTTSKey           string `env:"GEMINI_TTS_KEY" envDefault:""`
	GeminiTTSModel         string `env:"GEMINI_TTS_MODEL" envDefault:"gemini-3.1-flash-tts-preview"`
	GeminiTTSVoice         string `env:"GEMINI_TTS_VOICE" envDefault:"Charon"`
	GeminiTTSVoiceFemale   string `env:"GEMINI_TTS_VOICE_FEMALE" envDefault:"Zephyr"`
	GeminiTTSStylePrompt   string `env:"GEMINI_TTS_STYLE_PROMPT" envDefault:"Deep and warm tone ASMR, goosebumps"`
	GeminiTTSDirectorNote  string `env:"GEMINI_TTS_DIRECTOR_NOTE" envDefault:"Warm, understanding, soft tone with gentle inflections. Pause naturally between paragraphs."`
	GeminiTTSConcurrency   int    `env:"GEMINI_TTS_CONCURRENCY" envDefault:"2"`
	// Google Cloud Speech-to-Text v2 (per transcribe podcast in chirp_2).
	GoogleSTTCredentialsJSON string `env:"GOOGLE_STT_CREDENTIALS_JSON" envDefault:""`
	GoogleSTTProject         string `env:"GOOGLE_STT_PROJECT" envDefault:""`
	GoogleSTTLocation        string `env:"GOOGLE_STT_LOCATION" envDefault:"eu"`
	GoogleSTTEndpoint        string `env:"GOOGLE_STT_ENDPOINT" envDefault:""`
	GoogleSTTModel           string `env:"GOOGLE_STT_MODEL" envDefault:"chirp_2"`
	GoogleSTTLanguage        string `env:"GOOGLE_STT_LANGUAGE" envDefault:"it-IT"`
	GoogleSTTConcurrency     int    `env:"GOOGLE_STT_CONCURRENCY" envDefault:"4"`
	ImageRouterKey         string `env:"IMAGE_ROUTER_KEY" envDefault:""`
	GeminiResumePrompt     string `env:"GEMINI_RESUME_PROMPT" envDefault:"PARLI SOLO ITALIANO"`
	TolgeeKey              string `env:"TOLGEE_KEY" envDefault:""`
	PrintfulKey            string `env:"PRINTFUL_KEY" envDefault:""`
	PrintfulWebhookURL     string `env:"PRINTFUL_WEBHOOK_URL" envDefault:""`
	PrintfulWebhookSecret  string `env:"PRINTFUL_WEBHOOK_SECRET" envDefault:""`
	UnsplashKey            string `env:"UNSPLASH_KEY" envDefault:""`
	ZitadelPAT              string `env:"ZITADEL_PAT"`
	ZitadelHOST             string `env:"ZITADEL_HOST"`
	ZitadelOrganizationID   string `env:"ZITADEL_ORGANIZATION_ID"`
	ZitadelOIDCClientID       string `env:"ZITADEL_OIDC_CLIENT_ID"`
	ZitadelOIDCClientSecret   string `env:"ZITADEL_OIDC_CLIENT_SECRET" envDefault:""`
	ZitadelOIDCRedirectURI    string `env:"ZITADEL_OIDC_REDIRECT_URI"`
	ZitadelLoginClientUserID  string `env:"ZITADEL_LOGIN_CLIENT_USER_ID"`
	MCPClientID             string `env:"MCP_CLIENT_ID" envDefault:""`
	// Fingerprint SHA-256 aggiuntivi (separati da virgola) da pubblicare in
	// /.well-known/assetlinks.json sotto la relation get_login_creds, oltre a
	// quello della chiave di release. Servono a far funzionare le passkey sulle
	// build Android firmate col keystore di debug, che e` diverso per ogni
	// macchina di sviluppo: per questo il valore sta in env e non nel codice.
	// Lasciarlo vuoto in produzione: ogni fingerprint elencato qui puo`
	// richiedere le passkey del nostro relying party.
	AndroidDebugSHA256 string `env:"ANDROID_DEBUG_SHA256" envDefault:""`
	// Durata in secondi dei link S3 firmati che serviamo per immagini e
	// documenti. Un link firmato e` una capability anonima: chi ce l'ha
	// scarica il file senza passare piu` da noi, quindi la sua durata e` la
	// finestra in cui un link finito in un log, in un Referer o in una chat
	// resta spendibile. Stava a un'ora fissa nel codice; il default e` ora
	// cinque minuti, che basta per aprire un PDF o caricare una lista di
	// immagini. In env perche` un CDN davanti a noi puo` volere finestre piu`
	// larghe, e non si cambia una policy di sicurezza con una release.
	S3PresignTTLSeconds int `env:"S3_PRESIGN_TTL_SECONDS" envDefault:"300"`
	// FileLinkRequireAuth decide se il download diretto di un file
	// (/api/files/...) richiede una richiesta autenticata. Vale nell'hook
	// OnFileDownloadRequest.
	//
	//   true  (default) — una richiesta anonima riceve 404. Una richiesta
	//                     autenticata (header Authorization con bearer Zitadel
	//                     o token PocketBase, oppure un file token PocketBase
	//                     valido in ?token=) riceve il 307 verso il link S3
	//                     firmato, o il file dal backend se S3 e` spento.
	//   false           — comportamento storico: il link firmato va a
	//                     chiunque conosca l'URL, senza autenticazione.
	//
	// A `true` smettono di funzionare tutti i consumatori che un header non
	// possono mandarlo: le installazioni della vecchia app, i crawler delle
	// anteprime social, i player audio esterni. Per le collection che devono
	// restare leggibili senza autenticazione c'e` FILE_LINK_PUBLIC_COLLECTIONS.
	//
	// Il default e` `true`: un'immagine tirata su senza toccare la config e`
	// quella sicura, non quella comoda.
	FileLinkRequireAuth bool `env:"FILE_LINK_REQUIRE_AUTH" envDefault:"true"`
	// FileLinkPublicCollections e` l'elenco, separato da virgola, delle
	// collection (nome o id) i cui file restano scaricabili senza
	// autenticazione anche con FILE_LINK_REQUIRE_AUTH=true. Per queste il
	// comportamento e` quello storico: link S3 firmato a chiunque, o file dal
	// backend se S3 e` spento.
	//
	// Il default NON e` vuoto, ed e` una scelta: le collection elencate qui
	// hanno gia` `viewRule = ""` nello schema, cioe` sono pubbliche per decisione
	// nostra. Metterle dietro autenticazione non protegge niente che non fosse
	// gia` leggibile via /api/collections, e in compenso rompe i consumatori che
	// un header non possono mandarlo:
	//
	//   events, stamp          anteprime social di /links/event e /links/stamp
	//                          (il crawler di Telegram/WhatsApp non ha sessione)
	//   podcasts,              audio dato ad ExoPlayer e AVPlayer, che scaricano
	//   podcast_episodes,      per conto loro e con range request lunghe quanto
	//   quid_articles_audio    l'ascolto: un link firmato scadrebbe a meta'
	//   ex_apps, addons        icone dell'area pubblica, mostrate prima del login
	//   local_offices          immagini delle sedi, viewRule pubblica
	//
	// Restano dietro autenticazione le collection che contengono dati dei soci:
	// documents, members_registry, users, deals, sigs, events_schedule.
	//
	// Un'immagine tirata su senza toccare la config si comporta quindi cosi':
	// gli allegati riservati chiusi, il resto come prima.
	FileLinkPublicCollections string `env:"FILE_LINK_PUBLIC_COLLECTIONS" envDefault:"events,stamp,podcasts,podcast_episodes,quid_articles_audio,ex_apps,addons,local_offices"`

	// --- Integrita` dell'app (Play Integrity / App Attest) ---
	//
	// Servono solo agli utenti con users.access_level = "watched": per loro
	// OGNI richiesta autenticata sotto /api/ deve portare la prova che arriva
	// dall'app ufficiale su un dispositivo genuino (vedi main/api/integrity).
	// Gli utenti "free" non toccano mai queste variabili e quelli "blocked"
	// vengono respinti prima ancora di arrivare alla verifica.
	//
	// Nessuna di queste e` obbligatoria e nessuna entra in MustValidate: il
	// backend deve partire anche su un ambiente senza credenziali Google. Se
	// manca la config, la verifica fallisce CHIUSA (403 integrity_failed, con
	// il motivo nei log) solo per gli utenti "watched"; mai aperta.

	// PlayIntegrityPackageName e` il package Android atteso sia come
	// requestDetails.requestPackageName che come appIntegrity.packageName, e
	// quello su cui si chiama decodeIntegrityToken.
	PlayIntegrityPackageName string `env:"PLAY_INTEGRITY_PACKAGE_NAME" envDefault:"it.mensa.app"`
	// PlayIntegrityCertSHA256 elenca (separati da virgola) i digest SHA-256 dei
	// certificati di firma ammessi, quelli che Play riporta in
	// appIntegrity.certificateSha256Digest. Si accettano sia la forma esadecimale
	// con i due punti che la Play Console mostra ("AB:CD:..."), sia base64 /
	// base64url: vengono normalizzati tutti in base64url senza padding. Con la
	// App Signing di Play il digest che conta e` quello della chiave di
	// distribuzione di Google, non quello della chiave di upload. Vuoto = nessun
	// binario Android passa la verifica.
	PlayIntegrityCertSHA256 string `env:"PLAY_INTEGRITY_CERT_SHA256" envDefault:""`
	// PlayIntegrityCredentialsJSON e` la chiave del service account Google
	// (con accesso a Play Integrity API) per decodeIntegrityToken. Si accetta
	// il JSON "grezzo" oppure il JSON in base64 standard, che e` il formato di
	// FIREBASE_AUTH_KEY: il secondo e` piu` comodo da passare in un env file.
	PlayIntegrityCredentialsJSON string `env:"PLAY_INTEGRITY_CREDENTIALS_JSON" envDefault:""`
	// PlayIntegrityRequireLicensed, se true, pretende anche
	// accountDetails.appLicensingVerdict == LICENSED (app installata da Play).
	// Default false: chi installa da TestFlight-like/side-load Android o da un
	// account non Play verrebbe altrimenti escluso.
	PlayIntegrityRequireLicensed bool `env:"PLAY_INTEGRITY_REQUIRE_LICENSED" envDefault:"false"`
	// AppAttestAppID e` "<TeamID>.<bundle id>" di iOS: ne si fa lo SHA-256 e
	// deve coincidere con l'rpIdHash che l'app attesta.
	AppAttestAppID string `env:"APP_ATTEST_APP_ID" envDefault:"6WA5D3RJBU.it.mensa.app"`
	// AppAttestEnvironment: "production" (default) o "development". Decide
	// l'AAGUID accettato in attestazione (appattest / appattestdevelop): le
	// build firmate con l'entitlement di sviluppo ne producono uno diverso.
	// In produzione va lasciato "production", altrimenti le chiavi generate
	// su build di sviluppo passerebbero la verifica.
	AppAttestEnvironment string `env:"APP_ATTEST_ENVIRONMENT" envDefault:"production"`

	// --- Video del recap (tools/recapvideo) ---
	//
	// RecapChromium e` il percorso dell'eseguibile di Chromium con cui il
	// server disegna i fotogrammi del video del recap (pagina "Recap" della
	// dashboard). Vuoto (default) = si cerca chromium, chromium-browser o
	// google-chrome nel PATH: nell'immagine Docker c'e` il pacchetto alpine
	// chromium, quindi in produzione non serve impostarla. Serve in sviluppo,
	// o con un Chromium fuori dal PATH. Se non si trova nessun Chromium il
	// server parte lo stesso: solo il video non si puo` generare.
	RecapChromium string `env:"RECAP_CHROMIUM" envDefault:""`
}

var cfg = config{}

func init() {
	if os.Getenv("DEBUG") == "true" {
		fmt.Println("DEBUG MODE ON | Getting env from .env file")
		if err := env.Parse(&cfg); err != nil {
			fmt.Printf("%+v\n", err)
		}

	} else {
		if err := env.Parse(&cfg); err != nil {
			fmt.Printf("%+v\n", err)
		}
	}
}

// MustValidate returns an error listing every missing required core env var.
// Call this at boot to fail-fast before serving traffic.
func MustValidate() error {
	var missing []string
	if cfg.PasswordUUID == "" {
		missing = append(missing, "PASSWORD_UUID")
	}
	if cfg.PasswordSalt == "" {
		missing = append(missing, "PASSWORD_SALT")
	}
	if cfg.StripeSecret == "" {
		missing = append(missing, "STRIPE_SECRET")
	}
	if cfg.FirebaseAuthKey == "" {
		missing = append(missing, "FIREBASE_AUTH_KEY")
	}
	if cfg.GeminiKey == "" {
		missing = append(missing, "GEMINI_KEY")
	}
	if cfg.ZitadelPAT == "" {
		missing = append(missing, "ZITADEL_PAT")
	}
	if cfg.ZitadelHOST == "" {
		missing = append(missing, "ZITADEL_HOST")
	}
	if cfg.ZitadelOrganizationID == "" {
		missing = append(missing, "ZITADEL_ORGANIZATION_ID")
	}
	if cfg.ZitadelOIDCClientID == "" {
		missing = append(missing, "ZITADEL_OIDC_CLIENT_ID")
	}
	if cfg.ZitadelOIDCRedirectURI == "" {
		missing = append(missing, "ZITADEL_OIDC_REDIRECT_URI")
	}
	if cfg.ZitadelLoginClientUserID == "" {
		missing = append(missing, "ZITADEL_LOGIN_CLIENT_USER_ID")
	}
	if cfg.Area32InternalEmail == "" {
		missing = append(missing, "AREA32_INTERNAL_EMAIL")
	}
	if cfg.Area32InternalPassword == "" {
		missing = append(missing, "AREA32_INTERNAL_PASSWORD")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required env vars: %s", strings.Join(missing, ", "))
	}
	return nil
}

func GetPasswordUUID() string {
	return cfg.PasswordUUID
}

// GetS3PresignTTL e` la durata dei link S3 firmati.
//
// Un valore non positivo in env verrebbe accettato da AWS come "gia` scaduto"
// e romperebbe ogni download senza un errore leggibile: in quel caso si torna
// al default di cinque minuti invece di fidarsi della configurazione.
func GetS3PresignTTL() time.Duration {
	if cfg.S3PresignTTLSeconds <= 0 {
		return 5 * time.Minute
	}
	return time.Duration(cfg.S3PresignTTLSeconds) * time.Second
}

// GetFileLinkRequireAuth dice se il download diretto di un file richiede
// autenticazione (true, sicuro e default: gli anonimi ricevono 404) o resta
// aperto a chiunque (false, comportamento storico). Vedi il campo omonimo.
func GetFileLinkRequireAuth() bool {
	return cfg.FileLinkRequireAuth
}

// IsFileLinkPublicCollection dice se la collection (per nome o id) e` fra
// quelle dichiarate in FILE_LINK_PUBLIC_COLLECTIONS, cioe` i cui file restano
// scaricabili senza autenticazione.
func IsFileLinkPublicCollection(nameOrID ...string) bool {
	for _, entry := range strings.Split(cfg.FileLinkPublicCollections, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		for _, candidate := range nameOrID {
			if candidate != "" && candidate == entry {
				return true
			}
		}
	}
	return false
}

func GetPasswordSalt() string {
	return cfg.PasswordSalt
}

func GetEmailProviderPassword() string {
	return cfg.EmailProviderPassword
}

func GetFireBaseAuthKey() string {
	return cfg.FirebaseAuthKey
}

func GetStripeSecret() string {
	return cfg.StripeSecret
}

func GetDocsUUID() string {
	return cfg.DocsUUID
}

func GetStripeWebhookSignature() string {
	return cfg.StripeWebhookSignature
}

func GetArea32InternalEmail() string {
	return cfg.Area32InternalEmail
}

func GetArea32InternalPassword() string {
	return cfg.Area32InternalPassword
}

func GetGeminiKey() string {
	return cfg.GeminiKey
}

// GetGeminiTTSKey ritorna la API key dedicata al TTS, con fallback alla
// GeminiKey condivisa se non e` impostata. Permette di isolare costi e
// rate limit del TTS dal resto delle chiamate Gemini.
func GetGeminiTTSKey() string {
	if cfg.GeminiTTSKey != "" {
		return cfg.GeminiTTSKey
	}
	return cfg.GeminiKey
}

func GetGeminiTextModel() string  { return cfg.GeminiTextModel }
func GetGeminiImageModel() string { return cfg.GeminiImageModel }

func GetGeminiTTSModel() string        { return cfg.GeminiTTSModel }
func GetGeminiTTSVoice() string        { return cfg.GeminiTTSVoice }
func GetGeminiTTSVoiceFemale() string  { return cfg.GeminiTTSVoiceFemale }
func GetGeminiTTSStylePrompt() string {
	return cfg.GeminiTTSStylePrompt
}

func GetGeminiTTSDirectorNote() string {
	return cfg.GeminiTTSDirectorNote
}

func GetGeminiTTSConcurrency() int {
	if cfg.GeminiTTSConcurrency < 1 {
		return 1
	}
	return cfg.GeminiTTSConcurrency
}

// Google Cloud Speech-to-Text v2 (chirp_2) — credentials e tuning per il
// podcast transcribe.
func GetGoogleSTTCredentialsJSON() string { return cfg.GoogleSTTCredentialsJSON }
func GetGoogleSTTProject() string         { return cfg.GoogleSTTProject }
func GetGoogleSTTLocation() string        { return cfg.GoogleSTTLocation }
func GetGoogleSTTEndpoint() string        { return cfg.GoogleSTTEndpoint }
func GetGoogleSTTModel() string           { return cfg.GoogleSTTModel }
func GetGoogleSTTLanguage() string        { return cfg.GoogleSTTLanguage }
func GetGoogleSTTConcurrency() int {
	if cfg.GoogleSTTConcurrency < 1 {
		return 1
	}
	return cfg.GoogleSTTConcurrency
}

func GetGeminiResumePrompt() string {
	return cfg.GeminiResumePrompt
}

func GetTolgeeKey() string {
	return cfg.TolgeeKey
}

func GetPrintfulKey() string {
	return cfg.PrintfulKey
}

func GetPrintfulWebhookURL() string {
	return cfg.PrintfulWebhookURL
}

func GetPrintfulWebhookSecret() string {
	return cfg.PrintfulWebhookSecret
}

func GetImageRouterKey() string {
	return cfg.ImageRouterKey
}

func GetUnsplashKey() string {
	return cfg.UnsplashKey
}

func GetZitadelPAT() string {
	return cfg.ZitadelPAT
}

func GetZitadelHost() string {
	return cfg.ZitadelHOST
}

func GetZitadelOrganizationID() string {
	return cfg.ZitadelOrganizationID
}

func GetZitadelOIDCClientID() string {
	return cfg.ZitadelOIDCClientID
}

func GetZitadelOIDCClientSecret() string {
	return cfg.ZitadelOIDCClientSecret
}

func GetZitadelOIDCRedirectURI() string {
	return cfg.ZitadelOIDCRedirectURI
}

func GetZitadelLoginClientUserID() string {
	return cfg.ZitadelLoginClientUserID
}

func GetMCPClientID() string {
	return cfg.MCPClientID
}

// GetAndroidDebugSHA256 ritorna i fingerprint di debug configurati, ripuliti e
// senza voci vuote. Nil quando la variabile non e` impostata (caso produzione).
func GetAndroidDebugSHA256() []string {
	raw := strings.Split(cfg.AndroidDebugSHA256, ",")
	out := make([]string, 0, len(raw))
	for _, f := range raw {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Integrita` dell'app: vedi i campi omonimi in config.

func GetPlayIntegrityPackageName() string      { return cfg.PlayIntegrityPackageName }
func GetPlayIntegrityCredentialsJSON() string  { return cfg.PlayIntegrityCredentialsJSON }
func GetPlayIntegrityRequireLicensed() bool    { return cfg.PlayIntegrityRequireLicensed }
func GetAppAttestAppID() string                { return cfg.AppAttestAppID }

// GetPlayIntegrityCertSHA256 ritorna le voci grezze di
// PLAY_INTEGRITY_CERT_SHA256, ripulite e senza voci vuote. La normalizzazione
// (hex con i due punti o base64 -> base64url) la fa tools/integrity, che sa
// anche segnalare le voci malformate.
func GetPlayIntegrityCertSHA256() []string {
	raw := strings.Split(cfg.PlayIntegrityCertSHA256, ",")
	out := make([]string, 0, len(raw))
	for _, f := range raw {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// GetAppAttestEnvironment ritorna "production" o "development". Qualsiasi
// altro valore (anche un refuso) ricade su "production": e` l'ambiente piu`
// restrittivo, e un refuso non deve ammorbidire la verifica.
func GetAppAttestEnvironment() string {
	if strings.EqualFold(strings.TrimSpace(cfg.AppAttestEnvironment), "development") {
		return "development"
	}
	return "production"
}

// GetRecapChromium e` il percorso di Chromium per il video del recap, ""
// se va cercato nel PATH. Vedi il campo RecapChromium.
func GetRecapChromium() string {
	return cfg.RecapChromium
}
