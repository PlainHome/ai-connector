# PlainHome AI Connector

**Connect an AI assistant on your computer to your Home Assistant. Free, open source, no usage
statistics.**

A set-up wizard for Windows and Mac. It works with the Claude, ChatGPT and Google Antigravity
apps, makes a backup first and asks before each change. No terminal needed.

![The first page of the wizard](https://raw.githubusercontent.com/PlainHome/ai-connector/main/screenshots/welcome.png)

## Get it

**This is a BETA, version 0.7.0-beta.2.** The stable version is 0.6.3
([get it here](https://github.com/PlainHome/ai-connector/releases/latest)). The beta adds three
ways to install Home Assistant. The mini PC way was run by a person on real hardware with the
earlier beta.1; nobody has run the beta.2 files yet. See "What was not tested" under Status. The files below are the stable version; the beta files
are on the page of all files.

Pick your computer:

- [Download for Windows](https://github.com/PlainHome/ai-connector/releases/latest/download/plainhome-ai-connector-windows-amd64.exe)
- [Download for Mac (Apple chip, M1 or newer)](https://github.com/PlainHome/ai-connector/releases/latest/download/plainhome-ai-connector-macos-arm64.zip)
- [Download for Mac (Intel chip)](https://github.com/PlainHome/ai-connector/releases/latest/download/plainhome-ai-connector-macos-amd64.zip)

The program is not signed yet, so your computer warns the first time. On Windows: **More info**,
then **Run anyway**. On a Mac: **Done**, then System Settings, Privacy & Security, **Open
Anyway**. Step by step under "More" below.

[All files and check sums](https://github.com/PlainHome/ai-connector/releases/latest) · [Questions and problems](https://github.com/PlainHome/ai-connector/issues) · [plainhome.fyi](https://plainhome.fyi/ai-connector/)

## What it does

1. Finds your Home Assistant.
2. You sign in on Home Assistant's own page. The program never sees your password.
3. Makes a safety backup first.
4. Connects Claude, ChatGPT or Antigravity. You choose which, and how much they may do.
5. Turns on automatic backups.

Nothing changes until you click. One button undoes what it set up; a few things stay, such as
the safety backup.

**No Home Assistant yet?** An optional first step helps you install it from scratch, in one of
three ways. The program never writes a disk itself.

- **Raspberry Pi with a microSD card.** It opens Raspberry Pi Imager with Home Assistant ready
  to pick, waits while the Pi starts, and carries on from there.
- **A mini PC, with a USB stick.** It leads you through Home Assistant Installer, a free program
  from the Open Home Foundation that writes the stick, and through three settings on the mini PC.
  Then it waits for the new Home Assistant and carries on.
- **A virtual machine.** Marked Advanced. It links to Home Assistant's own guide.

It takes about an hour.

<details>
<summary>Every step in detail</summary>

0. Only if you have no Home Assistant yet: you choose how to install it. On a Raspberry Pi, it
   opens Raspberry Pi Imager so that it offers Home Assistant OS, waits while you write the card
   and start the Pi, and sends you to Home Assistant's own page to create your account. Open
   Imager with the button in the wizard, not on its own: on its own it shows its standard list
   and writes the wrong system. On a mini PC, it shows you each click in Home Assistant Installer
   (with real pictures of it), then the three settings on the mini PC (UEFI start, Secure Boot
   off, start from the stick), and waits for the new Home Assistant. For a virtual machine it
   links to Home Assistant's own guide. The program never writes a card or a stick itself.
1. Finds your Home Assistant on the network, or takes the address you type.
2. Signs you in through Home Assistant's own login page. The program never sees your password.
3. Checks the version and that you are an administrator.
4. Makes a safety backup before it changes anything.
5. Shows the assistant apps (Claude, ChatGPT, Antigravity): what each is, whether
   the free plan is enough or which paid plan is the smallest that works (from the maker's own
   pages, with the day they were read, and "not confirmed" where they do not say), whether the
   app is on your computer, a link to the maker's download page (the page looks again by itself
   once you have installed it), and how to create an account. You pick which ones to connect.
   In Claude, use the Code tab; in ChatGPT, Codex is its part that works with files and tools.
6. Lets you pick the devices the assistant may use. Locks, alarms, covers and similar need an
   extra confirmation.
7. Shows the full list of changes. Nothing changes until you click.
8. Makes the changes: switches on Home Assistant's MCP server and limits it to device control,
   shares the devices, makes one access token per assistant, and adds one entry to each
   assistant's settings file, after saving a dated copy of the file. Everything else in those
   files stays byte for byte.
9. Turns on daily automatic backups (keeping the three newest) if you have none. It creates the
   encryption key, hands it to Home Assistant and does not keep it; you download it from Home
   Assistant as the emergency kit.
10. Lists what it changed, with one button that undoes what it can. The last page also offers
    buttons to change the backups, the access level or the assistants, and the two idea pages. Undoing the changes inside
    Home Assistant needs Home Assistant to be reachable and you to be signed in. Undo leaves
    some things on purpose: in Home Assistant the safety backup and the encryption key for
    backups; on your computer the saved copy of the safety backup, the folder with the copy of your
    configuration, dated copies of some files it changed, and the program's log.

With the **Full helper** level (Home Assistant OS only, and only after one explicit tick), step
8 also makes a login key on your computer, installs Home Assistant's "Advanced SSH & Web
Terminal" app (or adds the key to the one you have), tests the login, writes one more token and
a shortcut called `ha_ssh` into a marked block in `~/.profile`, and copies your configuration
into `~/ha-config` (the whole configuration folder, `secrets.yaml` with Home Assistant's own
passwords included) with house rules for the assistant, two small helper scripts (`ws.py`, and on
Windows `ha_ssh.ps1`, which needs no Git for Windows) and, for each assistant you connected, four lines
about that folder at the end of the assistant's own instructions file. That gives the assistant the same power
as an administrator at Home Assistant's keyboard. Undo removes the login key, the tokens, the
lines in `~/.profile`, the four lines in the assistants' own instruction files and the connection
entries; it leaves the folder `~/ha-config` and the
dated copy of `~/.profile` in place.

Worth knowing: the access token belongs to your administrator account. The MCP server only offers
the devices you shared, but the token itself can do more if someone takes it from your computer.
The wizard says this where it matters.

</details>

## Private by design

- No usage statistics.
- No account with this program.
- No server of the author's.
- The program connects only to the places in the list below.

Worth knowing: the access key it makes works like your administrator account. Keep it private.

<details>
<summary>Everything it sends and stores</summary>

This is the promise, and the lists that make it checkable. The wizard shows the same lists in
a page you can open from any step ("What this program sends and stores"), with the exact places
for your computer.

<!-- promise:begin (generated from catalog/promise.json and its English texts; to rewrite: UPDATE_README=1 go test ./catalog -run TestReadmePromise) -->

- No usage statistics. The program does not count or report what you do.
- No account with this program. (Your AI assistant app has its own account with its maker.)
- No server of the author's. The program has no address of the author's in it, so nothing it sends can go there.
- The program connects only to the places listed below. A few of them are other programs' own connections, and those are listed too.

**Three things worth knowing**

1. When you connect an assistant, an access key for your Home Assistant (a long password) is written into files on this computer, and dated copies of those files can hold it too. Undo cancels the key.
2. On Windows, the window is drawn by a part of Windows that Microsoft makes, and it can contact Microsoft. In a test on Windows on 2026-11-23, it was seen to do so without the program's settings. With the settings, nothing was seen in six minutes; the limits are under The window itself.
3. Looking for your Home Assistant asks your network's name service, and getting the list of images for a Raspberry Pi shows this computer's internet address to that server.

#### Where the program connects

These are all the places the program itself connects to. A new place would be a change of the program, and a test compares this list with the program's code.

| Who | When | What is sent | What is never sent |
|---|---|---|---|
| Your own Home Assistant, at the address you pick or type. | From the Find step on, whenever the program reads from or changes your Home Assistant. Every change is shown first and waits for your click. If the program found your Home Assistant itself (by the search or by the standard names), it remembers that. Then every connection it makes to it (web, live connection and SSH) looks the name up first and refuses to connect unless the name leads to an address that only works inside a home network (a so-called private address) or to this computer. Such addresses start with 10., 192.168. or 172.16 to 172.31, or are one of a few other kinds, such as 169.254. and 100.64 to 100.127. It says so, sends nothing, and asks you to search again or type the address. A name that led to such an address is connected to at exactly that address. If you typed the address yourself, that is your choice and nothing is restricted. The window or browser that shows Home Assistant's pages, and the assistants, look names up on their own, outside this program's control. | Requests to your Home Assistant: its version, your user name and the code Home Assistant uses for your user account inside itself (the program keeps only a scrambled form of it), the one-time code of the sign-in, and everything listed under What the program asks Home Assistant to do. It makes access keys (long passwords) there. Each key is written to a file on this computer, and only there: one for each assistant to that assistant's settings file, and at the Full helper level one more to your .profile file (a settings file in your user folder). Dated copies of those files can hold them too. The same address that the program stores for your Home Assistant is the address it writes into each assistant's settings (and into .profile): the assistant then connects to it by itself, outside this program's control. | Your Home Assistant password. You type it on Home Assistant's own page, and the program only gets a one-time code back. |
| The same computer as your Home Assistant, over SSH (a protected way to log in to another computer), on port 22 or on another port the login app is given. A port is one numbered door into a computer. | Only at the Full helper level, after you tick its box and click to make the changes: to test the login and to copy your settings folder to this computer. | The public half of the login key, so that it lets the key in, and a few commands: one that reads Home Assistant's information to test the login, and one that copies the whole settings folder to this computer. | The private half of the login key. It stays on this computer. |
| A device on your own home network that answered the search or has the standard name. It is contacted at the address its answer came from, on the port it announced (for the standard name: port 8123, then port 80). A port is one numbered door into a computer. | In the Find step, and again and again while the install step waits for a new Home Assistant (every round repeats the search and the name look-ups). Only an address that only works inside a home network (a so-called private address), or this computer, is ever listed or contacted; an announced address outside a home network is ignored. Such addresses start with 10., 192.168. or 172.16 to 172.31, or are one of a few other kinds, such as 169.254. and 100.64 to 100.127. The program stores the address the answer came from. There is one exception: if Home Assistant itself declares a name for local use, and that name, checked just then, leads only to such addresses and one of them is the address that answered, the program stores that name. A name that a device only announces for itself is never stored. The standard names are listed only when every answer to their look-up is such an address, and are stored under the address that answered. A plain request that asks a listed device for its start page, before you pick it, looks the name up like any other. | A plain web request to see whether it is a Home Assistant: it asks for the start page and the version, without a sign-in or a key. | No password, no key, and nothing to an address outside your own network. |
| Your computer's name service (DNS: the service that turns names into addresses). Windows and macOS may also ask all the devices on your home network at once, and may add the ending your network uses to a short name. The question can travel to the name service your network gives your computer, usually your router, which may pass it on to your internet provider. Names: `homeassistant.local`, `homeassistant`. | In the Find step, and again and again while the install step waits for a new Home Assistant (every round repeats the name look-ups and the search). In the install step, when you click Open Raspberry Pi Imager. And whenever the program connects to an address that is a name, including a name you typed or picked: the computer looks the name up again each time. | The name, and which computer asked. The names the program asks for are: homeassistant.local and homeassistant; version.home-assistant.io (the image list); the name Home Assistant declares for local use (only to check it, see below); and any name you type or pick. Whoever answers can see them. | Nothing else goes with the question, and the program looks up no other name on its own. |
| Your own home network, asked at all devices at once (multicast: one message that every device on the network can hear; address 224.0.0.251, port 5353). | In the Find step, and while the install step waits for a new Home Assistant. | A short question, who is a Home Assistant, and then a follow-up question about the name, port and version of each device that answers. The program lists the answers. It contacts a device that answered only as described under A device on your own home network. | Nothing is sent to the internet. |
| version.home-assistant.io, a server of the Home Assistant project, over HTTPS (an encrypted web connection). (`version.home-assistant.io:443`) | Only in the optional install step, after you click Open Raspberry Pi Imager. Never otherwise. | One ordinary web request for one small file: the list of Home Assistant images. Like any web request it shows this computer's internet address to that server, and it names its sender as Go-http-client (the program's web tool). | No account, no key, and nothing from your Home Assistant. |
| The window's web view: the part of your system that draws web pages inside other programs (on Windows it is WebView2 from Microsoft, on a Mac it is WebKit from Apple). This program did not write it. | While the window is open. It shows this program's own page on this computer, and pages of your own Home Assistant (the sign-in page, and any other page of your Home Assistant that stays in the window). The system's own part can also contact its maker: see The window itself below. | To your Home Assistant: what any browser sends to a sign-in page. What the web view itself sends to its maker is not controlled by this program: see The window itself below. | This program's own code sends nothing to the web view's maker. |
| This computer itself (address 127.0.0.1, which never leaves the computer). | Always, while the program runs. The wizard you are looking at is served by the program to this computer only. A second start of the program also talks to the first one this way. | The wizard's pages and your clicks, between the program and its own window or browser tab. | Nothing on this connection can be reached from another computer. |

**Web pages that open in your browser**

The program does not contact these. After you click a link, it hands the address to your browser, and your browser contacts the page. In the program's own window, the web view may contact the page once first: see The window itself below.

| Pages | When |
|---|---|
| The web pages of the assistants' makers: Anthropic (Claude), OpenAI (ChatGPT) and Google (Antigravity), for downloading, signing up and prices. (`claude.com`, `claude.ai`, `chatgpt.com`, `antigravity.google`, `accounts.google.com`) | Only when you click such a link on the assistants page. The program gives the address to your browser; your browser contacts the page, not the program. |
| Raspberry Pi's pages: the download page of the Imager and its download file. (`www.raspberrypi.com`, `downloads.raspberrypi.com`) | Only when you click such a link in the install step. Your browser contacts the page, not the program. |
| The pages of Home Assistant Installer on GitHub: its download files, which come from GitHub's file server, and the list of all its versions. Home Assistant Installer is a free program from the Open Home Foundation that writes a USB stick for a mini PC. (`github.com`, `release-assets.githubusercontent.com`) | Only when you click such a link on the mini PC way of the install step. Your browser contacts the page, not the program. Home Assistant Installer is a separate program with its own connections: when it starts, it asks GitHub whether a newer version of itself exists, and it asks every Home Assistant it finds on your network whether its first-time set-up is done. When it writes the stick, it downloads Home Assistant OS and a small Linux system. |
| This program's web site, plainhome.fyi: the guide to switching off Secure Boot, and the download address of Home Assistant Installer, which sends your browser on to the file on GitHub. (`plainhome.fyi`) | Only when you click such a link on the mini PC way of the install step. Your browser contacts the page, not the program. |
| Home Assistant's own installation guide on home-assistant.io. (`www.home-assistant.io`) | Only when you click the link on the virtual machine way of the install step. Your browser contacts the page, not the program. |
| The project page of this program. It may not be open yet while the program is being tested. (`github.com`) | Only when you click the link to it, in the rail or on this page. Your browser contacts the page, not the program. |
| Pages inside your own Home Assistant, such as settings and backups. | Only when you click a link to one. Your browser opens it, next to the sign-in you already have there. |

**Other programs this program starts**

Each of these has connections of its own. They are not the program's, and are listed so that nothing is hidden.

| Program | What happens |
|---|---|
| Your default web browser | The program asks the system to open an address in your browser: the links above after your click; when the program shows its page in your browser instead of its own window, its own page on this computer (127.0.0.1, with a one-time start code), at the start; and, in the install step, the first-time page of the Home Assistant you just installed. What the browser then does is the browser's own. |
| Raspberry Pi Imager, another program with its own behaviour | Started only when you click Open Raspberry Pi Imager. This program hands it a list of Home Assistant images and starts it with the Imager's usage reporting switched off. The Imager then downloads the image you choose from where the list points: GitHub, which may pass the download on to its own storage servers. The Imager may also contact its own makers. This program cannot see or control that. This program never writes a disk. |
| The assistant apps (Claude, ChatGPT, Antigravity) | Opened only when you click the button to open an app on the assistants page. After you are done, the apps connect to your Home Assistant, and to their own makers, with their own connections. This program is not part of those. |
| Git, a version tool, if it is installed | Full helper level only. The program runs git on this computer for four local commands that make a history folder (.git) inside the copied settings folder: set it up, add the files, read your name setting, and save a first snapshot. Programs that git could run by itself are switched off. Nothing is uploaded anywhere and no server is contacted. |
| Small tools of your system | To check whether Raspberry Pi Imager is already running, whether developer tools are installed on a Mac, and to show a message box on a Mac. None of them is told to contact anything. |
| A copy of this same program | On a Mac, when the program is started from a terminal and shows its page in the browser, it starts a copy of itself that keeps running in the background. It is the same file. |
| The web view's own helper programs (Windows) | On Windows the window starts the helper programs of WebView2, which belong to Windows or to Microsoft. They make the connections described under The window itself. |
| Your computer's file manager | Opened only when you click Show me the folder after the Full helper level: the program asks the system to show the working folder in Explorer or Finder. The program never opens a folder that the page names. |

#### What the program asks Home Assistant to do

Besides reading, the program asks your Home Assistant to do the things below. Each change is shown to you first and waits for your click. A few of them make Home Assistant itself connect to other places. Those connections are Home Assistant's, not this program's.

| What | What happens | Level |
|---|---|---|
| Read facts | Reads its version, your user name, the code Home Assistant uses for your user account inside itself (the program keeps only a scrambled form of it) and whether you are an administrator, the list of devices and the rooms they are in, its backups and backup settings, which apps are installed and which could be installed. | Control and Full helper |
| Sign you in | Starts a sign-in on Home Assistant's own page, swaps the one-time code that comes back for a sign-in, and cancels that sign-in when the program ends. | Control and Full helper |
| Make a backup | Makes a full backup before anything else is changed. It is stored on your Home Assistant. If you ask, the program also downloads a copy to this computer. Undo does not delete it. | Control and Full helper |
| Create access keys | Makes access keys (long passwords): one for each assistant you connect, and one more at the Full helper level. Each key is written to a file on this computer and to nowhere else: the assistant's settings file for the first kind, and your .profile file for the extra one. Dated copies of those files can hold them too. Undo cancels the keys. | Control and Full helper |
| Switch on the connection for assistants | Turns on Home Assistant's MCP server (the part of Home Assistant that AI assistants connect to) and limits it to the controls Home Assistant's own voice assistant uses. Undo puts it back as it was. | Control and Full helper |
| Share devices | Marks the devices you choose as shared with the assistants. Undo puts the sharing back as it was. | Control and Full helper |
| Set up automatic backups | Turns on daily automatic backups when you have none, keeping the newest ones, and sets an encryption key. Backup settings that already exist are left alone. Undo does not delete the encryption key, because backups made with it need it. | Control and Full helper |
| Install and start a login app | Asks Home Assistant to install the community app Advanced SSH & Web Terminal (an app that lets someone log in to the computer Home Assistant runs on), to add the login key to it, and to start and restart it. When it is not installed yet, Home Assistant downloads it itself from the app's makers: that connection is Home Assistant's own, not this program's. Undo removes the key, and removes the app only if this program installed it and nobody added a key since. | Full helper level only |

#### What the program saves on this computer

The program does save files. It saves them only on this computer, and only the ones below, together with the few things the window or browser keeps for the program's page (listed after the files). The wizard's own page shows the exact places for the computer it runs on.

| File | Windows | macOS | Linux | What is in it | Can it hold a secret? | What Undo does |
|---|---|---|---|---|---|---|
| The state file | `%LOCALAPPDATA%\plainhome-ai-connector\state.json` | `~/Library/Application Support/plainhome-ai-connector/state.json` | `~/.config/plainhome-ai-connector/state.json` | Where you are in the wizard, which way you chose to install Home Assistant and the page of it you were on, the language, the colour setting (same as this computer, light or dark), the address of your Home Assistant and whether it was found or typed, a short random code that names this installation (not secret, not your name), a short fingerprint (a scrambled code, not your name) of the Home Assistant user who last passed the check, so that a different user is noticed, the short ending of the names the program gives that Home Assistant's items on this computer (such as -cabin or -2), the list of Home Assistants it could see when the install began, or saw being set up afterwards (their addresses, or the ids they announce, kept so it can tell the new one from the old ones), plus the list of changes (see the next entry). Short-lived working files, whose names end in .tmp, exist while it is written. If the file was ever unreadable, the damaged copy is set aside under a name that starts with state.json.corrupt. A check refuses to write anything that looks like an access key. | No. | Kept. It is the record that makes Undo possible. Delete the folder by hand to remove it. |
| The list of changes | `%LOCALAPPDATA%\plainhome-ai-connector\state.json` | `~/Library/Application Support/plainhome-ai-connector/state.json` | `~/.config/plainhome-ai-connector/state.json` | Inside the state file: one line for each change the program made, with what is needed to undo it, such as ids and earlier values. It holds no access key and no backup key, only short scrambled codes (fingerprints) used to recognise one, which cannot be used as the key. When you prove you have the emergency kit, it keeps one such code of your backup key, so that the program notices when that key is changed in Home Assistant. It does hold file paths and the address of your Home Assistant. | No. | Undo marks each line as undone. The lines stay. |
| The log | `%LOCALAPPDATA%\plainhome-ai-connector\plainhome-ai-connector.log` | `~/Library/Application Support/plainhome-ai-connector/plainhome-ai-connector.log` | `~/.config/plainhome-ai-connector/plainhome-ai-connector.log` | A text file of what the program did and why it stopped: its version and a number that identifies each run, which way it showed the wizard, the host name of each link it opened (for a link into your Home Assistant, that is its address), the folder where it found an assistant's tool when it had to search wider, start-up problems with their details, and short error lines. In a test or beta build (its version contains "dev" or "beta") it also notes every page you open, every request the page makes with how long it took, every change in the list and what became of it, every search for Home Assistant with what it found, and each error with its details. It can hold your Home Assistant's address, the names of your devices and automations, and folder names, which can contain your user name. Every line is cleaned of long codes and of anything after a question mark in a web address. It is meant to hold no key and no sign-in code. When it passes about 250 kB, the program drops the older lines and keeps only the newest part, about 32 kB. If the program crashes, the log may end with a technical report of the crash. | No. | Kept. Undo does not touch it. You can delete it at any time. |
| The start-up files | `%LOCALAPPDATA%\plainhome-ai-connector\instance.json`<br>`%LOCALAPPDATA%\plainhome-ai-connector\instance.lock` | `~/Library/Application Support/plainhome-ai-connector/instance.json`<br>`~/Library/Application Support/plainhome-ai-connector/instance.lock` | `~/.config/plainhome-ai-connector/instance.json`<br>`~/.config/plainhome-ai-connector/instance.lock` | Two small files that let a second start of the program find the running one: the port number (a numbered door, on this computer only), a random key made fresh for each run, the version and a number that identifies the running program. instance.json is removed when the program stops; instance.lock stays and is empty. | A random key made fresh for each run. It lets another copy of the program on this computer talk to the running one, and is useless once the program stops. It is not a key to Home Assistant. | Not part of Undo. instance.json goes away when the program stops. |
| The window marker | `%LOCALAPPDATA%\plainhome-ai-connector\window-attempt` | `~/Library/Application Support/plainhome-ai-connector/window-attempt` | `~/.config/plainhome-ai-connector/window-attempt` | A tiny file holding a time. It exists only while the program is trying to open its window. If the program is killed at that moment it stays, and the next start uses your browser instead. | No. | Not part of Undo. It is removed when the window is on screen or when the program ends. |
| The image list for the Imager | `%LOCALAPPDATA%\plainhome-ai-connector\haos-imager-list.json` | `~/Library/Application Support/plainhome-ai-connector/haos-imager-list.json` | `~/.config/plainhome-ai-connector/haos-imager-list.json` | The list of Home Assistant images handed to Raspberry Pi Imager, made from the list at home-assistant.io: names, sizes and download addresses. Short-lived working files, whose names start with .list- and end in .tmp, exist while it is written. | No. | Kept. Not part of Undo. |
| The web view's data folder | `%LOCALAPPDATA%\plainhome-ai-connector\webview\` | not made | not made | Windows only: the web view's own data folder, with its cache, cookies and page data (including what the program's own page keeps, see below) and the components it downloaded (about 65 MB). On a Mac the program asks the web view for a store that is not kept on disk, and the folder is not made. Not tried on a Mac yet, so it is not known whether the web view keeps other files there. This program makes the folder and a small test file in it; everything else in it is the web view's. | It might. It holds what the pages shown in the window leave behind. On 2026-11-23 the place where Home Assistant's own page keeps its sign-in was not found in any file of the folder. | Kept. Not part of Undo. It is safe to delete while the program is closed; it is made again at the next start. |
| The assistants' settings files | `%USERPROFILE%\.claude.json`<br>`%USERPROFILE%\.gemini\config\mcp_config.json`<br>`%USERPROFILE%\.codex\config.toml` | `~/.claude.json`<br>`~/.gemini/config/mcp_config.json`<br>`~/.codex/config.toml` | `~/.claude.json`<br>`~/.gemini/config/mcp_config.json`<br>`~/.codex/config.toml` | The settings file of each assistant you connect: Claude, Antigravity and ChatGPT. If its folder (.gemini/config or .codex) is not there yet, the program makes it, but only for an assistant that is installed. The program adds one entry for Home Assistant (called homeassistant; a second Home Assistant on the same computer gets its own entry, such as homeassistant-cabin, and an entry that was already there is never replaced; in ChatGPT's settings file each program entry sits between two marker lines that carry its name, such as # >>> plainhome-ai-connector [homeassistant-cabin]), with its address (the address the program stores, which the assistant then connects to by itself, outside this program's control) and an access key. If your router later gives Home Assistant another address, the assistant does not follow it, unless Home Assistant declared a name for itself; then run this program again. Everything else in the file stays as it was, byte for byte. Short-lived working files, whose names start with .plainhome-ai-connector- and end in .tmp, exist while it is written. | Yes. It can hold an access key for your Home Assistant (a long password). Anyone who can read the file can use it until Undo cancels it. | Undo removes only that entry, or puts back the entry it replaced. The rest of the file is not touched. |
| Dated copies of those settings files | `<settings file>.plainhome-ai-connector-<date>-<time>.bak`<br>`<settings file>.plainhome-ai-connector-previous-<date>-<time>.<ext>` | `<settings file>.plainhome-ai-connector-<date>-<time>.bak`<br>`<settings file>.plainhome-ai-connector-previous-<date>-<time>.<ext>` | `<settings file>.plainhome-ai-connector-<date>-<time>.bak`<br>`<settings file>.plainhome-ai-connector-previous-<date>-<time>.<ext>` | Before a settings file is changed, a dated copy of the whole file is saved next to it (a copy ending in .bak). When an entry is replaced, a copy of the old entry is saved too (with previous in its name). A copy holds whatever the file held, including other programs' keys and an earlier access key. | Yes. It can hold an access key for your Home Assistant (a long password). Anyone who can read the file can use it until Undo cancels it. | After Undo has taken the connection out and cancelled the access key, it deletes the .bak copies it made and the previous-entry copy it has put back. If anything stopped it from finishing cleanly, the copies stay and the wizard names them. |
| The login key | `%USERPROFILE%\.ssh\ha`<br>`%USERPROFILE%\.ssh\ha.pub`<br>`%USERPROFILE%\.ssh\ha-<name>`<br>`%USERPROFILE%\.ssh\ha-<name>.pub` | `~/.ssh/ha`<br>`~/.ssh/ha.pub`<br>`~/.ssh/ha-<name>`<br>`~/.ssh/ha-<name>.pub` | `~/.ssh/ha`<br>`~/.ssh/ha.pub`<br>`~/.ssh/ha-<name>`<br>`~/.ssh/ha-<name>.pub` | Full helper level only: a login key for the SSH app, as two files: ha (private) and ha.pub (public). The folder .ssh is made if it is not there. If a file by that name exists, the program uses the name plainhome-ai-connector instead. It never overwrites a file. When the computer is connected to a second Home Assistant, the names get an ending of their own, such as ha-cabin and ha-cabin.pub (or ha-2), and the known-hosts file and the Windows helper's settings file follow the same name. | Yes. It holds the private half of the login key, without a passphrase. Anyone who can read it can log in to your Home Assistant's SSH app until Undo removes the key from it. | Undo removes both files (unless you changed them since) and the key's entry in Home Assistant's SSH app. |
| The known-hosts file | `%USERPROFILE%\.ssh\ha_known_hosts`<br>`%USERPROFILE%\.ssh\ha-<name>_known_hosts` | `~/.ssh/ha_known_hosts`<br>`~/.ssh/ha-<name>_known_hosts` | `~/.ssh/ha_known_hosts`<br>`~/.ssh/ha-<name>_known_hosts` | Full helper level only: the identity fingerprint (a short code that identifies it) of your Home Assistant's SSH app, saved at the first login so that a change of computer is noticed. Nothing in it is secret. | No. | Removed together with the key, unless you changed it. |
| The settings file of the Windows helper | `%USERPROFILE%\.ssh\ha_ssh_config`<br>`%USERPROFILE%\.ssh\ha-<name>_ssh_config` | not made | not made | Full helper level, Windows only: a small text file next to the login key with the settings Windows' own ssh program uses for the helper script ha_ssh.ps1: the address of your Home Assistant, the port and user name of its login app, where the login key and the known-hosts file are, strict checking of Home Assistant's identity and the cipher. It holds no password and no key. It lies in your own .ssh folder and has the permissions of that folder (the program sets no more on Windows, like the login key itself). | No. | Undo deletes it, together with the login key, while it is still the file the program wrote. A file you changed is left alone. |
| Your .profile file | `%USERPROFILE%\.profile` | `~/.profile` | `~/.profile` | Full helper level only: a marked block of lines in your .profile file (a settings file in your user folder that some programs read when they start) with the address of your Home Assistant, an access key and a shortcut called ha_ssh. For a second Home Assistant on the same computer the program adds a second block beside the first, with its own ending on every name (for example ha_ssh_cabin and HA_URL_CABIN, or ha_ssh_2), and never changes the first one or a line that was there. The rest of the file stays as it is. If there was no .profile, the program makes one. It is plain text, and on Windows file permissions do not protect it. | Yes. It can hold an access key for your Home Assistant (a long password). Anyone who can read the file can use it until Undo cancels it. | Undo removes the block, or the whole file if the program made it and nothing else is in it. A block you edited yourself is left alone. |
| Dated copies of your .profile | `%USERPROFILE%\.profile.plainhome-ai-connector-<date>-<time>.bak` | `~/.profile.plainhome-ai-connector-<date>-<time>.bak` | `~/.profile.plainhome-ai-connector-<date>-<time>.bak` | Full helper level only: a dated copy of your .profile as it was before the program changed it, made only when the file already existed. | Yes. It can hold an access key for your Home Assistant (a long password). Anyone who can read the file can use it until Undo cancels it. | Kept. Undo does not delete it. |
| The assistants' own instruction files | `%USERPROFILE%\.claude\CLAUDE.md`<br>`%USERPROFILE%\.codex\AGENTS.md`<br>`%USERPROFILE%\.gemini\GEMINI.md` | `~/.claude/CLAUDE.md`<br>`~/.codex/AGENTS.md`<br>`~/.gemini/GEMINI.md` | `~/.claude/CLAUDE.md`<br>`~/.codex/AGENTS.md`<br>`~/.gemini/GEMINI.md` | Full helper level only: for each assistant you connect (and leave ticked), two lines of text between marker lines of this program at the end of that assistant's own instruction file (Claude: CLAUDE.md in the .claude folder; ChatGPT: AGENTS.md in the .codex folder; Antigravity: GEMINI.md in the .gemini folder, which Google's Gemini command-line tool also reads). The folder is made too when it is missing. They say where the working folder is and that the assistant should read the house rules there. Nothing else in the file is touched. If the file did not exist, the program makes it. If you keep the file with a tool of your own that rewrites it, that tool may remove the lines again. | No. | Undo removes exactly those lines, or the whole file if the program made it and nothing else is in it. Lines you edited yourself are left alone. |
| Dated copies of the assistants' instruction files | `%USERPROFILE%\.claude\CLAUDE.md.plainhome-ai-connector-<date>-<time>.bak`<br>`%USERPROFILE%\.codex\AGENTS.md.plainhome-ai-connector-<date>-<time>.bak`<br>`%USERPROFILE%\.gemini\GEMINI.md.plainhome-ai-connector-<date>-<time>.bak` | `~/.claude/CLAUDE.md.plainhome-ai-connector-<date>-<time>.bak`<br>`~/.codex/AGENTS.md.plainhome-ai-connector-<date>-<time>.bak`<br>`~/.gemini/GEMINI.md.plainhome-ai-connector-<date>-<time>.bak` | `~/.claude/CLAUDE.md.plainhome-ai-connector-<date>-<time>.bak`<br>`~/.codex/AGENTS.md.plainhome-ai-connector-<date>-<time>.bak`<br>`~/.gemini/GEMINI.md.plainhome-ai-connector-<date>-<time>.bak` | Full helper level only: a dated copy of an assistant's instruction file as it was before the program added its lines, made only when the file already existed. | No. | Kept. Undo does not delete it. |
| The working folder | `%USERPROFILE%\ha-config\`<br>`%USERPROFILE%\ha-config-<name>\` | `~/ha-config/`<br>`~/ha-config-<name>/` | `~/ha-config/`<br>`~/ha-config-<name>/` | Full helper level only: a folder with a copy of the WHOLE settings folder of your Home Assistant, all of it except these parts: .storage, database files, log files, and the folders deps, tts, backups, .ssh and .cloud. Also left out, in every subfolder too, are files that could give instructions to an assistant on this computer from the Home Assistant side: the folders .claude, .codex, .gemini, .agents, .agent, _agents and _agent, and the files .mcp.json, mcp_config.json, hooks.json, and any of AGENTS.md, AGENTS.override.md, AGENTS.local.md, CLAUDE.md, CLAUDE.override.md, CLAUDE.local.md, GEMINI.md, GEMINI.override.md or GEMINI.local.md, also with .new or a number added before .md (such as AGENTS.new.md or AGENTS.new-1.md), that is not the one this program writes. It includes secrets.yaml, the file that holds your Home Assistant's own passwords and keys, and any certificate and key files in it, and the network key of your Zigbee devices if you use that. For a second Home Assistant on the same computer the folder is called ha-config-cabin (or ha-config-2), never the first one's. The folder also holds the house rules for the assistant (a text file the assistant reads: AGENTS.md, and CLAUDE.md for Claude), a .gitignore and, if Git is installed, a history folder (.git) with one first snapshot. Nothing is uploaded anywhere. | Yes. It is a copy of your Home Assistant settings folder, which includes the file secrets.yaml with passwords and keys. | Kept. Undo does not delete it. On the last page the program shows you the folder and can delete it when you ask: it asks twice, and it deletes only the folder it made itself, after Undo. If you do not want it, you can also delete the folder by hand. |
| Helper scripts in the working folder | `%USERPROFILE%\ha-config\ha_ssh.ps1`<br>`%USERPROFILE%\ha-config\ws.py`<br>`%USERPROFILE%\ha-config-<name>\ha_ssh.ps1`<br>`%USERPROFILE%\ha-config-<name>\ws.py` | `~/ha-config/ws.py`<br>`~/ha-config-<name>/ws.py` | `~/ha-config/ws.py`<br>`~/ha-config-<name>/ws.py` | Full helper level only: ws.py, a short Python script that runs on the Home Assistant side and asks it which devices it has found but not set up yet (it uses Home Assistant's own connection for apps and sends no access key). On Windows also ha_ssh.ps1, a PowerShell script that logs in to Home Assistant's SSH app with Windows' own ssh program; the address, the login name, the port and the places of the login key and of the known-hosts file are written into it. Neither script holds a password or an access key. They sit in the working folder next to the house rules. If a file of that name is already there and is not the program's own unchanged one, it is left alone and the new text is saved next to it with .new in its name. | No. | Kept with the folder. Undo does not delete them. |
| The copy of the safety backup | `%USERPROFILE%\Downloads\home-assistant-safety-backup-<date>.tar` | `~/Downloads/home-assistant-safety-backup-<date>.tar` | `~/Downloads/home-assistant-safety-backup-<date>.tar` | Only if you click Save a copy on this computer: a copy of the safety backup made at the start (a backup file ending in .tar), saved in your Downloads folder, or in your user folder if there is no Downloads folder. A temporary file ending in .part exists while it downloads. | Yes. It holds everything in your Home Assistant, passwords and keys included, unless the backup is encrypted. An encrypted backup can only be opened with the key from the emergency kit. | Kept. Undo never touches it. |
| The report for a helper | `%USERPROFILE%\Downloads\plainhome-ai-connector-report-<date>-<time>.txt` | `~/Downloads/plainhome-ai-connector-report-<date>-<time>.txt` | `~/Downloads/plainhome-ai-connector-report-<date>-<time>.txt` | Only if you click Save a report for a helper: one plain text file in your Downloads folder (or in your user folder if there is none), named plainhome-ai-connector-report- followed by the date and time. It holds the program's log, its version, your system and its version, which steps are done, the language and colour setting, the access level and assistants you chose, your Home Assistant's version and kind of installation, and a list of what the program changed with the result of each change. It is made to hold no access key, no encryption key and no sign-in code. It can hold your Home Assistant's address, the names of your devices and folder names that contain your user name. Nothing is sent anywhere: you decide whether to send the file. | No. | Kept. Undo does not touch it. You can delete it at any time. |
| A temporary folder for Git | `%TEMP%\plainhome-ai-connector-nohooks-<number>\` | `$TMPDIR/plainhome-ai-connector-nohooks-<number>/` | `/tmp/plainhome-ai-connector-nohooks-<number>/` | While Git runs (Full helper level), an empty temporary folder in the system's temporary folder, so that no program of Git's own can run by itself. | No. | The program removes it again at once. |

<date> and <time> stand for the day and the time it was made.

- The system's web view keeps its own files and may contact its maker, as described under The window itself. This program does not control that; it only asks the web view to do less.
- Your operating system keeps its own records of programs that were run and files that were made, such as Windows' lists of recent files, or logs and caches on a Mac. This program can neither list nor switch those off.

**Kept by the window or browser for this program's page**

These are not files of the program. The window or the browser keeps them for the program's own page on this computer.

| What | Name | What it holds | When it goes away |
|---|---|---|---|
| The session cookie | `has_session_<port>` | A small piece of text called has_session_ followed by the number of the port the program is using this time. It holds a random code made when the program started, which shows that a page belongs to this run. It is not a Home Assistant key. | When you close the window or the browser. A browser that is set to bring back your tabs may keep it longer. That does no harm: each run makes a new secret and the program refuses the old one, so the cookie is useless once the program has stopped (and the port number in its name is a new one at the next start). |
| The language flag | `plainhome-ai-connector.lang-chosen` | The word 1, saved under the name plainhome-ai-connector.lang-chosen in the browser's local storage, to remember that a language was chosen. The language itself is kept in the state file. | Not by itself. In a browser it stays until you clear the site data, and each run uses a new port, so each run leaves its own small flag. In the program's own window on Windows it stays in the web view's data folder; on a Mac the window is set not to keep it (not tried yet). |
| The install step's place | `plainhome-ai-connector.install.elapsed` | One number saved under the name plainhome-ai-connector.install.elapsed in the browser's session storage: how many minutes the search has run. It lets a reload keep that count. Which way you chose and the page you are on are kept in the state file instead. | When the install step is finished, or when you close the window or the browser tab. |
| The assistants page's memory of your picks | `plainhome-ai-connector.assistants.picked` | The word 1, saved under the name plainhome-ai-connector.assistants.picked in the browser's session storage once you have picked an assistant, so that the page can tell you, after a reload, that your picks were lost. The picks themselves are not saved. | When you close the window or the browser tab. |
| The clipboard |  | Only when you click a copy button: the text you asked to copy. That is a sentence to give your assistant, the details for a helper (with the log file's place), or the path of the backup copy. | When you copy something else, or switch off the computer. This program does not clear it. |
| The browser's own history and cache |  | Only when the program shows its page in your browser instead of its own window: the browser keeps the address of the page in its history (127.0.0.1, the port, and a one-time start code that stops working after its first use or after two minutes), and may keep copies of the wizard's files in its cache, as it does for any page. This program does not control that. | When you clear your browser's history and cache. |

#### The window itself

On Windows the window is drawn by WebView2, the part of Windows that draws web pages inside other programs. Microsoft makes it and this program did not write it. Like Microsoft Edge, it can contact Microsoft. This was measured on Windows 11 on 2026-11-23, first without and then with the program's five built-in settings, each time for six minutes on a first start with a fresh data folder:

- At start: one request to a Microsoft configuration service. (`config.edge.skype.com`) Without the settings: seen once, a second after the start. With the program's settings: not seen.
- About once a minute at first: a request to Microsoft's Edge service. (`edge.microsoft.com`) Without the settings: seen about a minute after the start, then about once a minute for a few minutes, then rarely. With the program's settings: not seen.
- On the first start: a download of the web view's own components, about 22 MB. (`msedge.b.tlu.dl.delivery.mp.microsoft.com`) Without the settings: 22.5 MB over plain HTTP (not protected), kept in the web view's folder. With the program's settings: not seen.
- Usage statistics. None seen in any run.
- Checks of pages and downloads by Microsoft (a service called SmartScreen). None seen. The program asks the web view not to do them; this measurement could not show whether that switch does anything, because the window only loads local pages.
- Crash reports. None seen. No crash happened, so this was not exercised.
- When you click a link to a web page, the web view may connect to that page's address once before the link opens in your browser. Seen once, for the Raspberry Pi Imager download link.

With the program's five built-in settings, no connection from the window's web view to any address outside this computer was seen in six minutes on a first start with a fresh data folder. A control run without the settings showed the configuration request, the Edge service requests and the download of about 22 MB of components again. The limits: this was one first start and six minutes. A check that comes once a day or once a week would not show up in such a test.

On a Mac the window is drawn by WebKit, the part of macOS that draws web pages inside other programs. Apple makes it and this program did not write it. The program asks it for a store that is not kept on disk. Not tried on a Mac yet, so what the web view keeps and what it contacts there is not known. Nothing has been measured on a Mac.

On Linux the program has no window of its own. It always shows the wizard in your default browser, and what the browser does is the browser's own business.

The program can also show these pages in your own browser instead of its own window. That needs a start option, described in the README under 'For testers'. Your browser then does what it normally does.

#### How to check this yourself

1. The Windows download, plainhome-ai-connector.zip, also holds the complete source code, so anyone can read it. The Mac downloads do not.
2. The two lists above, and the list of what the program asks Home Assistant to do, are checked by tests against the program's code. A test fails when the code gets a new web address, a new place it connects to from a known list of files, a new request to Home Assistant, a new file it writes, or a new program it starts, that is not in the lists.
3. The tests cannot catch everything. They cannot see an address that the program builds while it runs. They cannot see a new connection or write added inside a file that is already on the lists, and they do not notice a new file that uses an already existing web client to fetch a page. They do not look inside the libraries the program is built with, at the parts of the system that draw the window, or at other programs the program starts. Treat the lists as a careful account, not as a guarantee.
4. The program keeps a small log of what it did. It is the file called log in the list of saved files above.
5. Your firewall or your router can also show you which addresses this program connects to.
6. Two switches for testers exist. They change where one connection goes and how the window starts. They act only when they are set in the computer's environment before the program starts. They are described in the README under 'For testers'. Nobody else needs them.

<!-- promise:end -->

</details>

## Status

A BETA, 0.7.0-beta.2. The stable version is 0.6.3
(https://github.com/PlainHome/ai-connector/releases/latest). The whole wizard has been run on Windows 11 and on one Mac at the Full helper
level, with "Undo everything" afterwards, but with earlier versions, not this beta. The program
files are not signed yet.

<details>
<summary>What was tried, what was not, and known faults</summary>

**Version 0.7.0-beta.2, a beta.** The wizard has
fourteen languages (English, Danish, German, Dutch, French, Spanish, Italian, Portuguese, Polish,
Ukrainian, Swedish, Norwegian, Greek, Chinese Simplified). All except English are machine
translated. Danish has been read by a native speaker, except the new install pages of this beta; the
other twelve have not been read, and the program says so on every page in those languages. The pages are
short, with the longer explanations behind "Details". The wizard is light or dark, as the computer
is or as you choose. After the set-up the last page offers two idea pages, "First prompts" and
"Dashboard ideas", and buttons to change the backups, the access level or the assistants. Opening
the program again after the set-up asks for the sign-in and lands on the last page. "Save a report
for a helper" writes a text file for someone who helps you. Both access levels are built:
**Control** (the assistant controls the devices you share) and **Full helper** (it can also read
and change the configuration over SSH; Home Assistant OS only). An optional first step helps
someone without Home Assistant install it, in one of three ways (see below).

What changed in 0.7.0-beta.2 (2026-12-04):

- The program never overwrites a connection you already have. A second Home Assistant gets a
  connection of its own, named `homeassistant-<place>` or `homeassistant-2`. The same goes for the
  helper lines, the key and the folder at the Full helper level.
- "Undo everything" removes only what the program wrote. A backup copy of a settings file that you
  edited afterwards is kept.
- After an install, the new Home Assistant is listed first and marked. One that was already on your
  network is marked too, and choosing it asks first.
- The Home Assistant Installer download is fixed to version 1.0.0-beta.2, and the button names it.
- On a Mac, the pages explain the password question that appears when the stick is written.
- Every page has one main button.

What is new since 0.6.3 (2026-12-02): the optional first step now offers three ways to install
Home Assistant.

- Raspberry Pi with a microSD card, through Raspberry Pi Imager, as before.
- A mini PC, through a USB stick. The program leads the person through Home Assistant Installer
  from the Open Home Foundation, which writes the stick, and through three settings on the mini
  PC. The pages show real screenshots of Home Assistant Installer, each with a credit line; its
  licence is in `third_party/home-assistant-installer`. The site plainhome.fyi has a guide for
  the settings on Dell, HP and Lenovo mini PCs.
- A virtual machine, marked Advanced, with a link to Home Assistant's own guide.
- The way chosen and the page reached are kept in the state file. The report for a helper says
  the way and the page.
- A beta writes the detailed log, as the privacy section says.
- The program still writes no disk itself.

What changed in 0.6.3 (2026-12-02), and is part of this beta:

- The lowest Home Assistant version accepted is now 2026.10 (it was 2026.2). With an older one the
  Check page stops with a message and a link to Home Assistant's updates, instead of failing later
  on the Connect page. This fixes the first known fault of 0.6.2.
- The Backups page names Google Drive as the long way, with the "Publish app" warning, and marks
  OneDrive as recommended (all fourteen languages).
- The assistant's house rules have a new rule 14: try what you made, and never be the only judge
  of your own work (English and Danish).
- The house rules now name zsh next to bash for loading the profile, so that the shortcut `ha_ssh`
  is found by an assistant on a Mac too.

The 0.6.3 changes were checked by automatic tests, the end-to-end run, and the Check page against
a throwaway Home Assistant of an older and of the current version. No person has run the 0.7.0-beta.2 files
on Windows or on a Mac; the records of earlier versions are below.

What was tried with 0.7.0-beta.1 (2026-12-02):

- The automatic tests, Go and wizard, including a limit on the number of words of every new page.
- The end-to-end run on Linux in a browser against a throwaway Home Assistant, through the mini PC
  way, with the program stopped and started again in the middle. It returned to the saved page.
- On virtual machines only, in our own test set-up: the Windows build of Home Assistant Installer
  1.0.0-beta.1, on Windows 11 in English, wrote a virtual USB stick, with the SmartScreen window
  and the administrator question. A virtual mini PC (UEFI, Secure Boot off) started from that
  unchanged stick and installed Home Assistant OS on a disk. With three disks, it installed on
  the NVMe disk (from a test image made with the `.deb` copy of the installer). Extra cases, each
  on its own: a disk of 16 GB is shown and cannot be chosen; with Secure Boot on the start is
  refused ("Access Denied"); with the old start mode the screen freezes; without a network card
  the install works, and Home Assistant then waits.

Only read, never run: the settings for Dell, HP and Lenovo, from the makers' manuals; the Mac
build of Home Assistant Installer, its release file only; the places Home Assistant Installer
connects to, from its source and from one list of open connections.

What was tried:

- On a Mac (2026-11-26, version 0.6.2): one Mac mini with an Apple chip (M4 Pro) on macOS 26,
  with the download for Apple chips. The program started from the download, opened in its own
  window, took over from an older running version and kept its place in the wizard. A real SD card
  was written through the button "Open Raspberry Pi Imager" (Imager 2.0.12, from the Applications
  folder). A real Raspberry Pi started from that card, and the wizard found it while it was
  preparing and followed it until it was ready. The Mac asked its Local Network question when the
  search began, and after the answer the search worked without a restart. The whole wizard was
  completed once on that Mac: sign in, safety backup with a copy in Downloads, the Claude app, the
  Full helper level (all changes made), automatic backups, Finish. Afterwards the assistant
  reached Home Assistant in all three ways: the connection, the access key and SSH (seen by the
  person who ran the test).
- On a Mac again (2026-11-27 and the night after, the final 0.6.2 files): the download for Apple
  chips was fetched, its check sum matched, the seal was valid, macOS showed its "could not
  verify" question and the program opened in its own window. The wizard was then run by a test
  assistant on that Mac, started without the window and with the search off: a typed address was
  found, a person signed in on Home Assistant's page in Safari, safety backup, Claude at the Full
  helper level in place of an older connection (all changes made), the connection check passed,
  and `ha_ssh` answered from a bash shell. "Undo everything" put the older connection and the
  files back exactly as they were; one spare copy of `.profile` was left behind.
- On Windows 11 by a person (2026-11-27, the final 0.6.2 file), against a throwaway Home
  Assistant OS in a virtual machine, with a typed address: the whole wizard at the Full helper
  level with Claude, ChatGPT and Antigravity picked, automatic backups to OneDrive, Finish. Claude
  then reached Home Assistant through the connection, with its access key and over SSH. "Undo
  everything" was pressed afterwards: seen from Home Assistant, the SSH app and every access key
  the program made were gone, and the safety backup was kept.
- On Windows 11 in a virtual machine, against a throwaway Home Assistant OS: the real window,
  with version 0.6.1.
- The automated end-to-end run in fourteen languages against a throwaway Home Assistant in a
  container.

What was not tested:

- Never a real USB stick, never a real mini PC, and never a real person going through the mini PC
  way.
- Never from a Mac, for any part of the mini PC way.
- Never a Windows in another language than English. The texts describe the buttons of Windows'
  own windows by place as well as by name, but those windows were never seen in another language.
- The settings guide for Dell, HP and Lenovo is read from the makers' manuals and not seen on the
  machines.
- The new texts in the 13 other languages are machine translated and not read by a native
  speaker. That includes Danish for the new pages.
- No person has run the 0.7.0-beta.2 files on Windows or on a Mac. A person ran beta.1 on
  Windows and on a Mac (2026-12-04, the mini PC way, on real hardware).
- The Windows "format this drive?" question after the stick is written was never seen. The advice
  not to format rests on Home Assistant Installer's own text.
- SmartScreen on a real browser download, Windows 10, and the answer "No" to the administrator
  question.
- A person closing the window normally on each page and starting again. A page saved less than
  about a second before the program is killed can be lost; the person then returns one page
  earlier.
- On a Mac with the final files: "Open Anyway" after the "could not verify" question; the
  sign-in inside the program's own window; the Local Network question. All three were done on
  2026-11-26 with an earlier 0.6.2 build. Never tried on a Mac: the Control level; saying "Don't
  Allow" to the Local Network question; ChatGPT and Antigravity; closing the window with the red
  button or with Cmd+Q; moving the application to the Applications folder; the Intel download;
  macOS 13, 14 and 15.
- On Windows: ChatGPT and Antigravity reaching Home Assistant with the final file; the Control
  level by a person; whether connections that were on the computer before came back after Undo.
- Home Assistant in a container (Docker) by a person; only the automated run used one.
- The Linux program (it is built but has never been started).
- Display scaling of 150 % and a 1366x768 screen (at 125 % on a 1280x800 screen the window opens
  taller than the work area).
- A computer whose own language is not English.
- Any other real hardware than the one Mac and the one Raspberry Pi above.

Known faults in 0.7.0-beta.2:

- If your router gives Home Assistant a new address, the program adds a second connection instead
  of updating its own. The old one stops working. This is to be fixed in 0.7.0.
- With two Home Assistants, the note for the assistant about the first one does not say which house
  it is.
- On a Mac, the "Local Network" question can appear on the first install page.

- On Windows the right mouse button shows no menu in the window. Paste with Ctrl+V.
- A typed address of a Home Assistant that is still preparing its first start gets the message
  "it is not Home Assistant". Wait until Home Assistant is ready and try again.
- On a Mac the shortcut `ha_ssh` is not there in a newly opened Terminal. It is there after
  `source ~/.profile`, which the house rules tell the assistant to run first. A person never
  needs it.
- After "Undo everything" the last page still says "Your assistant keeps its connection".
- Mini PC way, Home Assistant Installer 1.0.0-beta.2 is pinned (a beta from the Open Home Foundation).
  The faults below were seen on 1.0.0-beta.1 and are not rechecked on 1.0.0-beta.2: the
  Linux AppImage makes a stick that does not start. Take the `.deb` package. The Windows file is
  not signed, so Windows shows SmartScreen and an administrator question with "unknown
  publisher". After that question its window opens behind other windows. On its last screen
  "Restart" is preselected, so Enter with the stick still in starts the installer again. Take the
  stick out first. It asks every Home Assistant on your network whether its first-time set-up is
  done.
- Mini PC way, in the program: on Linux the download button opens the releases page, not the
  file. The place in the way is kept as a page number, so a later version with other pages could
  put a returning person on another page. There is no picture of a mini PC's start list.

Not in this version: pushing the Home Assistant configuration to git, signed binaries. The program
never installs an assistant itself: it links to each maker's download page.

</details>

## More

<details>
<summary>Start it on Windows, and where the log is</summary>

Windows: double-click the downloaded program. The first time, Windows shows "Windows protected
your PC": click **More info**, then **Run anyway**. The wizard opens in a window of its own. If
you start the program again while it runs, it brings the window to the front. If a start shows
nothing, the file `plainhome-ai-connector.log` in the program's folder says what happened (Windows:
`%LOCALAPPDATA%\plainhome-ai-connector`, macOS: `~/Library/Application Support/plainhome-ai-connector`). To open that
folder on Windows, paste `%LOCALAPPDATA%\plainhome-ai-connector` into the address bar of File Explorer and press
Enter. On a Mac, open Finder, choose the Go menu, then Go to Folder, and paste
`~/Library/Application Support/plainhome-ai-connector`. The log is meant to hold no key and no sign-in code; the
table above says what it does hold.

</details>

<details>
<summary>Start it on a Mac</summary>

Download the zip that fits your Mac. To see which one: Apple menu, then About This Mac. If it
says "Apple M1" (or M2, M3, M4), take `plainhome-ai-connector-macos-arm64.zip`. If it says "Intel", take
`plainhome-ai-connector-macos-amd64.zip`. Open the zip (Safari does it for you; otherwise double-click it in
Downloads). It holds one application, **PlainHome AI Connector**. It needs macOS 13.3 or later
(the same About This Mac window shows the version).

1. Double-click **PlainHome AI Connector**. A message says "PlainHome AI Connector" Not Opened,
   and that Apple could not verify it is free of malware. It has two buttons, **Move to Trash**
   and **Done**. Click **Done**, not "Move to Trash".
2. Open **System Settings**, then **Privacy & Security**. It offers **Open Anyway** for
   "PlainHome AI Connector": click it. The program then starts. This is what was seen on macOS 26.
   Older versions of macOS may word it differently (not tried): the button may read **Allow
   Anyway**, and a password, Touch ID or one more **Open** may be asked for.
3. The wizard opens in a window of its own. If you lose it, double-click the application again:
   that brings the window to the front.
4. When the Mac asks whether "PlainHome AI Connector" may find and connect to devices on your
   local network, click **Allow**. It uses this to find your Home Assistant.
5. If you clicked "Don't Allow", open **System Settings**, then **Privacy & Security**, then
   **Local Network**, and switch **PlainHome AI Connector** on. Then try the search again in the
   wizard.

If you want to write a Raspberry Pi card: open Raspberry Pi Imager with the button in the wizard,
not on its own. Opened on its own, it shows its standard list and writes the wrong system.

This version is sealed but not signed with an Apple developer identity and not checked by Apple
(notarized), which is why steps 1 and 2 are needed. It was run on a Mac on 2026-11-26: one Mac
mini with an Apple chip (M4 Pro) on macOS 26, with the Apple-chip download. The Intel download has
never been run, and macOS 13, 14 and 15 have not been tried.

</details>

<details>
<summary>What the zip with the source holds</summary>

The Windows download `plainhome-ai-connector.zip` also holds the complete source code. The Mac downloads do not.

The program (`plainhome-ai-connector.exe`), this README, and a folder `source/` with the complete source
code: the Go program, the wizard, the unit tests beside the code (they are what checks the
promise above), the tools to build the Mac app, the zips and the language check, `LICENSE`,
`SECURITY.md` and the translators' guide (`catalog/locales/TRANSLATING.md`). The test rigs that
need a throwaway Home Assistant (end-to-end, harness, spike programs) and the project's working
papers are not in it. The screenshots are in a separate zip,
`plainhome-ai-connector-screenshots.zip`, and are not needed to build or test. That zip holds only the newest
set, taken by the automated end-to-end run for this version, one folder per language. Older sets
are not published.

To build and test from the zip, unpack it, open the `source` folder and follow "Build and test"
under "For testers" below.

</details>

<details>
<summary>For testers: flags, build and test</summary>

Starting from a terminal, and the flags:

```
plainhome-ai-connector serve
```

On Windows and macOS it opens the wizard in a window of its own; if no window can be made, or
with `--browser`, it uses your default browser at an address on `127.0.0.1`. Flags:
`--browser`, `--no-browser` (shows nothing; for scripts), `--no-discovery`, `--state-dir DIR`,
`--home DIR`, `--version`. A newer version replaces a running older one; in the browser, starting
it again opens the tab again.

If you tried a test build under the program's earlier name: this program does not see that
build's state or its list of changes. To remove such an old test set-up, use Undo in the old
program first.

To show the wizard in your own browser instead of the program's window (which avoids the web
view, but not what your browser does by itself), start it with `plainhome-ai-connector serve --browser`.

Two switches exist for testers. `PLAINHOME_AI_CONNECTOR_TEST_SSH_ADDR` (host and port) sends the SSH
connection of the Full helper level to that address instead of Home Assistant's. And
`PLAINHOME_AI_CONNECTOR_TEST_WEBVIEW_ARGS` replaces the settings the window's web view is started with.
Both act only when they are set in the environment before the program starts.

**Build and test**

Needs Go 1.27 and Node 22.

```
make build      # the wizard, then the binary in bin/
make test       # unit tests, Go and wizard
make i18n-check # every language is complete and checked
```

These work from the unpacked `source` folder as well as from a git checkout. Making a release
(`make release`: the binaries for Linux, Windows and macOS, the two macOS zips, the two download zips and
`SHA256SUMS` in `dist/release/`) needs a git checkout of the project, because it builds the source
zip from the checked-in files; it does not work from the zip.

The tests in the zip never contact a Home Assistant. The project's own end-to-end run, which
starts a throwaway Home Assistant in Docker, is not part of the zip.

</details>

## Licence

MIT. The licence text is the file `LICENSE` in the `source` folder.

Two parts have their own licence, in `third_party/`: the vendored `go-webview2` (its `LICENSE`
beside it), and seven screenshots of Home Assistant Installer shown on the mini PC pages
(Apache License 2.0; `third_party/home-assistant-installer/` names them and says what was changed).
