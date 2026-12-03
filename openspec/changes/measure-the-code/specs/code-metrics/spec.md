<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

A separate measuring tool reports how large and tangled the code is, and the project's limits are checked against that report.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## ADDED Requirements

### Requirement: [MTR-001] The metrics report format
The `api` module SHALL define the metrics report, `pumi.metrics.v1alpha1.Report`: the tree measured, the adapter's name and version, the files measured, relative to the workspace, sorted and each once, and for each metric its name, its largest value in the tree as a whole number, and where that value is. No field SHALL assume a language. An invocation document SHALL be able to name the report as its output message.

#### Scenario: The report is an output message
- **WHEN** the api module is asked for the output message `pumi.metrics.v1alpha1.Report`
- **THEN** it gives the message's type and the JSON Schema that `make generate` wrote for it

#### Scenario: Files of several languages
- **WHEN** a report lists the files `lib/b.rs` and `src/a.py` and the metrics `function.cyclomatic_complexity` with 4 at `src/a.py:3 f` and `function.parameters` with 2
- **THEN** it reads back from its protojson with the same tree, adapter, files and metrics

### Requirement: [MTR-002] The metrics adapter contract
A metrics adapter SHALL be a check program with the process contract of decision 0272: it reads one harness invocation, measures the files of its workspace that it can read, changes no file there, and writes a completed result whose output is a report for the input tree. The harness invocation SHALL carry no threshold: the adapter only measures, and Pumi compares.

#### Scenario: An adapter that keeps the contract
- **WHEN** the metrics conformance suite runs a fake metrics adapter that reports the input tree, its name and version, the files it says it measures and each of its metrics, and changes no file
- **THEN** every scenario of the suite passes

#### Scenario: No threshold reaches the adapter
- **WHEN** the kernel requests a measurement whose document holds the thresholds `function.parameters` 7
- **THEN** the harness invocation that the runner derives from the document holds no threshold

### Requirement: [MTR-003] A conformance suite for metrics adapters
The `conformance` module SHALL have a suite that a metrics adapter's tests run with the adapter's executable, sample files, the files among them it says it measures and the metrics it reports. It SHALL fail an adapter whose result is not a completed report of the required shape for the input tree, that changes a file of its workspace, or whose report's files are not exactly the files it says it measures. It SHALL assume no language.

#### Scenario: The report's shape
- **WHEN** a fake adapter's report names another tree, has no adapter version, lists a metric twice or leaves out a metric it says it reports
- **THEN** the scenario of the report's shape fails, and the scenario of the files passes

#### Scenario: A file changed
- **WHEN** a fake adapter writes a file in its workspace
- **THEN** the scenario of the unchanged workspace fails

#### Scenario: The files measured
- **WHEN** a fake adapter's report lists a file it did not say it measures, or leaves out one it did
- **THEN** the scenario of the files measured fails

### Requirement: [MTR-004] The level sets the metric thresholds
A profile, and the `settings` section of a configuration file with no lock, SHALL set the metrics the level checks, each by name with its threshold; a value over the threshold breaches it. pumi SHALL refuse a threshold below 0 or with no name. The public set's profile `default` SHALL check `function.cyclomatic_complexity` at 15 and `function.parameters` at 7, and its budgets gate SHALL warn.

#### Scenario: From the profile
- **WHEN** the lock chooses a profile whose thresholds are `function.parameters` 5
- **THEN** the level's thresholds are `function.parameters` 5

#### Scenario: From the settings section
- **WHEN** a configuration file with no lock sets the threshold `function.parameters` 5 in its `settings` section
- **THEN** the level's thresholds are `function.parameters` 5

#### Scenario: A threshold that cannot hold
- **WHEN** a profile sets the threshold `function.parameters` to -1, or a threshold with no name
- **THEN** pumi refuses the level, naming the threshold

#### Scenario: The default profile
- **WHEN** the lock chooses the public set's profile `default`
- **THEN** the level's thresholds are `function.cyclomatic_complexity` 15 and `function.parameters` 7, and the budgets gate's response is warn

### Requirement: [MTR-005] A level that checks metrics needs a metrics adapter
When the level sets a threshold and the workflow has a state that measures, pumi SHALL refuse the configuration when it starts, before it opens the log, unless `checks` names a program for the component `metrics`, with a message that says to name a metrics adapter or remove the thresholds. A level with no threshold SHALL need no such program.

#### Scenario: Thresholds with no adapter
- **WHEN** the level sets the threshold `function.parameters` 7, the workflow is the first workflow, and `checks` names no program for `metrics`
- **THEN** pumi refuses the configuration with a message that says to name a metrics adapter under `checks` for `metrics` or remove the thresholds

#### Scenario: No thresholds and no adapter
- **WHEN** the level sets no threshold, the workflow is the first workflow, and `checks` names no program for `metrics`
- **THEN** pumi accepts the configuration

### Requirement: [MTR-006] The run measures the plan's tree after the scope gate
The `budgets` and `archived-budgets` states of the first workflow SHALL each start the check program of the component `metrics` on the plan's tree, after the scope gate passed it. The kernel SHALL put the level's thresholds in that invocation's document, which the log records. With no threshold, the kernel SHALL request no measurement and SHALL decide the state's result transitions on entry, also after a restart.

#### Scenario: The measurement's document
- **WHEN** the level's thresholds are `function.cyclomatic_complexity` 15 and `function.parameters` 7, and the scope gate passes the plan's tree
- **THEN** the kernel requests a check of the component `metrics` with the plan's tree as its input tree and both thresholds in its document

#### Scenario: A level that checks no metric
- **WHEN** the level sets no threshold and the scope gate passes the plan's tree
- **THEN** the kernel requests no invocation in the budgets state and decides its result transitions, and the plan goes on to the DCO gate

#### Scenario: After a restart
- **WHEN** the kernel restarts after the plan entered the budgets state with no threshold set and before it decided
- **THEN** it decides the state's result transitions once

### Requirement: [MTR-007] Pumi computes the metrics over their thresholds
`budgets.breached` SHALL be, sorted, the names of the thresholds in the document of the plan's last measurement of the head tree whose report has a value over the threshold or leaves the metric out, for the report's tree and adapter version. It SHALL be missing when the plan has no measurement whose document's input tree and report's tree are the head tree, or when that report names no adapter version.

#### Scenario: Under every threshold
- **WHEN** the thresholds are `function.cyclomatic_complexity` 15 and `function.parameters` 7, and the report gives 15 and 7
- **THEN** `budgets.breached` is empty

#### Scenario: Over a threshold
- **WHEN** the same thresholds, and the report gives 16 and 3
- **THEN** `budgets.breached` holds `function.cyclomatic_complexity`

#### Scenario: A checked metric the report leaves out
- **WHEN** the same thresholds, and the report gives only `function.cyclomatic_complexity` 3 and an unchecked metric at 99
- **THEN** `budgets.breached` holds `function.parameters`

#### Scenario: No measurement of the tree
- **WHEN** the plan's only measurement is of another tree, or its report names another tree or no adapter version
- **THEN** `budgets.breached` is missing

### Requirement: [MTR-008] The budgets gate decides on the metrics over their thresholds
A policy of the public set SHALL pass the budgets gate when `budgets.breached` is empty or the level checks no metric. With a metric breached, the gate SHALL be denied under enforce, and SHALL pass with a warning under warn while the open warnings are under the cap. A person's override SHALL pass it, and approval required SHALL deny a tree nobody approved. A level that checks a metric SHALL deny a tree with no `budgets.breached`, also under warn.

#### Scenario: Under the thresholds
- **WHEN** the level checks metrics and `budgets.breached` is empty
- **THEN** the budgets gate passes, by the policy `gate.budgets`

#### Scenario: Over a threshold under enforce
- **WHEN** `budgets.breached` holds `function.parameters`, the response is enforce, and the gate has attempts left
- **THEN** the budgets gate is denied, and the plan goes back to implementing

#### Scenario: Warned
- **WHEN** `budgets.breached` holds `function.parameters`, the response is warn, and the open warnings are under the cap
- **THEN** the budgets gate passes, and a `warning.raised` names the budgets gate

#### Scenario: Overridden and approval required
- **WHEN** `budgets.breached` holds `function.parameters` and a person overrode the budgets gate for the tree, or the profile requires approval and nobody approved a tree with nothing breached
- **THEN** the gate passes with no warning, or is denied, in that order

#### Scenario: Not measured
- **WHEN** the level checks metrics, the response is warn, and `budgets.breached` is missing
- **THEN** the budgets gate is denied

#### Scenario: No metric checked
- **WHEN** the level checks no metric and the plan has no measurement
- **THEN** the budgets gate passes, by the policy `gate.budgets`

### Requirement: [MTR-009] The implementer is told which metrics are over
After the budgets gate denied the plan's tree, each implementing task SHALL have a section `## The budgets gate's findings` that lists each metric of the plan's last measurement that breached, with its value, its threshold and where the value is, or that the report left it out, until a later budgets decision for the plan allows. Any other task SHALL have no such section.

#### Scenario: The retry after a breach
- **WHEN** the report gave `function.parameters` 9 at `src/a.go:3 Run` over the threshold 7, the budgets gate denied the tree, and the plan goes back to implementing
- **THEN** the implementing task's section `## The budgets gate's findings` names `function.parameters`, 9, the threshold 7 and `src/a.go:3 Run`

#### Scenario: After the budgets gate passed
- **WHEN** a later measurement was under every threshold and the budgets gate passed
- **THEN** the next implementing task has no section `## The budgets gate's findings`

#### Scenario: After a restart
- **WHEN** the kernel restarts after the budgets gate denied the tree
- **THEN** the next implementing task has the section `## The budgets gate's findings`

### Requirement: [MTR-010] The same at both levels
MTR-008 SHALL hold for a run whose lock chooses the public set's profile `default` and whose configuration names a metrics program, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, as it stands on trunk, whose level checks no metric.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the report gives values under the thresholds and `function.parameters` 9
- **THEN** the budgets gate passes by `gate.budgets`, and then passes with a warning by `gate.warn`

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and the plan reaches the budgets gate with no measurement
- **THEN** the budgets gate passes by `gate.budgets`
