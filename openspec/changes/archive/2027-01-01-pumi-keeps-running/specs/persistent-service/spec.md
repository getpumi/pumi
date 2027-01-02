<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A person starts Pumi once and it stays running in the background, for every project they give it. After a crash or a restart of the computer it comes back and continues the work it was doing.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-30.

## ADDED Requirements

### Requirement: [SVC-001] One service runs every project it is given
`pumi start` SHALL run the Pumi service in the foreground until it is stopped. The service SHALL keep the projects it is given in its own data directory, `$XDG_STATE_HOME/pumi`, or `~/.local/state/pumi` without it, and run each one in its process as `pumi run` runs a clone: the control plane on the clone's log, the kernel, the model gateway and the runner, with the project's configuration file and environment (SVC-004). When it starts, it SHALL start every project it keeps.

#### Scenario: Two projects at once
- **WHEN** a person adds two projects, each a clone with its configuration file, to a running service, and adds a plan to each
- **THEN** both plans run at the same time in the service's one process

#### Scenario: The projects are kept
- **WHEN** the service with two projects is stopped and `pumi start` runs again
- **THEN** both projects run again, with no project added again

#### Scenario: A stop ends every project
- **WHEN** the service gets SIGTERM
- **THEN** every project's run stops as `pumi run` stops on Ctrl-C, each log is closed, and `pumi start` exits with status 0

### Requirement: [SVC-002] The router and the coordinator are kept apart
The service's process SHALL hold the router, which serves the service's API and checks the token, and the coordinator, which keeps and starts the projects (decision 0706). They SHALL be two components, `internal/router` and `internal/coordinator`, that do not import each other; the router SHALL reach the coordinator only through an interface that it declares, and only `cmd/pumi` SHALL wire them together.

#### Scenario: The import graph
- **WHEN** `make imports` checks the core module
- **THEN** neither `internal/router` nor `internal/coordinator` imports the other or any other component, and only `cmd/pumi` imports both

### Requirement: [SVC-003] A person adds and lists projects through the service
`pumi project add --config <file> [--name <name>] [<clone>]` SHALL give the service, through its API, the clone, by default that of the current directory, and its configuration file; the service SHALL keep it under its name, by default the one it has or the clone's directory name, and start it. The same clone added again SHALL replace its file and environment and start again; another clone under a name in use SHALL be refused. `pumi project list` SHALL print each project and whether it runs.

#### Scenario: A project is added
- **WHEN** a person runs `pumi project add --config pumi.txtpb` in a clone while the service runs
- **THEN** the command prints the project's name, `pumi project list` lists it as running, and a plan added to the clone with `pumi add` runs

#### Scenario: Added again
- **WHEN** the person runs the same `pumi project add` again after changing a variable that the configuration names
- **THEN** the project runs again with the new value, and the list still holds it once

#### Scenario: A name in use
- **WHEN** a person adds a second clone under a name that another clone has
- **THEN** the command fails and names the project that holds the name, and the list is unchanged

#### Scenario: No service runs
- **WHEN** a person runs `pumi project add` or `pumi project list` while no service runs
- **THEN** the command fails and says that no Pumi service runs and that `pumi start` or `pumi install` starts one

### Requirement: [SVC-004] Each project keeps its own environment
`pumi project add` SHALL send the service `PATH` and the variables that the configuration names, `forge.token_env` and the providers' API keys, from the terminal, refusing a missing one by name (decision 0762). The service SHALL write them to the project's file, which only they may read, and run the project with those that its configuration still names over its own environment. No value SHALL be printed, logged or put on a command line or in the unit; CST-002 and CST-003 still hold.

#### Scenario: The variables reach the project
- **WHEN** a project whose configuration has a forge section is added from a terminal whose `PATH` holds a directory with a tool and whose token variable is set, and the service was started with neither
- **THEN** the project's forge adapter gets the token and the project's check finds the tool, and no other process of the project gets the token

#### Scenario: A missing variable
- **WHEN** the terminal lacks `PATH` or the forge's token variable that the configuration names
- **THEN** `pumi project add` fails, names the variable, and the service keeps no project and no file for it

#### Scenario: Only the person reads it
- **WHEN** a project is added
- **THEN** its environment file has the mode 0600, its directories 0700, and no value of it is in the service's output, the command's output, any process's arguments or the systemd unit

### Requirement: [SVC-005] One project that cannot run does not stop the others
A project that cannot start, such as for a refused configuration or a held log, or whose run ends with an error, SHALL leave the service and the other projects running, and `pumi project list` and the service's output SHALL say why it does not run. After an error of its run or a held log it SHALL start again after 5 s, doubling per try up to 5 min, and 5 s again after a run of 10 min; the list SHALL show when. Otherwise it SHALL wait until it is added again or the service starts again.

#### Scenario: A refused configuration
- **WHEN** a service runs two projects and a third is added whose configuration names a model role that it neither lists nor defaults
- **THEN** the two keep running, `pumi project add` reports the refusal, and the list shows the third as not running with the refusal, and no time when it is tried again

#### Scenario: Tried again
- **WHEN** the person fixes the third project's configuration and adds it again
- **THEN** the list shows it as running

#### Scenario: Stopped with an error
- **WHEN** a running project's run ends with an error while the service runs two others
- **THEN** the two keep running, the list shows the project as not running with the error and the time 5 seconds later when it is tried again, and after that time it runs again

#### Scenario: It keeps stopping
- **WHEN** it ends with an error each time it starts again
- **THEN** the waits are 5 s, 10 s, 20 s, 40 s, 80 s, 160 s and then 5 minutes each, and after it has run for 10 minutes the next wait is 5 s again

### Requirement: [SVC-006] Today's commands still work on a clone the service runs
Every person command of `pumi`, such as `pumi status`, `pumi add` and `pumi approve`, SHALL work in a clone that the service runs as it works with `pumi run`, through the socket of the clone's log. The process that holds a clone's log SHALL record what it is and its process id beside the lock, and a process refused the lock SHALL name that holder: `pumi run` refused on a clone the service runs, and the service refused on a clone that `pumi run` holds (decision 0190).

#### Scenario: A person command
- **WHEN** the service runs a project and the person runs `pumi status` and `pumi add` in its clone
- **THEN** both reach the project's control plane through its socket, and the plan added runs in the service

#### Scenario: pumi run on a clone the service runs
- **WHEN** a person runs `pumi run` on a clone that the service runs
- **THEN** it fails and says that the Pumi service, with its process id, holds the clone's log

#### Scenario: The service on a clone pumi run holds
- **WHEN** a project is added whose clone `pumi run` holds
- **THEN** `pumi project list` shows the project as not running because `pumi run`, with its process id, holds the log, and when it is tried again, and once `pumi run` stops the project runs

### Requirement: [SVC-007] Only the person reaches the service
The service SHALL listen only on a loopback address, `127.0.0.1:7346` unless `--listen` gives another, and refuse to start on any other. With no token file it SHALL write a new random token to `token` in its data directory, readable only by the person, and keep it (decision 0763). Every call SHALL need that token, except a bare question whether the service runs, which answers nothing about projects. Clients SHALL reach `PUMI_SERVICE`, a loopback address, when it is set.

#### Scenario: A call with no token
- **WHEN** a client lists the projects with no token or with another one
- **THEN** the call fails with the code unauthenticated and the service changes nothing

#### Scenario: The question whether it runs
- **WHEN** a client asks whether the service runs, with no token
- **THEN** the answer says that it runs and holds no project, clone or count of projects

#### Scenario: Another address
- **WHEN** `pumi start --listen 0.0.0.0:7346` runs
- **THEN** it fails, says that the service listens only on the computer itself, and listens nowhere

#### Scenario: The token is kept
- **WHEN** the service is killed and started again
- **THEN** the token file holds the same token, has the mode 0600, and a client with it lists the projects

### Requirement: [SVC-008] An agent run that a stop of Pumi cut off runs again with no attempt
A lease that the control plane expires when it starts, because the process that held it ended (decision 0588), SHALL be marked so in its `lease.expired`. The kernel SHALL run an agent run in doubt for that reason again as today and mark that transition on in-doubt, which SHALL use no attempt, of the in-doubt attempts or of a gate, in the attempts fact and in `pumi report` (decision 0761). While Pumi stops, no lease SHALL expire. An invocation in doubt for another reason SHALL keep today's rules.

#### Scenario: A lost agent run
- **WHEN** the process that runs a plan's planning run ends with SIGKILL and Pumi starts again on the log
- **THEN** the lease's `lease.expired` says the process ended, the plan runs planning again as a new invocation, and the plan's in-doubt attempts and its gates' attempts are as they were before the lost run

#### Scenario: An agent slow to stop
- **WHEN** Pumi is stopped while an agent run is in progress, the agent takes longer to stop than its lease lasts, and Pumi starts again
- **THEN** the lease expires only at that start, marked as one whose process ended, and the run again uses no attempt

#### Scenario: A lease that ended while Pumi ran
- **WHEN** an agent run's lease expires while the control plane runs, because no runner renewed it
- **THEN** the `lease.expired` is not marked, and the run again uses an in-doubt attempt as today

#### Scenario: A crash that repeats
- **WHEN** a plan's hard cap is 2,500 tokens and Pumi is killed three times in a row during the same step's agent run of the plan, each run with 1,000 tokens recorded
- **THEN** the runs again after the first and the second are allowed and use no attempt, and the run again after the third, whose usage fact counts 3,000 tokens (running-spend SPD-003), is denied by the hard cap and the plan waits for a person

### Requirement: [SVC-009] A run in progress continues after a kill and after a restart
When the service is killed with SIGKILL, or the computer restarts, so that every process of the service ends, its temporary files are gone and `pumi start` runs again, every project SHALL run again and each plan whose run was in progress SHALL go on from its log without a person: a check or a lost agent run runs again, and a merge in doubt is asked of the forge adapter, as today.

#### Scenario: After a kill
- **WHEN** a plan's implementing run is in progress, the service's process alone is killed with SIGKILL, and `pumi start` runs again
- **THEN** the plan runs implementing again and goes on to the state it reaches with no kill, with no command of a person between the kill and that state

#### Scenario: After a restart
- **WHEN** a plan's implementing run is in progress, every process of the service and its adapters is killed with SIGKILL, its temporary work directory is removed, and `pumi start` runs again
- **THEN** the plan goes on the same way, with no command of a person

### Requirement: [SVC-010] One command installs the service
`pumi install` SHALL write the systemd user unit `pumi.service`, which runs the absolute path of the running pumi with `start`, restarts it after it fails and ends its other processes with it; reload, enable and start or restart it with `systemctl --user`; and turn lingering on with `loginctl enable-linger`, so that it starts with the computer. It SHALL print what it did. With no systemd user manager, or beside a running service that systemd does not run, it SHALL change nothing and say so.

#### Scenario: Installed
- **WHEN** a person runs `pumi install` where `systemctl --user` and `loginctl` work
- **THEN** the unit is in `$XDG_CONFIG_HOME/systemd/user`, or `~/.config/systemd/user` without it, and has `ExecStart=<absolute path> start`, `Restart=on-failure`, `RestartSec=5`, `KillMode=control-group` and `WantedBy=default.target`, systemctl was asked to reload, enable and start it, lingering was turned on, and the output says so and names `systemctl --user status pumi`

#### Scenario: Installed again
- **WHEN** the person runs `pumi install` again
- **THEN** the unit is written again, and systemctl is asked to enable it and to restart the service

#### Scenario: The data directory
- **WHEN** `XDG_STATE_HOME` is set in the terminal that runs `pumi install`
- **THEN** the unit sets the same value, so that the service keeps its data where the commands look for it

#### Scenario: Another service runs
- **WHEN** a `pumi start` of the person's own answers at the service's address
- **THEN** `pumi install` writes no unit, fails, and says to stop that `pumi start`

#### Scenario: Lingering refused
- **WHEN** `loginctl enable-linger` fails
- **THEN** the service is still installed, and the output says that it starts when the person signs in, not with the computer, and gives the command that turns lingering on

#### Scenario: No systemd user manager
- **WHEN** `systemctl --user` cannot reach a user manager
- **THEN** `pumi install` writes no unit, fails, and says that it needs systemd, and on WSL how systemd is turned on

### Requirement: [SVC-011] On WSL the command prints the Windows task
On WSL, `pumi install` SHALL also print the one Windows task that the person adds, a PowerShell command that starts the distribution at sign-in and keeps it running with no time limit and on battery, with what to expect: Pumi runs from the Windows sign-in on, not from the start of the computer, and stops when WSL is shut down, until the task runs again (decision 0756). Pumi SHALL change no Windows setting. Elsewhere it SHALL print no Windows task.

#### Scenario: On WSL
- **WHEN** a person runs `pumi install` in the WSL distribution `Ubuntu`
- **THEN** the output holds a `Register-ScheduledTask` command with a trigger at sign-in and no time limit that runs `wsl.exe -d Ubuntu` with a command that keeps running in a hidden window, and says that Pumi runs from the Windows sign-in, not from the start of the computer, and stops when WSL is shut down until the task runs again, and no Windows program was run

#### Scenario: Not on WSL
- **WHEN** a person runs `pumi install` on a Linux computer that is not WSL
- **THEN** the output holds no Windows task
