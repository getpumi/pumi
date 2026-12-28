<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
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

the code review epic (getpumi/pumi#384) is handed over in the website and its first plan is merged there; the instructions for Pumi's own builds describe the new way; the time runs waited for the person is compared with the runner fix epic's.
