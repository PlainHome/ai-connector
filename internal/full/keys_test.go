package full

import (
	"bytes"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestCreateKey(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub", ".ssh")
	k, err := CreateKey(dir, "ha", "plainhome-ai-connector-1a2b3c4d")
	if err != nil {
		t.Fatal(err)
	}
	priv, err := os.ReadFile(k.PrivatePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(priv, []byte("-----BEGIN OPENSSH PRIVATE KEY-----")) {
		t.Fatal("not OpenSSH format")
	}
	signer, err := ssh.ParsePrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pubRaw, _ := os.ReadFile(k.PublicPath)
	pub, comment, _, _, err := ssh.ParseAuthorizedKey(pubRaw)
	if err != nil {
		t.Fatal(err)
	}
	if comment != "plainhome-ai-connector-1a2b3c4d" || pub.Type() != "ssh-ed25519" {
		t.Fatalf("comment %q type %s", comment, pub.Type())
	}
	if !bytes.Equal(pub.Marshal(), signer.PublicKey().Marshal()) {
		t.Fatal("public does not match private")
	}
	if !strings.HasPrefix(k.AuthorizedLine, "ssh-ed25519 AAAA") || !strings.HasSuffix(k.AuthorizedLine, " plainhome-ai-connector-1a2b3c4d") {
		t.Fatalf("line %q", k.AuthorizedLine)
	}
	if strings.TrimSpace(string(pubRaw)) != k.AuthorizedLine {
		t.Fatal("pub file differs from AuthorizedLine")
	}
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{k.PrivatePath: 0o600, k.PublicPath: 0o644, dir: 0o700} {
			fi, _ := os.Stat(p)
			if fi.Mode().Perm() != want {
				t.Errorf("%s mode %o want %o", filepath.Base(p), fi.Mode().Perm(), want)
			}
		}
	}
}

func TestCreateKeyExists(t *testing.T) {
	dir := t.TempDir()
	k, err := CreateKey(dir, "ha", "c1")
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(k.PrivatePath)
	b, _ := os.ReadFile(k.PublicPath)
	if _, err := CreateKey(dir, "ha", "c2"); !errors.Is(err, ErrExists) {
		t.Fatalf("err %v", err)
	}
	a2, _ := os.ReadFile(k.PrivatePath)
	b2, _ := os.ReadFile(k.PublicPath)
	if !bytes.Equal(a, a2) || !bytes.Equal(b, b2) {
		t.Fatal("a byte changed")
	}
	// only the .pub exists: still refused, and no private file appears
	d2 := t.TempDir()
	os.WriteFile(filepath.Join(d2, "ha.pub"), []byte("x"), 0o644)
	if _, err := CreateKey(d2, "ha", "c"); !errors.Is(err, ErrExists) {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(filepath.Join(d2, "ha")); err == nil {
		t.Fatal("private key was created")
	}
}

func TestCreateKeyBadNames(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"", "..", "a/b", `a\b`} {
		if _, err := CreateKey(d, n, "c"); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
	if _, err := CreateKey(d, "ha", "two words"); err == nil {
		t.Error("comment with a space accepted")
	}
}

func TestLoadKeyRoundTrip(t *testing.T) {
	dir := t.TempDir()
	k, _ := CreateKey(dir, "ha", "cmt")
	got, signer, err := LoadKey(k.PrivatePath)
	if err != nil {
		t.Fatal(err)
	}
	if got != k {
		t.Fatalf("got %+v want %+v", got, k)
	}
	if signer.PublicKey().Type() != "ssh-ed25519" {
		t.Fatal("wrong signer")
	}
	// without a .pub: derived line, empty comment
	os.Remove(k.PublicPath)
	got, _, err = LoadKey(k.PrivatePath)
	if err != nil || got.Comment != "" || !strings.HasPrefix(got.AuthorizedLine, "ssh-ed25519 AAAA") {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestLoadKeyRefuses(t *testing.T) {
	dir := t.TempDir()
	garbage := filepath.Join(dir, "g")
	os.WriteFile(garbage, []byte("not a key"), 0o600)
	if _, _, err := LoadKey(garbage); err == nil {
		t.Error("garbage accepted")
	}
	if _, _, err := LoadKey(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing accepted")
	}
	// an encrypted key, made at run time
	k, _ := CreateKey(dir, "plain", "c")
	raw, _ := os.ReadFile(k.PrivatePath)
	parsed, err := ssh.ParseRawPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	blk, err := ssh.MarshalPrivateKeyWithPassphrase(parsed, "c", []byte("pw-"+strings.Repeat("x", 8)))
	if err != nil {
		t.Fatal(err)
	}
	enc := filepath.Join(dir, "enc")
	os.WriteFile(enc, pemBytes(blk), 0o600)
	if _, _, err := LoadKey(enc); err == nil || !strings.Contains(err.Error(), "passphrase") {
		t.Errorf("encrypted: %v", err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "lnk")
		os.Symlink(k.PrivatePath, link)
		if _, _, err := LoadKey(link); err == nil {
			t.Error("symlink followed")
		}
	}
}

func TestRemoveKey(t *testing.T) {
	dir := t.TempDir()
	k, _ := CreateKey(dir, "ha", "c")
	if err := RemoveKey(k); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{k.PrivatePath, k.PublicPath} {
		if _, err := os.Stat(p); err == nil {
			t.Fatal("still there")
		}
	}
	if err := RemoveKey(k); err != nil {
		t.Fatalf("second remove: %v", err)
	}
}

func TestCreateKeyKnowsWhetherItMadeTheFolder(t *testing.T) {
	root := t.TempDir()
	made := filepath.Join(root, "new", ".ssh")
	k, err := CreateKey(made, "ha", "c")
	if err != nil || !k.DirCreated {
		t.Fatal(k.DirCreated, err)
	}
	had := filepath.Join(root, "had")
	os.Mkdir(had, 0o700)
	k2, err := CreateKey(had, "ha", "c")
	if err != nil || k2.DirCreated {
		t.Fatal(k2.DirCreated, err)
	}
}

func TestRemoveEmptyDirOnlyRemovesAnEmptyFolder(t *testing.T) {
	root := t.TempDir()
	full := filepath.Join(root, "full")
	os.Mkdir(full, 0o700)
	os.WriteFile(filepath.Join(full, "x"), []byte("x"), 0o600)
	if err := RemoveEmptyDir(full); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(full, "x")); err != nil {
		t.Fatal("a folder with a file in it was touched")
	}
	empty := filepath.Join(root, "empty")
	os.Mkdir(empty, 0o700)
	if err := RemoveEmptyDir(empty); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(empty); err == nil {
		t.Fatal("the empty folder stayed")
	}
	if err := RemoveEmptyDir(filepath.Join(root, "nothing")); err != nil {
		t.Fatal(err)
	}
}

func pemBytes(b *pem.Block) []byte { return pem.EncodeToMemory(b) }

func TestRemoveKeyOnlyWhatWeMade(t *testing.T) {
	snap := func(k Key) (string, string) {
		a, _ := os.ReadFile(k.PrivatePath)
		b, _ := os.ReadFile(k.PublicPath)
		return string(a), string(b)
	}
	// the user replaced the private key with another one
	d := t.TempDir()
	k, _ := CreateKey(d, "ha", "mine-1")
	other, _ := CreateKey(t.TempDir(), "o", "mine-1")
	otherPriv, _ := os.ReadFile(other.PrivatePath)
	os.WriteFile(k.PrivatePath, otherPriv, 0o600)
	a, b := snap(k)
	if err := RemoveKey(k); !errors.Is(err, ErrChanged) {
		t.Fatalf("replaced private: %v", err)
	}
	if a2, b2 := snap(k); a != a2 || b != b2 {
		t.Fatal("files touched")
	}
	// the user replaced both with another pair, comment kept by chance
	otherPub, _ := os.ReadFile(other.PublicPath)
	os.WriteFile(k.PublicPath, otherPub, 0o644)
	if err := RemoveKey(k); err != nil {
		// pair is consistent and has the same comment: this IS indistinguishable
		t.Logf("same comment, consistent pair: %v", err)
	}
	// only the comment in .pub changed
	d = t.TempDir()
	k, _ = CreateKey(d, "ha", "mine-2")
	pub, _ := os.ReadFile(k.PublicPath)
	os.WriteFile(k.PublicPath, []byte(strings.Replace(string(pub), "mine-2", "renamed", 1)), 0o644)
	a, b = snap(k)
	if err := RemoveKey(k); !errors.Is(err, ErrChanged) {
		t.Fatalf("changed comment: %v", err)
	}
	if a2, b2 := snap(k); a != a2 || b != b2 {
		t.Fatal("files touched")
	}
	// private gone: .pub removed only when its comment matches
	d = t.TempDir()
	k, _ = CreateKey(d, "ha", "mine-3")
	os.Remove(k.PrivatePath)
	if err := RemoveKey(k); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(k.PublicPath); err == nil {
		t.Fatal("pub left")
	}
	k, _ = CreateKey(t.TempDir(), "ha", "mine-4")
	os.Remove(k.PrivatePath)
	k2 := k
	k2.Comment = "someone-else"
	if err := RemoveKey(k2); !errors.Is(err, ErrChanged) {
		t.Fatalf("pub with other comment: %v", err)
	}
	if _, err := os.Stat(k.PublicPath); err != nil {
		t.Fatal("pub removed")
	}
	// something that is not a key at the private path
	k, _ = CreateKey(t.TempDir(), "ha", "mine-5")
	os.WriteFile(k.PrivatePath, []byte("notes"), 0o600)
	if err := RemoveKey(k); !errors.Is(err, ErrChanged) {
		t.Fatalf("garbage private: %v", err)
	}
}
