package full

// Tests for "a second Home Assistant gets its own block" (design 5.18, beta.2
// task 3). Written from the requirement: a profile line the program did not
// make is never changed; a block for another Home Assistant carries a name
// suffix on the markers, the variables and the function. The suffix reaches
// the program as ProfileVars.Suffix ("" = today's names, "-cabin" = Cabin).

import (
	"strings"
	"testing"
)

// oldProfileShape is what an older program version (0.6.1-dev, no journal of
// this program) left in ~/.profile for a Raspberry Pi: invented values.
const oldProfileShape = "# my own settings\n" +
	"export EDITOR=vi\n" +
	"# Home Assistant access (Raspberry Pi)\n" +
	"export HA_HOST=\"192.0.2.10\"\n" +
	"export HA_URL=\"http://192.0.2.10:8123\"\n" +
	"export HA_TOKEN=\"test-token-not-real\"\n" +
	"ha_ssh() { ssh -i \"$HOME/.ssh/ha\" -p 22 -o IdentitiesOnly=yes \"root@$HA_HOST\" \"$@\"; }\n"

func cabinVars(tk string) ProfileVars {
	v := vars(tk)
	v.Host, v.URL = "192.0.2.21", "http://192.0.2.21:8123"
	v.KeyPath, v.KnownHostsPath = "$HOME/.ssh/ha-cabin", "$HOME/.ssh/ha-cabin_known_hosts"
	v.Suffix = "-cabin"
	return v
}

func countLines(s, prefix string) int {
	n := 0
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, prefix) {
			n++
		}
	}
	return n
}

func TestProfile_SecondHAGetsOwnBlock(t *testing.T) {
	p := put(t, oldProfileShape)
	if _, err := ProfileWrite(p, cabinVars(tok("c")), t0); err != nil {
		t.Fatal(err)
	}
	got := get(t, p)
	if !strings.HasPrefix(got, oldProfileShape) {
		t.Fatalf("the lines that were there are not byte-identical at the start:\n%s", strings.ReplaceAll(got, "test-token-not-real", "T"))
	}
	for _, want := range []string{
		"# >>> plainhome-ai-connector-cabin (managed",
		"# <<< plainhome-ai-connector-cabin\n",
		"export HA_HOST_CABIN=\"192.0.2.21\"\n",
		"export HA_URL_CABIN=\"http://192.0.2.21:8123\"\n",
		"export HA_TOKEN_CABIN=\"" + tok("c") + "\"\n",
		"ha_ssh_cabin() {",
		"$HOME/.ssh/ha-cabin",
		"root@$HA_HOST_CABIN",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	// nothing unsuffixed was added: the old definitions are still the only ones
	for _, pre := range []string{"export HA_HOST=", "export HA_URL=", "export HA_TOKEN=", "ha_ssh()"} {
		if n := countLines(got, pre); n != 1 {
			t.Errorf("%q defined %d times, want 1 (the old one)", pre, n)
		}
	}
	// the new function must not call the old host variable
	nb := got[strings.Index(got, "# >>> plainhome-ai-connector-cabin"):]
	if strings.Contains(strings.ReplaceAll(nb, "$HA_HOST_CABIN", ""), "$HA_HOST") {
		t.Errorf("the new block reads the old HA_HOST:\n%s", strings.ReplaceAll(nb, tok("c"), "T"))
	}
}

func TestProfile_SuffixedBlockExactText(t *testing.T) {
	got, err := ProfileBlock(cabinVars("TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	want := "# >>> plainhome-ai-connector-cabin (managed, remove with the wizard's undo)\n" +
		"# Access to Home Assistant. Secret: never in git, never in a chat.\n" +
		"export HA_HOST_CABIN=\"192.0.2.21\"\n" +
		"export HA_URL_CABIN=\"http://192.0.2.21:8123\"\n" +
		"export HA_TOKEN_CABIN=\"TOKEN\"\n" +
		"ha_ssh_cabin() { ssh -i \"$HOME/.ssh/ha-cabin\" -p 22 -o IdentitiesOnly=yes -o \"UserKnownHostsFile=\\\"$HOME/.ssh/ha-cabin_known_hosts\\\"\" -o StrictHostKeyChecking=yes \"root@$HA_HOST_CABIN\" \"$@\"; }\n" +
		"# <<< plainhome-ai-connector-cabin\n"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
	// a number suffix too: HA_URL_2, ha_ssh_2
	v := cabinVars("TOKEN")
	v.Suffix = "-2"
	b, err := ProfileBlock(v)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b, "export HA_URL_2=") || !strings.Contains(b, "ha_ssh_2() {") || !strings.Contains(b, "# >>> plainhome-ai-connector-2 ") {
		t.Errorf("number suffix:\n%s", b)
	}
	// an empty suffix is exactly today's block
	plain, _ := ProfileBlock(vars("TOKEN"))
	v = vars("TOKEN")
	v.Suffix = ""
	if again, _ := ProfileBlock(v); again != plain || !strings.Contains(plain, "export HA_HOST=") {
		t.Error("empty suffix changed the block")
	}
}

func TestProfile_SuffixRefusesUnsafe(t *testing.T) {
	for _, s := range []string{"-ca bin", "-cabin\n", "-ca$bin", "-ca\"bin", "cabin", "-", "--x", "-Cabin", "-ca;bin"} {
		v := cabinVars("TOKEN")
		v.Suffix = s
		if _, err := ProfileBlock(v); err == nil {
			t.Errorf("suffix %q accepted", s)
		}
	}
}

// The plain block and the suffixed block live side by side; writing one never
// touches the other (the markers share a prefix, which must not confuse the search).
func TestProfile_TwoBlocksDoNotTouchEachOther(t *testing.T) {
	p := put(t, "# top\n")
	if _, err := ProfileWrite(p, vars(tok("a")), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := ProfileWrite(p, cabinVars(tok("c")), t0); err != nil {
		t.Fatal(err)
	}
	both := get(t, p)
	if countLines(both, "# >>> plainhome-ai-connector") != 2 {
		t.Fatalf("want two blocks:\n%s", both)
	}
	// rewrite the plain one with a new token: the cabin block is byte-identical
	if _, err := ProfileWrite(p, vars(tok("b")), t0); err != nil {
		t.Fatal(err)
	}
	now := get(t, p)
	cabinBlock := both[strings.Index(both, "# >>> plainhome-ai-connector-cabin"):]
	if !strings.HasSuffix(now, cabinBlock) {
		t.Errorf("the cabin block changed:\n%s", now)
	}
	if !strings.Contains(now, tok("b")) || strings.Contains(now, tok("a")) {
		t.Error("the plain block was not updated")
	}
	// and the other way round
	before := get(t, p)
	plainPart := before[:strings.Index(before, "# >>> plainhome-ai-connector-cabin")]
	if _, err := ProfileWrite(p, cabinVars(tok("d")), t0); err != nil {
		t.Fatal(err)
	}
	after := get(t, p)
	if !strings.HasPrefix(after, plainPart) || !strings.Contains(after, tok("d")) || strings.Contains(after, tok("c")) {
		t.Errorf("cabin rewrite touched the plain block or did not update:\n%s", after)
	}
	if countLines(after, "# >>> plainhome-ai-connector") != 2 {
		t.Error("a block was duplicated")
	}
}
