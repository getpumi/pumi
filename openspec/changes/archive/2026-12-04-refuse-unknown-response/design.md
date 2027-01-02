<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- **Where it comes from.** The code review of getpumi/pumi#215 (judge-from-another-maker) found that `policysets` reads an unknown `GateSettings.response` value as unset, which the control plane enforces. #215 refused only an unknown `other_maker` value, which failed open, and listed the `response` case as a proposed follow-up; Michael chose it as the change of the first full-workflow run of one of Pumi's own changes (own-repository-level OWN-005) on 2026-12-04.
- **What exists.** `internal/controlplane/policysets/policysets.go`: `validGate` refuses an `other_maker` value that is not in `policyv1alpha1.OtherMaker_name`, and `responseOf` maps `RESPONSE_WARN` and `RESPONSE_ENFORCE` and returns no response for any other value. The `response` setting is the warn-instead-of-stop capability's (WRN-001, `openspec/specs/gate-responses/spec.md`).
- **Not in scope.** Other enumerations of the configuration file or the workflow file.

## Rough definition of done

pumi refuses a level that gives a gate a response value it does not know, naming the gate and the value, and loads every level it loaded before.
