package imager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func env(goos, home string, vars map[string]string, look func(string) (string, error)) Env {
	return Env{GOOS: goos, Home: home, Getenv: func(k string) string { return vars[k] }, LookPath: look}
}

func envPF(goos, home, pf string) Env {
	e := env(goos, home, nil, nil)
	e.ProgramFiles = pf
	return e
}

// E7: the Program Files folder comes from the system's known folder, passed
// in as Env.ProgramFiles; the %ProgramFiles% variable is never consulted.
func TestE7ProgramFilesIsTheKnownFolderNotTheVariable(t *testing.T) {
	good := `D:\Programme\Raspberry Pi Ltd\Imager\rpi-imager.exe`
	evil := `C:\Evil\Raspberry Pi Ltd\Imager\rpi-imager.exe`
	withFiles(t, "", good, evil)
	e := env("windows", "", map[string]string{"ProgramFiles": `C:\Evil`}, nil)
	e.ProgramFiles = `D:\Programme`
	f, ok := Find(e)
	if !ok || f.Path != good {
		t.Fatalf("%+v %v", f, ok)
	}
	// the variable alone, with no known folder, is not used either
	e.ProgramFiles = ""
	if f, ok := Find(e); ok {
		t.Fatalf("used the variable: %+v", f)
	}
}

// withFiles makes fileExists and the registry answer from a fixed set.
func withFiles(t *testing.T, registry string, files ...string) {
	t.Helper()
	oldF, oldR := fileExists, registryAppPath
	t.Cleanup(func() { fileExists, registryAppPath = oldF, oldR })
	fileExists = func(p string, dirOK bool) bool {
		if strings.HasSuffix(p, ".app") && !dirOK {
			return false // a folder is only acceptable on macOS
		}
		for _, f := range files {
			if f == p {
				return true
			}
		}
		return false
	}
	registryAppPath = func() string { return registry }
}

func TestFindWindowsPrefersTheRegistry(t *testing.T) {
	reg := `D:\Tools\Imager\rpi-imager.exe`
	withFiles(t, reg, reg, `C:\Program Files\Raspberry Pi Ltd\Imager\rpi-imager.exe`)
	f, ok := Find(envPF("windows", `C:\Users\a`, `C:\Program Files`))
	if !ok || f.Path != reg {
		t.Fatalf("%+v %v", f, ok)
	}
}

func TestFindWindowsFallsBackToProgramFiles(t *testing.T) {
	std := `C:\Program Files\Raspberry Pi Ltd\Imager\rpi-imager.exe`
	withFiles(t, "", std)
	f, ok := Find(envPF("windows", "", `C:\Program Files`))
	if !ok || f.Path != std {
		t.Fatalf("%+v %v", f, ok)
	}
	// a registry entry that points at nothing is passed over
	withFiles(t, `E:\gone\rpi-imager.exe`, std)
	if f, ok := Find(envPF("windows", "", `C:\Program Files`)); !ok || f.Path != std {
		t.Fatalf("stale registry entry: %+v %v", f, ok)
	}
	// no known folder given: the usual place
	withFiles(t, "", std)
	if f, ok := Find(env("windows", "", nil, nil)); !ok || f.Path != std {
		t.Fatalf("no variable: %+v %v", f, ok)
	}
}

func TestFindWindowsMissing(t *testing.T) {
	withFiles(t, "")
	if _, ok := Find(env("windows", "", nil, nil)); ok {
		t.Fatal("found nothing, reported found")
	}
}

func TestFindWindowsIgnoresARegistryValueThatIsNotTheImager(t *testing.T) {
	// the key's default value is only trusted when it names rpi-imager.exe
	withFiles(t, `C:\Windows\System32\cmd.exe`, `C:\Windows\System32\cmd.exe`)
	if f, ok := Find(env("windows", "", nil, nil)); ok {
		t.Fatalf("took %q", f.Path)
	}
}

func TestFindMac(t *testing.T) {
	sys := "/Applications/Raspberry Pi Imager.app"
	user := "/Users/a/Applications/Raspberry Pi Imager.app"
	withFiles(t, "", user)
	f, ok := Find(env("darwin", "/Users/a", nil, nil))
	if !ok || f.Path != user {
		t.Fatalf("%+v %v", f, ok)
	}
	withFiles(t, "", sys, user)
	if f, _ := Find(env("darwin", "/Users/a", nil, nil)); f.Path != sys {
		t.Fatalf("system folder first: %q", f.Path)
	}
	withFiles(t, "")
	if _, ok := Find(env("darwin", "/Users/a", nil, nil)); ok {
		t.Fatal("found nothing, reported found")
	}
	// no home: only the system folder is looked in, never "/Applications" under ""
	withFiles(t, "", "/Applications/Raspberry Pi Imager.app")
	if f, ok := Find(env("darwin", "", nil, nil)); !ok || f.Path != sys {
		t.Fatalf("%+v %v", f, ok)
	}
}

func TestFindLinuxUsesTheSearchPath(t *testing.T) {
	look := func(n string) (string, error) {
		if n == "rpi-imager" {
			return "/usr/bin/rpi-imager", nil
		}
		return "", errors.New("no")
	}
	withFiles(t, "", "/usr/bin/rpi-imager")
	f, ok := Find(env("linux", "/home/a", nil, look))
	if !ok || f.Path != "/usr/bin/rpi-imager" {
		t.Fatalf("%+v %v", f, ok)
	}
	if _, ok := Find(env("linux", "/home/a", nil, func(string) (string, error) { return "", errors.New("no") })); ok {
		t.Fatal("found")
	}
	if _, ok := Find(env("linux", "/home/a", nil, nil)); ok {
		t.Fatal("nil LookPath must mean not found")
	}
}

func TestStartArgs(t *testing.T) {
	if got := startArgs("/tmp/l.json"); !reflect.DeepEqual(got, []string{"--repo", "/tmp/l.json", "--disable-telemetry"}) {
		t.Fatal(got)
	}
	if got := windowsArgs(`C:\Users\a b\state\haos-imager-list.json`); got != `--repo "C:\Users\a b\state\haos-imager-list.json" --disable-telemetry` {
		t.Fatal(got)
	}
}

func TestMacCommand(t *testing.T) {
	name, args := startCommand("darwin", Found{Path: "/Applications/Raspberry Pi Imager.app"}, "/Users/a b/state/l.json")
	want := []string{"-n", "-a", "/Applications/Raspberry Pi Imager.app", "--args", "--repo", "/Users/a b/state/l.json", "--disable-telemetry"}
	if name != "/usr/bin/open" || !reflect.DeepEqual(args, want) {
		t.Fatalf("%s %q", name, args)
	}
}

func TestLinuxCommand(t *testing.T) {
	name, args := startCommand("linux", Found{Path: "/usr/bin/rpi-imager"}, "/tmp/l.json")
	if name != "/usr/bin/rpi-imager" || !reflect.DeepEqual(args, []string{"--repo", "/tmp/l.json", "--disable-telemetry"}) {
		t.Fatalf("%s %q", name, args)
	}
}

func TestErrorCodeOneTwoTwoThreeIsDeclined(t *testing.T) {
	if err := mapStartError(syscall.Errno(1223)); !errors.Is(err, ErrDeclined) {
		t.Fatalf("1223 gave %v", err)
	}
	if err := mapStartError(fmt.Errorf("wrapped: %w", syscall.Errno(1223))); !errors.Is(err, ErrDeclined) {
		t.Fatalf("wrapped 1223 gave %v", err)
	}
	if err := mapStartError(syscall.Errno(740)); err == nil || errors.Is(err, ErrDeclined) {
		t.Fatalf("740 gave %v", err)
	}
	if err := mapStartError(nil); err != nil {
		t.Fatal(err)
	}
}

func TestCheckListPath(t *testing.T) {
	good := map[string]string{"linux": "/home/a/state/l.json", "darwin": "/Users/a b/l.json", "windows": `C:\Users\a b\l.json`}
	for goos, p := range good {
		if err := checkListPath(goos, p); err != nil {
			t.Errorf("%s %q: %v", goos, p, err)
		}
	}
	bad := [][2]string{
		{"linux", ""}, {"linux", "relative/l.json"}, {"linux", "file:///tmp/l.json"}, {"linux", "https://x/l.json"},
		{"linux", "/tmp/l.json\n--evil"}, {"windows", `C:\a"b\l.json`}, {"windows", "file:///C:/l.json"}, {"windows", `l.json`},
		{"windows", `\\server\share\l.json`},
	}
	for _, c := range bad {
		if err := checkListPath(c[0], c[1]); err == nil {
			t.Errorf("%s %q accepted", c[0], c[1])
		}
	}
}

func TestStartRefusesAMissingListFile(t *testing.T) {
	// the Imager exits without a word for a path that does not exist, so the
	// program checks first and nothing is started
	p := filepath.Join(t.TempDir(), "nope.json")
	err := Start(env("linux", "", nil, nil), Found{Path: "/bin/true"}, p)
	if err == nil || errors.Is(err, ErrDeclined) {
		t.Fatalf("err = %v", err)
	}
	if _, serr := os.Stat(p); serr == nil {
		t.Fatal("Start created the file")
	}
}

func TestIsImagerProcess(t *testing.T) {
	for _, n := range []string{"rpi-imager.exe", "RPI-IMAGER.EXE", "Rpi-Imager.exe"} {
		if !isImagerProcess(n) {
			t.Errorf("%q not recognised", n)
		}
	}
	for _, n := range []string{"", "rpi-imager", "rpi-imager-cli.cmd", "rpi-imager-callback-relay.exe", "notrpi-imager.exe", "plainhome-ai-connector.exe"} {
		if isImagerProcess(n) {
			t.Errorf("%q wrongly recognised", n)
		}
	}
}

func TestDownloadLinks(t *testing.T) {
	cases := map[string]string{
		"windows": "https://downloads.raspberrypi.com/imager/imager_latest.exe",
		"darwin":  "https://downloads.raspberrypi.com/imager/imager_latest.dmg",
		"linux":   "",
	}
	for goos, want := range cases {
		if got := DownloadURL(goos); got != want {
			t.Errorf("%s: %q", goos, got)
		}
	}
	if PageURL != "https://www.raspberrypi.com/software/" {
		t.Fatal(PageURL)
	}
}

func TestFindWindowsRegistryValueMustBeAPlainAbsoluteDrivePath(t *testing.T) {
	std := `C:\Program Files\Raspberry Pi Ltd\Imager\rpi-imager.exe`
	e := envPF("windows", "", `C:\Program Files`)
	for _, reg := range []string{
		`rpi-imager.exe`,
		`.\rpi-imager.exe`,
		`Imager\rpi-imager.exe`,
		`\\evil\share\rpi-imager.exe`,
		`\rpi-imager.exe`,
		`C:rpi-imager.exe`,
		`D:\a"b\rpi-imager.exe`,
		`"D:\Tools\rpi-imager.exe"`,
		`D:\Tools\rpi-imager.exe --evil`,
		`D:\Tools\rpi-imager.exe" --x "y`,
		`%ProgramFiles%\Imager\rpi-imager.exe`,
	} {
		// the file "exists" at the value as given, so only the rule can refuse it
		withFiles(t, reg, reg, std)
		f, ok := Find(e)
		if !ok || f.Path != std {
			t.Errorf("%q: took %+v %v, want the default path", reg, f, ok)
		}
	}
	for _, reg := range []string{`D:\Tools\Imager\RPI-IMAGER.EXE`, `D:/Tools/rpi-imager.exe`} {
		withFiles(t, reg, reg, std)
		if f, ok := Find(e); !ok || f.Path != reg {
			t.Errorf("%q: %+v %v", reg, f, ok)
		}
	}
}

func TestFindOnlyAMacBundleMayBeAFolder(t *testing.T) {
	// a Linux search path result that is a folder is not a program
	withFiles(t, "", "/opt/bundle.app")
	look := func(string) (string, error) { return "/opt/bundle.app", nil }
	if f, ok := Find(env("linux", "", nil, look)); ok {
		t.Fatalf("took %+v", f)
	}
	// the bundle on macOS is accepted (the stub says folders are fine there)
	b := "/Applications/Raspberry Pi Imager.app"
	withFiles(t, "", b)
	if f, ok := Find(env("darwin", "", nil, nil)); !ok || f.Path != b {
		t.Fatalf("%+v %v", f, ok)
	}
}

func TestRealFileExistsIsAStrictAboutFolders(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !fileExists(file, false) || !fileExists(file, true) {
		t.Error("a regular file must count")
	}
	if fileExists(dir, false) {
		t.Error("a folder counted where only files may")
	}
	if !fileExists(dir, true) {
		t.Error("a folder must count for a macOS bundle")
	}
	if fileExists(filepath.Join(dir, "none"), true) {
		t.Error("a missing path counted")
	}
}

// E4: a first start waits for the person's answer to macOS's question.
func TestE4MacOpenTimeoutIsNinetySeconds(t *testing.T) {
	if macOpenTimeout.Seconds() != 90 {
		t.Fatalf("macOpenTimeout = %v", macOpenTimeout)
	}
}
