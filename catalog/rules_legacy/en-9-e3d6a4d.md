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
