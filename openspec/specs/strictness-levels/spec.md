# strictness-levels Specification

## Purpose

A project picks a level of strictness from a pinned set of rules instead of a hand-written file, and the rules a change is judged by are the ones already on trunk.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [LVL-001] The public set in each release
Each release SHALL bundle the public policy set, named `public`, with a version, a digest, the policies of the settable gates that were in `api/policy/gates.cedar`, and the profile `default`. The control plane SHALL add no gate policy of its own: it SHALL decide with the core invariants, the core policies and then the policies of the pinned sets.

#### Scenario: The spec gate's policy comes from the public set
- **WHEN** a run pins the profile `default` of the public set and the spec adapter reports a plan's spec valid
- **THEN** the spec gate passes, and the decision names the policy `gate.spec` of the public set

#### Scenario: No pinned set
- **WHEN** the control plane is wired with no policy files besides the core invariants and the core policies
- **THEN** a decision of the spec gate denies, also for a valid spec

### Requirement: [LVL-002] The lock file
The configuration file SHALL name a lock file by its path relative to the root of the repository. The lock SHALL name the chosen profile and the set that holds it, and SHALL pin each set it uses by name, version and digest, and a project's own set also by its directory in the repository.

#### Scenario: A lock that pins the public set
- **WHEN** the lock pins the public set at the version and digest of the release and chooses its profile `default`
- **THEN** f31 run starts with the settings of `default` and the policies of the public set

### Requirement: [LVL-003] A set that does not match its pin
form31 SHALL refuse to start when a pinned set's version or digest differs from the lock, when the lock does not pin the public set, when the lock chooses a profile that its sets do not have, when a lock or set file does not parse, or when a set's policies do not validate against the Cedar schema. The refusal SHALL name the set and the version and digest that f31 found.

#### Scenario: A project set edited without its pin
- **WHEN** a file of the project's own set changes and the lock still pins the old digest
- **THEN** f31 run refuses to start, naming the set and the digest it computed

#### Scenario: A release with another public set
- **WHEN** the lock pins a version of the public set that the release does not bundle
- **THEN** f31 run refuses to start, naming the version and digest the release bundles

#### Scenario: A lock with no public set
- **WHEN** the lock pins only the project's own set
- **THEN** f31 run refuses to start, naming the public set and the version and digest the release bundles

#### Scenario: An unknown profile
- **WHEN** the lock chooses the profile `strict`, which none of its sets has
- **THEN** f31 run refuses to start, naming the profile

### Requirement: [LVL-004] Every setting from the pinned profile
A run whose configuration file names a lock SHALL take each profile setting it reads from the chosen profile: maxAttempts of each gate and of in-doubt, the reviewers and the usage budget of each gate, the warnings cap, the required outside checks and parallelism. f31 SHALL refuse a configuration file that names a lock and also has a `settings` section.

#### Scenario: Attempts and parallelism from the profile
- **WHEN** the chosen profile gives plan review 3 attempts and parallelism 2
- **THEN** a plan review that fails is retried until its third attempt, and two plans run at once

#### Scenario: Reviewers from the profile
- **WHEN** the chosen profile gives plan review 2 reviewers and one review passes the plan
- **THEN** the plan review gate denies

#### Scenario: A lock and a settings section
- **WHEN** the configuration file names a lock and has a `settings` section
- **THEN** form31 refuses the file, naming the `settings` section

### Requirement: [LVL-005] The rules on trunk
form31 SHALL read the lock and the files of the project's own sets from the commit of the trunk branch, when f31 run starts or when a person's command opens the log itself, and never from the working directory or a plan's tree. A lock or set file that the commit does not hold SHALL be a refusal.

#### Scenario: A working directory that differs from trunk
- **WHEN** the trunk's lock chooses a profile with 2 attempts for plan review and the working directory's copy chooses one with 5
- **THEN** the run uses 2 attempts for plan review

#### Scenario: A lock that is only in the working directory
- **WHEN** the configuration file names a lock that the working directory holds and the trunk's commit does not
- **THEN** f31 run refuses to start, naming the lock and the trunk

### Requirement: [LVL-006] A change that edits the rules is judged by the old ones
The decisions about a plan whose tree changes the lock, a set or a profile SHALL use the level read from trunk. Each `decision.made` SHALL record a policy set digest that covers the policy files and the lock that decided it.

#### Scenario: A plan that edits its own rules
- **WHEN** a plan's tree changes the profile that the trunk's lock chooses
- **THEN** each decision about the plan records the digest of the trunk's level and applies the trunk's settings

#### Scenario: Two levels give two digests
- **WHEN** two runs decide with the same policy files and locks that choose different profiles
- **THEN** their `decision.made` events record different policy set digests

### Requirement: [LVL-007] Loosening is judged at the current level
A change that loosens the level, such as one that raises a gate's attempts or chooses a profile with fewer reviewers, SHALL be judged by the level on trunk, gate by gate, until it is on trunk.

#### Scenario: A change that raises the attempts
- **WHEN** the trunk's profile gives plan review 1 attempt and a plan's tree raises it to 5
- **THEN** the plan's first failing plan review escalates without a retry

### Requirement: [LVL-008] Tightening is not held back
A change that tightens the level SHALL be judged by the level on trunk, not by the tighter level it brings, and SHALL need no step beyond the gates of that level. The first f31 run after the change is on trunk SHALL use the tighter level.

#### Scenario: A change that raises the reviewers
- **WHEN** the trunk's profile gives plan review 1 reviewer and a plan's tree raises it to 2, and one review passes the plan
- **THEN** the plan review gate passes the plan

#### Scenario: The tighter level after the change is on trunk
- **WHEN** the change that raises plan review to 2 reviewers is on trunk and f31 run starts again
- **THEN** a plan review with one passing review is denied

### Requirement: [LVL-009] A project's own set only tightens
A project's own set SHALL carry profiles and forbid policies only, and SHALL name the public set it uses by digest. f31 SHALL refuse a project set that has a permit policy, or that names a public set other than the one the lock pins.

#### Scenario: A project set with a permit
- **WHEN** the project's own set has a policy that permits the scope gate
- **THEN** f31 run refuses to start, naming the set and the policy

#### Scenario: A project set with a forbid
- **WHEN** the project's own set forbids the spec gate for plans of one project and the spec is valid
- **THEN** the spec gate denies, and the decision names the project set's policy

#### Scenario: A profile in the project's own set
- **WHEN** the lock chooses a profile of the project's own set
- **THEN** the run uses that profile's settings and the public set's policies

### Requirement: [LVL-010] A configuration file with no lock
form31 SHALL accept a configuration file that names no lock, read its `settings` section as before, and decide with the policies of the public set that the release bundles. Form 31's own configuration file names a lock (own-level OWN-001).

#### Scenario: A file with no lock
- **WHEN** form31 reads a configuration file that names no lock and whose `settings` section gives parallelism 2 and the spec gate 4 attempts
- **THEN** it reads the file, takes maxAttempts and parallelism from its `settings` section, and decides with the public set's policies and no lock

#### Scenario: Form 31's own configuration file
- **WHEN** form31 reads `.form31/form31.txtpb`, which names the lock `.form31/form31.lock.txtpb` and has no `settings` section
- **THEN** it does not read it as a file with no lock: it decides with the level that the lock chooses (own-level OWN-001)
