---
# What this repository's standards ask a design of a change here to state,
# wherever the design is written. Each section names the rule that asks for it;
# leave out a section that does not apply, and delete these comments.
feature: <feature-slug>
status: draft            # draft | active | archived
---

# <Feature title>

## Drivers

The drivers the change reaches, which is its claim (ORCH-01), and what changes
for each. Where a driver re-implements a helper the others share under
`driver/`, why its platform differs.

## Defaults and overrides

Each default the design adds or changes, why it is the obvious choice
(GLOBAL-09), and what overrides it, used exclusively (GLOBAL-10). Each merge or
fallback, named, with what triggers it and how the user sees it (GLOBAL-10,
GLOBAL-11). Any verification on by default (GLOBAL-12). "None" when the design
adds or changes no default, override, merge or fallback.

## Security note

When the change alters the posture of a security boundary or changes the relay
(GLOBAL-06): the boundary, how its posture changes, and what the TEST-08 suite
should exercise.

## Bootstrap comparison

When the change alters the bootstrap model (BOOT-07): the current and proposed
model diagrams, a table with one row per invariant (BOOT-01 to BOOT-06:
current, proposed, what changes for each driver), and what the change gains
and what it costs. The human's review of the design accepts it explicitly.

## Rules

The rules the change relies on, the bootstrap invariants among them (BOOT-07),
and each rule it changes, by name, with its current and proposed wording.

## Tier-2 gaps

Each platform path whose tier-2 validation the change does not add, so the gap
is tracked (TEST-03).

## Breaks

On a program trunk only: each flag, subcommand or config key renamed or
removed without an alias, and the error that names its replacement (UX-03).
