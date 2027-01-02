# quote-index Specification

## Purpose

When a judge backs up a point by quoting the work, it no longer copies text or counts lines. It asks Form 31 for the pieces of a file, such as a function, a statement, a heading or a paragraph, and names the pieces it means. Form 31 finds those pieces again with the same code and records their exact text and lines. A judge that is right is no longer thrown out because it miscounted a line, and a project can teach Form 31 to split any kind of file by adding a parser for it.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Requirements

### Requirement: [QIX-001] A parser is a WebAssembly module
Form 31 SHALL index a file by running a parser, a WASI preview 1 command module, with the file's bytes on standard input and no arguments, environment, files or network, a fixed clock and random source, at most 256 MiB of memory and one minute. It SHALL write `{"units":[...]}`, each unit with a `name`, `start` and `end` byte offsets and its own `units`, children inside their parent and siblings in order; anything else SHALL make the file one that cannot be indexed.

#### Scenario: The same file twice
- **WHEN** a parser indexes the same bytes twice
- **THEN** both indexes are the same

#### Scenario: A module that misbehaves
- **WHEN** a test module exits with status 1, writes text that is not JSON, gives a child outside its parent, or runs past its time, a minute unless a test sets it
- **THEN** the file cannot be indexed, and the error says why

### Requirement: [QIX-002] Form 31's own parsers
Form 31 SHALL ship three committed parser modules built from its own source: `go`, with a file's declarations, then a function's statements, then those in a block statement; `markdown`, with the headings, each holding what follows up to the next heading of its level or higher, then the blocks, then a list's items; and `lines`, with the runs of lines that are not blank, then each line. A test SHALL fail when a committed module is not what its build gives.

#### Scenario: A Go function
- **WHEN** the `go` parser indexes a file with a function `changedPaths` whose body has an `if` statement holding a `return`
- **THEN** a unit `changedPaths` spans the function from `func` to its closing brace, and its second unit holds the `return` as its first unit

#### Scenario: A Markdown heading
- **WHEN** the `markdown` parser indexes `## A` followed by a paragraph and a list of two items
- **THEN** a unit `A` holds a paragraph and a list, and the list holds two units

#### Scenario: The built modules
- **WHEN** the test builds each parser and compares it with the committed module
- **THEN** they are the same

### Requirement: [QIX-003] The configuration chooses the parser
The project section's `quote_parsers` SHALL map path globs to parser modules, the first matching glob choosing; after them `*.go` SHALL choose `go`, `*.md` `markdown`, and any other file `lines`. A project's module SHALL be a path that the project's protected paths cover, read from the plan's base commit; the configuration SHALL be refused when it names another path, and a module that the base commit does not hold SHALL make every file it would index one that cannot be indexed.

#### Scenario: A project's parser
- **WHEN** the configuration maps `*.sql` to `.form31/parsers/sql.wasm`, which the base commit holds
- **THEN** a quote of `db/a.sql` is resolved with that module, and the quote records its SHA-256

#### Scenario: A parser in the judged tree
- **WHEN** the judged tree changes `.form31/parsers/sql.wasm`
- **THEN** the runner and `form31-quote` still use the module of the base commit

#### Scenario: A module outside the protected paths
- **WHEN** the configuration maps a glob to `tools/sql.wasm`, which no protected path covers
- **THEN** form31 refuses the configuration and names the path

### Requirement: [QIX-004] Unit IDs
A unit's ID SHALL be, from the top down, joined with `/`, each unit's name when the parser gives one that is not empty, holds no `/` and no sibling has, and otherwise its position among its siblings, counted from 1. A unit's lines SHALL be those that its first and last byte are on.

#### Scenario: A name and positions
- **WHEN** the `go` parser indexes a function `f` whose second statement is an `if` holding one statement
- **THEN** that statement's ID is `f/2/1`

#### Scenario: Names that are not unique
- **WHEN** a Markdown file has two headings `## Notes` at the same level
- **THEN** they are units `1` and `2` by position, not `Notes`

### Requirement: [QIX-005] Every judge may run `form31-quote`
The runner SHALL put a program `form31-quote` first on the `PATH` of every agent run that is a judge or a side of an arbitration, and the kernel SHALL add `form31-quote index` and `form31-quote show` to the commands of the grant of every such run, whatever the project's configuration grants.

#### Scenario: A plan review's grant
- **WHEN** the kernel asks for a run of plan review whose project grants judges no command
- **THEN** the run's commands hold `form31-quote index` and `form31-quote show`

### Requirement: [QIX-007] What `form31-quote` prints
`form31-quote index <path>` SHALL print the units of a file of the workspace as a tree, each with its ID, its line range and its first line, and `form31-quote show <path> <unit>` the text of a unit; `--handoff` in place of the path SHALL name the run's handoff document. Both SHALL use the parsers that the runner uses (QIX-003), and exit with status 1 and the reason for a file that cannot be indexed or a unit that does not resolve.

#### Scenario: The index of a file
- **WHEN** a judge runs `form31-quote index cmd/f31/trees.go` and `form31-quote show cmd/f31/trees.go changedPaths/2`
- **THEN** the first prints the units of the file with their IDs and lines, and the second the text of the unit

#### Scenario: A unit that does not resolve
- **WHEN** a judge runs `form31-quote show go.mod nothing`
- **THEN** it exits with status 1 and says that the file has no unit `nothing`

### Requirement: [QIX-006] The handoff document is a file
For a run whose document has a handoff document, the runner SHALL write the document's Markdown as a read-only file beside the workspace, which `form31-quote --handoff` and the runner's check index with the `markdown` parser.

#### Scenario: A refinement check
- **WHEN** the refinement check runs `form31-quote index --handoff`
- **THEN** it prints the units of the handoff document, its `Epic narrative` and `Background` headings among them
