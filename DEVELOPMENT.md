# Kvittoburken — Utvecklarguide

Den här guiden beskriver hur du sätter upp en utvecklingsmiljö, bygger och kör **Kvittoburken** lokalt.

> Letar du efter att installera eller använda Kvittoburken? Se översikten i [`README.md`](README.md).
> Vill du driftsätta servercontainern? Se [`CONTAINER.md`](CONTAINER.md).

---

## Förstagångsinstallation för utvecklare

Den här guiden går igenom hur du sätter upp en ny utvecklingsmiljö på Ubuntu/Debian-baserade system.

### 1. Installera systemkrav

Öppna en terminal och installera nödvändiga systempaket:

```bash
# Byggverktyg
sudo apt-get update
sudo apt-get install -y make

# Protocol Buffers-kompilator
sudo apt-get install -y protobuf-compiler

# Node.js och npm (för frontend-beroenden och verktyg)
sudo apt-get install -y nodejs npm

# Go (version 1.22+ rekommenderas)
sudo snap install go --classic
```

### 2. Installera Go Protobuf-plugin och konfigurera PATH

Installera Go-kodgeneratorn för `protoc`:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
```

Se till att `$(go env GOPATH)/bin` finns i din `PATH`. Lägg till följande i `~/.bashrc` (eller `~/.profile`) om den inte redan finns där:

```bash
export PATH=$PATH:$(go env GOPATH)/bin
```

Ladda sedan om skalet:

```bash
source ~/.bashrc
```

### 3. Installera frontend-beroenden

Frontend-beroenden installeras automatiskt av `make` vid behov. Du kan också installera dem uttryckligen eller om du bara arbetar i katalogen `client/`:

```bash
make deps-client
# eller:
cd client && npm install
```

> **Obs:** Alla frontend-paket (som `typescript`, `oidc-client-ts` och `protobufjs`) hanteras lokalt i `client/package.json`. Du behöver inte installera dem i repots rotkatalog.

### 4. Miljökonfiguration

Kopiera mallfilen för miljövariabler till `.env`:

```bash
cp .env-template .env
```

Redigera `.env` för att konfigurera din miljö (OIDC-uppgifter, molnlagringsleverantör m.m.). Se avsnittet [Miljövariabler](#miljövariabler) nedan för fullständig dokumentation.

---

## Bygga projektet

Använd `Makefile` i rotkatalogen för att bygga protobufs och statiska filer. Beroenden installeras automatiskt om de inte redan finns:

| Kommando | Beskrivning |
| :--- | :--- |
| `make` eller `make all` | Säkerställer automatiskt att beroenden är installerade, bygger alla Go- och JS-protobufs, kompilerar TypeScript och förbereder versionshanterade frontend-resurser. |
| `make deps` | Laddar ner Go-beroenden och installerar frontend-paket med npm. |
| `make build-proto` | Kompilerar endast `.proto`-definitionerna för både Go och JS. |
| `make build-proto-go` | Kompilerar Go-protobufs i `server/` (och installerar automatiskt `protoc-gen-go` vid behov). |
| `make build-proto-js` | Kompilerar JS/TS-protobufs i `client/`. |
| `make build-assets` | Bygger JS-protobufs, kompilerar TypeScript (`tsc`), kopierar statiska filer och översättningar samt genererar SRI-hashar. |
| `make clean` | Rensar alla genererade protobufs och byggda frontend-artefakter. |
| `make clean-all` | Rensar genererade artefakter och tar bort `client/node_modules`. |
| `make container` | Bygger produktionscontaineravbildningen (`kvittoburken:latest`). |

---

## Köra applikationen

### Köra lokalt

1. Bygg frontend-resurser och protobufs:
   ```bash
   make all
   ```

2. Starta Go-backendservern:
   ```bash
   go run server/main.go
   ```

3. Öppna webbläsaren och gå till `http://localhost:8080` (eller den konfigurerade porten `PORT`).

### Felsökning med Docker och Delve

För att köra backend med Delve-felsökaren (headless) på port `40000`:

```bash
make run-debug
```

---

## Miljövariabler

All molninfrastruktur, lagringsbuckets, IAM-behörigheter och tjänstekonton provisioneras och hanteras externt av `tingdahl-it-ops`. Applikationen kräver att följande miljövariabler är konfigurerade vid körning (eller via `.env`):

### Grundläggande serverinställningar

| Variabel | Beskrivning | Standardvärde / Exempel |
| :--- | :--- | :--- |
| `PORT` | HTTP-port för backendservern | `8080` |
| `ENVIRONMENT` | Driftmiljö (`dev`, `stage`, `prod`) | `dev` |
| `DEFAULT_TIMEZONE` | Tidszon för bokföringsdatum och räkenskapsår | `Europe/Stockholm` |
| `APP_URL` | Primär applikations-URL / origin | `http://localhost:8080` |
| `API_URL` | Kanonisk API-URL (samma som `APP_URL` vid single-origin) | `http://localhost:8080` |
| `CORS_ALLOWED_ORIGINS` | Kommaseparerad lista över tillåtna CORS-origins | `http://localhost:5173,http://localhost:8080` |
| `ASSETS_URL` / `ASSETS_BASE_URL` | Valfri CDN-bas-URL för statiska frontend-filer | Tom |
| `TRUSTED_PROXIES` | Valfri kommaseparerad lista över IP-adresser/CIDR för omvänd proxy vid klient-IP-uppslagning | Tom |

### Säkerhet och interna API-nycklar

| Variabel | Beskrivning | Header / Användning |
| :--- | :--- | :--- |
| `HEALTHCHECK_API_KEY` | Hemlig nyckel som krävs för `/api/v1/health` | `X-API-Key: <key>` |
| `CRON_SECRET` | Hemlig nyckel som krävs för underhållsuppgifter på `/api/cron` | `Authorization: Bearer <secret>` eller `X-Cron-Key: <secret>` |

### Molnlagring (`PUBLIC_CLOUD`)

Backend stöder både **S3** (AWS S3, Scaleway Object Storage, MinIO, Cloudflare R2) och **GCP** (Google Cloud Storage):

```bash
PUBLIC_CLOUD=s3   # eller 'gcp'
```

> **Obs:** Endast miljövariablerna för vald lagringsbackend krävs vid körning. Om en leverantör inte är vald (eller exkluderad vid kompilering) kontrolleras inte dess konfigurationsvariabler.

#### S3-lagring (`PUBLIC_CLOUD=s3`)

| Variabel | Beskrivning | Exempel |
| :--- | :--- | :--- |
| `S3_BUCKET` | Namn på mål-bucket | `kvittoburken-dev-appdata-nl-ams` |
| `S3_REGION` | S3-region | `nl-ams`, `eu-north-1` |
| `S3_ENDPOINT` | Anpassad endpoint-URL (för Scaleway, MinIO, R2) | `https://s3.nl-ams.scw.cloud` |
| `AWS_ACCESS_KEY_ID` | Access key ID för lagringen | `SCW...` eller `AKIA...` |
| `AWS_SECRET_ACCESS_KEY` | Secret access key för lagringen | Hemlig sträng |

#### Google Cloud Storage (`PUBLIC_CLOUD=gcp`)

| Variabel | Beskrivning | Exempel |
| :--- | :--- | :--- |
| `GCS_BUCKET` | Namn på Google Cloud Storage-bucket | `my-gcs-bucket` |
| `GOOGLE_CLOUD_PROJECT` | GCP-projekt-ID | `my-project-id` |
| `GOOGLE_APPLICATION_CREDENTIALS` | Sökväg till JSON-nyckelfil för service account (för lokal utveckling) | `/path/to/sa-key.json` |

### Kompileringstaggar (build tags)

Binära beroenden och funktioner kan exkluderas vid kompilering:
- **Servering av statiska filer**: `go build -tags exclude_static` (eller `no_static`) utelämnar servering av statiska filer och SPA-rutter för renodlade API-driftsättningar där frontend-resurser serveras från en separat container eller CDN.
- **S3-lagringsdrivrutin**: `go build -tags exclude_s3` utelämnar AWS/S3-beroenden.
- **GCS-lagringsdrivrutin**: `go build -tags exclude_gcs` utelämnar GCS-beroenden.

### OIDC-autentisering för flera leverantörer

| Variabel | Beskrivning |
| :--- | :--- |
| `OIDC_PROVIDERS_CONFIG` | JSON-array med konfigurerade identitetsleverantörer (t.ex. Google, Microsoft Entra ID). Kan alternativt läsas från `oidc-config.json`. |
| `<PROVIDER>_OIDC_CLIENT_SECRET` | Hemlighet som motsvarar `secret_name` i OIDC-konfigurationen (t.ex. `GOOGLE_OIDC_CLIENT_SECRET`, `MICROSOFT_OIDC_CLIENT_SECRET`). |

---

## Projektstruktur

```
├── client/              # Frontend-applikation i TypeScript
│   ├── assets/          # Statiska filer (bilder, stilmallar, HTML)
│   ├── locales/         # Översättningsfiler för i18n (JSON)
│   ├── src/             # Källkod i TypeScript
│   ├── package.json     # Frontend-beroenden och skript
│   └── tsconfig.json    # Konfiguration för TypeScript-kompilatorn
├── server/              # Backend i Go
│   ├── companies/       # Företags- och organisationstjänster (proto och Go)
│   ├── users/           # Användarhantering (proto och Go)
│   ├── accounting/      # Bokförings- och transaktionslogik (proto och Go)
│   ├── publicclouds/    # Molnspecifika lagringsleverantörer (GCP, S3)
│   └── main.go          # Startpunkt för applikationen
├── scripts/             # Bygg- och versionshanteringsskript
├── Makefile             # Huvudsaklig byggautomation
└── AI_GUIDELINES.md     # Kodriktlinjer för AI- och mänskliga bidragsgivare
```

---

## Bidra och kodriktlinjer

Följ riktlinjerna i [`AI_GUIDELINES.md`](AI_GUIDELINES.md) när du bidrar:
- Undvik hårdkodade magiska strängar; deklarera exporterade konstanter.
- Extrahera all synlig användartext till `client/locales/` (`I18n.t('KEY')`).
- Håll molnspecifika implementationer isolerade bakom Go-gränssnitt.
