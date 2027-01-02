<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->

## Background

Epic [getpumi/pumi#12](https://github.com/getpumi/pumi/issues/12). Decisions of this grooming: [0609](https://github.com/getpumi/design/blob/main/decisions/0609-shadow-mode-on-pumis-own-repository-is-a-second-profile.md) to [0618](https://github.com/getpumi/design/blob/main/decisions/0618-epic-metrics-add-stops-and-per-build-columns.md) (getpumi/design#240). Depends on E6 to E11, all closed. design #176 is answered by 0614; design #43 stays open for profiling before v1 (0616).

- **Shadow mode on Pumi's own repository (answer 1).** Own runs keep enforcing (0493) and Pumi keeps merging its own changes after Michael's approval with CI required (0507, 0575); CI and Michael still decide merges until the release (0065, 0347). Shadow mode means a second profile decided beside the real one and only recorded. 0066 step 1 gets a Later changes note.
- **The shadow profile (answer 2).** The lock may name one shadow profile from a pinned set, beside the profile in use (0411). Pumi's own lock names the public `default`. Shadow decisions are `decision.made` with `MODE_SHADOW`, which exists in api/proto/pumi/events/v1alpha1/plans.proto and nothing writes yet. A shadow decision never stops, warns, counts toward the warnings cap, or changes the merge decision and its `Pumi-Mode` (0529).
- **No extra work (answer 8).** A shadow decision uses only the facts the real run produced. One that needs a fact never produced is recorded as not evaluated, naming the fact. Shadow cannot show what would have happened after the paths diverge (profiles.md, Profiling approach).
- **Stops (answer 4).** A stop is each wait on a person, with its cause (a question, an approval, attempts used up, a cap, a failed run, in doubt) and how long it waited. Today `escalation.raised` holds only plan and question (api/proto/pumi/events/v1alpha1/people.proto), so escalations start recording their cause.
- **The report (answer 3).** `pumi report` prints per plan and per track the run metrics of 0061 (tokens, cost, wall time, attempts, gate outcomes, warnings, overrides, reverts), the stops, and each gate's outcome under both profiles, as text and as JSON. It can read a log copied out of its clone (answer 5).
- **Logs of own runs (answer 5, design #176).** Before a build thread removes its folder on GiantCompy, it copies the run's log to project files; closeouts run `pumi report` on the kept logs. A build kit step, not product code.
- **Epic metrics table (answer 10).** From E12 on, history/epic-metrics.md (0417) adds stops by cause and the highest and median run spend and hours of one build, from `pumi report`.
- **The own lock already names the shadow profile (0625).** E12.1 (#312, a485c0c) set `shadow_profile: "default"` and `shadow_profile_set: "public"` in `.pumi/pumi.lock.txtpb` as a task for a person (decision 0625). This change checks that setting instead of making it; it does not need a task for a person to set it again.
- **SHD-001 wording (Michael, 2026-12-12, on getpumi/pumi#315).** In the living spec `shadow-profile`, SHD-001's "the same checks as the profile in use" means the checks of the lock and of the profile's settings, not MTR-005. As merged in #317, a shadow profile that sets metric thresholds loads without a metrics adapter (`cmd/pumi/config.go` applies MTR-005 to the profile in use only), and its budgets decision is not evaluated for the metrics no unit gives (SHD-005). That behavior is right. If this change touches SHD-001, it can make the wording say so.
- **On main since the refinement.** E12.1 (#312, a485c0c) records shadow decisions as `decision.made` with `MODE_SHADOW`; E12.2 (#313, 05bc5f5) records each wait for a person with its cause and when it started and ended; E12.3 (#314, f59d21d) adds `pumi report`, which reads a copied log with `--log`; getpumi/pumi#324 (fdfd659) lets an implementer stop its run with a question or with what is left. This plan's own run is the first own run with all of them, and its `pumi report` is the evidence of the Done when.
- **Not in E12.** Critical path first (0021, 0189) comes after the MVP (answer 6). Tuning profiles from shadow data, design #43, stays open for profiling before v1; E12 only collects (answer 7). Telemetry export stays a rule only (0145).
- **Profiles compared.** Public `default` vs own `self-development` at d87cde8: token budget per gate 5M vs 100M, thresholds 15/7 warn vs 47/16 enforce, outside checks none vs 9 CI jobs, scope enforce vs warn, parallelism 3 vs 1, warnings cap 10 vs 20, 1 reviewer in both.

## Done when

Pumi's own lock names the public `default` as its shadow profile; the epic's last plan runs with it and its `pumi report` shows both profiles' decisions, its stops and its metrics; the build kit copies each build's log to project files before cleanup; the E12 closeout fills its epic metrics row, with the new columns, from `pumi report`.
