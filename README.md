# Kvittoburken

**Bokföringsprogram med öppen källkod för svensk bokföring — anpassat för företag med få transaktioner.**

Passar perfekt för enskilda firmor och mindre aktiebolag som vill ha enkel, tydlig bokföring med full kontroll över sin data.

---

## Kom igång — Installera Kvittoburken

Välj det sätt som passar dig bäst:

### Windows (skrivbordsapp — gratis)

**[Ladda ner Kvittoburken för Windows (.exe)](https://github.com/tingdahl/kvittoburken/releases/latest/download/Kvittoburken-windows-amd64.exe)**

Fristående skrivbordsprogram som lagrar allt lokalt i en SQLite-databasfil — ingen server, inget molnkonto och ingen krånglig installation krävs.

### Linux (Snap — gratis)

**[Installera från Snap Store](https://snapcraft.io/kvittoburken)**

Eller direkt i terminalen:

```bash
sudo snap install kvittoburken
```

Körs lokalt i en enda SQLite-databasfil på din dator, utan behov av server eller molnkonto.

### Egen server (Container — gratis)

**[Läs guiden för containerdriftsättning (CONTAINER.md)](CONTAINER.md)**

Kör Kvittoburken som en fleranvändarserver i Docker/Kubernetes med OIDC-inloggning och lagring i S3, Google Cloud Storage eller en lokal katalog. I guiden hittar du länk till senaste avbildningen i GitHub Container Registry (GHCR) och färdiga exempel för Docker Compose och `docker run`.

### Driftad molntjänst (utan installation)

Vill du komma igång direkt utan att installera eller drifta något själv? En driftad lösning finns tillgänglig på **[https://kvittoburken.se](https://kvittoburken.se)**.

---

> Letar du efter andra format eller förhandsversioner (t.ex. MSIX eller macOS)? Se [alla utgåvor på GitHub Releases](https://github.com/tingdahl/kvittoburken/releases).

---

## Funktioner

- **Svensk BAS-kontoplan** — färdig att använda direkt ur lådan.
- **SIE4-import och -export** — enkelt utbyte med revisorer och andra bokföringsprogram.
- **Bankavstämning** — importera kontoutdrag och matcha dem mot verifikationer.
- **Kvitto- och underlagshantering** — ladda upp, organisera och koppla kvitton via inkorgen.
- **Skattekonto och mejlade kvitton** — valfria integrationer vid serverdrift (se [`CONTAINER.md`](CONTAINER.md)).
- **Du äger din data** — spara allt lokalt i en SQLite-fil eller på din egen lagring.

---

## Utveckling och licens

- **Utvecklarguide:** [`DEVELOPMENT.md`](DEVELOPMENT.md)
- **Containerdriftsättning:** [`CONTAINER.md`](CONTAINER.md)
- **Kodriktlinjer:** [`AI_GUIDELINES.md`](AI_GUIDELINES.md)
- **Licens:** [`LICENSE`](LICENSE)
