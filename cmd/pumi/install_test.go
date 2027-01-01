// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The one fake of systemctl, loginctl, schtasks.exe and wsl.exe: the test binary
// started through a link of that name, which TestMain chooses by the program's
// name as it chooses pumi-quote. It records each call as a line of the file that
// fakeCalls names, "<program> <arguments>", and fails a call that starts with a
// line of fakeFail, which holds one prefix on each line.
const (
	fakeCalls = "PUMI_FAKE_CALLS"
	fakeFail  = "PUMI_FAKE_FAIL"
)

// fakePrograms are the programs that the fake stands for.
var fakePrograms = []string{"systemctl", "loginctl", "schtasks.exe", "wsl.exe"}

// fakeTool acts as one of fakePrograms when the test binary was started through
// a link of its name, and returns its exit status.
func fakeTool() (int, bool) {
	name := filepath.Base(os.Args[0])
	known := false
	for _, p := range fakePrograms {
		known = known || p == name
	}
	if !known {
		return 0, false
	}
	call := strings.Join(append([]string{name}, os.Args[1:]...), " ")
	if path := os.Getenv(fakeCalls); path != "" {
		if err := recordCall(path, call); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 9, true
		}
	}
	for _, prefix := range strings.Split(os.Getenv(fakeFail), "\n") {
		if prefix != "" && strings.HasPrefix(call, prefix) {
			fmt.Fprintf(os.Stderr, "the fake %s refuses the call %q\n", name, call)
			return 1, true
		}
	}
	return 0, true
}

// recordCall appends the call as a line to the file at path.
func recordCall(path, call string) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(filepath.Base(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = fmt.Fprintln(f, call)
	return err
}

// installFixture is the PATH of links to the fake, the file that records its
// calls and the environment of an install.
type installFixture struct {
	t     *testing.T
	home  string
	calls string
	env   environment
}

// newInstallFixture returns a fixture whose PATH holds only the links of the
// fake, with the calls that fail given by failing, and with the variables vars
// besides.
func newInstallFixture(t *testing.T, failing []string, vars ...string) *installFixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range fakePrograms {
		if err := os.Symlink(exe, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	f := &installFixture{t: t, home: filepath.Join(dir, "home"), calls: filepath.Join(dir, "calls")}
	if err := os.Mkdir(f.home, 0o750); err != nil {
		t.Fatal(err)
	}
	f.env = environment{vars: append([]string{
		// Without it each fake, the test binary built with -race, sleeps a second
		// when it exits.
		"GORACE=atexit_sleep_ms=0",
		"PATH=" + bin, "HOME=" + f.home, "XDG_CONFIG_HOME=" + filepath.Join(f.home, "config"),
		fakeCalls + "=" + f.calls, fakeFail + "=" + strings.Join(failing, "\n"),
	}, vars...)}
	return f
}

// install runs pumi install with the kernel release release and returns its
// output and error.
func (f *installFixture) install(release string) (string, error) {
	f.t.Helper()
	var out bytes.Buffer
	err := install(f.t.Context(), f.env, release, &out)
	return out.String(), err
}

// recorded returns the calls that the fake recorded, one for each line.
func (f *installFixture) recorded() []string {
	f.t.Helper()
	b, err := os.ReadFile(f.calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// unit returns the content of the unit that the install wrote, and whether it
// wrote one.
func (f *installFixture) unit() (string, bool) {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.home, "config", "systemd", "user", "pumi.service"))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b), true
}

// hasCall reports whether calls holds the call.
func hasCall(calls []string, call string) bool {
	for _, c := range calls {
		if c == call {
			return true
		}
	}
	return false
}

// Verifies: SVC-010
func TestInstallWritesTheUnitAndStartsIt(t *testing.T) {
	t.Parallel()
	for name, scenario := range map[string]func(*testing.T){
		"installed":              checkInstalled,
		"installed again":        checkInstalledAgain,
		"lingering refused":      checkLingeringRefused,
		"no user manager":        checkNoUserManager,
		"no user manager on WSL": checkNoUserManagerOnWSL,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			scenario(t)
		})
	}
}

// checkInstalled is the scenario Installed of SVC-010.
func checkInstalled(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := newInstallFixture(t, nil)
	out, err := f.install("6.1.0-generic")
	if err != nil {
		t.Fatalf("pumi install: %v\n%s", err, out)
	}
	unit, ok := f.unit()
	if !ok {
		t.Fatal("the install wrote no unit under XDG_CONFIG_HOME")
	}
	for _, want := range []string{"ExecStart=" + exe + " start\n", "Restart=on-failure\n", "RestartSec=5\n", "KillMode=control-group\n", "WantedBy=default.target\n"} {
		if !strings.Contains(unit, want) {
			t.Errorf("the unit lacks %q:\n%s", want, unit)
		}
	}
	if strings.Contains(unit, "Environment") || strings.Contains(unit, "TOKEN") {
		t.Errorf("the unit holds an environment:\n%s", unit)
	}
	calls := f.recorded()
	for _, want := range []string{"systemctl --user daemon-reload", "systemctl --user enable --now pumi.service", "loginctl enable-linger"} {
		if !hasCall(calls, want) {
			t.Errorf("the calls are %q, want %q", calls, want)
		}
	}
	if !strings.Contains(out, "systemctl --user status pumi") {
		t.Errorf("the output does not name `systemctl --user status pumi`:\n%s", out)
	}
}

// checkInstalledAgain is the scenario Installed again of SVC-010.
func checkInstalledAgain(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, nil)
	for _, which := range []string{"install", "install again"} {
		if out, err := f.install("6.1.0-generic"); err != nil {
			t.Fatalf("pumi %s: %v\n%s", which, err, out)
		}
	}
	if calls := f.recorded(); !hasCall(calls, "systemctl --user restart pumi.service") {
		t.Errorf("the calls are %q, want a restart", calls)
	}
}

// checkLingeringRefused is the scenario Lingering refused of SVC-010.
func checkLingeringRefused(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"loginctl enable-linger"})
	out, err := f.install("6.1.0-generic")
	if err != nil {
		t.Fatalf("pumi install with lingering refused: %v\n%s", err, out)
	}
	if _, ok := f.unit(); !ok {
		t.Error("the service is not installed")
	}
	for _, want := range []string{"when you sign in, not with the computer", "loginctl enable-linger"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not say %q:\n%s", want, out)
		}
	}
}

// checkNoUserManager is the scenario No systemd user manager of SVC-010.
func checkNoUserManager(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"systemctl --user"})
	out, err := f.install("6.1.0-generic")
	if err == nil || !strings.Contains(err.Error(), "systemd") {
		t.Fatalf("pumi install = %v, want an error that says that it needs systemd; output:\n%s", err, out)
	}
	if _, ok := f.unit(); ok {
		t.Error("the install wrote a unit with no user manager")
	}
	if strings.Contains(err.Error(), "wsl.conf") {
		t.Errorf("off WSL, the error mentions /etc/wsl.conf: %v", err)
	}
}

// checkNoUserManagerOnWSL is the same scenario on WSL.
func checkNoUserManagerOnWSL(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"systemctl --user"}, "WSL_DISTRO_NAME=Ubuntu")
	_, err := f.install("6.1.0-microsoft-standard-WSL2")
	if err == nil || !strings.Contains(err.Error(), "/etc/wsl.conf") {
		t.Fatalf("pumi install on WSL = %v, want an error that says that /etc/wsl.conf turns systemd on", err)
	}
}

// Verifies: SVC-011
func TestInstallPrintsTheWindowsTaskOnWSL(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t, nil, "WSL_DISTRO_NAME=Ubuntu")
	out, err := f.install("6.1.0-microsoft-standard-WSL2")
	if err != nil {
		t.Fatalf("pumi install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"schtasks.exe /Create", "/SC ONLOGON", "wsl.exe -d Ubuntu", "from the Windows sign-in on", "not from the start of the computer",
		"when WSL is shut down", "until the task runs again",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not hold %q:\n%s", want, out)
		}
	}
	for _, call := range f.recorded() {
		if strings.HasPrefix(call, "schtasks.exe") || strings.HasPrefix(call, "wsl.exe") {
			t.Errorf("the install ran the Windows program: %s", call)
		}
	}
	other := newInstallFixture(t, nil)
	out, err = other.install("6.1.0-generic")
	if err != nil {
		t.Fatalf("pumi install off WSL: %v\n%s", err, out)
	}
	if strings.Contains(out, "schtasks") || strings.Contains(out, "wsl.exe") {
		t.Errorf("off WSL, the output holds a Windows task:\n%s", out)
	}
}
