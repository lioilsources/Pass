# Handoff pro MacBook: review screenshoty Ol1n Passu

App Store chce u každého produktu Passu screenshot nákupu („Review Information → Screenshot“).
Bez něj zůstává produkt ve stavu MISSING_METADATA a nejde do review. Simulátory běží jen
na MacBooku, proto tahle práce patří sem.

## Co udělat

Pro každou appku z tabulky:

1. Checkout repa (`main`/`master`), `flutter pub get`.
2. Veřejný SDK klíč RevenueCat: v repu Pass na MacBooku
   `bin/passctl rc key --app <slug> --store ios` (potřebuje `.env` repa Pass s `RC_SECRET_API_KEY`
   a `RC_PROJECT_ID`; když chybí, napiš Olinovi). Klíč nevypisuj do logu ani do commitu.
3. Spusť na simulátoru iPhone 6.7" (např. iPhone 16 Pro Max):
   `flutter run -d <sim> --dart-define=RC_IOS_KEY="$(…rc key…)"`.
   Bez klíče se tlačítko OL1N PASS neukáže.
4. Otevři paywall tlačítkem **OL1N PASS** (místo v tabulce) a počkej, až se načte seznam appek.
5. `xcrun simctl io <sim> screenshot <slug>.png`. Na screenshotu musí být nadpis Ol1n Pass,
   seznam appek a tlačítko nákupu. Nesmí tam být nic jiného než UI appky (žádné debug pruhy:
   build `--release` nebo `--profile`, ne debug).
6. Ulož do repa Pass: `store/review/<slug>.png`, commit + push (PR, merge po zelené gate).

| slug | repo | kde je OL1N PASS |
|---|---|---|
| lexify | DuolingoCards | obchod / nastavení s nákupy |
| orbitrontactics | OrbitronTactics | Store tab |
| webtoon | Webtoon | AppBar obchodu (za rodičovskou bránou) |
| storyteller | storyteller | spodní panel úložiště, vedle Obnovit nákupy |
| kaceny | Kaceny | AppBar výběru skinů |
| handwrittenstickers | HandWrittenStickers | obrazovka balíčků |
| papanek | Papanek | obchod |
| behanek | behanek | pod Obnovit nákupy |

Ceny se na simulátoru nemusí načíst (produkty ještě nejsou schválené); paywall pak ukáže
seznam appek bez ceny, to pro review stačí.

## Po dokončení

Napiš do session Pass na M2 (nebo Olinovi), že jsou PNG v `store/review/`. Nahrání do App Store
Connect udělá M2 session v Chromu.
