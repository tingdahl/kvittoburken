# Guide för containerdriftsättning

Den här guiden beskriver hur du driftsätter den förbyggda servercontaineravbildningen för **Kvittoburken** som publiceras av CI/CD till GitHub Container Registry (GHCR), samt hur du bygger samma avbildning lokalt med `make container`.

**Senaste version i containerregistret (GHCR):** [`ghcr.io/tingdahl/kvittoburken:latest`](https://github.com/tingdahl/kvittoburken/pkgs/container/kvittoburken)

> Tillbaka till översikten: [`README.md`](README.md) · Utvecklarguide: [`DEVELOPMENT.md`](DEVELOPMENT.md)

---

## 1. Översikt över containeravbildningen

Produktionsutgåvor via [`.github/workflows/release-prod.yml`](.github/workflows/release-prod.yml) bygger och publicerar en multi-arkitektur-avbildning baserad på [`Dockerfile`](Dockerfile) med taggarna `<version>` och `:latest` (minst de 5 senaste produktionsversionerna och alla från de senaste 90 dagarna behålls i registret).

Varje push till `main` kör [`.github/workflows/release.yml`](.github/workflows/release.yml), som publicerar utvecklingsavbildningen med taggen `:edge` (äldre ersatta `:edge`-avbildningar rensas automatiskt):

| Egenskap | Värde |
| :--- | :--- |
| **Produktionsavbildning** | [`ghcr.io/tingdahl/kvittoburken:latest`](https://github.com/tingdahl/kvittoburken/pkgs/container/kvittoburken) (och `:<version>`) |
| **Utvecklingsavbildning** | `ghcr.io/tingdahl/kvittoburken:edge` (från `main`) |
| **Paketregister** | [GitHub Container Registry (alla taggar och versioner)](https://github.com/tingdahl/kvittoburken/pkgs/container/kvittoburken) |
| **Arkitekturer** | `linux/amd64`, `linux/arm64` |
| **Basavbildning** | `scratch` (saknar skal, `curl`, `wget` och pakethanterare) |
| **Arbetskatalog** | `/app` |
| **Startpunkt** | `./server` |
| **Användare / Grupp** | `65534:65534` (`nobody:nogroup`, icke-root) |
| **Standardport** | `ENV PORT=80` (`EXPOSE 80 8080`) |
| **Inkompilerade lagringsdrivrutiner** | `s3`, `gcs` (alias `gcp`), `local` (`sqlite` ingår **inte**) |
| **Inkompilerad e-postdrivrutin** | `smtp` (`noop` exkluderas vid bygge) |
| **Test-endpoints** | **Inte** inkompilerade i den publicerade avbildningen |

Innehåll inbakat i avbildningen:
- `/app/server` — statisk Go-binär (`CGO_ENABLED=0`)
- `/app/client/public` — förkomprimerade (`.zst`) frontend-SPA-filer
- `/etc/ssl/certs/ca-certificates.crt` — rotcertifikat (CA) för utgående TLS

> **Obs:** `oidc-config.json` ligger i `.gitignore` och inkluderas **inte** i CI/CD-avbildningen. Du måste ange OIDC-konfiguration vid körning via `OIDC_PROVIDERS_CONFIG` eller genom att montera `/app/oidc-config.json`.

---

## 2. Snabbstart

### Alternativ A: Docker Compose (egen server med lokal volymlagring)

Se till att värdkatalogen eller volymen som monteras på `/data` är skrivbar av UID/GID `65534:65534`:

```bash
mkdir -p ./data
# Skapa ./oidc-config.json baserat på oidc-config.template.json (montera inte en katalog)
chown -R 65534:65534 ./data
```

```yaml
services:
  kvittoburken:
    image: ghcr.io/tingdahl/kvittoburken:latest
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      PORT: "8080"
      ENVIRONMENT: "prod"
      DEFAULT_TIMEZONE: "Europe/Stockholm"
      APP_URL: "https://books.example.com"
      HEALTHCHECK_API_KEY: "replace-with-strong-random-key"
      CRON_SECRET: "replace-with-strong-random-secret"
      SESSION_JWT_SECRET: "replace-with-openssl-rand-hex-32"
      STORAGE_PROVIDER: "local"
      LOCAL_STORAGE_DIR: "/data"
      # OIDC-klienthemligheter som matchar secret_name i oidc-config.json
      GOOGLE_OIDC_CLIENT_SECRET: "your-google-client-secret"
    volumes:
      - ./data:/data
      - ./oidc-config.json:/app/oidc-config.json:ro
    read_only: true
    cap_drop:
      - ALL
```

### Alternativ B: `docker run` (S3-kompatibel molnlagring)

```bash
docker run -d \
  --name kvittoburken \
  --restart unless-stopped \
  --read-only \
  --cap-drop=ALL \
  -p 8080:8080 \
  -e PORT=8080 \
  -e ENVIRONMENT=prod \
  -e DEFAULT_TIMEZONE=Europe/Stockholm \
  -e APP_URL=https://books.example.com \
  -e HEALTHCHECK_API_KEY="$(openssl rand -hex 24)" \
  -e CRON_SECRET="$(openssl rand -hex 24)" \
  -e SESSION_JWT_SECRET="$(openssl rand -hex 32)" \
  -e STORAGE_PROVIDER=s3 \
  -e S3_BUCKET=my-kvittoburken-bucket \
  -e S3_REGION=nl-ams \
  -e S3_ENDPOINT=https://s3.nl-ams.scw.cloud \
  -e AWS_ACCESS_KEY_ID=your-access-key \
  -e AWS_SECRET_ACCESS_KEY=your-secret-key \
  -e OIDC_PROVIDERS_CONFIG='{"auth_providers":[{"id":"google","name":"Google","icon":"google","issuer":"https://accounts.google.com","auth_url":"https://accounts.google.com/o/oauth2/v2/auth","token_url":"https://oauth2.googleapis.com/token","jwks_url":"https://www.googleapis.com/oauth2/v3/certs","client_id":"your-client-id.apps.googleusercontent.com","secret_name":"GOOGLE_OIDC_CLIENT_SECRET","redirect_path":"/api/v1/auth/callback/google","scopes":["openid","email","profile"]}]}' \
  -e GOOGLE_OIDC_CLIENT_SECRET=your-google-client-secret \
  ghcr.io/tingdahl/kvittoburken:latest
```

---

## 3. Obligatoriska miljövariabler

Alla variabler nedan valideras strikt vid uppstart (`server/app/app.go` och `server/common/common.go`); containern avslutas omedelbart om något obligatoriskt värde saknas eller är ogiltigt.

| Variabel | Beskrivning | Exempel / Anteckningar |
| :--- | :--- | :--- |
| `PORT` | TCP-port som HTTP-servern lyssnar på. Avbildningen använder `80` som standard (`EXPOSE 80 8080`). | Sätt `PORT=8080` i miljöer där icke-root inte får binda till privilegierade portar (`< 1024`). Får inte vara tom. |
| `ENVIRONMENT` | Driftmiljö. Valideras strikt vid uppstart. | Måste vara något av `dev`, `stage`, `prod` eller `test` (använd `prod` i produktion). Faller tillbaka på `OTAP` om den inte är satt. |
| `DEFAULT_TIMEZONE` | IANA-tidszon för bokföringsdatum och räkenskapsår. | `Europe/Stockholm` |
| `APP_URL` | Kanonisk extern frontend-origin (protokoll + värd + valfri port). | `https://books.example.com` — används för validering av OIDC `return_to`, inbjudningslänkar, Skattekonto-callbacks och CORS. |
| `HEALTHCHECK_API_KEY` | Hemlighet som krävs i headern `X-API-Key` för `GET /api/v1/health`. | Generera med `openssl rand -hex 24`. |
| `CRON_SECRET` | Hemlighet som krävs via `Authorization: Bearer <secret>` eller `X-Cron-Key: <secret>` för `GET /api/cron`. | Generera med `openssl rand -hex 24`. |
| `SESSION_JWT_SECRET` | Hemlighet med hög entropi för att signera sessions-JWT:er (12h TTL, rullande förnyelse inom 4h, max 14d livslängd), företagsinbjudningar och OAuth2-state för Skattekonto. | Generera med `openssl rand -hex 32`. Rotation ogiltigförklarar alla aktiva sessioner och väntande inbjudningslänkar. |

Utöver variablerna ovan måste du konfigurera **en lagringsbackend** (avsnitt 4) och **OIDC-autentisering** (avsnitt 5).

---

## 4. Konfiguration av lagringsbackend (obligatoriskt — välj en)

Val av drivrutin kontrollerar miljövariabler i följande ordning:

1. `STORAGE_PROVIDER`
2. `STORAGE_BACKEND`
3. `PUBLIC_CLOUD`

Godkända värden i den publicerade avbildningen: `s3`, `gcs` (alias `gcp`) eller `local`. Om ingen av variablerna är satt används `s3` som standard.

### 4.1 S3-kompatibel lagring (`STORAGE_PROVIDER=s3` eller `PUBLIC_CLOUD=s3`)

Fungerar med AWS S3, Scaleway Object Storage, Cloudflare R2, MinIO m.fl. **Alla fem variablerna krävs vid uppstart:**

| Variabel | Beskrivning | Exempel |
| :--- | :--- | :--- |
| `S3_BUCKET` | Namn på mål-bucket. | `my-kvittoburken-bucket` |
| `S3_REGION` | Regionidentifierare för bucketen. | `nl-ams`, `eu-north-1` |
| `S3_ENDPOINT` | S3 API endpoint-URL (**måste anges uttryckligen även för AWS S3**). | `https://s3.nl-ams.scw.cloud` eller `https://s3.eu-north-1.amazonaws.com` |
| `AWS_ACCESS_KEY_ID` | Access key ID. | `SCW...` eller `AKIA...` |
| `AWS_SECRET_ACCESS_KEY` | Secret access key. | Hemlig sträng |

**Krav på bucket:**
- IAM-behörigheter för `GetObject`, `PutObject`, `DeleteObject`, `HeadObject` och `ListBucket`.
- CORS-regler som tillåter `GET` och `PUT` från din `APP_URL`-origin så att webbläsare kan ladda upp och ner kvitton direkt via försignerade URL:er.

> **CSP-notering:** Serverns inbyggda `Content-Security-Policy` `connect-src` tillåter `'self'`, `API_URL`, `ASSETS_URL`, `https://*.scw.cloud`, `https://*.storage.googleapis.com` och `https://*.s3.nl-ams.scw.cloud`. Om din S3-endpoint använder en annan domän (t.ex. `*.amazonaws.com`, `*.r2.cloudflarestorage.com` eller en egen MinIO-värd) behöver du antingen proxya objektlagringen under `APP_URL`/`API_URL` eller skriva över headern `Content-Security-Policy` i din omvända proxy.

### 4.2 Google Cloud Storage (`STORAGE_PROVIDER=gcs` eller `PUBLIC_CLOUD=gcp`)

| Variabel | Obligatorisk | Beskrivning |
| :--- | :--- | :--- |
| `GCS_BUCKET` | Ja | Namn på GCS-bucket. |
| `GOOGLE_CLOUD_PROJECT` | Villkorlig | Krävs om den inte kan upptäckas automatiskt via GCP:s metadataserver (Cloud Run, GKE, GCE). |
| `GOOGLE_APPLICATION_CREDENTIALS` | Villkorlig | Valfritt på GCP med Workload Identity / ADC; obligatoriskt utanför GCP och ska peka på en monterad JSON-nyckelfil för service account som är läsbar av `65534:65534`. |

**Krav på bucket:**
- IAM-behörigheter för att läsa, skriva, lista och ta bort objekt samt signeringsbehörighet för att generera V4-signerade `GET`/`PUT`-URL:er.
- Bucket-CORS som tillåter `GET` och `PUT` från din `APP_URL`-origin.

### 4.3 Lokal kataloglagring (`STORAGE_PROVIDER=local`)

| Variabel | Beskrivning | Exempel |
| :--- | :--- | :--- |
| `LOCAL_STORAGE_DIR` | Sökväg inne i containern där objekt, lås och temporära filer lagras. | `/data` |

- Montera en persistent volym på `LOCAL_STORAGE_DIR` som ägs av eller är skrivbar av UID/GID `65534:65534` (`chown -R 65534:65534 /path/to/data`).
- Objekt serveras direkt av containern på `/_storage/...` bakom sessionsautentisering, så ingen extern bucket-CORS krävs.
- Avsett för **eninstans-driftsättningar** (samtidig åtkomst hanteras med lokala OS-fillås).

---

## 5. Konfiguration av OIDC-autentisering (obligatoriskt)

Servern kräver minst en konfigurerad OIDC-identitetsleverantör via **antingen**:

1. Miljövariabeln `OIDC_PROVIDERS_CONFIG` innehållande JSON-konfigurationen, **eller**
2. En monterad JSON-fil på `/app/oidc-config.json` (söks även på `./oidc-config.json`, `../oidc-config.json` och `./server/oidc-config.json`). Se till att filen är läsbar av UID/GID `65534:65534`.

Se [`oidc-config.template.json`](oidc-config.template.json) för en fungerande mall för Google och Microsoft Entra ID.

### JSON-schema (arrayen `auth_providers`)

| Fält | Obligatoriskt | Beskrivning |
| :--- | :--- | :--- |
| `id` | Ja | Unik identifierare för leverantören som används i inloggnings- och callback-URL:er (t.ex. `google`, `microsoft`). |
| `name` | Ja | Visningsnamn på inloggningsknappen. |
| `issuer` | Ja | OIDC issuer-URL (t.ex. `https://accounts.google.com`). |
| `client_id` | Ja* | OAuth2-klient-ID (*kan anges/skrivas över via `client_id_name`). |
| `client_id_name` | Nej | Namn på en miljövariabel som anger/skriver över `client_id` (t.ex. `MICROSOFT_OIDC_CLIENT_ID`). |
| `secret_name` | Rekommenderas | Namn på en miljövariabel som innehåller klienthemligheten (t.ex. `GOOGLE_OIDC_CLIENT_SECRET`, `MICROSOFT_OIDC_CLIENT_SECRET`). Föredras framför `client_secret` direkt i JSON. |
| `client_secret` | Nej | Klienthemlighet direkt i JSON (undvik till förmån för `secret_name`). |
| `redirect_path` | Ja | Callback-sökväg registrerad hos identitetsleverantören (t.ex. `/api/v1/auth/callback/google`). |
| `icon` | Nej | Ikonnyckel i gränssnittet (t.ex. `google`, `microsoft`). |
| `scopes` | Nej | Begärda scopes (vanligtvis `["openid", "email", "profile"]`). |
| `auth_url`, `token_url`, `jwks_url` | Nej | Valfria statiska endpoints. När **alla tre** är satta hoppas HTTP-anrop för OIDC discovery över helt. |

### Krav vid uppsättning hos IdP

- **Redirect URI att registrera:** `<API_URL><redirect_path>` (eller `<APP_URL><redirect_path>` om `API_URL` inte är satt).
- **Krävda claims:** Identitetsleverantören måste returnera ett `sub`-claim och ett verifierat `email`-claim (`email_verified: true`).
- **Hemligheter:** Sätt miljövariabler som matchar varje `secret_name` (och valfritt `client_id_name`) som refereras i JSON-konfigurationen.

---

## 6. Valfria miljövariabler och funktioner

### 6.1 Nätverk, origins och omvänd proxy

| Variabel | Standardvärde | Beskrivning |
| :--- | :--- | :--- |
| `API_URL` | `APP_URL` | Kanonisk extern API-origin om den körs på en separat domän från `APP_URL`. Används även för OIDC- och Skattekonto-callbacks samt läggs till i CSP `connect-src`. |
| `CORS_ALLOWED_ORIGINS` | Ej satt | Kommaseparerade extra tillåtna CORS-origins (faller tillbaka på `ALLOWED_ORIGIN`). `APP_URL`, `API_URL` och same-host-origins tillåts automatiskt. |
| `APP_DOMAIN` | Ej satt | Valfri basdomän som också tillåts av CORS (`https://<domain>`, och `http://<domain>` vid vanlig HTTP). |
| `ASSETS_URL` | Ej satt | CDN-bas-URL som läggs till i CSP-direktiv vid körning (faller tillbaka på `ASSETS_BASE_URL`). Observera att HTML-elementens `<script>`/`<link>`-URL:er bakas in vid **byggtillfället**. |
| `TRUSTED_PROXIES` | Loopback, privata nätverk enligt RFC 1918/4193 samt Cloudflare edge-IP:er | Kommaseparerad lista över direkta peer-IP:er, CIDR:er, `cloudflare`/`cf` eller `*`. Styr vilka noder som betros för `CF-Connecting-IP`, `X-Real-IP` och `X-Forwarded-For` (används av rate limitern per IP) och tillåts anropa `GET /api/v1/status`. |

### 6.2 Utgående e-post (företagsinbjudningar via SMTP)

Utgående e-post är **valfritt**. Om `EMAIL_FROM` inte är satt genereras ändå delbara länkar för företagsinbjudningar i gränssnittet och inga SMTP-anslutningar görs.

Den publicerade avbildningen kompilerar endast e-postdrivrutinen `smtp`, så `EMAIL_PROVIDER` blir automatiskt `smtp`. SMTP-inställningarna valideras först när det första mejlet skickas.

| Variabel | Krävs vid utskick | Standardvärde | Beskrivning |
| :--- | :--- | :--- | :--- |
| `EMAIL_FROM` | Ja (aktiverar utskick) | Ej satt | Avsändaradress, t.ex. `Kvittoburken <noreply@example.com>`. |
| `SMTP_HOST` | Ja | — | Värdnamn för SMTP-server. |
| `SMTP_USERNAME` | Ja | — | Användarnamn för SMTP-autentisering. |
| `SMTP_PASSWORD` | Ja | — | Lösenord för SMTP-autentisering. |
| `SMTP_PORT` | Nej | `587` (`465` för `tls`) | SMTP-port (`1`–`65535`). Att sätta `465` utan `SMTP_TLS_MODE` väljer automatiskt `tls`. |
| `SMTP_TLS_MODE` | Nej | `starttls` | `starttls` (vägrar nedgradering till klartext), `tls` (implicit SMTPS) eller `none`. |
| `SMTP_AUTH_METHOD` | Nej | `auto` | `auto` (väljer `PLAIN`, `LOGIN` eller `CRAM-MD5`), `plain`, `login` eller `cram-md5`. |
| `SMTP_HELO` | Nej | — | Valfri `EHLO`/`HELO`-klientidentitet. |
| `EMAIL_OVERRIDE_TO` | Nej | — | Omdirigerar **all** utgående e-post till en enda adress (användbart för `dev`/`stage`). |

### 6.3 Inkommande mejlade kvitton

| Variabel | Beskrivning |
| :--- | :--- |
| `INCOMING_EMAIL_DOMAIN` | Valfri domän (t.ex. `email.example.com`). Aktiverar hämtning av mejlade kvitton från `incoming_attachments/<company_id>/` och 90-dagars rensning under `/api/cron`. |

För att driftsätta den tillhörande Cloudflare Email Worker som validerar inkommande mejl och sparar bilagor i S3-kompatibel lagring, se [`workers/email-ingest/README.md`](workers/email-ingest/README.md).

### 6.4 Integration med Skatteverkets Skattekonto

Aktiveras automatiskt när alla fyra uppgiftsvariablerna är satta:

| Variabel | Standardvärde | Beskrivning |
| :--- | :--- | :--- |
| `SKATTEVERKET_ENV` | `test` | `test` (Komplett testtjänst), `mockup` (Enkel testtjänst) eller `prod` (Driftsatt tjänst). |
| `SKATTEVERKET_CLIENT_ID` | — | OAuth2-klient-ID. |
| `SKATTEVERKET_CLIENT_SECRET` | — | OAuth2-klienthemlighet. |
| `SKATTEVERKET_APIGW_CLIENT_ID` | — | Header-värde för API Gateway client ID. |
| `SKATTEVERKET_APIGW_CLIENT_SECRET` | — | Header-värde för API Gateway client secret. |

Registrera OAuth2 redirect URI `<API_URL>/api/v1/skattekonto/callback` (faller tillbaka på `APP_URL` om `API_URL` inte är satt).

---

## 7. Drift- och säkerhetsparametrar

### Omvänd proxy, TLS och gränser
- Terminera TLS i din omvända proxy eller lastbalanserare och vidarebefordra `X-Forwarded-Proto: https` (krävs för `Strict-Transport-Security` och HTTPS-origin-matchning) samt klient-IP-headers (`X-Forwarded-For`, `X-Real-IP` eller `CF-Connecting-IP`).
- **HTTP-serverns timeouts:** `ReadHeaderTimeout: 10s`, `ReadTimeout: 30s`, `WriteTimeout: 60s`, `IdleTimeout: 120s`.
- **Rate limiting:** Minnesbaserad begränsare per IP som tillåter **30 anrop/sek** med en burst på **60** (returnerar `429 Too Many Requests` med `Retry-After: 1`). Se till att `TRUSTED_PROXIES` stämmer med dina proxy-hopp så att inte alla användare klumpas ihop på en enda IP-adress.

### Hälsokontroller och prober
Eftersom avbildningen är `FROM scratch` (saknar `sh`, `curl` och `wget`) ska du konfigurera **HTTP-prober i din orkestrator** (t.ex. Kubernetes `httpGet`, Cloud Run-prober eller lastbalanserarens hälsokontroll) i stället för `CMD`-hälsokontroller inne i containern.

| Endpoint | Autentisering | Svar | Avsedd användning |
| :--- | :--- | :--- | :--- |
| `GET /api/v1/status` | Ingen; direkt peer måste matcha `TRUSTED_PROXIES` (eller standardvärden för loopback/privat/Cloudflare), annars `403`. | `200 OK` med `{"status": "ok"}` | Liveness / intern LB-probe |
| `GET /api/v1/health` | Header `X-API-Key: <HEALTHCHECK_API_KEY>` | `200 OK` med `{"status": "ok", "version": "<commit>"}` eller `503` om lagringen inte är tillgänglig | Readiness / extern drifttidsövervakning |

### Schemalagt underhåll (`GET /api/cron`)
Konfigurera en extern schemaläggare (t.ex. systemd timer, Kubernetes `CronJob`, Cloudflare Cron eller Cloud Scheduler) som skickar ett autentiserat `GET /api/cron`-anrop regelbundet (t.ex. dagligen):

```bash
curl -fsS -H "Authorization: Bearer ${CRON_SECRET}" https://books.example.com/api/cron
# Eller med headern X-Cron-Key:
curl -fsS -H "X-Cron-Key: ${CRON_SECRET}" https://books.example.com/api/cron
```

Uppgifter som körs i sekvens:
- `01 users` — tar bort inaktuella företagsroller för borttagna eller obefintliga företag.
- `02 companies` — kör per-företags bokföringskontroll och rensning av föräldralösa filer.
- `03 incoming_attachments` — raderar ohämtade objekt äldre än 90 dagar (ingen åtgärd om `INCOMING_EMAIL_DOMAIN` inte är satt).

Om en tidigare cron-körning fortfarande pågår returnerar endpointen `409 Conflict`.

### Loggning
- **Applikationsloggar:** strukturerad text skrivs till `stderr`.
- **Revisionsloggar (audit):** strukturerad JSON skrivs till `stdout`.

### Säkerhetshärdning
- Containern körs som icke-root `65534:65534` (`nobody:nogroup`).
- Kompatibel med skrivskyddat rotfilsystem (`--read-only` / `readOnlyRootFilesystem: true`); endast `LOCAL_STORAGE_DIR` behöver skrivbehörighet när `local`-lagring används.
- Släpp alla Linux-kapabiliteter (`--cap-drop=ALL`) och sätt `PORT=8080` så att `NET_BIND_SERVICE` inte behövs.

---

## 8. Bygga en egen container (`make container`)

För att bygga avbildningen lokalt från källkod:

```bash
make container
```

Åsidosätt byggparametrar via Make-variabler (mappas till Docker `--build-arg`-värden i [`Makefile`](Makefile) och [`Dockerfile`](Dockerfile)):

| Variabel | Standardvärde | Beskrivning |
| :--- | :--- | :--- |
| `IMAGE_NAME` | `kvittoburken` | Avbildningens repository/namn. |
| `IMAGE_TAG` | `latest` | Tagg för avbildningen. |
| `CONTAINER_IMAGE` | `$(IMAGE_NAME):$(IMAGE_TAG)` | Fullständig avbildningsreferens. |
| `ENVIRONMENT` | `dev` | Sätt till `test` för att kompilera in `testendpoints` (mock-IdP); använd **aldrig** `test` i produktion. |
| `EMAIL_PROVIDER` | `smtp` | Inkompilerad e-postdrivrutin: `smtp` (exkluderar `noop`) eller `noop` (exkluderar `smtp`). |
| `ASSETS_URL` | *(tom)* | CDN-bas-URL som bakas in i HTML-resursreferenser vid byggtillfället (faller tillbaka på `ASSETS_BASE_URL`). |
| `API_URL` | *(tom)* | API-bas-URL som skickas till frontend-bygget. |

`Dockerfile` accepterar också `--build-arg BACKEND=<tag>` (t.ex. `exclude_s3`, `exclude_gcs`, `exclude_local` eller `exclude_static`) när du kör `docker build` direkt.

Exempel på ett produktionsliknande bygge med separat CDN-origin:

```bash
make container \
  CONTAINER_IMAGE=ghcr.io/my-org/kvittoburken:custom \
  ENVIRONMENT=prod \
  EMAIL_PROVIDER=smtp \
  ASSETS_URL=https://cdn.example.com \
  API_URL=https://api.example.com
```
