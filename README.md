# Kvittoburken

**Gratis bokföring på dina villkor — öppen källkod för svensk bokföring.**

Kvittoburken är ett enkelt bokföringsprogram för enskilda företagare och aktiebolag. Det är skapat för företag som inte behöver all funktionalitet, utan vill ha ett enkelt och tydligt verktyg. Kvittoburken passar särskilt bra för holdingbolag, mindre jord- och skogsbruk och andra företag med få transaktioner och utan anställda.

Du kan fritt flytta hela bokföringen fram och tillbaka mellan din egen dator, din egen server och en driftad tjänst som **[kvittoburken.se](https://kvittoburken.se)** — välj den drift som passar dig för stunden.

---

## Kom igång — Installera Kvittoburken

Välj det sätt som passar dig bäst:

### Windows (skrivbordsapp — gratis)

**[Ladda ner Kvittoburken för Windows (.exe)](https://github.com/tingdahl/kvittoburken/releases/latest/download/Kvittoburken-windows-amd64.exe)**

Fristående skrivbordsprogram som lagrar allt lokalt i en fil — ingen server och inget molnkonto krävs. Endast en användare kan komma åt bokföringen, och du ansvarar själv för backup och programuppdateringar. Vissa funktioner (flera användare, mejlade kvitton och koppling till skattekonto) kräver egen server eller driftad tjänst.

### Linux (Snap — gratis)

**[Installera från Snap Store](https://snapcraft.io/kvittoburken)**

Eller direkt i terminalen:

```bash
sudo snap install kvittoburken
```

Körs lokalt i en fil på din dator, utan behov av server eller molnkonto (en användare; du ansvarar själv för backup och uppdateringar).

### Egen server (Container — gratis)

**[Läs guiden för containerdriftsättning (CONTAINER.md)](CONTAINER.md)**

Kör Kvittoburken som en fleranvändarserver i Docker/Kubernetes med OIDC-inloggning och lagring i S3 eller Google Cloud Storage. Funktionen på din egen server är identisk med den driftade tjänsten på `kvittoburken.se` — du ansvarar själv för konfiguration av backup, lagring, inloggning, uppdateringar och säkerhet.

### Driftad molntjänst (utan installation)

Vill du komma igång direkt utan att installera eller drifta något själv? Kommersiell drift av Kvittoburken finns tillgänglig på **[https://kvittoburken.se](https://kvittoburken.se)**, där backup, lagring, inloggning, uppdateringar och säkerhet hanteras åt dig. Du kan när som helst ta hela din bokföring och flytta den till din egen dator eller en egen server.

---

> Letar du efter andra format eller förhandsversioner (t.ex. MSIX eller macOS)? Se [alla utgåvor på GitHub Releases](https://github.com/tingdahl/kvittoburken/releases).

---

## Vad Kvittoburken har — och inte har

En avskalad bokföring gjord för företag med få transaktioner.

### Kvittoburken har

- **Bokföring enligt svensk BAS-kontoplan**
- **Flöden för att bokföra utgifter, inkomster och överföringar** med kopplade verifikationer och banktransaktioner
- **Inläsning av banktransaktioner via fil**
- **Rapporter:** Resultat, Moms och Balans
- **Import och export i SIE4** samt fullständig flytt av hela bokföringen mellan egen dator, egen server och `kvittoburken.se`
- **Stöd för flera användare** *(inte på egen dator)*
- **Skicka in kvitton och underlag med mejl** *(inte på egen dator)*
- **Koppling till skattekonto** *(inte på egen dator)*
- **Öppen källkod ([Apache 2.0](LICENSE))** — ingen leverantörsinlåsning och gratis när du kör programmet själv

### Kvittoburken har inte

- **Support**
- **Direktkopplingar till banker** *(banktransaktioner läses in via fil)*
- **Automatisk igenkänning av kvitton**
- **Löneadministration**
- **Fakturering** *(du kan naturligtvis bokföra händelsen manuellt)*

---

## Dina data och öppen källkod

Dina data är dina. Importera och exportera bokförda transaktioner i SIE4 till och från andra bokföringsprogram, och exportera den fullständiga bokföringen fram och tillbaka mellan `kvittoburken.se`, din egen server och din egen dator.

Kvittoburken är öppen källkod under [Apache 2.0-licensen](LICENSE). Skulle `kvittoburken.se` någon gång läggas ner, byta ägare eller om företaget bakom tjänsten försvinner är du aldrig fast — vem som helst har rätt att granska, köra och vidareutveckla koden, och du kan alltid öppna din exporterade bokföring på din egen dator eller en egen server.

---

## Varför finns Kvittoburken?

Kvittoburken skapades för att få ett riktigt bokföringsprogram till en passiv jordbruksfastighet (som omsätter ungefär 3 000 kr de flesta år), utan att betala hela årsomsättningen för ett bokföringsprogram. Projektet är öppen källkod och tar gärna emot välskrivna förslag på kodförbättringar.

---

## Utveckling och licens

- **Utvecklarguide:** [`DEVELOPMENT.md`](DEVELOPMENT.md)
- **Containerdriftsättning:** [`CONTAINER.md`](CONTAINER.md)
- **Kodriktlinjer:** [`AI_GUIDELINES.md`](AI_GUIDELINES.md)
- **Licens:** [`LICENSE`](LICENSE)
