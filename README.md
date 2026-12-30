# Projekat: EV punjači u Srbiji

Web aplikacija koja na interaktivnoj mapi prikazuje punjače za električna vozila u Srbiji. Podaci dolaze sa
javnog servisa [Open Charge Map](https://openchargemap.org) (OCM). Zadatak je opisan u
[projekat.pdf](projekat.pdf).

Aplikacija radi u (lokalnom) oblaku, na emulatoru **[MiniStack](https://github.com/ministackorg/ministack)**,
u istom okruženju kao na vežbama, i deployuje se sa **Serverless Framework v3**. Lambde su napisane u
**Go-u**:

1. **`syncChargers`** (Lambda): na svakih 5 minuta (EventBridge) preuzima sve punjače u Srbiji sa OCM-a i
   upisuje ih u DynamoDB tabelu, zajedno sa sažetkom (koliko punjača ima svaki grad, kada je osveženo);
2. **`getChargers`**, **`getCharger`**, **`getNearby`**, **`getTowns`** (Lambde iza API Gateway-a): vraćaju
   punjače u gradu ili u celoj Srbiji, detalje jednog punjača, punjače oko tačke na mapi i listu gradova;
3. **web stranica** u S3 bucket-u (statički sajt): mapa sa markerima, pretragom, listom gradova, filterima i
   punjačima u blizini.

Pravi AWS nalog nije potreban.

![Arhitektura projekta](docs/architecture.png)

## Šta je urađeno

**Minimalni zahtevi**

| Zahtev | Kako |
|---|---|
| Ažurni podaci | `syncChargers` se pokreće sam na svakih 5 minuta (`schedule: rate(5 minutes)` u `serverless.yml`) i čuva podatke u DynamoDB-u. Stranica čita samo sačuvane podatke i ne čeka OCM |
| Pretraga po gradu | Polje i dugme na vrhu stranice. `GET /chargers?town=...` radi **Query** na GSI `TownIndex`. Naziv grada se normalizuje isto pri upisu i pri pretrazi: mala/velika slova, razmaci, ćirilica/latinica, dijakritici (`internal/towns`) |
| Prikaz na mapi | Leaflet + OpenStreetMap. Popup sadrži naziv, adresu, grad i poštanski broj, broj priključaka, verifikovan (Da/Ne) i ID, a `N/A` kada podatak nedostaje |
| Broj rezultata | „Prikazano 28 punjača · Beograd“, sa ispravnim oblikom („Prikazan 1 punjač“, „Prikazana 3 punjača“) |
| Izvor podataka | U dnu stranice: link ka Open Charge Map-u i vreme poslednjeg osvežavanja |
| Automatsko postavljanje | `./start.sh` podiže sve od nule: MiniStack, deploy, prvo preuzimanje podataka i stranicu u S3 |
| API ključ | Samo u `.env`, koji je u `.gitignore`. U `serverless.yml` stoji `${env:OCM_API_KEY}` |

**Proširenja** (preporučeno je bar dva; urađeno je deset)

| Proširenje | Kako |
|---|---|
| **Bolji grad** | Grad se određuje iz koordinata kada OCM-ov tekst nedostaje, kada nije poznat grad (selo, kvart, greška u kucanju) ili kada je predaleko od tačke (npr. „Beograd“ upisan za punjač kod Niša). Uzima se najbliži od ~90 većih gradova (`internal/towns`) |
| **Grupisanje markera** | `Leaflet.markercluster`: bliski markeri postaju krug sa brojem, koji se razdvaja kad se mapa uveliča |
| **Boja markera + legenda** | Zeleno: verifikovan, narandžasto: nije verifikovan. Grupe su plave. Legenda je dole desno |
| **Cela Srbija** | Dugme „Cela Srbija“, odnosno `GET /chargers` bez `town`. To je **Scan** (vidi [zašto je ovde u redu](#cela-srbija-zašto-je-ovde-scan-u-redu)) |
| **Ručno osvežavanje** | Dugme „Osveži podatke“, odnosno `POST /sync`, koje pokreće istu Lambdu kao raspored. Najviše jednom u minuti |
| **Filteri** | „Samo verifikovani“ i „Najmanje N priključaka“, kao `FilterExpression` na serveru (`?verified=true&minPoints=4`) |
| **Brzi punjači** (nova ideja) | Filteri „Snaga“ (od 11, 22, 50 ili 150 kW; od 50 kW je brzi DC punjač) i „Priključak“ (CCS, Type 2, CHAdeMO, Tesla). Prozorčić, detalji i lista „u blizini“ pokazuju najveću snagu i vrste priključaka. Važi i za grad, celu Srbiju i punjače u blizini. Vidi [brzi punjači](#brzi-punjači-snaga-i-priključak) |
| **Lista gradova** | Padajuća lista samo sa gradovima koji imaju punjače, uz broj punjača („Beograd (112)“). Dobija se jednim `GetItem` na sažetak koji `syncChargers` računa pri upisu |
| **Punjači u blizini** | Dugme „Punjači u blizini“ otvara panel levo od mape. Klik na mapu postavlja tačku (može da se prevuče), ili „Moja lokacija“; poluprečnik 10, 20, 30 ili 50 km. Na mapi su krug i punjači u njemu, a u panelu lista poređana po udaljenosti. Klik na punjač u listi otvara njegov prozorčić na mapi. Ako u krugu nema punjača, prikazuje se najbliži, van kruga. Server: `GET /nearby` (vidi [zašto Scan](#punjači-u-blizini-zašto-scan)) |
| **Detalji punjača** | „Više detalja“ u popup-u otvara panel sa tipovima konektora, snagom, strujom, cenom, operaterom, statusom i napomenama. Stranica ih dobija od servera po ID-ju: `GET /chargers/{id}`, odnosno `GetItem` |

## Šta vam treba

- **Docker** sa Compose v2 (`docker compose version` treba da radi)
  - macOS / Windows: [Docker Desktop](https://www.docker.com/products/docker-desktop/)
  - Linux: Docker Engine i paket `docker-compose-plugin`
- **Go 1.26 ili noviji** ([go.dev/dl](https://go.dev/dl/)): `go version` treba da radi. Lambde se
  kompajliraju na vašem računaru.
- **Chrome ili Firefox**. Adrese tipa `*.localhost` (stranica i API) Safari ne otvara.
- **OCM API ključ** (besplatan, vidi dole)

Node.js, npm, AWS CLI i AWS nalog **ne trebaju**: Serverless i npm rade u kontejneru.

## Pokretanje, korak po korak

1. **Napravite OCM API ključ** (jednom):

   1. Registrujte se na https://openchargemap.org (gore desno *Sign In*).
   2. *My Profile* → *My Apps* → *Register an application*, i kopirajte ključ.

2. **Upišite ključ u `.env`** (jednom). Napravite `.env` iz šablona i upišite ključ umesto `your-key-here`:

   ```sh
   cp .env.example .env
   ```

   `.env` je u `.gitignore`: **ključ nikad ne ide u git**, niti u kod. Ključ možete proveriti iz terminala
   (zamenite `VAS_KLJUC`). Treba da dobijete JSON sa 2 punjača, kao u `docs/ocm-primer.json`:

   ```sh
   curl "https://api.openchargemap.io/v3/poi?key=VAS_KLJUC&countrycode=RS&maxresults=2&compact=true&verbose=false"
   ```

3. **Pokrenite sve jednom komandom** (iz foldera projekta):

   ```sh
   ./start.sh
   ```

   Skripta redom:

   | Korak | Komanda |
   |---|---|
   | proveri da `.env` postoji i da je ključ upisan | |
   | napravi Lambde: za svaku jedan Linux program `bootstrap`, u `.build/<ime>.zip` | `go run ./scripts/build` |
   | pokrene MiniStack i StackDeck i sačeka da prorade | `docker compose up -d --wait` |
   | instalira npm pakete (samo prvi put, ili kad se promeni `package-lock.json`) | `./bin/npm install` |
   | deployuje tabele, Lambde, API, raspored i bucket | `./bin/npm run deploy` |
   | odmah preuzme podatke, da se ne čeka prvo pokretanje po rasporedu | `./bin/npm run sync` |
   | postavi stranicu u S3, uz `config.js` sa adresom API-ja | `./bin/npm run upload` |

   Na kraju ispiše adresu stranice. Upozorenja `deprecated` od npm-a i Serverless-a su očekivana (Serverless
   v3 je star) i bezopasna. **Ne pokrećite** `npm audit fix --force`.

   **Windows:** u PowerShell-u ili cmd-u pokrenite iste korake ručno:

   ```bat
   go run ./scripts/build
   docker compose up -d --wait
   bin\npm install
   bin\npm run setup
   ```

4. **Otvorite stranicu** u Chrome-u ili Firefox-u:

   ```
   http://ev-chargers-web-local.s3-website.localhost:4566/index.html
   ```

   Uvek sa `/index.html`, jer za `/` MiniStack ispiše listu fajlova. Adresu API-ja stranica čita iz
   `config.js`, koji pravi `npm run upload`, pa `?api=` u adresi nije potreban. I dalje radi ako ga dodate:
   `...index.html?api=http://<id>.execute-api.localhost:4566`.

5. **StackDeck**, web konzola koja liči na AWS Console: http://localhost:4577. Tu se vide tabele (**DynamoDB**
   → `chargers-local`, `chargers-meta-local`), Lambde, bucket i logovi (**CloudWatch**).

Posle `docker compose down` (ili restarta računara) MiniStack nema više ništa, jer sve čuva u memoriji.
Samo ponovo pokrenite `./start.sh`.
