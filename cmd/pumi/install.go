// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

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
)

// unitName is the name of the systemd user unit that pumi install writes
// (requirement SVC-010, decision 0756).
const unitName = "pumi.service"

// installer is what pumi install runs with: where it looks for systemctl and
// loginctl, its environment, and where it writes.
type installer struct {
	env environment
	out io.Writer
}

// run runs cmd, which the caller built with constant arguments (gosec G204), in
// pumi's environment, with the program found on the PATH of that environment,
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

// onWSL reports whether pumi runs on WSL: the distribution's name is set, or the
// kernel's release names Microsoft.
func onWSL(env environment, release string) bool {
	return env.getenv("WSL_DISTRO_NAME") != "" || strings.Contains(strings.ToLower(release), "microsoft")
}

// install writes the systemd user unit pumi.service, which runs the absolute
// path of this pumi with start, restarts it after it fails and ends its other
// processes with it, reloads, enables and starts or restarts it with systemctl
// --user, turns lingering on with loginctl, and prints what it did; on WSL it
// also prints the one Windows task that the person adds and what to expect
// (requirements SVC-010 and SVC-011, decision 0756). It changes nothing when no
// systemd user manager answers. It runs no Windows program: release is the
// kernel's release, which tells WSL.
func install(ctx context.Context, env environment, release string, out io.Writer) error {
	i := installer{env: env, out: out}
	wsl := onWSL(env, release)
	if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "show-environment")); err != nil {
		return noUserManager(wsl, reply)
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("pumi cannot tell where its program is: %w", err)
	}
	unit, err := unitPath(env)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(unit)
	installed := statErr == nil
	if err := writeUnit(unit, exe); err != nil {
		return err
	}
	if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "daemon-reload")); err != nil {
		return fmt.Errorf("systemctl --user daemon-reload failed: %w: %s", err, reply)
	}
	if installed {
		if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "restart", unitName)); err != nil {
			return fmt.Errorf("systemctl --user restart %s failed: %w: %s", unitName, err, reply)
		}
		_, _ = fmt.Fprintf(out, "pumi wrote %s again and restarted the service %s.\n", unit, unitName)
	} else {
		if reply, err := i.run(exec.CommandContext(ctx, "systemctl", "--user", "enable", "--now", unitName)); err != nil {
			return fmt.Errorf("systemctl --user enable --now %s failed: %w: %s", unitName, err, reply)
		}
		_, _ = fmt.Fprintf(out, "pumi wrote %s, enabled the service %s and started it.\n", unit, unitName)
	}
	if reply, err := i.run(exec.CommandContext(ctx, "loginctl", "enable-linger")); err != nil {
		_, _ = fmt.Fprintf(out, "The service starts when you sign in, not with the computer, because lingering is off: %v %s\n"+
			"Turn it on with `loginctl enable-linger`, which may need administrator rights on this computer.\n", err, reply)
	} else {
		_, _ = fmt.Fprintln(out, "Lingering is on, so the service starts with the computer.")
	}
	_, _ = fmt.Fprintln(out, "See the service with `systemctl --user status pumi`, and give it a project with `pumi project add`.")
	if wsl {
		printWindowsTask(out, env.getenv("WSL_DISTRO_NAME"))
	}
	return nil
}

// noUserManager returns the error of an install that found no systemd user
// manager, which says that pumi needs systemd, and on WSL how it is turned on.
func noUserManager(wsl bool, reply string) error {
	msg := "pumi install needs systemd and a user manager, and `systemctl --user` cannot reach one"
	if reply != "" {
		msg += " (" + reply + ")"
	}
	msg += "; pumi changed nothing"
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
			return "", errors.New("neither XDG_CONFIG_HOME nor HOME is set, so pumi cannot tell where the systemd user units are")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user", unitName), nil
}

// writeUnit writes the unit that runs exe with start. It holds no environment
// variable (requirement SVC-004). The 5 seconds between restarts keep the service
// under systemd's limit of 5 starts in 10 seconds, over which systemd gives it up.
func writeUnit(path, exe string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("opening %s: %w", dir, err)
	}
	defer func() { _ = root.Close() }()
	text := fmt.Sprintf(`# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: The Pumi Authors

[Unit]
Description=The Pumi service

[Service]
ExecStart=%s start
Restart=on-failure
RestartSec=5
KillMode=control-group

[Install]
WantedBy=default.target
`, unitExec(exe))
	if err := root.WriteFile(filepath.Base(path), []byte(text), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// unitExec returns exe as systemd's ExecStart takes it: quoted when it has a
// space.
func unitExec(exe string) string {
	if strings.ContainsAny(exe, " \t") {
		return `"` + strings.ReplaceAll(exe, `"`, `\"`) + `"`
	}
	return exe
}

// printWindowsTask prints the one Windows task that the person adds on WSL, so
// that WSL starts at the Windows sign-in and stays running, and what to expect
// (requirement SVC-011, decision 0756). Pumi runs no Windows program and changes
// no Windows setting.
func printWindowsTask(out io.Writer, distro string) {
	if distro == "" {
		distro = "<your distribution>"
	}
	_, _ = fmt.Fprintf(out, `
On WSL, a systemd service does not keep the WSL instance running (Microsoft's
documentation says so). Add this one task from a Windows terminal, so that WSL
starts when you sign in to Windows and keeps running; pumi changes no Windows
setting itself:

  schtasks.exe /Create /TN "Pumi" /SC ONLOGON /TR "wsl.exe -d %s -- sleep infinity" /F

What to expect:
- pumi runs from the Windows sign-in on, not from the start of the computer.
- pumi stops when WSL is shut down, such as by wsl.exe --shutdown or a restart of Windows, until the task runs again.
`, distro)
}
