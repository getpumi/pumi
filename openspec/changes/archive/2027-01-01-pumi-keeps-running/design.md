<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

First slice of the v1 service foundation (0743, 0746, 0747), specified by components/service.md (0703 to 0717). Decisions of this grooming: 0750 to 0759.

- **In the epic.** The persistent service with the router and the coordinator in its process, their interfaces kept apart (0706); actions and read views (0704); the person's token (0715); the service's own storage (0710 to 0713); the website; notifications. The service and its storage are built before the website.
- **Not in the epic.** The interactive console; the runner as its own process, containers and several versions at once (0747); import and scheduled export (0714); Pumi installing its own adapters (0727); and the mockups' operations, access, profile, marketplace, enterprise and hotfix screens.
- **Commands.** Today's commands stay and become clients of the API. The person-facing logic of internal/cli moves behind the API. getpumi/pumi#254 (a person's action checks the state it was meant for) and #306 (reading the log in pages) are settled here, because the website and the commands act on one plan at the same time.
- **The project's code.** The service fetches the trunk from the project's repository on the forge into its own git repository; a project is registered once. A command may still send a local change (today's `pumi add --change`), as content and not as a path. The rule that only the forge adapter gets the forge's token (0513) holds.
- **A person's own edits.** A plan can wait for a change that only a person may make, such as to a protected path. The person makes it anywhere, GitHub's editor included, and names the pushed commit in the website, as `pumi answer --tree` takes a commit today.
- **Programs and tools.** The configuration names adapter programs by a path beside it, which a fetched tree does not hold. The service finds each program on the computer by the digest the configuration pins. The project's own tools must be installed on the computer, as today, and the service says which it cannot find.
- **Staying up.** One command installs a systemd user service that restarts after a crash and starts with the computer. A systemd service does not keep a WSL instance running (Microsoft's documentation, checked 2026-12-30), so on WSL the command prints the one Windows task to add. The kernel already continues from the log after a stop.
- **Website.** TypeScript, React, React Aria Components and the Connect client generated from the same schema, embedded in the pumi binary. It uses only the API. Tokens of brand/ui.md become CSS custom properties. The license check (0076), the SPDX check, the metrics and CI cover the new code; Node joins the devcontainer image. OFL for the font files is getpumi/pumi#95. Look and components: brand/ui.md. Screens: the mockups at https://claude.ai/artifact/LMyxqRkKrGbiRPfWa12afm, a guide and not a specification; work is organized by track.
- **Notifications.** Web Push from the service, for the computer's browser and the phone's. On a desktop the browser must be running; Android wakes it. The message says that a plan waits and names it, with no code or log text. The phone reaches the website through a private network that the person sets up, such as Tailscale Serve; Pumi documents it, accepts only addresses that the person allowed, and still asks for the token.
- **Access.** The service listens only on the computer itself. Every call needs the token, and calls from other web pages are refused.
- **Ready for remote (0745).** The main tests reach the service only over the network and share no files with it. The storage has a conformance suite that a later database must pass. Neither is the remote setup itself.
- **Old logs.** Not moved. Kept copies are read with `pumi report --log`; the service starts one new log per project.
- **Gate outcomes** stay the same for the same work (0748); the golden cases show it.
- **What stays in Claude threads.** Grooming, design decisions, the code review trial, and hand fixes.

## Rough definition of done

one command installs it; after a kill and after a restart, a run in progress continues without a person; on WSL the command prints the Windows task, with what to expect.

## Answers from Michael, 2026-12-30

Michael settled these before the build. They are decided: planning writes them into the requirements and does not ask about them or choose otherwise. Their records are decisions 0761 to 0763 in getpumi/design.

- **A step that a stop of Pumi cut off (0761).** When Pumi starts again and an agent run is in doubt because the Pumi process that ran it ended, the plan runs the step again. The lost run counts, for the hard caps and the gate budgets, the usage last recorded for it (`usage.recorded`, 0685), and the new run uses no attempt: neither the plan's in-doubt attempts nor its gate's. A lost run with no recorded usage, as on Codex, which passes none while it runs, still counts its whole budget. The hard caps still stop a crash that repeats. An invocation in doubt for another reason, such as a lease that ended while Pumi ran or a judge's result that is no verdict, keeps today's rules. This changes 0191, 0199 and 0201 and running-spend SPD-003 for this case.
- **Secrets and PATH of the background service (0762).** A systemd service does not get the variables of the person's terminal. When a person adds a project, Pumi copies PATH and the variables that the project's configuration names (`forge.token_env` and the providers' API keys) from the person's terminal into a file, one per project, that only the person can read, and the service reads them from there. A variable that is missing is refused by name. No value is printed, logged, put on a command line or written to the systemd unit, and which process gets each credential stays as checked-start CST-002 and CST-003 set it.
- **The token from this plan on (0763).** The service listens on the computer itself only and writes the person's token to a file only the person can read (0715). Every network call needs the token, except a bare question whether the service is running, which gives away nothing about projects. This plan adds only the calls it needs, such as adding and listing projects. The actions and read views of the API, the commands as its clients and the refusal of calls from other web pages are getpumi/pumi#391.

## Michael's answer to the implementing run, 2026-12-30

The implementing run stopped because three lost runs of 1,000 tokens each never pass a hard cap of 3,000: the usage fact is the usage of one invocation, and `invariant.caps` forbids only usage over a cap. Michael chose the narrowest reading (option (a)), and decided two more points:

- **A crash that repeats.** An agent run that a stop of Pumi cut off counts in its usage fact its own usage (the last recorded one, or its whole budget with none) plus that of the lost runs directly before it in an unbroken row: runs of the same step of the same plan that a stop of Pumi also cut off and that were run again. A run of the step that ends with a result ends the row. Every other run's usage, `invariant.caps`, every other gate and the golden cases stay as they are; the usage fact stays per invocation, and a plan-wide total is not part of this change. The test uses a cap of 2,500 tokens and three lost runs of 1,000 tokens each: the retries after the first and the second are allowed, and the one after the third is denied and the plan waits for a person.
- **A project that stops with an error.** This changes SVC-005. The service starts a project that was running and stopped with an error again by itself, after a wait of 5 seconds that doubles with each further try up to 5 minutes, and back to 5 seconds after the project has run for 10 minutes. `pumi project list` shows it as not running, with the reason and when it is tried again. A project that cannot start because its configuration is refused is not tried again: it waits until a person adds it again or the service starts again. Neither stops the service or the other projects. The tests fire the waits through a seam of the coordinator and do not wait them out.
- **Decided, and staying as the spec has them:** `pumi install` turns lingering on itself, the service listens at `127.0.0.1:7346`, and the service writes a project's private file from what `pumi project add` sends it.

## Limits of this plan

- The project's record stays in the copy of the project, where it is today, until getpumi/pumi#390 moves it. In this plan a person gives Pumi a project by naming a copy on the computer and its configuration file. That is a step on the way and not the final form of adding a project (0755).
- `pumi run` and today's commands keep working as they do, also on a copy that the service serves, because the later plans of the epic are built with them. The log's lock still lets one process at a time hold a project's log (0190), and the person is told which one holds it.
- One project that cannot start, such as one with a refused configuration, does not stop the others, and the person can see why it does not run.

## Facts checked for this plan, 2026-12-30 at getpumi/pumi 3c20aa6

- `runEmbedded` in `cmd/pumi/embedded.go` runs one clone in one process: the control plane, the kernel, the gateway and the runner. It takes the clone's directory and an environment as parameters. It expires the leases of the last process when it starts (0588), and the kernel then recovers each invocation in doubt.
- An agent run in doubt runs again as a new invocation from the plan's last result tree, so the work of the lost run is gone. A check in doubt runs again. A merge in doubt asks the forge adapter. This plan does not change those rules.
- `invocationUsage` in `internal/controlplane/projections/projections.go` counts the whole budget of a run in doubt. In `.pumi/pumi.txtpb` that is 90 million of a plan's 100 million tokens, so one lost run usually takes a plan over its hard cap, and the plan then waits for a person. `in_doubt_max_attempts` is 2 in both policy sets and also counts failed runs (0237).
- Microsoft's documentation says "systemd services will NOT keep your WSL instance alive" (https://learn.microsoft.com/windows/wsl/systemd). So on WSL the person needs one Windows task that starts WSL at sign-in and keeps it running. What to expect, which the command says: Pumi runs from the Windows sign-in on, not from the start of the computer, and it stops when WSL is shut down, until the task runs again.
- A systemd user service starts at boot only for a user whose lingering is on (`loginctl enable-linger`); without it, it starts when the user signs in.

## Tests and tools of this plan

- The tests run where there is no systemd user manager. They run the service as a process of their own, reach it over the network, kill it with SIGKILL and start it again, and use one fake of `systemctl` and `loginctl`. The building thread tries the real service on a computer with systemd under WSL, with a kill and a restart, before Michael approves.
- `.pumi/**` and `AGENTS.md` are protected paths. A new component package needs an entry in `.pumi/imports.json`, and AGENTS.md describes the layout and the commands. If the plan needs either edit, it lists it as a task for a person, with the exact text.

## Design text from getpumi/design at f5bd17d

Copied because the agents of the run cannot read getpumi/design. A decision's own number is its reference.

### components/service.md: One service, one API

- Pumi runs as a persistent service, locally and remotely, with one API in both places. `pumi start` starts it on the person's machine ([0703](https://github.com/getpumi/design/blob/main/decisions/0703-pumi-is-a-persistent-service-with-one-api.md)).
- The console, the local website, thin commands, scripts and third-party tools are equal clients of the API. The person-facing logic that lives in the CLI today moves behind it.
- Today's commands stay as clients of the API, and the interactive console comes after the MVP ([0752](https://github.com/getpumi/design/blob/main/decisions/0752-commands-stay-and-the-console-comes-after-the-mvp.md)).
- The website is a TypeScript app inside the `pumi` program that uses only the API ([0754](https://github.com/getpumi/design/blob/main/decisions/0754-website-is-a-typescript-app-with-react-and-react-aria.md)). It covers watching runs, everything that waits on the person, and handing over an epic ([0751](https://github.com/getpumi/design/blob/main/decisions/0751-website-covers-the-work-screens-and-epic-hand-over.md)).
- When a run waits, the service notifies the person's computer and phone, and the person can answer from either ([0753](https://github.com/getpumi/design/blob/main/decisions/0753-notifications-reach-the-computer-and-the-phone.md)).
- One command installs the service so that it starts again after a crash or a restart; on WSL it prints the one Windows task to add ([0756](https://github.com/getpumi/design/blob/main/decisions/0756-pumi-installs-its-own-restart.md)).
- Its main tests reach it only over the network and share no files with it, and its storage has a conformance suite ([0757](https://github.com/getpumi/design/blob/main/decisions/0757-tests-treat-the-service-as-remote.md)).
- The API takes content and trees, not paths on the caller's disk, and every call is authenticated, also locally.
- Writes are actions: each is one Cedar action that the service decides and appends to the log. Reads are views projected from the log, with get, list and watch ([0704](https://github.com/getpumi/design/blob/main/decisions/0704-the-person-facing-api-is-actions-and-read-views.md)).

### components/service.md: Versions, the router and the coordinator

- Each kernel version runs as its own service. The kernel, its API, its storage and its projections are versioned together ([0705](https://github.com/getpumi/design/blob/main/decisions/0705-one-service-per-kernel-version.md)).
- A router in front checks identity, serves the clients' API and sends each call to the service that owns the plan or project. It holds no state, can run in several copies and can run outside Pumi's machine ([0706](https://github.com/getpumi/design/blob/main/decisions/0706-a-router-in-front-and-a-coordinator-behind.md)).
- A coordinator behind holds the machine-wide limits, the runner pool, container leases and the map from plan to version. It holds no workflow logic and its state can be rebuilt; while it is down, runs in progress go on and new runs wait. Routers keep a copy of the map that the coordinator invalidates.
- The router's API, the coordinator's interfaces and the runner protocol stay stable across versions. Each service also checks the caller's token.
- Locally, `pumi start` runs the router and the coordinator in one process with their interfaces kept apart, and starts the services that the projects need.

### Decision 0703. Pumi runs as a persistent service with one API, the same locally and remotely

#### Decision

- **A persistent service.** In v1, Pumi runs as a long-lived service on the person's machine as well as remotely, with one API in both places. `pumi start` starts it locally. The many commands that each start or reach `pumi run` today are replaced by calls to that API.
- **Equal clients.** The Pumi console, the local website, thin commands, scripts and third-party tools are all clients of the same API. None has a path that the others lack.
- **The logic moves behind the API.** The person-facing logic that lives in the CLI today moves into the service.
- **Content, not paths.** The API takes content and trees, not paths on the caller's disk, so a remote service and a local one take the same calls.
- **Authenticated even locally.** Every call is authenticated, also on the person's own machine.

#### Reasons

Remote mode was always meant to be a service. Making the local case the same service removes a second way of running Pumi, gives a website and a console the same footing as commands, and lets the local console and a hosted website show the same thing. A local HTTP API without authentication can be called by any web page the person opens.

Other options considered: an interactive session that replaces the commands and is not scriptable; keeping `pumi run` and its socket for local use.

#### Later changes

- The commands stay as clients of the API, and the console comes after the MVP ([0752](https://github.com/getpumi/design/blob/main/decisions/0752-commands-stay-and-the-console-comes-after-the-mvp.md)).

### Decision 0706. A router in front and a coordinator behind the versioned services

#### Decision

- **The router, in front,** checks identity, serves the API that clients see and sends each call to the service that owns the plan or project. It holds no state of its own, can run in several copies, and can run outside Pumi's machine.
- **The coordinator, behind,** holds the machine-wide limits, the runner pool, container leases and the map from plan to version. It holds no workflow logic, and its state can be rebuilt: after a restart, runners register again and leases renew or expire ([0666](https://github.com/getpumi/design/blob/main/decisions/0666-the-runner-renews-the-lease-from-claim-to-report.md)). While it is down, runs in progress go on ([0205](https://github.com/getpumi/design/blob/main/decisions/0205-runner-runs-on-while-the-control-plane-is-unreachable.md)) and new runs wait.
- **The map has one owner.** Routers keep a copy of the coordinator's map, which the coordinator invalidates when it changes.
- **Stable across versions:** the router's API, the coordinator's interfaces and the runner protocol.
- **Each service checks the caller's token too,** so a defect in the router cannot open a project by itself.
- **Locally,** `pumi start` runs the router and the coordinator in one process, with their interfaces kept apart, and starts the services that the projects need.

#### Reasons

With one service per version ([0705](https://github.com/getpumi/design/blob/main/decisions/0705-one-service-per-kernel-version.md)), something has to find the right service for a call and something has to enforce limits that span every project on the machine, such as how many runs go at once and how many containers use one subscription login. Splitting the two keeps the part that must be resilient small and lets the part that must be redundant hold no state. A hosted service needs the same front layer to route tenants to versions.

Other options considered: one component that both routes and coordinates.

### Decision 0750. The interface epic builds the service and its storage before the website

#### Decision

- The interface epic ([0747](https://github.com/getpumi/design/blob/main/decisions/0747-mvp-interface-epic-builds-the-service-storage-and-tokens.md)) builds the persistent service first, then the service's own storage and the API, and the website on top of them.
- No page is built on today's `pumi run` in between.

#### Reasons

Nothing that the website stands on moves after it is built. Michael chose this over the earlier website, although he wants the website as soon as possible ([0746](https://github.com/getpumi/design/blob/main/decisions/0746-interface-epic-before-the-gate-epic.md)).

Other options considered: the website first, on an API that today's `pumi run` serves, with the service and storage following under the same API (recommended by the grooming thread); a read-only page that reads today's log directly.

### Decision 0756. Pumi installs itself as a background service that restarts

#### Decision

- One command installs Pumi as a Linux background service, which starts again after a crash and with the computer, and continues the runs in progress.
- On WSL, the command prints the one Windows task that the person adds, so that WSL starts when they sign in. Pumi does not change Windows settings itself.

#### Reasons

Notifications ([0753](https://github.com/getpumi/design/blob/main/decisions/0753-notifications-reach-the-computer-and-the-phone.md)) reach the person only while Pumi runs. Microsoft's documentation says that systemd services do not keep a WSL instance running ([Microsoft](https://learn.microsoft.com/windows/wsl/systemd), checked on 2026-12-30).

Other options considered: the person runs `pumi start` after each restart; Pumi also creates the Windows task.

### Decision 0757. The interface epic's main tests treat the service as if it were remote

#### Decision

- The main tests of the interface epic reach the service only over the network and share no files with it.
- The storage port ([0710](https://github.com/getpumi/design/blob/main/decisions/0710-project-state-in-the-services-own-directory.md)) gets a conformance suite, which the later database must also pass.

#### Reasons

Michael wants little rework when the remote setup is added ([0745](https://github.com/getpumi/design/blob/main/decisions/0745-v1-is-for-solo-developers-and-accounts-for-remote.md)). A test that shares no files fails when something relies on a shared disk, which a review can miss. The event log already has a conformance suite of this kind.

Other options considered: also building a trial database storage now, which needs [#74](https://github.com/getpumi/design/issues/74) decided; design review only.

### Decision 0759. The interface epic has eight plans

#### Decision

1. Pumi keeps running.
2. Pumi keeps each project's record, and fetches its code.
3. Everything a person can do goes through one API, with a token.
4. Watch the work in a browser.
5. Answer and approve in the browser.
6. Start work in the browser.
7. Pumi tells the person when it needs them, on the computer and the phone.
8. Pumi's own work moves in.

Logs of earlier runs are not moved into the service; `pumi report --log` still reads their copies. Refinement may change the order ([0302](https://github.com/getpumi/design/blob/main/decisions/0302-refinement-in-pumi.md)).

#### Reasons

The order follows [0750](https://github.com/getpumi/design/blob/main/decisions/0750-service-and-storage-before-the-website.md): what the website stands on comes first. Watching comes before answering, so the website is useful before the epic is finished. The last plan proves the epic's finish line ([0758](https://github.com/getpumi/design/blob/main/decisions/0758-runs-move-to-the-website-and-grooming-stays-in-threads.md)).

Other options considered: none was raised; Michael approved the draft without changes.

### Decision 0710. A project's state lives in the service's own data directory, behind one storage port

#### Decision

- **Authoritative state.** Each project's event log, blobs and the git objects of its plans' trees live in the Pumi service's own data directory, not in the clone. The service reaches them through one storage port; a remote service puts a database behind the same port.
- **Derived state,** such as projections, read views and the knowledge base's index, may be cached on disk and can always be rebuilt from the log and the objects.
- **Other state stays where it is:** installed packages, subscription containers and API keys with the runner; the project's configuration and owned folders in the repository; attestation notes on the forge ([0526](https://github.com/getpumi/design/blob/main/decisions/0526-merge-decision-published-as-a-git-note.md)).

#### Reasons

The service takes content, not paths ([0703](https://github.com/getpumi/design/blob/main/decisions/0703-pumi-is-a-persistent-service-with-one-api.md)), and sends a run its tree as a git pack, so it needs an object store of its own. Keeping the log beside it gives a local service and a remote one the same shape, differing only in what is behind the port.

Other options considered: the clone's git directory, as in the MVP ([0157](https://github.com/getpumi/design/blob/main/decisions/0157-embedded-log-file-format.md)); a local database.

### Decision 0715. A person proves who they are to the service with a token

#### Decision

- Locally, `pumi start` writes a token to a file that only the person can read. The console and scripts send it with each call, and the website receives it through a one-time link.
- A remote service issues the same kind of token after the person signs in.
- The router and every service check it the same way ([0706](https://github.com/getpumi/design/blob/main/decisions/0706-a-router-in-front-and-a-coordinator-behind.md)).

#### Reasons

One kind of token, checked the same way everywhere, leaves only how it is issued to differ between local and remote. It needs no network and no forge account.

Other options considered: the operating system user, read from the Unix socket's peer credentials; signing in with the forge everywhere.

### Decision 0747. In the MVP, the interface epic builds the service with its own storage and tokens, and the runner stays inside it

#### Decision

- Beside the service, the router, the API, the console and the website of [0743](https://github.com/getpumi/design/blob/main/decisions/0743-the-interface-epic-is-the-first-slice-of-the-v1-foundation.md), the interface epic builds the service's own storage ([0710](https://github.com/getpumi/design/blob/main/decisions/0710-project-state-in-the-services-own-directory.md) to [0712](https://github.com/getpumi/design/blob/main/decisions/0712-the-storage-keeps-0157s-files.md)) and the person's token ([0715](https://github.com/getpumi/design/blob/main/decisions/0715-a-person-proves-who-they-are-with-a-token.md)). A project's state leaves the clone.
- The runner stays inside the service's process in the MVP. The separate runner, containers and several versions at once come after the MVP.
- The MVP therefore has a service and an interface, which [0099](https://github.com/getpumi/design/blob/main/decisions/0099-mvp-embedded-mode-only.md) left out. It still runs only on the person's own machine.

#### Reasons

The state moves before E13 creates ScaleWholesale's logs, so no project's logs have to be moved later. The API authenticates every call, also locally ([0703](https://github.com/getpumi/design/blob/main/decisions/0703-pumi-is-a-persistent-service-with-one-api.md)). The runner already reaches the control plane only through the runner protocol, so taking it out of the process later is contained.

Other options considered: only the parts that 0743 names, with the state in each clone until after the MVP; the separate runner in this epic too.

#### Later changes

- The console comes after the MVP, and today's commands stay as clients of the API ([0752](https://github.com/getpumi/design/blob/main/decisions/0752-commands-stay-and-the-console-comes-after-the-mvp.md)). The service fetches a project's code from the forge ([0755](https://github.com/getpumi/design/blob/main/decisions/0755-the-service-fetches-a-projects-code-from-the-forge.md)).
