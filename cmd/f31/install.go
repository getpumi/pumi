// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"form31.dev/form31/internal/router"
)

// unitName is the name of the systemd user unit that f31 install writes
// (requirement SVC-010, decision 0756).
const unitName = "form31.service"

// installer runs the programs of f31 install, which it looks for on the PATH of
// env.
type installer struct {
	env environment
}

// run runs cmd, which the caller built with constant arguments (gosec G204), in
// f31's environment, with the program found on the PATH of that environment,
// and returns its output with its error.
func (i installer) run(cmd *exec.Cmd) (string, error) {
	path, err := lookPath(i.env, cmd.Args[0])
	if err != nil {
		return "", err
	}
	cmd.Path, cmd.Err = path, nil
	cmd.Env = i.env.vars
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	return strings.TrimSpace(out.String()), err
}

// lookPath finds the program name on the PATH of env.
func lookPath(env environment, name string) (string, error) {
	for _, dir := range filepath.SplitList(env.getenv("PATH")) {
		path := filepath.Join(dir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("%s: not found on the PATH", name)
}

// kernelRelease returns the release of the running kernel, which names
// "microsoft" on WSL, or "" when it cannot be read.
func kernelRelease() string {
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// onWSL reports whether f31 runs on WSL: the distribution's name is set, or the
// kernel's release names Microsoft.
func onWSL(env environment, release string) bool {
	return env.getenv("WSL_DISTRO_NAME") != "" || strings.Contains(strings.ToLower(release), "microsoft")
}

// install writes the systemd user unit form31.service, which runs the absolute
// path of this f31 with start, restarts it after it fails and ends its other
// processes with it, reloads, enables and starts or restarts it with systemctl
// --user, turns lingering on with loginctl, and prints what it did; on WSL it
// also prints the one Windows task that the person adds and what to expect
// (requirements SVC-010 and SVC-011, decision 0756). It changes nothing when no
// systemd user manager answers, and when a service that systemd does not run
// answers at address, where the installed one would fail to listen, or at
// FORM31_SERVICE, whose projects the installed one would not get. It runs no
// Windows program: release is the kernel's release, which tells WSL.
func install(ctx context.Context, env environment, release, address string, out io.Writer) error {
	i := installer{env: env}
	wsl := onWSL(env, release)
	if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "show-environment")); err != nil {
		return noUserManager(wsl, err, reply)
	}
	if _, err := dataDir(env); err != nil {
		return err
	}
	if at := i.otherService(ctx, address); at != "" {
		return fmt.Errorf("a Form 31 service that systemd does not run already answers at %s: stop that `f31 start` and run f31 install again; f31 changed nothing", at)
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("f31 cannot tell where its program is: %w", err)
	}
	unit, err := unitPath(env)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(unit)
	text, err := unitText(exe, env.getenv("XDG_STATE_HOME"))
	if err != nil {
		return err
	}
	if err := writeUnit(unit, text); err != nil {
		return err
	}
	if err := i.start(ctx, unit, statErr == nil, out); err != nil {
		return err
	}
	i.linger(ctx, wsl, out)
	_, _ = fmt.Fprintln(out, "See the service with `systemctl --user status form31`, and give it a project with `f31 project add`.")
	if wsl {
		printWindowsTask(out, env.getenv("WSL_DISTRO_NAME"))
	}
	return nil
}

// otherService returns where a service that systemd does not run answers, or ""
// when none does: at FORM31_SERVICE, or at address, the only one where the
// installed service listens.
func (i installer) otherService(ctx context.Context, address string) string {
	if at := i.env.getenv("FORM31_SERVICE"); at != "" && at != address && router.Runs(ctx, at) {
		return at
	}
	if router.Runs(ctx, address) && !i.active(ctx) {
		return address
	}
	return ""
}

// active reports whether systemd runs the service.
func (i installer) active(ctx context.Context) bool {
	_, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "is-active", unitName))
	return err == nil
}

// start makes systemd read the unit, enable it and start it, or restart it when
// it was installed before.
func (i installer) start(ctx context.Context, unit string, installed bool, out io.Writer) error {
	if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload")); err != nil {
		return fmt.Errorf("systemctl --user daemon-reload failed: %w: %s", err, reply)
	}
	// An earlier install may have failed before it enabled the unit, so each one
	// enables it.
	if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "enable", "--now", unitName)); err != nil {
		return fmt.Errorf("systemctl --user enable --now %s failed: %w: %s", unitName, err, reply)
	}
	if installed {
		if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "restart", unitName)); err != nil {
			return fmt.Errorf("systemctl --user restart %s failed: %w: %s", unitName, err, reply)
		}
		_, _ = fmt.Fprintf(out, "f31 wrote %s again, enabled the service %s and restarted it.\n", unit, unitName)
	} else {
		_, _ = fmt.Fprintf(out, "f31 wrote %s, enabled the service %s and started it.\n", unit, unitName)
	}
	return nil
}

// linger turns lingering on and prints with what the service starts.
func (i installer) linger(ctx context.Context, wsl bool, out io.Writer) {
	reply, err := i.run(exec.CommandContext(ctx, "loginctl", "enable-linger"))
	switch {
	case err != nil:
		_, _ = fmt.Fprintf(out, "The service starts when you sign in, not with the computer, because f31 could not turn lingering on: %v %s\n"+
			"Turn it on with `loginctl enable-linger`, which may need administrator rights on this computer.\n", err, reply)
	case wsl:
		_, _ = fmt.Fprintln(out, "Lingering is on, so the service starts with WSL.")
	default:
		_, _ = fmt.Fprintln(out, "Lingering is on, so the service starts with the computer.")
	}
}

// noUserManager returns the error of an install that found no systemd user
// manager, because of cause with the output reply. It says that f31 needs systemd,
// and on WSL how it is turned on.
func noUserManager(wsl bool, cause error, reply string) error {
	msg := fmt.Sprintf("f31 install needs systemd and a user manager, and `systemctl --user` cannot reach one (%s); f31 changed nothing",
		strings.TrimSpace(cause.Error()+" "+reply))
	if wsl {
		msg += ". On WSL, turn systemd on in /etc/wsl.conf with\n\n[boot]\nsystemd=true\n\nthen run `wsl.exe --shutdown` from Windows and start the distribution again"
	}
	return errors.New(msg)
}

// unitPath returns where the unit is written: under XDG_CONFIG_HOME, or
// ~/.config without it.
func unitPath(env environment) (string, error) {
	base := env.getenv("XDG_CONFIG_HOME")
	if base == "" {
		home := env.getenv("HOME")
		if home == "" {
			return "", errors.New("neither XDG_CONFIG_HOME nor HOME is set, so f31 cannot tell where the systemd user units are")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user", unitName), nil
}

// unitText returns the unit that runs exe with start. The 5 seconds between
// restarts keep the service under systemd's limit of 5 starts in 10 seconds, over
// which systemd gives it up. The unit holds no variable of a project (requirement
// SVC-004), only state, the terminal's XDG_STATE_HOME, when it is set, so that the
// service keeps its data where the person's commands look for it.
func unitText(exe, state string) (string, error) {
	program, err := unitWord(exe)
	if err != nil {
		return "", err
	}
	environment := ""
	if state != "" {
		word, err := unitWord("XDG_STATE_HOME=" + state)
		if err != nil {
			return "", err
		}
		environment = "Environment=" + word + "\n"
	}
	return fmt.Sprintf(`# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: The Form 31 Authors

[Unit]
Description=The Form 31 service

[Service]
%sExecStart=%s start
Restart=on-failure
RestartSec=5
KillMode=control-group

[Install]
WantedBy=default.target
`, environment, program), nil
}

// writeUnit writes text as the unit at path.
func writeUnit(path, text string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", dir, err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(filepath.Base(path), []byte(text), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// unitWord returns s as one word of a systemd unit: with each %, which starts a
// specifier, doubled, and quoted when it has a space. It refuses quotes,
// backslashes, dollar signs and control characters: systemd takes no quote or
// backslash in the path of a program, however it is written.
func unitWord(s string) (string, error) {
	if strings.ContainsAny(s, "\"'\\$") || strings.ContainsFunc(s, unicode.IsControl) {
		return "", fmt.Errorf("f31 cannot write %q into a systemd unit: use a path without quotes, backslashes, dollar signs and control characters", s)
	}
	s = strings.ReplaceAll(s, "%", "%%")
	if strings.Contains(s, " ") {
		return `"` + s + `"`, nil
	}
	return s, nil
}

// printWindowsTask prints the one Windows task that the person adds on WSL, so
// that WSL starts at the Windows sign-in and stays running, and what to expect
// (requirement SVC-011, decision 0756). The command is PowerShell's, because
// schtasks.exe cannot turn off the limit of 3 days after which Windows ends a
// task, nor keep a task running on battery. Start-Process starts wsl.exe hidden
// in a console of its own: Windows Terminal, as the default terminal, shows the
// console of a task's own PowerShell although it is given -WindowStyle Hidden,
// and a wsl.exe in that console ends when a person closes the window. Form 31 runs no Windows program and
// changes no Windows setting.
func printWindowsTask(out io.Writer, distro string) {
	if distro == "" {
		distro = "<your distribution>"
	}
	_, _ = fmt.Fprintf(out, `
On WSL, a systemd service does not keep the WSL instance running (Microsoft's
documentation says so). Add this one task, so that WSL starts when you sign in to
Windows and keeps running; f31 changes no Windows setting itself. In PowerShell
on Windows, run as administrator with your own account, paste this one line:

  Register-ScheduledTask -TaskName Form 31 -Force -Action (New-ScheduledTaskAction -Execute powershell.exe -Argument '-NoProfile -WindowStyle Hidden -Command "Start-Process wsl.exe -ArgumentList ''-d %s --exec sleep infinity'' -WindowStyle Hidden"') -Trigger (New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME) -Settings (New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries)

and then, to start it now instead of at the next sign-in:

  Start-ScheduledTask -TaskName Form 31

What to expect:
- a window may open for a moment when the task runs. Task Scheduler then shows the
  task as Ready, not as Running, while WSL keeps running.
- f31 runs from the Windows sign-in on, not from the start of the computer.
- form31 stops when WSL is shut down, such as by wsl.exe --shutdown or a restart of Windows, until the task runs again.
`, distro)
}
