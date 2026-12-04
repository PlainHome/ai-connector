package full

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The helper files of the working folder. They sit next to AGENTS.md and
// follow the same ownership rule as the rules file: the fingerprint of what
// the program wrote is kept in the journal; a file equal to the program's text
// is replaced when the text changes, a file that differs (or whose origin is
// not known) is never touched, and the new text goes to a side file.
const (
	HelperPS1Name = "ha_ssh.ps1"
	HelperWSName  = "ws.py"
)

// utf8BOM starts ha_ssh.ps1: Windows PowerShell 5.1 reads a file without it as
// the system's code page, which would garble a home folder with an accented
// letter in its name.
var utf8BOM = string(rune(0xFEFF))

// WSScript is the script that asks Home Assistant, over its own Supervisor
// connection, which devices it has found. It runs on the Home Assistant side
// (lab proof v0.4-window-windows-2, way b).
const WSScript = `import socket,base64,os,json,struct,sys
s=socket.create_connection(("supervisor",80))
s.settimeout(30)
s.sendall(b"GET /core/websocket HTTP/1.1\r\nHost: supervisor\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: "+base64.b64encode(os.urandom(16))+b"\r\nSec-WebSocket-Version: 13\r\n\r\n")
f=s.makefile("rb")
if b" 101 " not in f.readline():sys.exit("Home Assistant did not accept the connection")
while f.readline() not in(b"\r\n",b""):pass
def rd(n):
    b=f.read(n)
    if len(b)<n:sys.exit("the connection closed")
    return b
def rx():
    while 1:
        h=rd(2);o=h[0]&15;n=h[1]&127
        if n==126:n=struct.unpack(">H",rd(2))[0]
        elif n==127:n=struct.unpack(">Q",rd(8))[0]
        if n>1<<24:sys.exit("the answer is too large")
        b=rd(n)
        if o==1:return b.decode()
        if o==8:sys.exit("the connection closed")
def tx(o):
    d=json.dumps(o).encode();m=os.urandom(4);n=len(d)
    s.sendall(b"\x81"+(bytes([128|n]) if n<126 else b"\xfe"+struct.pack(">H",n))+m+bytes(b^m[i%4] for i,b in enumerate(d)))
rx();tx({"type":"auth","access_token":os.environ["SUPERVISOR_TOKEN"]});print(rx())
tx({"id":1,"type":"config_entries/flow/progress"});print(rx())
`

// PutPython and GetPython are what ha_ssh.ps1 -Put and -Get run on the Home Assistant side
// (`python3 -`, a fixed command: the path and the data travel inside the script text as
// base64, so nothing is ever put into a shell command). @ROOT@ is /config (tests use another
// folder); @PATH@ is the path as base64 of its UTF-8 bytes; @DATA@ the file as base64.
//
// Inside the SSH app of Home Assistant OS /config is itself a symbolic link (to
// /homeassistant), so the ROOT is resolved too and the resolved target is compared with the
// resolved root. The path must be a file under the root, its folder must really (after links)
// lie below the root, and .storage and secrets.yaml are never read or written.
//
// Every way out prints one plain line: FAILED: and why (exit 3), or OK: with the byte count and
// the SHA-256 of what was written or read (exit 0). Silence never means success: an assistant
// that is told nothing reports a change that did not happen.
//
// -Put writes a temporary file next to the target, copies the old mode, renames it into place and
// reads the target back to compare: the target is the old file or the new one.
const PutPython = `import base64, hashlib, os, sys
def fail(why):
    sys.stdout.write('FAILED: ' + why + '\n')
    sys.stdout.flush()
    sys.exit(3)
shown = '@ROOT@'
root = os.path.realpath(shown)
try:
    p = base64.b64decode('@PATH@').decode('utf-8')
    d = base64.b64decode('@DATA@')
except Exception:
    fail('the request could not be read')
if not p.startswith(shown + '/') or '\n' in p or os.path.basename(p) == '':
    fail('that path is not allowed: it must be a file under ' + shown)
r = os.path.realpath(os.path.dirname(p))
b = os.path.basename(p)
if not (r == root or r.startswith(root + '/')) or r.startswith(root + '/.storage') or b == 'secrets.yaml' or b == '.storage':
    fail('that path is not allowed: it is outside ' + shown + ', or in .storage, or secrets.yaml')
if os.path.isdir(p):
    fail('that is a folder, not a file')
if os.path.islink(p):
    fail('that file is a link: not changed')
t = p + '.plainhome-ai-connector-tmp'
try:
    m = os.stat(p).st_mode & 0o7777
except OSError:
    m = 0o644
try:
    with open(t, 'wb') as f:
        f.write(d)
        f.flush()
        os.fsync(f.fileno())
    os.chmod(t, m)
    os.replace(t, p)
except OSError as e:
    try:
        os.remove(t)
    except OSError:
        pass
    fail('could not write the file (' + ('no room left on Home Assistant' if e.errno == 28 else 'the folder is missing or not writable') + ')')
try:
    with open(p, 'rb') as f:
        back = f.read()
except OSError:
    fail('the file was written but could not be read back')
if back != d:
    fail('the file on Home Assistant differs from what was sent')
sys.stdout.write('OK: wrote %d bytes to %s, sha256 %s\n' % (len(d), p, hashlib.sha256(d).hexdigest()))
`

// GetPython: see PutPython. On success it prints the OK line, then the file as one line of base64.
const GetPython = `import base64, hashlib, os, sys
def fail(why):
    sys.stdout.write('FAILED: ' + why + '\n')
    sys.stdout.flush()
    sys.exit(3)
shown = '@ROOT@'
root = os.path.realpath(shown)
try:
    p = base64.b64decode('@PATH@').decode('utf-8')
except Exception:
    fail('the request could not be read')
if not p.startswith(shown + '/') or '\n' in p:
    fail('that path is not allowed: it must be a file under ' + shown)
r = os.path.realpath(p)
if not r.startswith(root + '/') or r.startswith(root + '/.storage') or os.path.basename(r) == 'secrets.yaml':
    fail('that path is not allowed: it is outside ' + shown + ', or in .storage, or secrets.yaml')
if not os.path.exists(r):
    fail('the file is missing on Home Assistant: ' + p)
if not os.path.isfile(r):
    fail('that is not a file: ' + p)
try:
    with open(r, 'rb') as f:
        d = f.read()
except OSError:
    fail('the file could not be read')
sys.stdout.write('OK: read %d bytes from %s, sha256 %s\n' % (len(d), p, hashlib.sha256(d).hexdigest()))
sys.stdout.write(base64.b64encode(d).decode('ascii') + '\n')
`

// HelperVars are the values written into ha_ssh.ps1 when it is made: the two
// files it reads (absolute Windows paths). Everything ssh needs sits in the
// settings file (see sshconfig.go), nothing else is written into the script.
type HelperVars struct {
	ConfigPath  string // the program's own ssh settings file
	ProfilePath string // the profile file the access key check reads
	Suffix      string // this Home Assistant's name suffix ("" or "-cabin"): the check reads HA_URL_CABIN, not HA_URL
}

var reWinPath = regexp.MustCompile(`^[A-Za-z]:\\`)

func checkHelperPath(name, p string) error {
	if !reWinPath.MatchString(p) {
		return fmt.Errorf("%s is not an absolute Windows path", name)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f || r == ' ' || r == ' ' || r == '\u0085' {
			return fmt.Errorf("%s holds a control character", name)
		}
	}
	return nil
}

// psQuote makes a PowerShell single-quoted string: the only character with a
// meaning inside is the quote itself, written twice. The typographic quotes
// PowerShell also treats as quotes are doubled in the same way.
func psQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '‘', '’', '‚', '‛':
			b.WriteRune(r)
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

// HelperPS1 is the text of ha_ssh.ps1 (with a byte order mark). It holds no
// password and no access key. ssh is started as `ssh.exe -F <settings> -- <alias>`:
// the `--` stops any later word from being read as an ssh option, and a remote
// command or file name that starts with a dash is refused. -Check reads the
// address and the access key from the profile file itself, asks Home Assistant
// once and prints only "works", "refused (code)" or "no answer".
func HelperPS1(v HelperVars) (string, error) {
	if err := checkHelperPath("settings path", v.ConfigPath); err != nil {
		return "", err
	}
	if err := checkHelperPath("profile path", v.ProfilePath); err != nil {
		return "", err
	}
	if err := CheckSuffix(v.Suffix); err != nil {
		return "", err
	}
	vs := VarSuffix(v.Suffix)
	var b strings.Builder
	b.WriteString(utf8BOM)
	b.WriteString("# Runs a command on Home Assistant's SSH app with Windows' own OpenSSH client (no Git for Windows needed).\n")
	b.WriteString("# Made by plainhome-ai-connector. It holds no password and no access key.\n")
	b.WriteString("# Examples:  .\\ha_ssh.ps1 'ls /config'   .\\ha_ssh.ps1 -File ws.py   .\\ha_ssh.ps1 -Check\n")
	b.WriteString("[CmdletBinding(PositionalBinding = $false)]\n")
	b.WriteString("param([string]$File, [switch]$Check, [string]$Put, [string]$Get, [Parameter(ValueFromRemainingArguments = $true)]$Cmd)\n")
	fmt.Fprintf(&b, "$haConfig = %s\n$haProfile = %s\n$haAlias = %s\n", psQuote(v.ConfigPath), psQuote(v.ProfilePath), psQuote(SSHConfigAlias))
	b.WriteString("if ($Check) {\n")
	b.WriteString("  $url = $null; $tok = $null\n")
	b.WriteString("  try {\n")
	b.WriteString("    foreach ($l in Get-Content -LiteralPath $haProfile -ErrorAction Stop) {\n")
	b.WriteString("      if ($l -match '^export HA_URL" + vs + "=\"([^\"]*)\"$') { $url = $Matches[1] }\n")
	b.WriteString("      elseif ($l -match '^export HA_TOKEN" + vs + "=\"([^\"]*)\"$') { $tok = $Matches[1] }\n")
	b.WriteString("    }\n")
	b.WriteString("  } catch { }\n")
	b.WriteString("  if (-not $url -or -not $tok) { 'access key: no answer'; exit 1 }\n")
	b.WriteString("  try {\n")
	b.WriteString("    $r = Invoke-WebRequest -Uri ($url.TrimEnd('/') + '/api/') -Headers @{ Authorization = ('Bearer ' + $tok) } -UseBasicParsing -TimeoutSec 15 -ErrorAction Stop\n")
	b.WriteString("    $tok = $null\n")
	b.WriteString("    if ($r.StatusCode -eq 200) { 'access key: works'; exit 0 }\n")
	b.WriteString("    ('access key: refused (' + [int]$r.StatusCode + ')'); exit 1\n")
	b.WriteString("  } catch {\n")
	b.WriteString("    $tok = $null; $code = 0\n")
	b.WriteString("    if ($_.Exception.Response) { $code = [int]$_.Exception.Response.StatusCode }\n")
	b.WriteString("    if ($code -gt 0) { ('access key: refused (' + $code + ')') } else { 'access key: no answer' }\n")
	b.WriteString("    exit 1\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	b.WriteString("$ssh = Join-Path $env:SystemRoot 'System32\\OpenSSH\\ssh.exe'\n")
	b.WriteString("if (-not (Test-Path -LiteralPath $ssh)) { Write-Error 'Windows has no OpenSSH client here (ssh.exe).'; exit 1 }\n")
	b.WriteString("if ($File -and $File.StartsWith('-')) { Write-Error 'A file name must not start with a dash.'; exit 2 }\n")
	b.WriteString("if ($Cmd -and ([string]$Cmd[0]).StartsWith('-')) { Write-Error 'A command must not start with a dash.'; exit 2 }\n")
	// -Put and -Get: files travel as BYTES, base64 inside a script sent on standard input
	b.WriteString("function Test-HaPath([string]$p) {\n")
	b.WriteString("  return ($p -cmatch '^/config/[^\\r\\n''\"\\\\]+$') -and ($p -notmatch '(^|/)\\.\\.(/|$)') -and ($p -notmatch '//') -and ($p -notmatch '^/config/\\.storage(/|$)') -and ($p -notmatch '(^|/)secrets\\.yaml$')\n")
	b.WriteString("}\n")
	b.WriteString("function Get-HaSha([byte[]]$b) {\n")
	b.WriteString("  $h = [Security.Cryptography.SHA256]::Create()\n")
	b.WriteString("  return ([BitConverter]::ToString($h.ComputeHash($b)).Replace('-', '').ToLower())\n")
	b.WriteString("}\n")
	b.WriteString("function Send-HaScript([string]$tpl, [string]$remote, [string]$data) {\n")
	b.WriteString("  $pb = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($remote))\n")
	b.WriteString("  $src = $tpl.Replace('@ROOT@', '/config').Replace('@PATH@', $pb).Replace('@DATA@', $data)\n")
	b.WriteString("  $src | & $ssh -F $haConfig -- $haAlias 'python3 -'\n")
	b.WriteString("}\n")
	// -Put and -Get never end in silence: one line that starts with FAILED: or OK:
	b.WriteString("if ($Put -or $Get) {\n")
	b.WriteString("  if ($Put -and $Get) { 'FAILED: use -Put or -Get, not both'; exit 2 }\n")
	b.WriteString("  if ($File -or $Cmd.Count -ne 1) { 'FAILED: use -Put <local file> <path on Home Assistant>  or  -Get <path on Home Assistant> <local file>'; exit 2 }\n")
	b.WriteString("  $remote = if ($Put) { [string]$Cmd[0] } else { $Get }\n")
	b.WriteString("  if (-not (Test-HaPath $remote)) { 'FAILED: that path is not allowed: it must be a file under /config, without a quote, a backslash or a new line, and not in .storage or secrets.yaml'; exit 2 }\n")
	b.WriteString("  $putTpl = @'\n" + strings.TrimSuffix(PutPython, "\n") + "\n'@\n")
	b.WriteString("  $getTpl = @'\n" + strings.TrimSuffix(GetPython, "\n") + "\n'@\n")
	b.WriteString("  if ($Put) {\n")
	b.WriteString("    try { $local = (Resolve-Path -LiteralPath $Put -ErrorAction Stop).ProviderPath; $bytes = [IO.File]::ReadAllBytes($local) } catch { 'FAILED: the local file could not be read'; exit 2 }\n")
	b.WriteString("    $want = Get-HaSha $bytes\n")
	b.WriteString("    $lines = @(Send-HaScript $putTpl $remote ([Convert]::ToBase64String($bytes)))\n")
	b.WriteString("    $code = $LASTEXITCODE\n")
	b.WriteString("    $last = ''\n")
	b.WriteString("    if ($lines.Count -gt 0) { $last = ([string]$lines[$lines.Count - 1]).Trim() }\n")
	b.WriteString("    if ($last.StartsWith('FAILED:')) { $last; exit 1 }\n")
	b.WriteString("    if ($code -eq 0 -and $last.StartsWith('OK:') -and $last.EndsWith($want)) { $last; exit 0 }\n")
	b.WriteString("    'FAILED: Home Assistant did not confirm the file (the connection or the command failed, exit ' + $code + '): nothing is known to have been written'\n")
	b.WriteString("    exit 1\n")
	b.WriteString("  }\n")
	b.WriteString("  $full = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath([string]$Cmd[0])\n")
	b.WriteString("  $lines = @(Send-HaScript $getTpl $remote '')\n")
	b.WriteString("  $code = $LASTEXITCODE\n")
	b.WriteString("  $head = ''\n")
	b.WriteString("  if ($lines.Count -gt 0) { $head = ([string]$lines[0]).Trim() }\n")
	b.WriteString("  if ($head.StartsWith('FAILED:')) { $head; exit 1 }\n")
	b.WriteString("  if ($code -ne 0 -or -not $head.StartsWith('OK:') -or $lines.Count -lt 2) { 'FAILED: Home Assistant did not give the file (the connection or the command failed, exit ' + $code + ')'; exit 1 }\n")
	b.WriteString("  try { $bytes = [Convert]::FromBase64String(([string]$lines[1]).Trim()) } catch { 'FAILED: the file arrived damaged'; exit 1 }\n")
	b.WriteString("  if (-not $head.EndsWith((Get-HaSha $bytes))) { 'FAILED: the file arrived damaged (the checksum differs): nothing was written here'; exit 1 }\n")
	b.WriteString("  if (Test-Path -LiteralPath $full -PathType Container) { 'FAILED: the place to save to is a folder: give a file name'; exit 2 }\n")
	b.WriteString("  $tmp = $full + '.plainhome-ai-connector-tmp'\n")
	b.WriteString("  try { [IO.File]::WriteAllBytes($tmp, $bytes); Move-Item -LiteralPath $tmp -Destination $full -Force -ErrorAction Stop } catch { 'FAILED: the file could not be saved here'; exit 1 }\n")
	b.WriteString("  'OK: read ' + $bytes.Length + ' bytes from ' + $remote + ' into ' + $full + ', sha256 ' + (Get-HaSha $bytes)\n")
	b.WriteString("  exit 0\n")
	b.WriteString("}\n")
	b.WriteString("if ($File) {\n")
	b.WriteString("  if (-not $Cmd) { $Cmd = @('python3 -') }\n")
	b.WriteString("  Get-Content -Raw -LiteralPath $File | & $ssh -F $haConfig -- $haAlias @Cmd\n")
	b.WriteString("} else { & $ssh -F $haConfig -- $haAlias @Cmd }\n")
	b.WriteString("exit $LASTEXITCODE\n")
	return b.String(), nil
}

// FolderFileFingerprint identifies the exact text a folder file is written with.
func FolderFileFingerprint(text string) string { return fingerprint(rulesText(text)) }

// FolderFilePlan decides without writing what FolderFileApply will do for the
// file name in dir. recordedFP is the fingerprint kept when the program wrote it.
func FolderFilePlan(dir, name, text, recordedFP string) (RulesAction, error) {
	act, _, err := fileDecide(dir, name, text, recordedFP, nil)
	return act, err
}

// FolderFileSide is the side file name used when name is not the program's to replace.
func FolderFileSide(dir, name, text string) string { return sideTarget(dir, name, text) }

// FolderFileApply writes name in dir by the ownership rule and returns what it
// did (RulesAdd, RulesReplace, RulesSideFile or RulesKeep) and the side file's name.
func FolderFileApply(dir, name, text, recordedFP string) (RulesAction, string, error) {
	text = rulesText(text)
	act, cur, err := fileDecide(dir, name, text, recordedFP, nil)
	if err != nil {
		return act, "", err
	}
	p := filepath.Join(dir, name)
	side := ""
	switch act {
	case RulesAdd:
		if err := createExcl(p, []byte(text), 0o644); err != nil {
			return act, side, err
		}
	case RulesReplace:
		fi, err := os.Lstat(p)
		if err != nil {
			return act, side, err
		}
		if _, err := replaceFile(p, fi, cur, []byte(text), fi.Mode().Perm(), false, timeZero); err != nil {
			if errors.Is(err, ErrProfileChanged) {
				return act, side, ErrRulesChanged
			}
			return act, side, err
		}
	case RulesSideFile:
		side = sideTarget(dir, name, text)
		sp := filepath.Join(dir, side)
		if _, err := os.Lstat(sp); errors.Is(err, fs.ErrNotExist) {
			if err := createExcl(sp, []byte(text), 0o644); err != nil {
				return act, side, err
			}
		}
	}
	return act, side, nil
}
