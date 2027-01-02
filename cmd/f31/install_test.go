// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The one fake of systemctl, loginctl, powershell.exe and wsl.exe: the test binary
// started through a link of that name, which TestMain chooses by the program's
// name as it chooses form31-quote. It records each call as a line of the file that
// fakeCalls names, "<program> <arguments>", and fails a call that starts with a
// line of fakeFail, which holds one prefix on each line.
const (
	fakeCalls = "FORM31_FAKE_CALLS"
	fakeFail  = "FORM31_FAKE_FAIL"
)

// fakePrograms are the programs that the fake stands for.
var fakePrograms = []string{"systemctl", "loginctl", "powershell.exe", "wsl.exe"}

// fakeTool acts as one of fakePrograms when the test binary was started through
// a link of its name, and returns its exit status.
func fakeTool() (int, bool) {
	name := filepath.Base(os.Args[0])
	if !slices.Contains(fakePrograms, name) {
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
	// address is where the install asks whether a Form 31 service answers: by
	// default one where nothing listens.
	address string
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
	f := &installFixture{t: t, home: filepath.Join(dir, "home"), calls: filepath.Join(dir, "calls"), address: "127.0.0.1:1"}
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

// install runs f31 install with the kernel release release and returns its
// output and error.
func (f *installFixture) install(release string) (string, error) {
	f.t.Helper()
	var out bytes.Buffer
	err := install(f.t.Context(), f.env, release, f.address, &out)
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
	b, err := os.ReadFile(filepath.Join(f.home, "config", "systemd", "user", "form31.service"))
	if os.IsNotExist(err) {
		return "", false
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b), true
}

// Verifies: SVC-010
func TestInstall(t *testing.T) {
	t.Parallel()
	for name, scenario := range map[string]func(*testing.T){
		"installed":              checkInstalled,
		"installed again":        checkInstalledAgain,
		"after a failed install": checkInstalledAfterAFailure,
		"under the home":         checkInstalledUnderTheHome,
		"another service runs":   checkAnotherServiceRuns,
		"a relative data home":   checkRelativeState,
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
		t.Fatalf("f31 install: %v\n%s", err, out)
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
	for _, want := range []string{"systemctl --user daemon-reload", "systemctl --user enable --now form31.service", "loginctl enable-linger"} {
		if !slices.Contains(calls, want) {
			t.Errorf("the calls are %q, want %q", calls, want)
		}
	}
	if !strings.Contains(out, "systemctl --user status form31") {
		t.Errorf("the output does not name `systemctl --user status form31`:\n%s", out)
	}
}

// checkInstalledAgain is the scenario Installed again of SVC-010.
func checkInstalledAgain(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, nil)
	for _, which := range []string{"install", "install again"} {
		if out, err := f.install("6.1.0-generic"); err != nil {
			t.Fatalf("f31 %s: %v\n%s", which, err, out)
		}
	}
	if calls := f.recorded(); !slices.Contains(calls, "systemctl --user restart form31.service") {
		t.Errorf("the calls are %q, want a restart", calls)
	}
}

// checkInstalledAfterAFailure: an install after one that wrote the unit and
// failed to enable it enables it.
func checkInstalledAfterAFailure(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"systemctl --user enable"})
	if out, err := f.install("6.1.0-generic"); err == nil || !strings.Contains(err.Error(), "enable") {
		t.Fatalf("f31 install with enable refused = %v, want a failure that names it; output:\n%s", err, out)
	}
	before := len(f.recorded())
	f.env.vars = append(f.env.vars, fakeFail+"=")
	if out, err := f.install("6.1.0-generic"); err != nil {
		t.Fatalf("f31 install after the failure: %v\n%s", err, out)
	}
	if calls := f.recorded()[before:]; !slices.Contains(calls, "systemctl --user enable --now form31.service") {
		t.Errorf("the calls after the failed install are %q, want the unit enabled", calls)
	}
}

// checkInstalledUnderTheHome: without XDG_CONFIG_HOME the unit is under
// ~/.config, and the terminal's XDG_STATE_HOME is in the unit, so that the service
// and the commands use the same data. f31 install is run as a person runs it.
func checkInstalledUnderTheHome(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, nil, "XDG_CONFIG_HOME=", "XDG_STATE_HOME=/data/100% mine")
	var out bytes.Buffer
	if err := execute(t.Context(), f.env, t.TempDir(), []string{"install"}, &out, &out); err != nil {
		t.Fatalf("f31 install: %v\n%s", err, out.String())
	}
	unit := string(readFile(t, filepath.Join(f.home, ".config", "systemd", "user"), "form31.service"))
	if want := `Environment="XDG_STATE_HOME=/data/100%% mine"` + "\n"; !strings.Contains(unit, want) {
		t.Errorf("the unit lacks %q:\n%s", want, unit)
	}
}

// checkRelativeState: the service refuses a data directory that is not absolute,
// so the install does too.
func checkRelativeState(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, nil, "XDG_STATE_HOME=state")
	if _, err := f.install("6.1.0-generic"); err == nil || !strings.Contains(err.Error(), "XDG_STATE_HOME") {
		t.Errorf("f31 install with a relative XDG_STATE_HOME = %v, want a failure that names it", err)
	}
	if _, ok := f.unit(); ok {
		t.Error("the install wrote a unit")
	}
}

// checkAnotherServiceRuns: a service that systemd does not run keeps the
// installed one from listening, so the install changes nothing.
func checkAnotherServiceRuns(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"systemctl --user is-active"})
	f.address = httptestService(t)
	if _, err := f.install("6.1.0-generic"); err == nil || !strings.Contains(err.Error(), "f31 start") {
		t.Errorf("f31 install beside another service = %v, want a failure that names f31 start", err)
	}
	if _, ok := f.unit(); ok {
		t.Error("the install wrote a unit")
	}
	// It listens where FORM31_SERVICE says, not at the default address.
	elsewhere := newInstallFixture(t, []string{"systemctl --user is-active"}, "FORM31_SERVICE="+f.address)
	if _, err := elsewhere.install("6.1.0-generic"); err == nil || !strings.Contains(err.Error(), f.address) {
		t.Errorf("f31 install beside a service at FORM31_SERVICE = %v, want a failure that names %s", err, f.address)
	}
	// Also when systemd runs the service at the default address.
	elsewhere.env.vars = append(elsewhere.env.vars, fakeFail+"=")
	if _, err := elsewhere.install("6.1.0-generic"); err == nil || !strings.Contains(err.Error(), f.address) {
		t.Errorf("f31 install beside a second service at FORM31_SERVICE = %v, want a failure that names %s", err, f.address)
	}
	// The service that answers is the installed one.
	f.env.vars = append(f.env.vars, fakeFail+"=")
	if out, err := f.install("6.1.0-generic"); err != nil {
		t.Errorf("f31 install beside the installed service: %v\n%s", err, out)
	}
}

// Verifies: SVC-010
func TestAUnitHoldsAPathAsSystemdReadsIt(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/opt/form31": "/opt/form31", "/opt/my tools/form31": `"/opt/my tools/form31"`, "/opt/100%h/form31": "/opt/100%%h/form31",
	} {
		if got, err := unitWord(path); err != nil || got != want {
			t.Errorf("unitWord(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
	for _, path := range []string{`/opt/a"b`, "/opt/a'b", `/opt/a\b`, "/opt/$HOME", "/opt/a\nb"} {
		if got, err := unitWord(path); err == nil {
			t.Errorf("unitWord(%q) = %q, want a refusal", path, got)
		}
	}
}

// checkLingeringRefused is the scenario Lingering refused of SVC-010.
func checkLingeringRefused(t *testing.T) {
	t.Helper()
	f := newInstallFixture(t, []string{"loginctl enable-linger"})
	out, err := f.install("6.1.0-generic")
	if err != nil {
		t.Fatalf("f31 install with lingering refused: %v\n%s", err, out)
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
		t.Fatalf("f31 install = %v, want an error that says that it needs systemd; output:\n%s", err, out)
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
		t.Fatalf("f31 install on WSL = %v, want an error that says that /etc/wsl.conf turns systemd on", err)
	}
}

// Verifies: SVC-011
func TestInstallPrintsTheWindowsTaskOnWSL(t *testing.T) {
	t.Parallel()
	f := newInstallFixture(t, nil, "WSL_DISTRO_NAME=Ubuntu")
	out, err := f.install("6.1.0-microsoft-standard-WSL2")
	if err != nil {
		t.Fatalf("f31 install: %v\n%s", err, out)
	}
	for _, want := range []string{
		"Register-ScheduledTask", "New-ScheduledTaskTrigger -AtLogOn", "Start-Process wsl.exe -ArgumentList ''-d Ubuntu --exec sleep infinity'' -WindowStyle Hidden",
		"-ExecutionTimeLimit ([TimeSpan]::Zero)", "-DontStopIfGoingOnBatteries", "starts with WSL", "from the Windows sign-in on", "not from the start of the computer",
		"when WSL is shut down", "until the task runs again",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not hold %q:\n%s", want, out)
		}
	}
	for _, call := range f.recorded() {
		if strings.HasPrefix(call, "powershell.exe") || strings.HasPrefix(call, "wsl.exe") {
			t.Errorf("the install ran the Windows program: %s", call)
		}
	}
	if strings.Contains(out, "starts with the computer.") {
		t.Errorf("on WSL, the output says that the service starts with the computer:\n%s", out)
	}
	// The kernel's release alone tells WSL.
	unnamed := newInstallFixture(t, nil)
	if out, err := unnamed.install("6.1.0-microsoft-standard-WSL2"); err != nil || !strings.Contains(out, "-d <your distribution> --exec") {
		t.Errorf("f31 install on WSL with no distribution's name = %v, want the Windows task:\n%s", err, out)
	}
	other := newInstallFixture(t, nil)
	out, err = other.install("6.1.0-generic")
	if err != nil {
		t.Fatalf("f31 install off WSL: %v\n%s", err, out)
	}
	if strings.Contains(out, "ScheduledTask") || strings.Contains(out, "wsl.exe") {
		t.Errorf("off WSL, the output holds a Windows task:\n%s", out)
	}
}
