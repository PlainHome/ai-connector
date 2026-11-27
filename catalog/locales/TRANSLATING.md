# Translating PlainHome AI Connector

English (`en`) is the source. Every other language lives in `catalog/locales/<code>/`, with the same
five text files as English (`ui.json`, `engine.json`, `server.json`, `steps.json`, `promise.json`)
and one small file, `meta.json`. The languages the program offers are listed in
`catalog/languages.json`; adding a folder and a line there is all it takes for a language to appear
in the picker, under its own name ("Deutsch", "Polski").

**Folder names, exactly these:** `da`, `de`, `pl` (done), and for the languages that follow: `nl`, `fr`,
`es`, `it`, `pt`, `uk`, `sv`, `nb`, `el`, `zh-Hans`. Norwegian is Bokmål (`nb`); Chinese is Simplified
(`zh-Hans`). The page chooses a language at the first start from the system's language codes:
`no`, `nn`, `nb-*` choose `nb`; `zh`, `zh-CN`, `zh-SG`, `zh-Hans*` choose `zh-Hans`; `pt-BR`, `pt-PT` choose
`pt`; Traditional Chinese (`zh-TW`, `zh-HK`, `zh-Hant*`) is not offered and is never answered with
Simplified (`wizard/src/langpick.ts`, tested). `languages.json` gets `{"code", "name" (the language's own
name), "english_name"}` per language.

The people who read these texts are **not technical**. They are about to let a program change their
backups, an encryption key and their smart home. A sentence they cannot follow is a sentence that can
hurt them. Plain, friendly, calm; short sentences; no exclamation marks.

## The rules

1. **Say exactly what the English says, no more and no less.** The sentences about privacy, the
   encryption key, Undo and what is deleted are the ones to be most careful with. Do not soften them
   and do not add promises. If you cannot say it exactly, keep the English for that key and say so.
2. **Placeholders stay exactly as they are**: `{name}`, `{count}`, `{folder}`. Move them to where the
   language wants them; never translate, drop or add one. `make i18n-check` fails when they differ.
3. **Tense: the same as the English.** A row in a plan (`change.*.plan`, "will add") is the **future**: it
   describes what the program will do when the person clicks. Never write it in the past ("was added",
   "nothing was touched"): the person would think it has already happened. The `.done` rows are past.
   Check every sentence of a `.plan` text, also its last one ("Nothing else in the folder will be touched").
4. **Address the reader the way Home Assistant does in that language** (German "du"; Polish second person
   imperative with "Twój/Twoja" capitalised, as Home Assistant's own Polish does). Ask: how does Home
   Assistant's own translation say it?
5. **No forms that assume the reader's gender.** Many languages mark it on adjectives and past
   participles ("you are signed in", "you chose"): rewrite impersonally or with a noun ("Zalogowano Cię",
   "Wybrano: ..."). A native reader will catch the ones you missed; do not leave a masculine default.
6. **No "we", no "us", no "our", anywhere.** The texts speak of "the program", "this program", "it". What the
   authors measured or tried is written impersonally and exactly, with the date of the test: "In a test on Windows on
   2026-11-23, it was seen to ..."; "Not tried on a Mac yet."; "According to Anthropic's price page ...; not tried."
   Do not turn "was seen" into "we saw" and do not turn "not tried" into "not tried by us" or "not tried by the
   authors": the English does not say who. The one sentence in the rail's foot says "as far as could be measured";
   say that as an impersonal passive, not "as far as we could". `go test ./catalog` refuses a "we", "us" or "our"
   in any English text.
7. **Names of pages, menus and buttons inside Home Assistant are what Home Assistant shows in that
   language.** Take them from the frontend's own translation files, never from memory. One place to find
   them: the Docker image `ghcr.io/home-assistant/home-assistant:stable` (2026.11.x), directory
   `/usr/local/lib/python3.14/site-packages/hass_frontend/static/translations/` (the base file
   `<lang>-<hash>.json` plus the `app/`, `config/` and other sub-folders; each is a flat JSON of
   `ui.panel.config.backup.caption`-style keys); the same files are in the pip package
   `home-assistant-frontend` 20261028.8. Search the English value, read the other language's value. Where
   you cannot verify a name, keep the English name in quotes followed by the translation in brackets, and
   list it in your report: „Quit“ (Beenden).
8. **Names in other programs stay as the program shows them.** ChatGPT's "Quit ChatGPT", "Log Out",
   "File", "Open Folder…", "Allow once"; Claude's "Choose folder…" and its "Code" tab; Raspberry Pi
   Imager's buttons; macOS' settings. Do not translate what the person must find on screen unless you know
   the app shows it translated; if you add a translation, put it in brackets after the English.
9. **Counted texts have one key per plural form the language needs**: `<key>.one`, `.few`, `.many`,
   `.other` (and `.zero`, `.two` where a language has them). English, Danish, German, Dutch, Swedish,
   Norwegian, Greek, Spanish, Italian, French and Portuguese need `one` and `other`; Polish and Ukrainian
   `one`, `few`, `many`, `other`; Chinese `other` only. `.other` is also the text for a fraction, so make
   it grammatical for "1,5". The program chooses the form by the CLDR rule of the language
   (`catalog/plural.go`; `Intl.PluralRules` in the page). A missing form falls back to `.other`, then
   English.
   **A `.one` text must be true for every count that language's "one" covers, so it carries the count.** In French
   and Portuguese "one" also covers 0 ("0 sauvegarde"); in Ukrainian it covers 21, 31, ...; Portuguese "pt"
   follows Brazilian Portuguese (European "one" is 1 only). Every English `.one` text therefore has its count as a
   placeholder (`{n}`, `{count}`, `{copies}`, ...; `TestEveryOneFormCarriesItsCount` refuses one without), and every
   language keeps that placeholder in its `.one` form. If the English of any form of a counted text changes, all
   forms of that key count as out of date together.
10. **`<key>.window` variants** are the text used inside the program's own window ("your browser" otherwise).
    Translate them too. If English later adds a variant the language lacks, the window shows the English
    variant until it is translated: `status` lists it as missing.
11. **Do not translate** `ui.common.unreviewed_english`: it is the English sentence shown next to the
    translated notice. Copy it unchanged. `catalog/rules/` (the house rules for the assistant) is not
    translated either: a language without its own folder there gets the English rules with one line on top,
    "Answer the person in <language>."
12. Never write an exclamation mark, and never say "token" to the reader except where Home Assistant itself
    calls the list "Long-lived access tokens" (use Home Assistant's word there).
13. **One word per idea, and no two ideas under one word.** Use the glossary below, and add what you settle on
    for the sentences that need a new term. Two ideas that look alike need two words: our "login key" (a
    file for the SSH app) and Google's "sign-in key" (the credentials the person creates on Google's site)
    are not the same thing. Do not coin words ("Heimadresse"); say it plainly: the English says "an address that only works inside a home network (a so-called private address)", and that is what a translation must say. It must never be readable as a postal or home address. Check
    that button names quoted in one text are exactly the button's text elsewhere, and that two buttons on one
    page do not contain each other's text ("It worked" / "It did not"): the end-to-end test finds
    buttons by their text.
14. **Product names stay exactly as their makers write them, in every language:** this program's own
    name, PlainHome AI Connector, and Home Assistant, Home Assistant Cloud (also where Home Assistant's own translation says "Link"), ChatGPT, Codex, Claude,
    Antigravity, Raspberry Pi Imager, OneDrive, Google Drive. Do not decline them, hyphenate them into a
    compound ("Home-Assistant-App") or translate them. Where the language needs a case ending (Polish
    "w Home Assistancie"), word it so that the name stays whole ("w Home Assistant"), or add a noun
    ("die App von Home Assistant"). A name followed by a possessive ending ("Home Assistants") is fine.
    `go test ./catalog` checks it for every language wherever the English has the name.
15. **Buttons that sit near each other must not contain each other's text**, in any language: "It worked" and
    "It did not", "Undo everything" and "Cancel", "Start" and "First steps with your assistant". A test
    reads the locale files for these pairs (`TestButtonsAreToldApartByTheirText`). If you need a new word for
    one of them, change it everywhere the other texts quote the button.
16. A text the end-to-end test or a program parses (`ui.expose.total` starts with the number) keeps its
    shape; look for a number or a name at the start of an English text before you move it.
    **Keys whose shape is fixed** (found by reading `e2e/*.ts` and `wizard/src/**/*.test.tsx`):
    - `ui.expose.total` must start with `{n}`: the end-to-end test reads the number with `parseInt` from the start
      of the text. A `{total}` may follow, never precede.
    - `ui.expose.shared_count.one` and `.other` must start with `{n}` (the "already shared" fold's status is read
      the same way). Their count goes first in every language.
    - `ui.expose.shared_heading` is used as the beginning of a regular expression to find the fold: no regex
      characters in it (`.`, `(`, `*`, `?`, `+`, `[`), and no other fold heading may start with it.
    - `ui.backup.copy.done`, `.failed`, `.undo_note` are found by their exact full text (`exact: true`), and
      `ui.backup.copy.button` by its text with placeholders matched loosely: do not add or drop words that the
      English text does not have, and keep a placeholder where the English has one.
    - Button texts the end-to-end test clicks (`ui.common.next`, `ui.connect.apply`, `ui.connect.review`,
      `ui.done.undo_button`, `ui.done.undo_yes`, `ui.done.finish`, `ui.find.connect`, `ui.signin.open`,
      `ui.backup.start`, `ui.backups.turn_on`, `ui.backups.kit_last4_button`, `ui.try.worked`, `ui.try.failed`,
      `ui.try.show_folder`, `welcome.start`) are found by text: no two buttons on one page may contain each
      other's text (rule 15).
    - `ui.try.say.control` and `.full` are shown and copied exactly as written; the test looks for the whole sentence.
    - `ui.expose.kind.unlock` is used to find the rows that can unlock something: keep it a short, unique phrase.
17. **Ending an access key.** The English says "cancel the access key in Home Assistant" and "the access key was
    cancelled", everywhere, never "undo the key". The word for it must be the one a bank would use for a card
    (block, cancel, invalidate), never the word used for the Undo button, never the word used for the Cancel button,
    and never a word that means interrupting or stopping something. One word, in every text that ends a key
    (the glossary has a row for it).
18. **A sentence the person pastes into an assistant** (the ideas on the "Getting started" page, `ui.try.say.*`
    and the examples after `ui.access.examples_heading`) is written in the first person singular: "tell me",
    never "let us know" or "tell us". It is the person who speaks, to the assistant, about their own home.
19. **Plan, done, and counted texts.** Every `.plan` text is the future ("The program will ...", "will be added") in
    every sentence of it, the last one too; every `.done` text is the past. A text that counts "two or more" (a key
    like `change.token.replace_many.plan.other`, which has no `.one` in English) still needs every form the
    language's rule produces from 2 up: in Ukrainian 21 and 31 take the `.one` form, so such a key needs a `.one`
    text there, written from the `.other` English. `make i18n-check` requires it.

## Out of date, missing, extra, strict

`meta.json` in each language folder says whether a native speaker has read the language
(`"reviewed"`) and, per key, a short hash of the English text the translation was made from. At load
time, a key whose English has changed since (or that has no recorded hash) is shown **in English**,
not in a translation that may now be wrong; a language folder without `meta.json` counts as all out of
date, so it shows English and is never served unchecked.

```bash
export PATH="$HOME/.local/go/bin:$PATH"
make i18n-status                    # lists per language: missing, plural forms missing, out of date, extra, placeholders (never fails)
make i18n-check                     # STRICT: exits 1 on anything in any language folder that ships (all folders present):
                                    #   missing keys, missing plural forms, out-of-date keys, a missing meta.json,
                                    #   extra keys, differing placeholders, a folder not declared in languages.json
make i18n-stamp LANG_CODE=de        # records today's English as the source of every German text (-all)
go run ./tools/i18n stamp -keys ui.welcome.start,welcome.start de   # only these keys
```

A typo fix in English puts that key out of date in every language until it is stamped again; that is
intended. Stamp only after the language has really been brought up to date: stamping marks every text it
covers as translated from today's English (`stamp` refuses without `-all` or `-keys`). `make i18n-check` is
the gate for a language that ships; `go test ./catalog` runs the same checks. Build the tool into a temp
folder, never into the tree (`go run` does not leave a file).

To mark a language as read by a native speaker, set `"reviewed": true` in its `meta.json`. Only a
maintainer sets it, after a native speaker has read the whole language. Until then the rail shows, on every page, in that language and in English:
"Machine translated; not yet read by a native speaker. If something is unclear, switch to English."

## Glossary

One word per idea, everywhere. Fill your column before you translate the long texts, and change a term
everywhere when you change it once. `en` is the source.

| English | da | de | pl | nl | fr | es | it | pt | uk | sv | nb | el | zh-Hans |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| program | program | Programm | program | programma | programme | programa | programma | programa | програма | program | program | πρόγραμμα | 程序 |
| AI assistant | AI-assistent | KI-Assistent | asystent AI | AI-assistent | assistant IA | asistente de IA | assistente IA | assistente de IA | ШІ-асистент | AI-assistent | AI-assistent | βοηθός ΤΝ | AI 助手 |
| access key (a long password that lets a program in) | adgangsnøgle | Zugriffsschlüssel | klucz dostępu | toegangssleutel | clé d'accès | clave de acceso | chiave di accesso | chave de acesso | ключ доступу | åtkomstnyckel | tilgangsnøkkel | κλειδί πρόσβασης | 访问密钥 |
| login key (a small file that proves this computer may log in) | loginnøgle | Anmeldeschlüssel | klucz logowania | inlogsleutel | clé de connexion | clave de inicio de sesión | chiave di login | chave de login | ключ входу | inloggningsnyckel | innloggingsnøkkel | κλειδί εισόδου | 登录密钥 |
| Google's sign-in key (credentials the person creates) | (Google's) | Anmeldeschlüssel von Google | dane dostępowe | inloggegevens van Google | identifiants Google | credenciales de Google | credenziali di accesso (di Google) | credenciais (da Google) | облікові дані | inloggningsuppgifter (från Google) | påloggingsdata fra Google | διαπιστευτήρια σύνδεσης (της Google) | 登录凭据 |
| login app (Advanced SSH & Web Terminal) | login-app | Anmelde-App | aplikacja do logowania | inlog-app | application de connexion | aplicación de inicio de sesión | app di login | app de login | додаток для входу | inloggningsapp | innloggingsapp | εφαρμογή εισόδου | 登录应用 |
| encryption key (Home Assistant's word) | krypteringsnøgle | Verschlüsselungscode | klucz szyfrowania | encryptiesleutel | clé de chiffrement | clave de cifrado | chiave di crittografia | chave criptográfica | ключ шифрування | krypteringsnyckel | krypteringsnøkkel | κλειδί κρυπτογράφησης | 加密密钥 |
| emergency kit (Home Assistant's word) | nødkit | Notfallset | zestaw awaryjny | noodpakket | kit de secours | kit de emergencia | kit di emergenza | kit de emergência | аварійний комплект | 'emergency kit' (Home Assistant keeps the English words) | beredskapspakke | κιτ έκτακτης ανάγκης | 应急套件 |
| backup | sikkerhedskopi | Backup | kopia zapasowa | back-up | sauvegarde | copia de seguridad | backup | cópia de segurança | резервна копія | säkerhetskopia | sikkerhetskopi | αντίγραφο ασφαλείας | 备份 |
| safety backup (the backup made before this program changes anything; never "the first backup") | sikkerhedskopi først (title); elsewhere "sikkerhedskopien fra før ændringerne" | Sicherheits-Backup | kopia bezpieczeństwa | veiligheidsback-up | sauvegarde de sécurité | copia de seguridad previa | backup di sicurezza | cópia de segurança prévia | запобіжна резервна копія | säkerhetskopian före ändringarna (not "första säkerhetskopian") | sikkerhetskopi før endringene (title); elsewhere "sikkerhetskopien før endringene" (not "første sikkerhetskopi") | προληπτικό αντίγραφο ασφαλείας | 安全备份 |
| private address (an address that only works inside a home network; not a postal or home address) | privat adresse (adresse, der kun virker i et hjemmenetværk) | private Adresse (Adresse nur im lokalen Netzwerk) | adres prywatny (adres tylko wewnątrz sieci domowej) | privéadres (adres dat alleen binnen een thuisnetwerk werkt) | adresse privée (adresse qui ne fonctionne qu'à l'intérieur d'un réseau domestique) | dirección privada (dirección que solo funciona dentro de una red doméstica) | indirizzo privato (indirizzo che funziona solo dentro una rete domestica) | endereço privado (endereço que só funciona dentro de uma rede doméstica) | приватна адреса (адреса, що працює лише всередині домашньої мережі) | privat adress (adress som bara fungerar inne i ett hemnätverk) | privat adresse (adresse som bare fungerer inne i et hjemmenettverk) | ιδιωτική διεύθυνση (διεύθυνση που λειτουργεί μόνο μέσα σε οικιακό δίκτυο) | 私有地址（只在家庭网络内部有效的地址） |
| cancel an access key (the word a bank uses for a card; never the Undo or Cancel word) | spærre | ungültig machen | unieważnić | intrekken | révoquer | revocar | revocare | invalidar | анулювати | återkalla | sperre | ανακαλώ | 作废 |
| automatic backups (step title) | Automatiske sikkerhedskopier | Automatische Backups | Automatyczne kopie zapasowe | Automatische back-ups | Sauvegardes automatiques | Copias de seguridad automáticas | Backup automatici | Cópias de segurança automáticas | Автоматичні резервні копії | Automatiska säkerhetskopior | automatiske sikkerhetskopier | Αυτόματα αντίγραφα ασφαλείας | 自动备份 |
| working folder | arbejdsmappe | Arbeitsordner | folder roboczy | werkmap | dossier de travail | carpeta de trabajo | cartella di lavoro | pasta de trabalho | робоча папка | arbetsmapp | arbeidsmappe | φάκελος εργασίας | 工作文件夹 |
| house rules (AGENTS.md) | husregler | Hausregeln | zasady domowe | huisregels | règles de la maison | reglas de la casa | regole di casa | regras da casa | домашні правила | husregler | husregler | κανόνες του σπιτιού | 助手守则 |
| Full helper (access level) | Fuld hjælper | „Vollständiger Helfer“ | „Pełny pomocnik“ | “Volledige helper” | « Aide complète » | «Ayudante completo» | «Aiutante completo» | “Ajudante completo” | «Повний помічник» | Full hjälpare | «Full hjelper» | «Πλήρης βοηθός» | “全权助手” |
| Control (access level) | Styring | „Steuerung“ | „Sterowanie“ | “Bediening” | « Contrôle » | «Control» | «Controllo» | “Controlo” | «Керування» | Styrning | «Styring» | «Χειρισμός» | “控制” |
| access level (always "level", one word) | adgangsniveau | Stufe / Zugriffsstufe | poziom | toegangsniveau | niveau d'accès | nivel de acceso | livello di accesso | nível de acesso | рівень доступу | åtkomstnivå (page text: nivå) | tilgangsnivå | επίπεδο πρόσβασης | 权限级别 |
| Undo / Undo everything | Fortryd alt | „Alles rückgängig machen“ | „Cofnij wszystko“ | “Alles ongedaan maken” | « Tout défaire » (not « Tout annuler »: it contains « Annuler », the Cancel button) | «Deshacer todo» | «Annulla tutto» | “Desfazer tudo” | «Повернути все, як було» | Ångra allt | «Angre alt» | «Αναίρεση όλων» | “全部撤销” |
| a person who helps | en hjælper | helfende Person | osoba pomagająca | iemand die helpt | personne qui aide | una persona que ayuda | una persona che ti aiuta | quem ajuda | людина, яка допомагає | en hjälpare | en hjelper | όποιον βοηθά | 帮忙的人 |
| shortcut (ha_ssh) | genvej | Kurzbefehl | skrót | snelkoppeling | raccourci | acceso directo | scorciatoia | atalho | скорочена команда | genväg | snarvei | συντόμευση | 快捷命令 |
| button | knap | Schaltfläche | przycisk | knop | bouton | botón | pulsante | botão | кнопка | knapp | knapp | κουμπί | 按钮 |
| port (a numbered door into a computer) | port (netværksdør) | Port / Netzwerkanschluss (Port) | port (sieciowy) | poort | port réseau | puerto | porta (di rete) | porta (de rede) | мережеві двері (порт) | port (nätverksdörr (port)) | port (en nummerert dør inn til en datamaskin) | θύρα (δικτύου) | 端口 |
| local network (your home network) | hjemmenetværk | lokales Netzwerk | sieć domowa | thuisnetwerk | réseau local | red doméstica | rete domestica | rede doméstica | домашня мережа | hemnätverk | hjemmenettverk | οικιακό δίκτυο | 家庭网络 |
| the list of changes | listen over ændringer | Liste der Änderungen | lista zmian | lijst met wijzigingen | liste des modifications | lista de cambios | elenco delle modifiche | lista de alterações | список змін | listan över ändringar | listen over endringer | λίστα αλλαγών | 更改清单 |
| state file | tilstandsfil | Zustandsdatei | plik stanu | statusbestand | fichier d'état | archivo de estado | file di stato | ficheiro de estado | файл стану | tillståndsfil | tilstandsfil | αρχείο κατάστασης | 状态文件 |
| web view (the system's page renderer) | webvisning | Webansicht | widok internetowy | webweergave | affichage web | vista web | visualizzazione web | vista web | веб-перегляд | webbvy | nettvisning | προβολή ιστού | 网页视图 |
| user folder (also what an engine text calls the "home folder"; one word) | brugermappe | Benutzerordner | folder użytkownika | gebruikersmap | dossier utilisateur | carpeta de usuario | cartella utente | pasta do utilizador | папка користувача | användarmapp | brukermappe | φάκελος χρήστη | 用户文件夹 |
| image (Home Assistant OS image) | image | Image | obraz | image | image | imagen | immagine | imagem | образ | avbild | image | εικόνα | 镜像 |
| start (one run of the program) | start | Start | uruchomienie | start | lancement (button Start: « Commencer ») | inicio | avvio (button Start: «Inizia») | arranque (button Start: “Começar”) | запуск | start | oppstart / start | εκτέλεση (button Start: «Εκκίνηση») | 启动 |

**"set-up" and "set up"**: the English uses "set-up" (hyphen) only as a noun ("the set-up is finished", "first-time
set-up") and "set up" only as a verb or adjective ("what this program set up", "is not set up yet"). Never
"setup" as one word, except inside the names "PlainHome AI Connector" and "plainhome-ai-connector". Translate the noun and the
verb with their own words; do not use one word for both when your language has two.

Two words that read as computing terms and are not: **"prompt"** (in "First prompts" and in the idea
pages) means "a sentence to give your assistant", not the computing term; use the plain word for a
sentence you say or write to someone, not the technical loanword. **"Dashboard ideas"** are examples of
pictures a person could ask for; a "board" is one such picture.

Names of Home Assistant pages as Home Assistant shows them (verified in the frontend translation files,
Home Assistant 2026.11, see rule 7). Fill in your language the same way:

| English | de | pl | nl | fr | es | it | pt | uk | sv | nb | el | zh-Hans | your language |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Settings | Einstellungen | Ustawienia | Instellingen | Paramètres | Configuración | Impostazioni | Configuração | Налаштування | Inställningar | Innstillinger | Ρυθμίσεις | 设置 |  |
| System | System | System | Systeem | Système | Sistema | Sistema | Sistema | Система | System | System | Σύστημα | 系统 |  |
| Storage | Speicher | Pamięć masowa | Opslag | Stockage | Almacenamiento | Archiviazione | Armazenamento | Зберігання | Lagring | Lagring | Αποθηκευτικός χώρος | 存储 |  |
| Backups (page) | Backups | Kopie zapasowe | Back-ups | Sauvegardes | Copias de seguridad | Backup | Cópias de Segurança | Резервні копії | Säkerhetskopior | Sikkerhetskopier | Αντίγραφα ασφαλείας | 备份 |  |
| Updates | Updates | Aktualizacje | Updates | Mises à jour | Actualizaciones | Aggiornamenti | Atualizações | Оновлення | Uppdateringar | Oppdateringer | Ενημερώσεις | 更新 |  |
| Devices & services | Geräte & Dienste | Urządzenia oraz usługi | Apparaten en diensten | Appareils et services | Dispositivos y servicios | Dispositivi e servizi | Dispositivos & serviços | Пристрої та сервіси | Enheter och tjänster | Enheter og tjenester | Συσκευές & υπηρεσίες | 设备与服务 |  |
| Configure | Konfigurieren | Konfiguruj | Configureren | Configurer | Configurar | Configura | Configurar | Налаштувати | Konfigurera | Konfigurer | Διαμόρφωση | 配置 |  |
| Voice assistants | Sprachassistenten | Asystenci głosowi | Spraakassistenten | Assistants vocaux | Asistentes de voz | Assistenti vocali | Assistentes de voz | Голосові помічники | Röstassistenter | Taleassistenter | Φωνητικοί βοηθοί | 语音助手 |  |
| Expose (tab) | Verfügbarkeit | Udostępnij | Ontsluit | Exposer | Exponer | Esponi | Expor | Доступ до сутностей | Exponera | Eksponere | Έκθεση | 公开 |  |
| Security (profile) | Sicherheit | Bezpieczeństwo | Beveiliging | Sécurité | Seguridad | Sicurezza | Segurança | Безпека | Säkerhet | Sikkerhet | Ασφάλεια | 安全 |  |
| Long-lived access tokens | Langlebige Zugriffstoken | Długotrwałe tokeny dostępu | Toegangstokens met lange levensduur | Jetons d'accès longue durée | Tokens de acceso de larga duración | Token di accesso a lungo termine | Tokens de acesso de longa duração | Довгострокові токени доступу | Långlivade åtkomsttokens | Langvarige tilgangstokener | Tokens πρόσβασης μακράς διάρκειας | 长期访问令牌 |  |
| Apps | Apps | Aplikacje | Apps | Applications | Aplicaciones | Applicazioni | Apps | Додатки | Appar | Apper | Εφαρμογές | 应用 |  |
| Log (app tab) | Protokoll | Log | Logboek | Journal | Registro | Registro | Registo | Журнал | Logg | Logg | Αρχείο καταγραφής | 日志 |  |
| Configuration (app tab) | Konfiguration | Konfiguracja | Configuratie | Configuration | Configuración | Configurazione | Configuração | Конфігурація | Konfiguration | Konfigurasjon | Διαμόρφωση | 配置 |  |
| Download emergency kit | Notfallset herunterladen | Pobierz zestaw awaryjny | Download noodpakket | Télécharger le kit de secours | Descargar kit de emergencia | Scarica il kit di emergenza | Descarregar kit de emergência | Завантажити аварійний комплект | Ladda ner 'emergency kit' | Last ned beredskapspakken | Λήψη κιτ έκτακτης ανάγκης | 下载应急套件 |  |
| encryption key | Verschlüsselungscode | klucz szyfrowania | Encryptiesleutel | Clé de chiffrement | Clave de cifrado | chiave di crittografia | chave criptográfica | Ключ шифрування | krypteringsnyckel | Krypteringsnøkkel | Κλειδί κρυπτογράφησης | 加密密钥 |  |

Not verified for de and pl (kept in English with the translation in brackets): macOS' System Settings, Privacy
& Security, Local Network, Allow, Don't Allow; Notepad's "All files"; the optional Windows feature "OpenSSH
Client"; the buttons of Raspberry Pi Imager; the menus of Claude, ChatGPT and Antigravity.

## Words that went wrong in thirteen languages (the 0.6 round, 2026-11-24)

Each of these was translated wrongly by most first translators and corrected by the second
reader. Read them before you start.

- **"Scrambled form / scrambled code"** of the Home Assistant user id (promise texts): a one-way
  code made from the id. The id cannot be worked back out of it. Say that in plain words; not
  "mixed", "shuffled", "garbled", "veiled" or "encrypted".
- **"Undo"** where a short text means the button: the button's full name is "Undo everything".
  Use the button's exact name in your language.
- **"It"** in the short lines of the access page ("It can read your passwords file"): the
  assistant, never the change or the key.
- **The program is never "the assistant".** "Assistant" is the AI app (Claude, ChatGPT,
  Antigravity). This program is "the program" or "the set-up program". A word like "set-up
  assistant" or "installation assistant" for the wizard is wrong.
- **"Set-up"** (noun) is everything this program put in place; it is not installing Home
  Assistant. Do not use the word your language uses for the install step.
- **Example dashboards (`ui.boards.*`)** are labels inside pictures: "Bin full" is the robot
  vacuum's dust bin; "Garden room" is a room of the house facing the garden; "Down" / "Up" beside
  MBIT are download and upload speed; "Home" as a heading is the house, "Home" under a person's
  name means that person is at home; a bare percentage under a room is humidity; "Armed" is the
  alarm; "Waning" is the moon; "kWh so far today" counts from midnight.
- **Page names** ("First prompts", "Dashboard ideas") must be identical in the rail, on the
  button and in the heading, and short enough for the rail. For "dashboard" use the word Home
  Assistant's own interface uses in your language (Swedish: "kontrollpanel").

