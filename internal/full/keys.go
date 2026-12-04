// Package full is the work the "Full helper" access level does on the user's
// computer: an SSH key, a marked block in ~/.profile, safe unpacking of a tar
// stream and the working folder. It talks to no network and knows nothing
// about Home Assistant's API.
package full

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/crypto/ssh"
)

// ErrExists is returned when a key file is already there. Nothing is changed.
var ErrExists = errors.New("file exists")

// Key is an SSH key pair on disk.
type Key struct {
	PrivatePath, PublicPath, Comment string
	AuthorizedLine                   string // "ssh-ed25519 AAAA… comment"
	// DirCreated: the folder that holds the key did not exist and CreateKey made it.
	DirCreated bool
}

// RemoveEmptyDir removes the folder at path when it is a real folder (not a link) and empty;
// anything else, a folder with content included, is left as it is.
func RemoveEmptyDir(path string) error {
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if es, rerr := os.ReadDir(path); rerr == nil && len(es) > 0 {
			return nil // not empty: somebody else's files are in it
		}
		return err
	}
	return nil
}

func validKeyName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`+"\x00:")
}

func validComment(c string) bool {
	if c == "" {
		return false
	}
	for _, r := range c {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func authorizedLine(pub ssh.PublicKey, comment string) string {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub)))
	if comment != "" {
		line += " " + comment
	}
	return line
}

// CreateKey makes an ed25519 key pair without a passphrase: the directory 0700
// when it has to be created, both files created exclusively, the private one
// 0600 in OpenSSH format, the public one 0644. When either file is already
// there it returns ErrExists and changes nothing.
func CreateKey(sshDir, name, comment string) (Key, error) {
	if !validKeyName(name) {
		return Key{}, fmt.Errorf("key name %q is not usable", name)
	}
	if !validComment(comment) {
		return Key{}, errors.New("key comment must be one word")
	}
	k := Key{
		PrivatePath: filepath.Join(sshDir, name),
		PublicPath:  filepath.Join(sshDir, name+".pub"),
		Comment:     comment,
	}
	for _, p := range []string{k.PrivatePath, k.PublicPath} {
		if _, err := os.Lstat(p); err == nil {
			return Key{}, fmt.Errorf("%w: %s", ErrExists, p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Key{}, err
		}
	}
	if _, err := os.Lstat(sshDir); errors.Is(err, fs.ErrNotExist) {
		k.DirCreated = true
	}
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		return Key{}, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return Key{}, err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return Key{}, err
	}
	k.AuthorizedLine = authorizedLine(sshPub, comment)

	if err := createExcl(k.PrivatePath, pem.EncodeToMemory(block), 0o600); err != nil {
		return Key{}, err
	}
	if err := createExcl(k.PublicPath, []byte(k.AuthorizedLine+"\n"), 0o644); err != nil {
		os.Remove(k.PrivatePath)
		return Key{}, err
	}
	return k, nil
}

// createExcl creates path (it must not exist), writes data, and removes the
// file again when anything fails.
func createExcl(path string, data []byte, mode fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%w: %s", ErrExists, path)
	}
	if err != nil {
		return err
	}
	fail := func(err error) error { f.Close(); os.Remove(path); return err }
	if _, err := f.Write(data); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

// LoadKey reads an unencrypted private key. The comment and the authorized
// line come from the .pub next to it; without one they are derived from the
// private key (empty comment).
func LoadKey(privatePath string) (Key, ssh.Signer, error) {
	raw, err := readRegularNoFollow(privatePath)
	if err != nil {
		return Key{}, nil, err
	}
	signer, err := ssh.ParsePrivateKey(raw)
	if err != nil {
		var pm *ssh.PassphraseMissingError
		if errors.As(err, &pm) {
			return Key{}, nil, errors.New("the key is protected by a passphrase")
		}
		return Key{}, nil, errors.New("the file is not a usable private key")
	}
	k := Key{PrivatePath: privatePath, PublicPath: privatePath + ".pub"}
	k.AuthorizedLine = authorizedLine(signer.PublicKey(), "")
	if pubRaw, err := readRegularNoFollow(k.PublicPath); err == nil {
		if pub, comment, _, _, err := ssh.ParseAuthorizedKey(pubRaw); err == nil &&
			string(pub.Marshal()) == string(signer.PublicKey().Marshal()) {
			k.Comment = comment
			k.AuthorizedLine = authorizedLine(pub, comment)
		}
	}
	return k, signer, nil
}

func readRegularNoFollow(path string) ([]byte, error) {
	f, err := openNoFollow(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 1<<20 {
		return nil, errors.New("not a regular file")
	}
	b := make([]byte, fi.Size())
	if _, err := io.ReadFull(f, b); err != nil {
		return nil, err
	}
	return b, nil
}

// regularState: 0 missing, 1 a regular file, 2 anything else (a link, a folder).
func regularState(p string) (int, error) {
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 2, err
	}
	if fi.Mode().IsRegular() {
		return 1, nil
	}
	return 2, nil
}

// publicOfPrivate returns the public key of a private key file, also of an
// encrypted one (OpenSSH keys keep the public half in the clear).
func publicOfPrivate(raw []byte) (ssh.PublicKey, bool) {
	signer, err := ssh.ParsePrivateKey(raw)
	if err == nil {
		return signer.PublicKey(), true
	}
	var pm *ssh.PassphraseMissingError
	if errors.As(err, &pm) && pm.PublicKey != nil {
		return pm.PublicKey, true
	}
	return nil, false
}

// RemoveKey deletes the two files, but only while they are still the key the
// program made: the .pub's comment equals k.Comment and the private file holds
// the key the .pub names. Otherwise nothing is removed and the error is
// ErrChanged. If the private file is gone the .pub goes when its comment
// matches; if the .pub is gone the private file goes when its public key is the
// one in k.AuthorizedLine; if both are gone it is not an error.
func RemoveKey(k Key) error {
	ps, err := regularState(k.PrivatePath)
	if err != nil {
		return err
	}
	us, err := regularState(k.PublicPath)
	if err != nil {
		return err
	}
	if ps == 2 || us == 2 {
		return ErrChanged
	}
	var pubKey ssh.PublicKey
	if us == 1 {
		raw, err := readRegularNoFollow(k.PublicPath)
		if err != nil {
			return ErrChanged
		}
		pk, comment, _, _, err := ssh.ParseAuthorizedKey(raw)
		if err != nil || comment != k.Comment {
			return ErrChanged
		}
		pubKey = pk
	} else if k.AuthorizedLine != "" {
		if pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k.AuthorizedLine)); err == nil {
			pubKey = pk
		}
	}
	if ps == 1 {
		raw, err := readRegularNoFollow(k.PrivatePath)
		if err != nil {
			return ErrChanged
		}
		got, ok := publicOfPrivate(raw)
		if !ok || pubKey == nil || !bytes.Equal(got.Marshal(), pubKey.Marshal()) {
			return ErrChanged
		}
	}
	var first error
	for _, p := range []string{k.PrivatePath, k.PublicPath} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) && first == nil {
			first = err
		}
	}
	return first
}

// DeleteCopyIfSame deletes the dated copy when it is a plain file and the file
// at path now equals it byte for byte. It reports whether it deleted; a missing
// file, a link or a difference leaves the copy where it is.
func DeleteCopyIfSame(path, copyPath string) (bool, error) {
	for _, p := range []string{path, copyPath} {
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return false, nil
		}
	}
	a, err := os.ReadFile(path)
	if err != nil {
		return false, nil
	}
	b, err := os.ReadFile(copyPath)
	if err != nil || !bytes.Equal(a, b) {
		return false, nil
	}
	if err := os.Remove(copyPath); err != nil {
		return false, err
	}
	return true, nil
}
