# ROADMAP — Pass

Ol1n Pass: jeden nákup odemkne všechny unlocky ve všech appkách Ol1n (Flutter balíček `ol1n_pass`, Go `pass-api` a `passctl`, RevenueCat)

Rozdíl mezi plánem a skutečným stavem k **31. 12. 2026**, ověřeno proti hlavní větvi repa. Co z repa ověřit nejde, je označené „neověřeno“.

## Stav

- Stav: aktivní
- Poslední commit 2026-12-31
- Sdílené balíčky: žádné; chybí Ol1n Pass, telemetrie, žádost o hodnocení

## Zbývá

- [ ] Checklist „Pass je živý“: RC webhook → `#pass` ověřený test eventem, PromoClown `pass` → `status: active`, PromoHub search terms, věta o Passu ve store descriptions pilotních appek (`docs/PROMO_WIRING.md` §7, 6 položek)
- [ ] Rollout do zbylých appek: v katalogu má `pass_since` jen 7 z 33 appek (orbitrontactics, lexify, kirian, kaceny, storyteller, behanek, naproti); ostatní čekají na release s `ol1n_pass` (`catalog/apps.json`)
- [ ] Část B plánu Doplnění sady: stupňovaná cena lifetime Passu podle nákupů v appkách; schéma `lifetime_tiers` a ASC stupně v kódu jsou, dokončení a nasazení neověřeno (`Prompts/01-COMPLETE_THE_SET_PLAN.md` §5)
- [ ] Per-app checklist v `docs/RUNBOOK.md` (Keychain Sharing, RC produkty, ASC/Play IAP, review notes, `make sync-site`) pro každou nově přidanou appku (9 položek)
- [ ] Zrušení zaváděcí ceny 19,99 USD po 31. 1. 2027 a návrat na 49,99 (neověřeno, zda je to v katalogu/paywallu naplánováno)
- [ ] Product Hunt / Show HN draft ručně, bez agenta (`docs/PROMO_WIRING.md`)
- [ ] Otevřené otázky pro Olina: roční předplatné, consumables, Family Sharing (`Prompts/00-PASS_PLAN.md` §6; část rozhodnuta, neověřeno)

## Údržba

Po milníku odškrtni hotové, doplň nové a oprav datum. Podrobnosti patří do plánů, tady je jen výtah.
