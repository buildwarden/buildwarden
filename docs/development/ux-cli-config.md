# UX / CLI / Configuration Standards

Cross-cutting standards for the user-facing surface shared by all three binaries:
command-line ergonomics, output, and configuration. These serve both human
developers and AI agents driving the tools.

See [`README.md`](./README.md) for the rule format.

---

### UX-01 — Docs-coupling (the anti-drift keystone)

**Severity:** MUST
**Check:** automated + agent-judgment

Any new or changed user-facing surface (a CLI flag, subcommand, config key, or
output format) updates its reference documentation
(`docs/book/src/guide/{cli,configuration}.md`) in the same change. This is the
mechanical enforcement of the same "don't let prose drift from reality" instinct
behind the comment rule (GLOBAL-01).

The automated part is a surface diff against a docs diff.

---

### UX-02 — Stable machine-readable output

**Severity:** MUST
**Check:** automated + agent-judgment

Every human-facing output has a stable, documented machine-readable form (for
example `inspect --json`). Color and decoration are for humans only and auto-disable
when stdout is not a TTY or a structured format is requested. This keeps the tool
first-class for AI agents as well as humans.

The automated part checks TTY detection and the presence of a structured mode.

---

### UX-03 — Backward-compatible surfaces

**Severity:** MUST
**Check:** automated + agent-judgment

Flags, subcommands, and config keys are additive. A rename or removal ships an alias
plus a deprecation notice with a documented removal window, never a silent break.
While the componentization program runs, a change on its program trunk may
rename or remove one without the alias and window, only where the program's
change needs it and its design names the break, and still never silently: a
form a tagged release exposed is refused with an error that names its
replacement (UX-04).
Post-1.0 this tightens, consistent with the seam-stability posture (GLOBAL-08).

The automated part flags a removed or renamed surface with no alias or deprecation.

---

### UX-04 — Fail early, say what to do

**Severity:** MUST
**Check:** agent-judgment

A user-facing error states what failed and the concrete fix or next step, not just
the raw cause. This holds for every command and driver:

1. **A failure with a clear cause names its fix.** A missing privilege (root for
   `warden image prepare --driver vz`, Administrator or Hyper-V Administrators on
   Windows), an unprepared image, an absent tool, a stopped container runtime or a
   bad flag is not a bug. It returns a `driver.FixableError`
   (`driver.Fixable(fix, format, args...)`) whose `Fix` is the exact command or
   change that resolves it. warden prints `ERROR: <what is wrong>` plus
   `To fix: <what to do>` and leaves out the file-a-bug link, which is reserved for
   failures warden cannot explain.
2. **Check as early as it is cheap.** The check runs before any slow, costly or
   irreversible work: a download, a disk restore, a VM boot, a network standup. The
   bar is the successful run: a check belongs up front when it adds negligible time
   to a build or prepare that would have succeeded (a `stat`, a `LookPath`, a uid or
   token check, a manifest read). Checks that are themselves slow belong in
   `warden doctor --driver <d>`, not on every run.
3. **Recognized platform errors are mapped.** When a known limit surfaces as an
   opaque OS or framework error (for example VZErrorDomain code 6, Apple's
   two-running-macOS-VMs limit), it is translated into a `FixableError` at the call
   site.

---

### UX-05 — Consistent CLI shape

**Severity:** SHOULD
**Check:** agent-judgment

Cobra command and flag conventions stay consistent across binaries: naming style,
the `--driver` / `--runtime` patterns, and the split between global and per-command
flags. The surface should be predictable for a human and scriptable for an agent.

---

### UX-06 — Short flags follow standard conventions

**Severity:** SHOULD
**Check:** agent-judgment

CLI arguments provide short forms using standardized shortening practices when the
short form is unambiguous and does not conflict with common cross-CLI conventions
(`-v` for verbose, `-h` for help, and so on). Do not mint a short flag that collides
with a widely-expected meaning; when in doubt, long-form only.

---

### UX-07 — Minimal config, predictable defaults, layered overrides

**Severity:** MUST
**Check:** automated + agent-judgment

Configuration can be minimal: predictable defaults cover the common use-cases, and
any of them is easy to override, at up to three levels with clear precedence,
command line > environment > config file (`flag > environment variable >
warden.toml`, the same order as ORCH-03). There is one config file for a run, in
the control of whoever runs the build: `warden.toml` in the working directory by
default, or the file `--config` or `WARDEN_CONFIG` names, which is then the only
one read. No user-level or system-level file is read. A first-time user should get
a sensible run with little or no config. Driver and build knobs are flags and
config keys, with an environment variable where one is documented and never an
ad-hoc one; a knob need not have every level, and each level it has takes part
in that precedence and appears in the reference docs. A value set at any level
replaces the default and the lower levels' value (GLOBAL-10).

The automated part checks that defaults resolve with no config file present.

---

### UX-08 — Fail fast on config, in the component that uses it

**Severity:** MUST
**Check:** agent-judgment

A component validates the configuration it consumes, errors and mismatches
alike, when it initializes: after the overrides are applied (flags and
environment variables over file configuration, in the order UX-07 gives) and
before any real work begins, rather than failing deep into a build. What it
checks is the value in effect, not a value that a higher level replaced.

Only the configuration a run uses is validated. A `warden.toml` and the
environment may hold the settings of several drivers or components, for runs
that choose among them on the command line; a setting there that the run does
not use is not checked, and a bad value in it is not an error. A flag is given
to one run: a command may refuse, at startup, a flag that its run cannot use.
A config file that cannot be parsed is an error for every run that reads it.

This is required of every component in the BuildWarden organization and
highly recommended for components others write. It is not enforced
mechanically. The check judges, for each setting a change adds or touches, that
the component that uses it validates it at that point, and that nothing
validates a file or environment setting the run does not use.

Three checks predate this wording and are made whatever the run uses, as a
config file loads: the TOML type of `warden`'s own keys, `[vm] build_link`, and
`[vm] dns`. Each stays until the change that moves it to its consumer, which
takes it off this list. Nothing is added to the list.

---

### UX-09 — Exit codes stay meaningful

**Severity:** MUST
**Check:** automated + agent-judgment

A build's own non-zero exit is a `driver.ExitError`, and warden exits with that
code. `--timeout` exits 124 and Ctrl-C exits 130. Every other failure exits 1.
Scripts and agents driving warden can then tell "the build failed" from "warden
could not run the build".

The automated part is a table test over the exit paths; the agent part judges new
ones.
