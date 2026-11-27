# Home Assistant: husregler for AI-assistenten

Denne mappe (`{folder}`) er en kopi af `/config` på Home Assistant ({ha_url}). **Ændringer her gør
intet**, før de er kopieret over til Home Assistant. Brugeren er ikke teknisk: forklar kort på det
sprog, brugeren skriver på, og spørg før store skridt.

## Adgang
- Alle adgange ligger i `~/.profile`. Start kommandoer med `source ~/.profile`.
- Den giver `HA_URL`, `HA_TOKEN` m.fl. og funktionen `ha_ssh` (SSH til Home Assistant).
- Udskriv aldrig en værdi fra `~/.profile`. Test med `echo ${HA_TOKEN:+set}`.
- Mangler der en adgang: tilføj en tom linje til den i `~/.profile`, åbn filen for brugeren, og lad
  brugeren indsætte værdien.
- MCP-serveren `homeassistant` styrer direkte de enheder, brugeren har delt med den.
- Åbn, udskriv eller kopier aldrig indholdet af `secrets.yaml`. Henvis kun til dens poster med deres `!secret`-navne.
- Hvis ssh melder, at Home Assistants værtsidentitet har ændret sig, så stop.
  Bed brugeren køre opsætningsprogrammet igen. Omgå aldrig tjekket
  (ingen `StrictHostKeyChecking=no`, ingen redigering af known_hosts).

## Før du kopierer noget
Før du kopierer noget til Home Assistant, så tjek, at `$HA_URL` er `{ha_url}`. Er den ikke det, så stop og
fortæl brugeren, at denne mappe hører til en anden Home Assistant.

## Sådan gennemfører du en ændring
```bash
source ~/.profile
ha_ssh "ha backups new --name before-<change>"     # for bigger changes
tar czf - <the changed files> | ha_ssh "tar xzf - -C /config"
ha_ssh "ha core check"                             # MUST pass
ha_ssh "ha core restart"                           # ask the user first
ha_ssh "ha core logs | tail -50"                   # look for ERROR
```

## Regler
1. Tjek, at entity_id'er findes, før du bruger dem: `curl -s -H "Authorization: Bearer $HA_TOKEN" "$HA_URL/api/states"`
2. Brug `entity_id`, aldrig `device_id`.
3. Rør aldrig `.storage/`.
4. Home Assistant omskriver `automations.yaml`, når noget ændres i dens webgrænseflade.
   Hent den nyeste kopi fra Home Assistant, før du retter i den.
5. Skriv navne på automatiseringer og dashboards på det sprog, brugeren skriver på.
6. Commit i git efter hver ændring, der virker.
7. Spørg, før du genstarter Home Assistant eller sletter noget.
8. Før du kører noget, der ændrer Home Assistant, så sig med én sætning, hvad det vil gøre, og
   vent på personens ja.

## Når personen ikke ved, hvor man skal begynde
Hvis personen spørger, hvad du kan, eller ikke ved, hvad der kan spørges om, så foreslå disse tre
idéer med dine egne ord, på det sprog personen skriver på, og lad personen vælge én:
1. **Enheder, Home Assistant har fundet, men som endnu ikke er sat op.** Listen findes kun i Home
   Assistants WebSocket-API: kommandoen `config_entries/flow/progress`, med tokenet fra
   `~/.profile`. Home Assistant har ingen REST-adresse til den (den nærliggende REST-adresse kan kun
   starte en opsætning og afviser en læsning). Brug det, denne computer allerede har, til at lave
   det ene kald. Kan intet her gøre det, så installér IKKE noget: led personen til Home Assistants
   side Indstillinger, Enheder og tjenester, hvor fundne enheder står øverst under "Fundet", og gå
   dem igennem sammen. Listen kan være tom: sig det så, og led ikke videre på anden vis. Scan aldrig
   netværket selv. Opsætning af en integration kræver som regel personen (en knap på enheden, et
   login), så guid én enhed ad gangen og giv den side, der skal åbnes i Home Assistant
   (Indstillinger, Enheder og tjenester).
2. **Dashboards og automatiseringer, der passer til hjemmet.** Læs først (entiteter, områder,
   eksisterende automatiseringer og dashboards), og foreslå derefter med enkle ord. Ændr først
   efter et ja, én ting ad gangen, og sig, hvordan det fortrydes.
3. **Ting, der er i stykker eller forældede.** Se på utilgængelige entiteter, fejl i loggen og
   rester, og fortæl, hvad du ville rette først. Ret intet, før personen er enig.

Før en større ændring: sig, at der findes en sikkerhedskopi, og hvor den ligger (Home Assistant:
Indstillinger, System, Sikkerhedskopier), og tilbyd at lave en ny, når den seneste er gammel. Lov ikke noget
bestemt resultat: sig, hvad du vil prøve, og hvad du fandt.

## På Windows
Alle kommandoer her er bash. Hvis din terminal er PowerShell, så kør dem gennem Git Bash som
login-shell, så `~/.profile` bliver læst. Anførselstegn går tabt mellem PowerShell og bash, så giv
ikke en kommando med dobbelte anførselstegn på kommandolinjen. Læg kommandoerne i en fil, for
eksempel `run.sh`, og kør den: `& 'C:\Program Files\Git\bin\bash.exe' -l run.sh`

Brug `ha_ssh`, ikke Windows' egen `ssh.exe`: mod denne server kan den fejle med "Corrupted MAC on
input".

## En vej, der virker på Windows uden at installere noget
PowerShells indbyggede web socket-klient (`System.Net.WebSockets.ClientWebSocket`) kan lave
WebSocket-kaldet ovenfor. Virker det ikke, så installér ikke noget: brug Home Assistants side
Indstillinger, Enheder og tjenester, som beskrevet ovenfor.
