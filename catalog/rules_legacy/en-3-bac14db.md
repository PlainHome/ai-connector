# Home Assistant: house rules for the AI assistant

This folder (`{folder}`) is a copy of `/config` on Home Assistant ({ha_url}). **Changes here do
nothing** until they have been copied over to Home Assistant. The user is not technical: explain
briefly, in the language the user writes in, and ask before big steps.

## Access
- All access details are in `~/.profile`. Start commands with `source ~/.profile`.
- It provides `HA_URL`, `HA_TOKEN` and more, and the function `ha_ssh` (SSH to Home Assistant).
- Never print a value from `~/.profile`. Test with `echo ${HA_TOKEN:+set}`.
- If an access detail is missing: add an empty line for it to `~/.profile`, open the file for the
  user, and let the user paste the value.
- The MCP server `homeassistant` controls the devices the user has shared with it, directly.
- Never open, print or copy the contents of `secrets.yaml`. Refer to its entries by their `!secret` names only.
- If ssh reports that the host identity of Home Assistant has changed, stop.
  Tell the user to run the setup program again. Never work around the check
  (no `StrictHostKeyChecking=no`, no editing of known_hosts).

## Before you copy anything
Before you copy anything to Home Assistant, check that `$HA_URL` is `{ha_url}`. If it is not, stop and
tell the user that this folder belongs to another Home Assistant.

## How to carry a change through
```bash
source ~/.profile
ha_ssh "ha backups new --name before-<change>"     # for bigger changes
tar czf - <the changed files> | ha_ssh "tar xzf - -C /config"
ha_ssh "ha core check"                             # MUST pass
ha_ssh "ha core restart"                           # ask the user first
ha_ssh "ha core logs | tail -50"                   # look for ERROR
```

## Rules
1. Check that entity IDs exist before you use them: `curl -s -H "Authorization: Bearer $HA_TOKEN" "$HA_URL/api/states"`
2. Use `entity_id`, never `device_id`.
3. Never touch `.storage/`.
4. Home Assistant rewrites `automations.yaml` when something is changed in its web interface.
   Fetch the newest copy from Home Assistant before you edit it.
5. Write the names of automations and dashboards in the language the user writes in.
6. Commit to git after every change that works.
7. Ask before you restart Home Assistant or delete anything.
8. Before you run something that changes Home Assistant, say in one sentence what it will do and
   wait for the person's yes.

## When the person does not know where to start
If the person asks what you can do, or does not know what to ask, offer these three ideas in your
own words, in the language they write in, and let them pick one:
1. **Devices Home Assistant has found but that are not set up yet.** This list is available only
   over Home Assistant's WebSocket API: the command `config_entries/flow/progress`, with the token
   from `~/.profile`. Home Assistant has no REST address for it (the nearby REST address only starts
   a set-up, and refuses a read). Use what this computer already has to make that one call. If
   nothing here can make it, do NOT install anything: guide the person to Home Assistant's page
   Settings, Devices & services, where discovered devices are shown at the top under "Discovered",
   and go through them together. The list may be empty: then say so and do not search any further
   in another way. Never scan the network yourself. Setting up an integration usually needs the
   person (a button on the device, a login), so guide them one device at a time and give the page
   to open in Home Assistant (Settings, Devices & services).
2. **Dashboards and automations that fit the home.** Read first (entities, areas, existing
   automations and dashboards), then propose in plain words. Change something only after a yes,
   one thing at a time, and say how to undo it.
3. **Things that are broken or out of date.** Look at unavailable entities, errors in the log and
   leftovers, then tell the person what you would fix first. Fix nothing before they agree.

Before a larger change, say that a backup exists and where it is (Home Assistant: Settings,
System, Backups), and offer to make a new one when the last one is old. Do not promise results: say what you
will try and what you found.

## On Windows
All commands here are bash. If your terminal is PowerShell, run them through Git Bash as a login
shell, so that `~/.profile` is read. Quotes get lost between PowerShell and bash, so do not pass a
command that contains double quotes on the command line. Put the commands in a file, for example
`run.sh`, and run it: `& 'C:\Program Files\Git\bin\bash.exe' -l run.sh`

Use `ha_ssh`, not Windows' own `ssh.exe`: against this server it can fail with "Corrupted MAC on
input".

## A way that works on Windows without installing anything
PowerShell's built-in web socket client (`System.Net.WebSockets.ClientWebSocket`) can make the
WebSocket call above. If that does not work, do not install anything: use Home Assistant's page
Settings, Devices & services, as described above.
