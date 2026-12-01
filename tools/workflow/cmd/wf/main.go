// Command wf reads and moves the feature queue on the workflow orphan branch
// (FLOW-03, FLOW-04, FLOW-05, FLOW-13). Workers call it instead of editing
// queue state by hand, so that step selection, leases and phase transitions
// are mechanical.
//
//	wf validate -state DIR [-areas CANDIDATE [-repo DIR]]
//	wf status   -state DIR [-all | -md]
//	wf next     -state DIR -worker cloud [-feature F]
//	wf claim    -state DIR -worker W -feature F -step S
//	wf release  -state DIR -worker W -feature F -step S -why TEXT
//	wf release  -state DIR -session MACHINE.RUN -why TEXT
//	wf release  -state DIR -machine M -stale -current M.RUN -why TEXT
//	wf renew    -state DIR -worker W -feature F -step S
//	wf check    -state DIR -repo DIR -feature F [-run]
//	wf check    -state DIR -repo DIR -feature F -step f7-merge|f6-merged-N
//	            [-repository OWNER/NAME]
//	wf check    -state DIR -repo DIR -sync -repository OWNER/NAME -pr N
//	wf sync-program -state DIR -repo DIR [-repository OWNER/NAME]
//	                [-worker W -head SHA]
//	wf done     -state DIR -repo DIR -worker W -feature F -step S [-run]
//	wf answer   -state DIR -worker W -feature F -question Q -answer TEXT
//	wf back     -state DIR -worker W -feature F -why FINDING [-to 1|3]
//	wf new      -state DIR -worker W -feature F -title T -priority P
//	            [-source S] [-follows ITEM]
//	            [-kind process -holds PATTERN,...] [-hold WHY -resumes WHEN]
//	            [-repos OWNER/NAME,...] [-areas AREA,...] [-seams SEAM,...]
//	            [-adopts CONSUMABLE@VERSION] [-urgent] [-lead host:NAME] [-program]
//	            [-escalate TEXT]
//	wf hold     -state DIR -worker W -feature F -why TEXT -resumes WHEN
//	wf trunk    -state DIR -feature F [-repository OWNER/NAME]
//	wf record   -state DIR -worker W -kind KIND -note TEXT [-feature F]
//	            [-repository OWNER/NAME] [-head SHA] [-ref REF]
//	wf record   -state DIR -list [-since TIME]
//	wf program-body -state DIR [-repository OWNER/NAME]
//	wf tag-next -state DIR -repo DIR [-checkouts DIR] [-repository OWNER/NAME]
//	            [-rc -feature F] [-due -worker W]
//	wf tags-due -state DIR [-machine M]
//	wf review-human -state DIR -worker W -feature F -why TEXT
//	wf move     -state DIR -worker human/NAME -feature F -to N [-why TEXT]
//	wf urgent   -state DIR -worker human/NAME -feature F [-clear]
//	wf state-step -state DIR -worker human/NAME -feature F (-note TEXT | -clear)
//	wf lead     -state DIR -worker W -feature F (-host NAME | -clear)
//	wf declare  -state DIR -repo DIR -worker W -feature F
//	wf relate   -state DIR -worker human/NAME -feature A -with B [-clear]
//	wf relations -state DIR [-feature F]
//	wf stale    -state DIR -repo DIR -worker W
//	wf commit   -state DIR -worker W -m MESSAGE [-claimed FEATURE/STEP]
//	            [-renewed FEATURE/STEP] [PATH...]
//	wf main     -state DIR [-trunk BRANCH]
//	            [-sha SHA -ci green|red|pending [-gates] [-run URL]]
//	            [-followup ITEM] [-up-to-date required|not-required]
//	wf digest   -state DIR
//	wf areas    -state DIR -list
//	wf areas    -state DIR -check -repo DIR [-rev REV] [-edges FILE|-]
//	wf gate     -state DIR -repo DIR -machine M -stamp FILE [-sweep-days N] [-record]
//	wf budget   -state DIR [-native]
//	wf rounds   -state DIR [-top N] [-line]
//	wf migrate  -state DIR -worker W [-done]
//	wf drops    -repo DIR [-base REV | -state DIR] -main FILE -branch FILE [-head REV]
//	wf sync-shape -repo DIR -base SHA -branch REF -head SHA -trunk REF -profile FILE
//
// An open item's priority is its position in FLOW-05's order, 1 for the
// first; a done item has none once queue/done/ exists (FLOW-05). Every
// command that changes state renumbers the open items when it saves, and
// commit renumbers what no command did. new -priority P places the item at
// position P as nearly as its class and status allow, prints "queued F
// position K" and logs that line on the item alone, with "(asked P)" when K
// is not P. move, a human's only (LOOP-04), places an open item the same way
// and logs "moved to position K from M (asked N)" with -why's reason. status
// prints each item's position, and -all a dash for a done item with no
// number, done items in the order they closed. migrate -done, run once by a
// human after queue-positions merges, creates queue/done/, moves every done
// item into it without its number and renumbers the open items; until then
// a done item keeps a number past every open item's.
//
// new -follows ITEM queues a fix or follow-up of ITEM: FLOW-05 classes it
// with the fixes, and wf next starts it only once ITEM is done. new -hold WHY
// -resumes WHEN queues the item on hold (FLOW-20): WHY is the text of a
// blocking question q1 whose resumes is WHEN (program-end unless the human
// named another point), and the item's first step waits for the human's
// answer to it (wf answer -question q1). Without -hold the loop may take the
// item at once. hold puts an item already queued or in progress on hold the
// same way, with the next free q<N>: on an item in progress every pending
// gate of its current phase waits for the answer, as a failed process test's
// P1 does (FLOW-20). A held item holds no limit and does not wait on the
// human (FLOW-05).
//
// new -repos names the repositories the item works in, its home first; an
// item homed in another repository than config.yaml's is tracked: wf seeds
// it two human steps, t1-work and t2-merge, runs no gate for it and counts
// it in no limit (FLOW-03). new -areas names the areas of the area map the
// item changes; without it the item is undeclared and collides with every
// item in its repositories, and given empty it declares that the item
// changes no area (FLOW-05). With -follows ITEM and no -areas the new item
// takes ITEM's repositories and areas, and its history says so; -repos and
// -areas override that. new -seams records a tracked item's seams, which wf
// cannot read from its design; for an item homed here wf declare copies
// them. new -adopts marks a reconciliation item, which FLOW-05 classes with
// the fixes (LOOP-07).
//
// new -program marks a program item, whose design lists componentization.md
// in related; wf checks the mark against the design (FLOW-20). Such an item,
// unless it is a process item or its areas reach the loop's machinery,
// .github/ or .goreleaser.yaml, works against its repository's program trunk
// where config.yaml's entry records one: the trunk is recorded on the item
// at Branch setup or its first declare, and a later declaration that would
// change it is refused. trunk prints the branch an item works against; main
// -trunk records the program trunk's reading in program.yaml beside
// main.yaml, and a refresh waits while the item's own trunk is red. stale
// compares each item with its own trunk, and areas -rev defaults to the
// program trunk while a program item works against it.
//
// A program item's merge step, and an f6-merged-<n> whose work entry is on a
// program trunk, are the loop's (FLOW-08, FLOW-20): next offers each to a
// cloud worker, and claim takes it, only while FLOW-08's merge gate passes
// for every repository the step covers, and they do not wait on the human.
// check -step runs that gate (check.MergeReady) in each of them, or only
// -repository's, each failure naming its point: the PR's base is the
// program trunk; its head is pr.head and the remote's; every check run on
// it passed, was skipped or neutral, and the ruleset's required ones
// succeeded; it contains the program trunk; the tier-2 report is for it with
// no open MUST the records do not defer; no human step is pending; the
// security boundary is none, or its only trip is GLOBAL-06's relay clause,
// accepted at its review (a security-note -ref design record) and found by
// Review to hold on the head (a security-note -ref diff record on it), or the
// human acknowledged its note (a security-ack record on the head); the
// merged-first PRs merged; and the rule changes are cleared. Every other
// merge step is the human's, as before. sync-program prints whether the
// trunk is ahead of the program trunk and, when it is, the sync branch
// sync/program-<trunk sha>; it waits while a program-sync-<sha> item that
// works in the repository is open. With -head, once the sync branch's merge
// is made and before it is pushed, it checks that the head is that merge and
// nothing more, and that its resolution edits no path FLOW-14 guards
// (check.GuardedResolution: a rule or machinery path, or a workflow change
// that touches a rule-running job), and records it (a sync record), the head
// the sync gate's point 2 reads. A guarded resolution is refused and nothing
// is recorded: the sync escalates as a conflict the loop cannot resolve
// (FLOW-01, FLOW-20). check -sync is the sync's gate (check.SyncReady). new -escalate files an
// item, such as program-sync-<sha>, whose first step is a human escalation
// carrying TEXT.
//
// record appends to the workflow branch's program/records.yaml each decision
// FLOW-20 lets the loop take in the human's place (a loop merge, a deferred
// or protected finding, an umbrella test, a process test, a security note
// read, an assumed question, a departure from a strategy decision, a return
// past the second, a sync and its conflict resolution, a filed
// item or relation, an area-map change, a tag, a hold resumed, an
// escalation), and the human's security-ack of a security note at a program
// merge; QUEUE.md lists the last week's under Decided for you, and record
// -list prints them for the run's digest. program-body renders a repository's
// records as the body of the pull request that lands its program trunk.
//
// While a repository entry has a program trunk (FLOW-20), Design records
// design_review: umbrella for a program feature it judges to pass the
// umbrella test, which seeds the cloud step f2-umbrella in place of the
// human's f2-design-review, and a process item's Design, which is cloud,
// records process-test or required, which seeds x2-process-test (cloud) or
// x2-design-review (human) for x2-implement to wait for. done on any of them
// requires the approval line: "approved at", "umbrella test passed at" or,
// on a process item, "process test passed at". review-human sends a pending
// umbrella test or process test to the human's design review. A program
// item escalates at its fifth return to Design.
//
// tag-next prints the pre-release tags the loop may create on a program
// trunk's head, vX.Y.Z-dev.N after the latest release without a suffix
// (<directory>/vX.Y.Z-dev.N per changed specification, the harness first),
// or "none" with why: the last merge changed no consumable, the head is
// tagged or its checks are not green, or specs-prerelease-tags is not done.
// tag-next -rc -feature F prints the release candidates, vX.Y.Z-rc.N (per
// specification directory with a -dev tag of its next version, the harness
// first), once F, the program item of the component's last phase, has
// merged into the program trunk's head and no other program item in the
// repository is open, the head's checks are green, and every module of
// another configured repository a go.mod at the head requires is pinned at
// that repository's latest tag, pre-releases included, read in its clone
// under -checkouts (a17 (a)). A tag recorded as due counts as taken, and a
// head with a pre-release due gets none. tag-next -due -worker W appends a
// tag-due record for each tag, at the head it checked, and prints "due" with
// the repository, tag and head: a cloud session creates no tag (FLOW-17).
// record refuses a second tag-due or tag record for one repository and tag.
// tags-due prints each tag due (a tag-due record and no tag record for it)
// in a repository machine M lists in hosts.yaml, or in every repository
// without -machine: repository, tag, commit, program trunk and when it was
// recorded due. gate wakes a machine for each, and native-tag.sh, run by
// the native session, creates only a tag tags-due lists.
//
// new -lead, and lead for an item already queued or in progress, name the
// host name whose machines take a feature's cloud steps of Branch setup
// through Guide (FLOW-04, FLOW-09). Any worker may set or clear a lead; lead
// re-labels the item's pending template steps of phases 0 to 5 that no lease
// holds and writes one history line, which the run's digest lists under
// Moved. A process item and a tracked item are never led.
//
// claim leases a step for lease_minutes (120 when unset), or, for a host
// worker host:<name>/<machine>.<run>, for host_lease_minutes (1200 when
// unset). renew sets a lease the worker holds to now plus that length; it
// counts nothing against the item's budget, and commit -renewed pushes it,
// renewing again on the new state after a rejected push, never claiming
// (FLOW-04). release -session releases every live lease of the session, as a
// machine's wrapper does when its session ends and an attended session at its
// Close; release -machine M -stale releases every live lease of a host worker
// whose session is M.<run>, other than -current and any attended-<UTC> run,
// as the wrapper does before the gate. Each release writes a history line.
//
// new -urgent, and urgent for an item already queued, mark a feature so that
// the waiting limit does not refuse its start (FLOW-05). Only a human worker
// sets the mark, never on a process item, a tracked item or an item that
// follows one, which that limit never refuses; urgent -clear takes it from
// any item. wf does not check what the item fixes: FLOW-05 says what the
// mark is for. claim prints the history line of a start past the waiting
// limit.
//
// claim and commit -claimed count a run on the first claim of the item by the
// worker's run, worked out from the worker and the item's history. -new-run
// is accepted and ignored, for callers that still pass it.
//
// done completes a step whose affinity the worker satisfies, and a human or
// host worker may also complete a merge step or an f6-merged-<n>, which stay
// cloud and are never claimed: the step's own check is the proof of the
// human's merge (FLOW-04). done refuses a step already done. state-step,
// a human's only, records a process item's state step, which Seed adds as
// x4-state when the item enters Close, or adds at once in Close; -clear
// removes it (FLOW-03).
//
// next and claim apply FLOW-05's limits to every worker: no step is offered
// or claimed whose claim would put an item's set over the in-progress limit,
// the alters_relationships limit or the PR slot, and no queued feature starts
// while the items waiting on the human number limits.waiting_on_human or
// more. next prints a blocked line with the reason and goes on to the next
// item.
//
// declare copies what the design on the item's branch declares into its
// queue file: repos, areas, seams, the rule IDs of rule_changes,
// alters_relationships and design_review, with the branch's commit as
// declared (FLOW-02). Until Design is done any worker may declare any value,
// except that a design with design_review: skip may not narrow: remove a
// repository or an area the queue has, or declare areas where it has none
// (FLOW-19). In Plan an agent's declare is refused. From Implement on an
// agent may only add areas, each one the area map has and the design implies
// as it stood at the commit its last approval names: the area of a path of a
// rule change, of a surface, or of a driver when the design declares no
// shared area. A design whose review was skipped is read on the branch.
// Every other difference is a design change, for a return to Design
// (FLOW-06). A human may declare any value after Design. No declaration is
// accepted that would put a limit over. For a process item only repos are
// recorded. relate records the human's word that two items collide whatever
// the areas say, and -clear removes it; relations prints each pair of open
// items that collide or are near, with the reason.
//
// The done-when checks compare the queue with the design from Plan on, for
// an item that has declared, and from Implement on require every path the
// branch changes to lie in a declared area (FLOW-03). check at Review and in
// Publish also reports a trial merge with the branch of each in-progress
// feature the item is disjoint from; the report never fails the check.
//
// stale seeds a refresh step on every item main has moved past (FLOW-10): an
// open pull request whose branch does not contain origin/main, or whose head
// is not the commit pr.head records, and a feature that merged main in
// Publish and has not finished it. It sets such a PR's pr.ci to pending, so
// it is not listed as ready to merge until its refresh has passed (FLOW-08).
// For an item with a PR it runs the merge check first: a PR the human merged
// gets no refresh, and prints "merged: ITEM" at its merge step; one merged
// while the item was sent back moves the item to Close with a human step
// that carries the finding. It refreshes nothing itself, and run again it
// adds nothing. done on a refresh step runs the refresh's done-when: main
// merged, the branch pushed, the consolidation entry naming the main commit
// and, with a PR recorded, the archived design and CI green on the pushed
// head. The first claim of a refresh step is not counted in the item's
// budget; next offers none while main.yaml records main red, except to the
// item it names as the fix.
//
// DIR is a checkout of the workflow branch; -repo is a checkout of the code
// with origin fetched. A worker is cloud, human or host:<name>, optionally
// with a /<session> suffix that tells its leases apart. Commands that change
// state write the queue file; the caller pushes it with wf commit.
//
// commit regenerates QUEUE.md and the digest pages (digest), commits them
// with the PATHs given and nothing else, and pushes the workflow branch. A
// PATH queue/F.yaml also names queue/done/F.yaml, and the reverse, when that
// exists, so a close commits the move. It renumbers the queue, and commits
// besides each queue file whose only uncommitted change is its priority line
// and the move of a done item an old wf left in queue/ with no other change.
// With nothing to commit it exits 0. On
// a rejected push it fetches and, when the checkout holds no uncommitted
// change that a reset would discard, resets to origin/workflow: a change is
// replayed with cherry-pick and checked with Validate; a claim (-claimed) is
// not replayed but asked again on the new state through what claim and, for
// a cloud worker, next check, and claimed once more when nothing refuses it.
// A conflict in a generated file, or in main.yaml, keeps the remote's copy;
// one in a queue file confined to priority lines is merged again with the
// remote's numbers (the session's, for an item it placed) and renumbered; one
// in any other file stops it. It tries three times. Exit 4: the claim is
// refused on the new state, and the worker asks next again. Exit 5: settle it
// by hand (a conflict, a new Validate error, another session's uncommitted
// files, three rejections). A change to areas.yaml is committed for a human
// worker only (FLOW-05), except that while a program trunk is configured
// (FLOW-20) another worker commits one when the push also carries a new
// area-map record (record -kind area-map -ref area-edges, or -ref the program
// design that names it) for each map change. It never force-pushes and
// pushes only workflow.
//
// main records in main.yaml what the session read about main: the head it
// saw and its check runs' result (green only when every run succeeded), a
// failing run's URL, the item filed to fix a red main, and whether GitHub
// requires an up-to-date branch on main (FLOW-08, FLOW-09). It reads no CI
// itself. A red keeps red_since, its first red commit, while main stays red;
// -gates marks a red the session's own gates found on the commit, which a
// green reading of the same commit does not clear. The follow-up is recorded
// once, while main is red. While main is red no refresh is offered but the
// follow-up's.
//
// digest builds digest/<date>.md from the run files in digest/<date>/, in
// file-name order; a page written by hand is first moved into the directory.
// commit runs it.
//
// areas -list prints the area map. areas -check compares it with the tree of
// REV (origin/main by default) and, with -edges, with the dependency lines
// the profile's command prints (tools/tier1/area-edges.sh): each path in the
// catch-all, each pattern that matches no file (a pattern whose area an open
// item declares is expected until that item merges), and each dependency
// between exclusive areas that reaches lacks or does not support. For
// origin/main it records the result in main.yaml. It is a report: it exits 0
// whatever it finds (FLOW-05, PROFILE-01).
//
// validate -areas checks a candidate map in place of areas.yaml, without
// saving it, and prints what it does to the open items: each relation that
// changes, the limit findings under it, and, with -repo, each declared item in
// progress whose branch has a path the candidate puts outside its areas, and
// the candidate's comparison with the paths of origin/main. It fails when the
// candidate fails validation or puts an item outside its areas.
//
// gate is the scheduled native session's go/no-go (FLOW-09): it exits 0 when
// machine M (hosts.yaml) has a ready host step, a tag due in a repository it
// lists (a "tag" line with the repository and the tag, FLOW-17), or open
// backlog gaps and main or a waiting branch moved since the stamp; 3 when
// idle. -record writes the
// stamp after a finished session.
//
// budget prints the steps one run may take: run_budget, or with -native the
// native_budget a scheduled native session spends (FLOW-13), falling back to
// run_budget.
//
// drops reads no queue: it is FLOW-14's check of an enforcement change by
// main's enforcement, run by tools/workflow/enforcement-check.sh. -main is
// the tier1 -json report of tier1 built from the merge base, -branch the
// branch's own, both over the diff from REV to -head (default HEAD). It
// fails when the branch's report drops a finding on a rule no approved
// rule_changes entry names.
//
// sync-shape reads no queue either: it is CI's recognition of a program
// sync's pull request (FLOW-01, FLOW-14, FLOW-20), run by main.yml's program
// sync step. -head on -branch must be a merge of two parents, the first an
// ancestor of -base (the PR's base commit) and the second of -trunk, whose
// hash the branch, sync/program-<sha>, names, and its resolution (where its
// tree differs from git's own merge of the two) may edit no path FLOW-14
// guards under -profile at either parent. Exit 0 prints "sync <head>
// merges <second> into <first>"; 1 prints each failed condition, and the PR
// is judged as any PR; 2 is a usage or git error, judged the same.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/buildwarden/buildwarden/tools/workflow/check"
	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

const usage = "usage: wf " +
	"validate|status|next|claim|renew|release|check|done|answer|back|new|hold|move|urgent|" +
	"lead|trunk|" +
	"state-step|declare|" +
	"relate|relations|stale|commit|main|digest|areas|gate|tags-due|budget|rounds|" +
	"migrate|drops|sync-shape [flags]"

// errIdle is gate's "nothing to do", exit status 3.
var errIdle = errors.New("idle")

type opts struct {
	state, repo, checkouts, worker, feature, step, why        string
	question, answer, note                                    string
	title, source, machine, stamp, kind, holds, follows, hold string
	resumes                                                   string
	lead, host, session, current, renewed                     string
	repos, areas, seams, adopts, with, message, claimed       string
	rev, edges, repository                                    string
	urgent, clear, check, list, clones, prepare, program      bool
	sync, rc, due                                             bool
	pr                                                        int
	escalate, ref, since                                      string
	// given holds the names of the flags the command line set, for a flag
	// whose empty value means something.
	given                                    map[string]bool
	base, head, mainReport, branchReport     string
	priority, sweepDays, to                  int
	run, record, native, md, all, held, done bool
	stale, line                              bool
	top                                      int
	now                                      time.Time
	// trunkRev is the trunk the command compares with, origin/<trunk>; empty,
	// the queue repository's origin/main.
	trunkRev string
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2:], time.Now().UTC()); err != nil {
		if errors.Is(err, errIdle) {
			os.Exit(3)
		}
		fmt.Fprintln(os.Stderr, "wf:", err)
		var xe *exitError
		if errors.As(err, &xe) {
			os.Exit(xe.code)
		}
		var ce *queue.CommitError
		if errors.As(err, &ce) {
			os.Exit(ce.Code)
		}
		os.Exit(1)
	}
}

func run(cmd string, args []string, now time.Time) error {
	// These read no queue and parse their own flags.
	if own, ok := map[string]func([]string) error{
		"main": mainCmd, "rules": rulesCmd, "sync-shape": syncShapeCmd,
	}[cmd]; ok {
		return own(args)
	}
	o := opts{now: now}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	fs.StringVar(&o.state, "state", ".", "checkout of the workflow branch")
	fs.StringVar(&o.repo, "repo", ".", "checkout of the code, origin fetched")
	fs.StringVar(&o.checkouts, "checkouts", "",
		"a directory of clones of the other repositories, DIR/<owner>/<name>, "+
			"origin fetched")
	fs.StringVar(&o.worker, "worker", "", "cloud, human or host:<name>, optionally /<session>")
	fs.StringVar(&o.feature, "feature", "", "feature name")
	fs.StringVar(&o.step, "step", "", "step id")
	fs.Bool("new-run", false, "ignored: runs are inferred from the worker and the history")
	fs.StringVar(&o.why, "why", "", "reason for a release, or back's finding")
	fs.IntVar(&o.to, "to", 1, "back: the phase to return to, 1 (Design) or 3 (Implement); "+
		"move: the position asked for")
	fs.BoolVar(&o.run, "run", false, "run make lint / make test where a check needs them")
	fs.StringVar(&o.question, "question", "", "question id")
	fs.StringVar(&o.answer, "answer", "", "the human's answer")
	fs.StringVar(&o.title, "title", "", "new: the feature's title")
	fs.StringVar(&o.source, "source", "", "new: where the item came from")
	fs.StringVar(&o.kind, "kind", "", "new: feature (default) or process; record: "+
		"the decision's kind ("+strings.Join(queue.RecordKinds, ", ")+")")
	fs.StringVar(&o.follows, "follows", "", "new: the item this one fixes or finishes")
	fs.BoolVar(&o.sync, "sync", false,
		"check: the program sync's gate for -repository's PR -pr (FLOW-20)")
	fs.IntVar(&o.pr, "pr", 0, "check -sync: the sync's pull request number")
	fs.BoolVar(&o.rc, "rc", false, "tag-next: the release candidates, once -feature, "+
		"the component's last phase, has merged (FLOW-20, a17)")
	fs.BoolVar(&o.due, "due", false, "tag-next: record each tag as due (a tag-due "+
		"record at the head checked) for a native session to create (FLOW-17)")
	fs.StringVar(&o.ref, "ref", "",
		"record: what the decision is about: a PR (#N), a finding's id, a tag, an item; "+
			"for a security-note, design or diff")
	fs.StringVar(&o.since, "since", "",
		"record -list: only records at or after this RFC 3339 time")
	fs.StringVar(&o.escalate, "escalate", "",
		"new: the item's first step is a human escalation carrying this text (FLOW-20)")
	fs.BoolVar(&o.program, "program", false,
		"new: a program item, whose design lists componentization.md in related (FLOW-20)")
	fs.StringVar(&o.holds, "holds", "",
		"new: process only, comma-separated affinity patterns it holds")
	fs.StringVar(&o.hold, "hold", "",
		"new: queue the item on hold; the reason is its blocking question q1 (FLOW-20)")
	fs.StringVar(&o.resumes, "resumes", "",
		"new -hold, hold: when the held item resumes, program-end unless the human "+
			"named another point (FLOW-20)")
	fs.StringVar(&o.repos, "repos", "",
		"new: comma-separated repositories the item works in, its home first")
	fs.StringVar(&o.areas, "areas", "",
		"new: comma-separated areas the item changes; given empty, it changes none; "+
			"validate: a candidate area map")
	fs.BoolVar(&o.check, "check", false, "areas: compare the map with a tree of -repo; "+
		"native: the install check of the machine's clones and profiles")
	fs.BoolVar(&o.clones, "clones", false,
		"native: print each second repository the machine lists, with its trunk")
	fs.BoolVar(&o.prepare, "prepare", false,
		"native: run the profiles' native.prepare for the machine's hosts, a #! script "+
			"through its interpreter on Windows; a failure prints a stale line with "+
			"its cause")
	fs.StringVar(&o.repository, "repository", "",
		"areas: owner/name, the repository whose map under repos/ to read; its tree is "+
			"its clone under -checkouts")
	fs.BoolVar(&o.list, "list", false, "areas: print the map's areas")
	fs.StringVar(&o.rev, "rev", "origin/main", "areas -check: the tree to compare")
	fs.StringVar(&o.edges, "edges", "",
		"areas -check: the dependency lines, a file or - for standard input")
	fs.StringVar(&o.seams, "seams", "", "new: a tracked item's comma-separated seams")
	fs.StringVar(&o.adopts, "adopts", "", "new: the release adopted, <consumable>@<version>")
	fs.BoolVar(&o.urgent, "urgent", false,
		"new: mark the feature urgent, a human worker only (FLOW-05)")
	fs.BoolVar(&o.clear, "clear", false,
		"urgent: remove the mark; relate: remove the collision; lead: remove the lead; "+
			"state-step: remove the state step")
	fs.StringVar(&o.note, "note", "",
		"state-step: the checklist of the process item's work on the workflow branch")
	fs.StringVar(&o.lead, "lead", "", "new: host:<name>, the feature's lead (FLOW-04)")
	fs.StringVar(&o.host, "host", "", "lead: the host name that leads the feature")
	fs.StringVar(&o.message, "m", "", "commit: the commit message")
	fs.StringVar(&o.claimed, "claimed", "",
		"commit: FEATURE/STEP the change claims, asked again on a rejected push")
	fs.StringVar(&o.renewed, "renewed", "",
		"commit: FEATURE/STEP whose lease the change renews, renewed again if rejected")
	fs.StringVar(&o.session, "session", "",
		"release: release every live lease of this session, <machine>.<run>")
	fs.BoolVar(&o.stale, "stale", false,
		"release: with -machine, release the leases earlier sessions of it left")
	fs.StringVar(&o.current, "current", "", "release -stale: the session to spare")
	fs.StringVar(&o.with, "with", "", "relate: the item the feature collides with")
	fs.IntVar(&o.priority, "priority", 0,
		"new: the position asked for, 1 first, kept as nearly as the item's class allows")
	fs.StringVar(&o.machine, "machine", "", "gate, tags-due: the machine's name in hosts.yaml")
	fs.StringVar(&o.stamp, "stamp", "", "gate: file recording the last finished session")
	fs.IntVar(&o.sweepDays, "sweep-days", 7, "gate: re-sweep open gaps after this many days")
	fs.BoolVar(&o.record, "record", false, "gate: write the stamp instead of deciding")
	fs.BoolVar(&o.native, "native", false, "budget: the native session's budget")
	fs.IntVar(&o.top, "top", 0, "rounds: only the N most repeated items")
	fs.BoolVar(&o.line, "line", false, "rounds: only the totals line, for a digest")
	fs.BoolVar(&o.md, "md", false, "status: print the QUEUE.md summary instead")
	fs.BoolVar(&o.all, "all", false, "status: add done items, for a retrospective (FLOW-13)")
	fs.BoolVar(&o.done, "done", false,
		"migrate: move the done items to queue/done/, once (queue-positions)")
	fs.StringVar(&o.base, "base", "origin/main", "drops: the diff's base; given -state "+
		"and not -base, origin/<program trunk> while a program item is in flight")
	fs.StringVar(&o.head, "head", "HEAD", "drops: the diff's head; sync-program: the "+
		"sync head to record")
	fs.StringVar(&o.mainReport, "main", "", "drops: the merge base's tier1 -json report")
	fs.StringVar(&o.branchReport, "branch", "", "drops: the branch's tier1 -json report")
	_ = fs.Parse(args)
	o.given = map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { o.given[fl.Name] = true })
	// -hold given with an empty reason is refused by new, never read as no hold.
	o.held = o.given["hold"]
	switch cmd {
	case "drops":
		if !o.given["base"] && o.given["state"] {
			// While a program item is in flight the diff's base is its
			// program trunk, as for wf areas -rev (FLOW-20).
			s, err := queue.Load(o.state)
			if err != nil {
				return err
			}
			if pt := programInFlight(s, s.Config.Repository); pt != "" {
				o.base = pt
			}
		}
		return drops(o)
	case "commit":
		return commitCmd(o, fs.Args())
	}

	s, err := queue.Load(o.state)
	if err != nil {
		return err
	}
	wire(s, o)
	cmds := map[string]func(*queue.State, opts) error{
		"validate": validate, "status": status, "next": next, "check": checkPhase,
		"answer": answer, "back": back, "new": newFeature, "move": move, "urgent": urgent,
		"lead": lead, "state-step": stateStep, "hold": hold, "trunk": trunkCmd,
		"sync-program": syncProgram, "record": record, "program-body": programBody,
		"review-human": reviewHuman, "tag-next": tagNext,
		"tags-due": tagsDue, "gate": gate, "budget": budget, "migrate": migrate,
		"stale": stale, "declare": declareItem, "relate": relate, "relations": relations,
		"digest": digest, "areas": areasCmd, "native": native, "rounds": rounds,
	}
	for _, c := range []string{"claim", "release", "renew", "done"} {
		cmds[c] = func(s *queue.State, o opts) error {
			if c == "release" && (o.session != "" || o.stale) {
				return releaseLeases(s, o)
			}
			return stepCmd(c, s, o)
		}
	}
	f, ok := cmds[cmd]
	if !ok {
		return fmt.Errorf("unknown command %q; %s", cmd, usage)
	}
	return f(s, o)
}

// wire sets the merge gate's answers on the state: whether it passes for an
// item's PR in a repository (check.MergeReady), and whether a loop merge it
// holds waits on the human (check.MergeWaitsOnHuman).
func wire(s *queue.State, o opts) {
	s.MergeGate = func(f *queue.Feature, repo string) bool {
		return check.OK(check.MergeReady(env(s, o), f, repo))
	}
	s.MergeWaitsOnHuman = func(f *queue.Feature, repo string) bool {
		return check.MergeWaitsOnHuman(env(s, o), f, repo)
	}
}

// commitCmd is wf commit: it pushes the session's paths with the generated
// files, and on a rejected push replays the change or asks the claim again.
func commitCmd(o opts, paths []string) error {
	lines, err := queue.Commit(o.state, queue.CommitRequest{
		Worker: o.worker, Message: o.message, Claimed: o.claimed, Renewed: o.renewed,
		Paths: paths, Now: o.now, Wire: func(s *queue.State) { wire(s, o) },
	})
	for _, l := range lines {
		fmt.Println(l)
	}
	return err
}

// mainCmd is wf main: it records what the session read about main in
// main.yaml, or with -repository about that repository's trunk in its own
// main.yaml under repos/. Its flags are its own, since its -run is a URL.
func mainCmd(args []string) error {
	var r queue.MainReading
	var state, repository, trunk string
	fs := flag.NewFlagSet("main", flag.ExitOnError)
	fs.StringVar(&state, "state", ".", "checkout of the workflow branch")
	fs.StringVar(&repository, "repository", "",
		"owner/name: record that repository's trunk in repos/<owner>/<name>/main.yaml; "+
			"absent, the queue's own in main.yaml")
	fs.StringVar(&trunk, "trunk", "",
		"the branch read: the repository's trunk (main.yaml, the default) or its "+
			"program trunk (program.yaml beside it, FLOW-20)")
	fs.StringVar(&r.SHA, "sha", "", "the head of main the session saw")
	fs.StringVar(&r.CI, "ci", "", "the result of its check runs: green, red or pending")
	fs.BoolVar(&r.Gates, "gates", false, "the red is the session's own gates' on the commit")
	fs.StringVar(&r.Run, "run", "", "a failing run's URL")
	fs.StringVar(&r.Followup, "followup", "", "the item filed to fix a red main")
	fs.StringVar(&r.UpToDate, "up-to-date", "",
		"whether GitHub requires an up-to-date branch on main: required or not-required")
	_ = fs.Parse(args)
	if r == (queue.MainReading{}) {
		return errors.New("main needs -sha and -ci, -followup or -up-to-date")
	}
	s, err := queue.Load(state)
	if err != nil {
		return err
	}
	v, err := s.ForRepository(repository)
	if err != nil {
		return err
	}
	if trunk == "" {
		return v.RecordMain(r)
	}
	repo := v.Config.Repository
	switch t, _ := s.Config.Trunk(repo); {
	case trunk == t:
		return v.RecordMain(r)
	case trunk == s.Config.ProgramTrunkOf(repo):
		return v.RecordProgram(r)
	}
	return fmt.Errorf("main: -trunk %s is neither the trunk nor the program trunk "+
		"config.yaml records for %s", trunk, repo)
}

// trunkCmd is wf trunk: the branch the item works against in a repository,
// its home by default, for agents to fork, merge, refresh and open the PR
// against (FLOW-20). With no program trunk recorded for the repository it
// says so beside the trunk.
func trunkCmd(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	repo := o.repository
	if repo == "" {
		repo = s.ReposOf(f)[0]
	}
	t, err := s.TrunkFor(repo, f)
	if err != nil {
		return err
	}
	if s.Config.ProgramTrunkOf(repo) == "" {
		fmt.Printf("%s\t(%s has no program trunk)\n", t, repo)
		return nil
	}
	fmt.Println(t)
	return nil
}

// digest is wf digest: it builds each day's page from the day's run files.
func digest(s *queue.State, _ opts) error {
	paths, err := s.Digest()
	for _, p := range paths {
		fmt.Println("wrote", p)
	}
	return err
}

// rounds is wf rounds: each item's steps, repeat steps and returns, and the
// totals across the done items. It reads the state and writes nothing.
func rounds(s *queue.State, o opts) error {
	if o.line {
		fmt.Println(s.RoundsLine())
		return nil
	}
	fmt.Print(s.RoundsReport(o.top))
	return nil
}

func validate(s *queue.State, o opts) error {
	if o.given["areas"] {
		return validateCandidate(s, o)
	}
	errs := s.Validate()
	for _, e := range errs {
		fmt.Println(e)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d problems", len(errs))
	}
	fmt.Printf("ok: %d features\n", len(s.Features))
	return s.WriteSummary()
}

func budget(s *queue.State, o opts) error {
	fmt.Println(s.Config.Budget(o.native))
	return nil
}

func status(s *queue.State, o opts) error {
	if o.md {
		fmt.Print(queue.Summary(s))
		return nil
	}
	// The positions as the order has them now, whatever a hand edit wrote.
	s.Renumber()
	for _, f := range s.Listed(o.all) {
		pos := "-"
		if f.Priority > 0 {
			pos = fmt.Sprint(f.Priority)
		}
		fmt.Printf("%s\t%s\t%s\t%s/%d %s\tsteps %d\truns %d\n",
			pos, f.Feature, f.Status, f.Round, f.Phase, queue.PhaseName(f),
			f.Budget.Spent.Steps, f.Budget.Spent.Runs)
		if f.IsProcess() {
			fmt.Printf("\t  process item, holds: %s\n", holdList(f.Holds))
		}
		if f.Follows != "" {
			fmt.Printf("\t  follows: %s\n", f.Follows)
		}
		if len(f.Repos) > 0 {
			fmt.Printf("\t  repos: %s\n", strings.Join(f.Repos, ", "))
		}
		if f.Areas != nil {
			fmt.Printf("\t  areas: %s\n", holdList(*f.Areas))
		}
		if f.Declared != "" {
			fmt.Printf("\t  declared: %s\n", f.Declared)
		}
		if f.Adopts != nil {
			fmt.Printf("\t  adopts: %s %s\n", f.Adopts.Consumable, f.Adopts.Version)
		}
		if f.Urgent != "" {
			fmt.Printf("\t  urgent: %s\n", f.Urgent)
		}
		if f.Lead != "" {
			fmt.Printf("\t  lead: %s\n", f.Lead)
		}
		for _, q := range f.Questions {
			if q.Status == "open" {
				fmt.Printf("\t  %s question %s: %s (recommended: %s)\n",
					q.Kind, q.ID, q.Question, q.Recommended)
			}
		}
	}
	return nil
}

func holdList(hs []string) string {
	if len(hs) == 0 {
		return "nothing"
	}
	return strings.Join(hs, ", ")
}

func next(s *queue.State, o opts) error {
	pick, blocked := s.Next(o.worker, o.now)
	if o.feature != "" {
		pick, blocked = s.NextFor(o.feature, o.worker, o.now)
	}
	for _, b := range blocked {
		fmt.Printf("blocked\t%s\t%s\n", b.Feature, b.Reason)
	}
	if pick == nil {
		fmt.Println("none")
		return nil
	}
	start := ""
	if pick.Starts {
		start = "\tstarts-feature"
	}
	fmt.Printf("next\t%s\t%s\t%s%s\n",
		pick.Feature.Feature, pick.Step.ID, pick.Step.Affinity, start)
	return nil
}

func checkPhase(s *queue.State, o opts) error {
	if o.sync {
		if o.repository == "" || o.pr < 1 {
			return errors.New("check -sync needs -repository and -pr")
		}
		if !printResults(check.SyncReady(env(s, o), o.repository, o.pr)) {
			return fmt.Errorf("the sync gate does not pass for %s PR #%d (FLOW-20)",
				o.repository, o.pr)
		}
		return nil
	}
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.step != "" {
		return checkMerge(s, o, f)
	}
	if !runChecks(s, o, f) {
		return fmt.Errorf("phase %d done-when not met", f.Phase)
	}
	return nil
}

// checkMerge is wf check -step for a loop merge: FLOW-08's merge gate in each
// repository the step covers, or only -repository's (FLOW-20). In a
// repository whose pull request has merged the gate reports the merge and
// passes (FLOW-03), so a step whose repositories have all merged passes and
// its confirmation records the merges.
func checkMerge(s *queue.State, o opts, f *queue.Feature) error {
	st, err := f.Step(o.step)
	if err != nil {
		return err
	}
	if !s.LoopMerges(f, st) {
		return fmt.Errorf("%s is not a merge into a program trunk: the human merges it "+
			"(FLOW-08)", st.ID)
	}
	repos := s.MergeRepos(f, st)
	if o.repository != "" && !slices.Contains(repos, o.repository) {
		return fmt.Errorf("%s covers %s, not %s: no gate ran, and nothing is merged "+
			"there (FLOW-08)", st.ID, strings.Join(repos, ", "), o.repository)
	}
	ok, checked := true, 0
	for _, repo := range repos {
		if o.repository != "" && repo != o.repository {
			continue
		}
		checked++
		ok = printResults(check.MergeReady(env(s, o), f, repo)) && ok
	}
	if checked == 0 {
		return fmt.Errorf("%s covers no repository: no gate ran (FLOW-08)", st.ID)
	}
	if !ok {
		return fmt.Errorf("the merge gate does not pass for %s (FLOW-08)", st.ID)
	}
	return nil
}

// syncProgram is wf sync-program: whether repo's trunk is ahead of its
// program trunk and, when it is, the branch the sync is built on,
// sync/program-<trunk sha>, cut from the program trunk with origin/<trunk>
// merged into it (FLOW-20, Decision 14). It waits while a program-sync item
// filed for an unresolved conflict in repo is open. With -head it records the
// sync head instead (recordSync).
func syncProgram(s *queue.State, o opts) error {
	repo := o.repository
	if repo == "" {
		repo = s.Config.Repository
	}
	pt := s.Config.ProgramTrunkOf(repo)
	if pt == "" {
		return fmt.Errorf("config.yaml records no program trunk for %s", repo)
	}
	if o.given["head"] {
		return recordSync(s, o, repo)
	}
	trunk, err := s.Config.Trunk(repo)
	if err != nil {
		return err
	}
	for _, f := range s.Ordered() {
		if strings.HasPrefix(f.Feature, "program-sync-") && f.Status != "done" &&
			slices.Contains(s.ReposOf(f), repo) {
			fmt.Printf("waits\t%s\t%s is open: the next sync waits for it\n", repo,
				f.Feature)
			return nil
		}
	}
	dir := o.repo
	if repo != s.Config.Repository {
		if dir, err = check.Clone(env(s, o), repo); err != nil {
			return err
		}
	}
	head, err := git(dir, "rev-parse", "--verify", "origin/"+trunk+"^{commit}")
	if err != nil {
		return err
	}
	if _, err := git(dir, "rev-parse", "--verify", "origin/"+pt+"^{commit}"); err != nil {
		return fmt.Errorf("origin/%s does not resolve in %s: fetch it (%w)", pt, dir, err)
	}
	ahead, err := notAncestor(dir, "origin/"+trunk, "origin/"+pt)
	if err != nil {
		return err
	}
	if !ahead {
		fmt.Printf("current\t%s\t%s contains origin/%s at %s\n", repo, pt, trunk,
			short(head))
		return nil
	}
	fmt.Printf("sync\t%s\tsync/program-%s\tmerge origin/%s (%s) into origin/%s\n", repo,
		head[:12], trunk, short(head), pt)
	return nil
}

// notAncestor runs git merge-base --is-ancestor: exit 1 is "not an
// ancestor", and any other failure (a missing ref, a broken repository) is an
// error, never read as one.
func notAncestor(dir, a, b string) (bool, error) {
	cmd := exec.Command("git", "merge-base", "--is-ancestor", a, b)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return false, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		return true, nil
	}
	return false, fmt.Errorf("git merge-base --is-ancestor %s %s: %w: %s", a, b, err,
		strings.TrimSpace(stderr.String()))
}

// recordSync is wf sync-program -head: it checks that the head is the sync's
// merge, its first parent origin/<program trunk> and its second a commit of
// the trunk, carrying nothing else, and that its resolution edits no path
// FLOW-14 guards (check.GuardedResolution), and appends a sync record naming
// the branch, sync/program-<second parent>, and the head (FLOW-20). The sync
// gate passes only a PR whose head is the one recorded for its branch. A
// guarded resolution is refused, recording nothing: a sync resolution may
// not edit the checks that stop the loop, so the sync escalates (FLOW-01).
func recordSync(s *queue.State, o opts, repo string) error {
	if o.worker == "" {
		return errors.New("sync-program -head needs -worker")
	}
	branch, clean, err := check.SyncHead(env(s, o), repo, o.head)
	if err != nil {
		return fmt.Errorf("%s is not a sync head: %w (FLOW-20)", o.head, err)
	}
	dir, err := check.Clone(env(s, o), repo)
	if err != nil {
		return err
	}
	full, err := git(dir, "rev-parse", "--verify", o.head+"^{commit}")
	if err != nil {
		return err
	}
	if err := guardedSync(s, repo, dir, branch, full); err != nil {
		return err
	}
	how := "a clean merge"
	if !clean {
		how = fmt.Sprintf("a conflict resolution, whose tier-2 report the gate reads "+
			"at %s/%s.json", check.SyncReportDir, full[:12])
	}
	r := queue.Record{At: o.now, By: o.worker, Kind: "sync", Repo: repo, Ref: branch,
		Head: full, Note: fmt.Sprintf("%s pushed at %s: %s", branch, full[:12], how)}
	if err := queue.AppendRecord(o.state, r); err != nil {
		return err
	}
	fmt.Printf("recorded\tsync\t%s\t%s\t%s\n", repo, branch, full[:12])
	if !clean {
		fmt.Printf("review\t%s\t%s/%s.json\n", repo, check.SyncReportDir, full[:12])
	}
	return nil
}

// guardedSync refuses a sync head whose resolution edits a path FLOW-14
// guards, or whose resolution wf cannot classify (FLOW-01, FLOW-20).
func guardedSync(s *queue.State, repo, dir, branch, head string) error {
	trunk, err := s.Config.Trunk(repo)
	if err != nil {
		return err
	}
	res, err := check.SyncShape(dir, "origin/"+s.Config.ProgramTrunkOf(repo), branch,
		head, "origin/"+trunk)
	if err != nil {
		return fmt.Errorf("%s is not a sync head: %w (FLOW-20)", short12(head), err)
	}
	profile := ""
	if e := s.Config.Entry(repo); e != nil {
		profile = e.Profile
	}
	guarded, err := check.GuardedResolution(dir, profile, head, res)
	if err != nil {
		return fmt.Errorf("%s's resolution cannot be classified: %w; escalate (FLOW-20)",
			short12(head), err)
	}
	if len(guarded) > 0 {
		return fmt.Errorf("%s resolves %s, which FLOW-14 guards: a sync resolution "+
			"may not edit them; escalate (FLOW-20)", short12(head),
			strings.Join(guarded, ", "))
	}
	return nil
}

// stepCmd is claim, release and done.
func stepCmd(cmd string, s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	st, err := f.Step(o.step)
	if err != nil {
		return err
	}
	// A human or host worker may complete a merge step with done, and never
	// claims one: claim, release and renew stay affinity-exact (FLOW-04).
	may := queue.Satisfies(o.worker, st.Affinity)
	if cmd == "done" {
		may = queue.MayComplete(o.worker, st)
	}
	if o.worker == "" || !may {
		return fmt.Errorf("worker %q may not take %s step %s (FLOW-04)", o.worker,
			st.Affinity, st.ID)
	}
	switch cmd {
	case "claim":
		if err := s.MayClaim(f, st, o.worker, o.now); err != nil {
			return err
		}
		if line := s.Claim(f, st, o.worker, o.now); line != "" {
			fmt.Println(line)
		}
	case "release":
		if s.ReleaseAt(f, st, o.worker, itemHead(s, f, o), o.why, o.now) {
			fmt.Printf("stalled\t%s\t%s\n", f.Feature, o.step)
		}
	case "renew":
		if err := s.Renew(f, st, o.worker, o.now); err != nil {
			return err
		}
	case "done":
		if err := finish(s, f, st, o); err != nil {
			return failed(s, f, o, err)
		}
	}
	return s.Save(f)
}

// unmet is a done-when that did not pass, with the checks that failed.
type unmet struct {
	error
	checks []string
}

// notMet prints the results and, when one failed, returns the error that
// names the failed checks.
func notMet(rs []check.Result, format string, a ...any) error {
	if printResults(rs) {
		return nil
	}
	u := unmet{error: fmt.Errorf(format, a...)}
	for _, r := range rs {
		if !r.OK {
			u.checks = append(u.checks, r.Name)
		}
	}
	return u
}

// failed is wf done refused: a done-when that failed under the worker's
// lease is recorded with the head of the item's branch, and the second in a
// row at one head stalls the step (queue.FailedAt). It returns err.
func failed(s *queue.State, f *queue.Feature, o opts, err error) error {
	var u unmet
	st, serr := f.Step(o.step)
	if !errors.As(err, &u) || serr != nil {
		return err
	}
	recorded, stalled := s.FailedAt(f, st, o.worker, itemHead(s, f, o),
		strings.Join(u.checks, "; "), o.now)
	if stalled {
		fmt.Printf("stalled\t%s\t%s\n", f.Feature, o.step)
	}
	if recorded {
		return errors.Join(err, s.Save(f))
	}
	return err
}

// itemHead is the head of the item's branch in the code checkout and in
// each other repository it works in, 12 digits each. It is "" when the
// item has no branch there yet or a checkout is missing: a release or
// failure at a head wf cannot read counts toward no stall.
func itemHead(s *queue.State, f *queue.Feature, o opts) string {
	head := branchHead(o.repo, f.Branch)
	if head == "" {
		return ""
	}
	for _, w := range f.Work {
		dir, err := check.Clone(env(s, o), w.Repo)
		if err != nil {
			return ""
		}
		h := branchHead(dir, w.Branch)
		if h == "" {
			h = "none"
		}
		head += "+" + h
	}
	return head
}

// branchHead is the branch's commit in the checkout: HEAD when the branch
// is checked out, else origin's as last fetched, or "".
func branchHead(repo, branch string) string {
	if branch == "" {
		return ""
	}
	ref := "refs/remotes/origin/" + branch
	if cur, err := git(repo, "symbolic-ref", "-q", "--short", "HEAD"); err == nil &&
		cur == branch {
		ref = "HEAD"
	}
	sha, err := git(repo, "rev-parse", "-q", "--verify", ref+"^{commit}")
	if err != nil {
		return ""
	}
	return short12(sha)
}

// releaseLeases is release -session and release -machine -stale: it releases
// every live lease of the session, or those earlier sessions of the machine
// left, saves each item it changed, and prints a line for each (FLOW-04).
func releaseLeases(s *queue.State, o opts) error {
	if o.why == "" {
		return errors.New("release needs -why")
	}
	var rs []queue.Released
	switch {
	case o.stale && o.session == "" && o.machine != "" && o.current != "":
		rs = s.ReleaseStale(o.machine, o.current, o.why, o.now)
	case !o.stale && o.machine == "" && o.session != "":
		rs = s.ReleaseSession(o.session, o.why, o.now)
	default:
		return errors.New("release takes -session MACHINE.RUN, or -machine M -stale " +
			"-current M.RUN")
	}
	saved := map[*queue.Feature]bool{}
	for _, r := range rs {
		fmt.Printf("released\t%s\t%s\t%s\n", r.Feature.Feature, r.Step, r.ClaimedBy)
		if !saved[r.Feature] {
			saved[r.Feature] = true
			if err := s.Save(r.Feature); err != nil {
				return err
			}
		}
	}
	return nil
}

// finish is wf done: it completes the step once its done-when passes. A gate
// has its phase's, and three steps that are not gates have their own: the
// design review, which precedes Plan, its approval (FLOW-19), a refresh,
// which no phase seeds, the refresh's (FLOW-10), and an f6-merged-<n>, the
// merge of its work entry's pull request (FLOW-08).
func finish(s *queue.State, f *queue.Feature, st *queue.Step, o opts) error {
	// The tick and an attended session may both confirm a merge: the second
	// is refused, not logged twice (FLOW-04).
	if st.Status == "done" {
		return fmt.Errorf("%s is already done; nothing to confirm", st.ID)
	}
	if err := queue.Early(f, st); err != nil {
		return err
	}
	if queue.IsReviewGate(st) {
		if err := notMet(check.Review(env(s, o), f),
			"%s has no recorded approval (FLOW-19, FLOW-20)", st.ID); err != nil {
			return err
		}
	}
	if queue.IsGate(f, st) {
		err := notMet(check.Phase(env(s, o), f),
			"%s done-when not met; phase stays %d (FLOW-03)", st.ID, f.Phase)
		if err != nil {
			return err
		}
	}
	if queue.IsRefresh(st) {
		if err := notMet(check.Refresh(env(s, o), f),
			"%s done-when not met (FLOW-10)", st.ID); err != nil {
			return err
		}
	}
	if n, ok := queue.MergedFirst(st); ok {
		if err := notMet(check.MergedFirst(env(s, o), f, n), "%s done-when not met: "+
			"the work entry's PR is not merged (FLOW-08)", st.ID); err != nil {
			return err
		}
	}
	if _, ok := queue.MergedFirst(st); ok || queue.IsMerge(st) {
		recordMerges(s, f, o)
	}
	queue.Complete(f, st, o.worker, o.now)
	if f.Phase > 0 && f.Round == "feature" {
		// Branch setup forked the branch from the item's trunk: from now on
		// it is checked against that one (FLOW-20).
		return s.PinTrunks(f, o.worker, o.now)
	}
	return nil
}

// recordMerges writes each work entry's merge commit, once the merge
// confirmation has seen it, as the entry's merged, and the home's as
// pr.merged: the queue's record of each pull request the item opened and
// the commit it merged as, which later checks read (FLOW-03, FLOW-08).
func recordMerges(s *queue.State, f *queue.Feature, o opts) {
	if f.PR != nil && f.PR.Merged == "" {
		if sha := check.HomeMerge(env(s, o), f); sha != "" {
			f.PR.Merged = sha
			f.Log(o.now, o.worker, "%s merged as %s (FLOW-08)", s.ReposOf(f)[0],
				short(sha))
		}
	}
	for i, sha := range check.WorkMerges(env(s, o), f) {
		if sha != "" && f.Work[i].Merged == "" {
			f.Work[i].Merged = sha
			f.Log(o.now, o.worker, "%s merged as %s (FLOW-08)", f.Work[i].Repo,
				short(sha))
		}
	}
}

func answer(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if queue.Kind(o.worker) != "human" {
		return fmt.Errorf("only a human answers questions (FLOW-07)")
	}
	for i := range f.Questions {
		q := &f.Questions[i]
		if q.ID != o.question {
			continue
		}
		q.Answer = o.answer
		q.Status = map[string]string{"blocking": "answered",
			"assumed": "confirmed"}[q.Kind]
		f.Log(o.now, o.worker, "%s question %s %s: %s", q.Kind, q.ID, q.Status, o.answer)
		for j := range f.Steps {
			st := &f.Steps[j]
			if st.Status == "pending" && strings.HasSuffix(st.ID, "-answer-"+q.ID) {
				queue.Complete(f, st, o.worker, o.now)
			}
		}
		return s.Save(f)
	}
	return fmt.Errorf("%s has no question %q", f.Feature, o.question)
}

// back returns the feature to Design (-to 1, FLOW-06) or Implement (-to 3,
// FLOW-10) with the finding.
func back(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.worker == "" || o.why == "" {
		return fmt.Errorf("back needs -worker and -why (the finding, FLOW-06)")
	}
	if o.to != 1 && o.to != 3 {
		return fmt.Errorf("back -to is 1 (Design) or 3 (Implement), not %d", o.to)
	}
	queue.Back(f, o.worker, o.now, o.why, o.to)
	return s.Save(f)
}

// migrate moves every unfinished item onto the single feature round and the
// new process phases, once, after workflow-streamline merges. With -done it
// moves the done items to queue/done/, once, after queue-positions merges.
func migrate(s *queue.State, o opts) error {
	if o.worker == "" {
		return fmt.Errorf("migrate needs -worker")
	}
	if o.done {
		moved, err := s.MigrateDone(o.worker)
		for _, f := range moved {
			fmt.Printf("moved\t%s\tqueue/done/%s.yaml\n", f.Feature, f.Feature)
		}
		return err
	}
	changed, err := s.Migrate(o.worker, o.now)
	if err != nil {
		return err
	}
	for _, f := range changed {
		fmt.Printf("migrated\t%s\t%s/%d %s\n", f.Feature, f.Round, f.Phase,
			queue.PhaseName(f))
		if err := s.Save(f); err != nil {
			return err
		}
	}
	return nil
}

// newFeature queues a feature (the workflow-intake entry point).
func newFeature(s *queue.State, o opts) error {
	if o.feature == "" || o.title == "" || o.priority < 1 {
		return fmt.Errorf("new needs -feature, -title and -priority")
	}
	kind, holds, err := kindFlags(o)
	if err != nil {
		return err
	}
	if o.given["resumes"] && !o.held {
		return errors.New("-resumes needs -hold: it names when a held item resumes")
	}
	f := &queue.Feature{
		Feature: o.feature, Title: o.title, Priority: o.priority, Source: o.source,
		Kind: kind, Holds: holds, Follows: o.follows, Lead: o.lead, Program: o.program,
		Design: "docs/design/" + o.feature + ".md", Branch: "feat/" + o.feature,
	}
	taken, err := declare(s, f, o)
	if err != nil {
		return err
	}
	if err := s.Add(f, o.now, o.worker); err != nil {
		return err
	}
	if taken != "" {
		f.Log(o.now, o.worker, "%s", taken)
	}
	if err := accept(s, f, o); err != nil {
		return err
	}
	if err := holdOrEscalate(f, o); err != nil {
		return err
	}
	if err := s.Save(f); err != nil {
		return err
	}
	fmt.Printf("queued\t%s\tposition %d\n", f.Feature, f.Priority)
	return nil
}

// hold is wf hold: it puts an item already queued or in progress on hold,
// with its reason and when it resumes (FLOW-20).
func hold(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.worker == "" {
		return errors.New("hold needs -worker")
	}
	if err := f.PutOnHold(o.why, o.resumes, o.now, o.worker); err != nil {
		return err
	}
	if err := s.Save(f); err != nil {
		return err
	}
	q := f.Hold()
	fmt.Printf("held\t%s\t%s\tresumes: %s\n", f.Feature, q.ID, q.Resumes)
	return nil
}

// holdOrEscalate files a new item on hold (-hold) or with an escalation as
// its first step (-escalate), as new's flags ask (FLOW-20).
func holdOrEscalate(f *queue.Feature, o opts) error {
	if o.held {
		if err := f.PutOnHold(o.hold, o.resumes, o.now, o.worker); err != nil {
			return fmt.Errorf("-hold: %w", err)
		}
	}
	if o.escalate != "" {
		if err := f.Escalate(o.escalate, o.now, o.worker); err != nil {
			return fmt.Errorf("-escalate: %w", err)
		}
	}
	return nil
}

// record is wf record: it appends a decision the loop took in the human's
// place to the program records, or with -list prints them in Decided for
// you order (FLOW-20, Decision 13).
func record(s *queue.State, o opts) error {
	if o.list {
		var since time.Time
		if o.since != "" {
			t, err := time.Parse(time.RFC3339, o.since)
			if err != nil {
				return fmt.Errorf("-since: %w", err)
			}
			since = t
		}
		for _, r := range queue.DecidedForYou(s.Records) {
			if !r.At.Before(since) {
				fmt.Println("- " + r.Line())
			}
		}
		return nil
	}
	if o.feature != "" {
		if _, err := s.Find(o.feature); err != nil {
			return err
		}
	}
	r := queue.Record{At: o.now, By: o.worker, Kind: o.kind, Feature: o.feature,
		Repo: o.repository, Ref: o.ref, Note: o.note}
	if o.given["head"] {
		r.Head = o.head
	}
	if err := queue.AppendRecord(o.state, r); err != nil {
		return err
	}
	fmt.Printf("recorded\t%s\t%s\n", r.Kind, orDash(r.Feature))
	return nil
}

// reviewHuman is wf review-human: a design the umbrella test or the process
// test did not settle goes to the human's design review (FLOW-19, FLOW-20).
func reviewHuman(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.worker == "" {
		return errors.New("review-human needs -worker")
	}
	if err := queue.ToHumanReview(f, o.why, o.worker, o.now); err != nil {
		return err
	}
	return s.Save(f)
}

// tagNext is wf tag-next: the pre-release tags the loop may create on a
// repository's program trunk head, one a line, or why there are none
// (FLOW-20, Decision 15): the -dev tags, or with -rc the release candidates
// once -feature, the component's last phase, has merged (a17 (a)). With
// -due it appends a tag-due record for each, at the head it checked, and
// prints "due" lines: the cloud creates no tag, and the next native session
// on a machine that lists the repository creates each (FLOW-17).
func tagNext(s *queue.State, o opts) error {
	repo := o.repository
	if repo == "" {
		repo = s.Config.Repository
	}
	switch {
	case o.feature != "" && !o.rc:
		return fmt.Errorf("tag-next -feature names the last phase of an -rc")
	case o.due && o.worker == "":
		return errors.New("tag-next -due needs -worker, who records the tags due")
	}
	tagsFor := nextTags
	if o.rc {
		tagsFor = func(e check.Env, repo string) ([]string, string, string, error) {
			return nextRCs(e, repo, o.feature)
		}
	}
	tags, head, why, err := tagsFor(env(s, o), repo)
	if err != nil {
		return err
	}
	if len(tags) == 0 {
		fmt.Printf("none\t%s\t%s\n", repo, why)
		return nil
	}
	for _, t := range tags {
		if !o.due {
			fmt.Println(t)
			continue
		}
		kind := "-dev"
		if o.rc {
			kind = "-rc"
		}
		if err := queue.AppendRecord(o.state, queue.Record{At: o.now, By: o.worker,
			Kind: "tag-due", Feature: o.feature, Repo: repo, Head: head, Ref: t,
			Note: fmt.Sprintf("wf tag-next %s named it at the head it checked; a "+
				"native session creates it (FLOW-17)", kind)}); err != nil {
			return err
		}
		fmt.Printf("due\t%s\t%s\t%s\n", repo, t, head)
	}
	return nil
}

// nextTags and nextRCs name the tags tag-next proposes; tests replace them,
// as they read the GitHub check runs of the head.
var (
	nextTags = check.TagNext
	nextRCs  = check.TagNextRC
)

// tagsDue is wf tags-due: the tags due in each repository the machine lists
// in hosts.yaml, or in every repository with no -machine, one a line as
// repository, tag, commit, program trunk and the time it was recorded due
// (FLOW-17). native-tag.sh creates only a tag this lists.
func tagsDue(s *queue.State, o opts) error {
	repos := []string(nil)
	if o.machine != "" {
		m, err := s.Machine(o.machine)
		if err != nil {
			return err
		}
		repos = s.Lists(m)
	}
	for _, r := range queue.Due(s.Records, "") {
		if repos != nil && !slices.Contains(repos, r.Repo) {
			continue
		}
		fmt.Printf("%s\t%s\t%s\t%s\t%s\n", r.Repo, r.Ref, r.Head,
			orDash(s.Config.ProgramTrunkOf(r.Repo)), r.At.UTC().Format(time.RFC3339))
	}
	return nil
}

// programBody is wf program-body: the program records of a repository as
// the body of the pull request that lands its program trunk (FLOW-20).
func programBody(s *queue.State, o opts) error {
	repo := o.repository
	if repo == "" {
		repo = s.Config.Repository
	}
	fmt.Print(queue.ProgramBody(s.Records, repo))
	return nil
}

func orDash(v string) string {
	if v == "" {
		return "-"
	}
	return v
}

// move is wf move: the human places an open item (FLOW-05, LOOP-04).
func move(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if !o.given["to"] {
		return errors.New("move needs -to, the position asked for")
	}
	if err := s.Move(f, o.to, o.why, o.worker, o.now); err != nil {
		return err
	}
	if err := s.Save(f); err != nil {
		return err
	}
	fmt.Printf("moved\t%s\tposition %d\n", f.Feature, f.Priority)
	return nil
}

// declare sets what new's -repos, -areas, -seams and -adopts say on the item.
// With -follows and no -areas the item takes the repositories and areas of
// the item it follows, and declare returns the history line that says so.
func declare(s *queue.State, f *queue.Feature, o opts) (string, error) {
	f.Repos, f.Seams = list(o.repos), list(o.seams)
	if o.given["areas"] {
		// Given empty, the item declares that it changes no area.
		areas := append([]string{}, list(o.areas)...)
		f.Areas = &areas
	}
	if o.given["adopts"] {
		consumable, version, ok := strings.Cut(o.adopts, "@")
		if !ok || consumable == "" || version == "" {
			return "", fmt.Errorf("-adopts is <consumable>@<version>, not %q",
				o.adopts)
		}
		f.Adopts = &queue.Adopts{Consumable: consumable, Version: version}
	}
	if o.follows == "" {
		return "", nil
	}
	parent, err := s.Find(o.follows)
	if err != nil {
		return "", fmt.Errorf("-follows: %w", err)
	}
	if o.given["areas"] {
		return "", nil
	}
	return f.Inherit(parent, o.given["repos"]), nil
}

// accept marks the queued item urgent when -urgent asks, and refuses an item
// wf validate would fail, before anything is written.
func accept(s *queue.State, f *queue.Feature, o opts) error {
	if o.urgent {
		if err := s.MarkUrgent(f, o.worker, o.now); err != nil {
			return err
		}
	}
	if f.Lead != "" && !s.Serves(f.Lead) {
		return fmt.Errorf("-lead: no machine in hosts.yaml serves %s", f.Lead)
	}
	if f.Lead != "" {
		if err := s.MayLeadOn(f, f.Lead); err != nil {
			return fmt.Errorf("-lead: %w", err)
		}
	}
	if len(f.Seams) > 0 && !s.Tracked(f) {
		return fmt.Errorf("-seams is for a tracked item: wf declare copies the seams of "+
			"%s, which is homed here, from its design (FLOW-02)", f.Feature)
	}
	return errors.Join(s.Problems(f)...)
}

// areasFor returns the state and options wf areas works with: the queue
// repository's map and trunk, or with -repository that repository's map
// under repos/, its clone and its trunk. -rev absent is the trunk.
func areasFor(s *queue.State, o opts) (*queue.State, opts, error) {
	t, err := queueTrunk(s)
	if err != nil {
		return nil, o, err
	}
	o.trunkRev = t
	v, err := s.ForRepository(o.repository)
	if err != nil {
		return nil, o, err
	}
	if v != s {
		if o.repo, err = check.Clone(env(s, o), o.repository); err != nil {
			return nil, o, err
		}
		trunk, err := s.Config.Trunk(o.repository)
		if err != nil {
			return nil, o, err
		}
		o.trunkRev = "origin/" + trunk
	}
	if !o.given["rev"] {
		o.rev = o.trunkRev
		repo := o.repository
		if repo == "" {
			repo = s.Config.Repository
		}
		if pt := programInFlight(s, repo); pt != "" {
			o.rev = pt
		}
	}
	return v, o, nil
}

// queueTrunk is the queue repository's trunk ref, origin/<trunk> from its
// config.yaml entry. With no queue repository set, as in a state before
// config.yaml named one, it is origin/main, as before.
// itemTrunk is origin/<the branch the item works against in repo>: its
// trunk, or its program trunk (FLOW-20). With no queue repository set, as in
// a state before repositories entries, it is origin/main.
func itemTrunk(s *queue.State, f *queue.Feature, repo string) (string, error) {
	if repo == "" {
		return "origin/main", nil
	}
	t, err := s.TrunkFor(repo, f)
	if err != nil {
		return "", err
	}
	return "origin/" + t, nil
}

// programInFlight returns origin/<program trunk> of repo while an open
// program item works against it there, or "": wf areas -rev and wf drops
// -base default to it then (FLOW-20).
func programInFlight(s *queue.State, repo string) string {
	pt := s.Config.ProgramTrunkOf(repo)
	if pt == "" {
		return ""
	}
	for _, f := range s.Features {
		if f.Status != "done" && slices.Contains(s.ReposOf(f), repo) &&
			s.OnProgramTrunk(repo, f) {
			return "origin/" + pt
		}
	}
	return ""
}

func queueTrunk(s *queue.State) (string, error) {
	if s.Config.Repository == "" {
		return "origin/main", nil
	}
	t, err := s.Config.Trunk(s.Config.Repository)
	if err != nil {
		return "", err
	}
	return "origin/" + t, nil
}

// trunk is the trunk ref the command compares with.
func (o opts) trunk() string {
	if o.trunkRev != "" {
		return o.trunkRev
	}
	return "origin/main"
}

// list splits a comma-separated flag value.
func list(value string) []string {
	var out []string
	for _, v := range strings.Split(value, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// urgent marks a queued feature urgent, or with -clear removes the mark, for
// a human worker (FLOW-05).
func urgent(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.clear {
		err = s.ClearUrgent(f, o.worker, o.now)
	} else {
		err = s.MarkUrgent(f, o.worker, o.now)
	}
	if err != nil {
		return err
	}
	return s.Save(f)
}

// stateStep is wf state-step: a human records a process item's state step,
// the x4-state Seed adds at Close, or with -clear removes it (FLOW-03).
func stateStep(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if err := queue.SetStateStep(f, o.note, o.clear, o.worker, o.now); err != nil {
		return err
	}
	return s.Save(f)
}

// lead sets the feature's lead, or with -clear removes it, for any worker
// (FLOW-04, FLOW-09).
func lead(s *queue.State, o opts) error {
	if o.worker == "" {
		return errors.New("lead needs -worker")
	}
	if o.clear == (o.host != "") {
		return errors.New("lead needs -host NAME or -clear")
	}
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	to := ""
	if o.host != "" {
		to = "host:" + strings.TrimPrefix(o.host, "host:")
	}
	if err := s.SetLead(f, o.worker, to, o.now); err != nil {
		return err
	}
	return s.Save(f)
}

// kindFlags parses new's -kind and -holds; a plain feature stores no kind.
func kindFlags(o opts) (string, []string, error) {
	if o.kind != "" && o.kind != "feature" && o.kind != "process" {
		return "", nil, fmt.Errorf("-kind is feature or process, not %q", o.kind)
	}
	holds := list(o.holds)
	if len(holds) > 0 && o.kind != "process" {
		return "", nil, fmt.Errorf("-holds needs -kind process")
	}
	if o.kind == "process" {
		return "process", holds, nil
	}
	return "", nil, nil
}

// env is where the done-when checks look for this command line.
func env(s *queue.State, o opts) check.Env {
	return check.Env{Repo: o.repo, Checkouts: o.checkouts, Workflow: o.state, Run: o.run,
		State: s, GitHub: gitHub}
}

// gitHub is what the checks wf runs read from GitHub; nil reads it with the
// gh command (check.Env.GitHub). Only the tests set it.
var gitHub check.GitHub

// declareItem is wf declare: it copies what the item's design declares on
// its branch into the queue file, by the rule for where the item is and who
// asks (FLOW-02), and prints the history line.
func declareItem(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if err := s.MayDeclare(f, o.worker); err != nil {
		return err
	}
	d, err := check.Declarations(env(s, o), f)
	if err != nil {
		return err
	}
	if err := s.Declare(f, d, o.worker, o.now); err != nil {
		return err
	}
	fmt.Printf("%s\t%s\n", f.Feature, f.History[len(f.History)-1].Event)
	return s.Save(f)
}

// relate is wf relate: the human's word that two items collide, or with
// -clear that they no longer do by that word (FLOW-05).
func relate(s *queue.State, o opts) error {
	f, err := s.Find(o.feature)
	if err != nil {
		return err
	}
	if o.with == "" {
		return errors.New("relate needs -with, the item it collides with")
	}
	if err := s.Relate(f, o.with, o.clear, o.worker, o.now); err != nil {
		return err
	}
	return s.Save(f)
}

// relations is wf relations: each pair of open items that collide or are
// near, with the reason, in FLOW-05's order; with -feature only that item's
// pairs. Disjoint pairs are not printed, and a process item is outside the
// relations.
func relations(s *queue.State, o opts) error {
	var open []*queue.Feature
	for _, f := range s.Listed(false) {
		if !f.IsProcess() {
			open = append(open, f)
		}
	}
	if o.feature != "" {
		f, err := s.Find(o.feature)
		if err != nil {
			return err
		}
		if f.IsProcess() {
			fmt.Printf("%s is a process item: outside the relations (FLOW-05)\n",
				f.Feature)
			return nil
		}
	}
	printed := false
	for i, a := range open {
		for _, b := range open[i+1:] {
			if o.feature != "" && a.Feature != o.feature && b.Feature != o.feature {
				continue
			}
			r := s.Relation(a, b)
			if r.Kind != queue.Colliding && r.Kind != queue.Near {
				continue
			}
			first, second := a.Feature, b.Feature
			if second == o.feature {
				first, second = second, first
			}
			fmt.Printf("%s, %s: %s\n", first, second, r)
			printed = true
		}
	}
	if !printed {
		fmt.Println("none: every pair is disjoint")
	}
	return nil
}

func runChecks(s *queue.State, o opts, f *queue.Feature) bool {
	return printResults(check.Phase(env(s, o), f))
}

// git runs git in the code checkout and returns what it printed.
func git(repo string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err,
			strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// stale seeds a refresh on each item main has moved past, after the merge
// check (FLOW-08, FLOW-10). It prints one line for each item it changed or
// found merged or gone, and saves each item it changed.
func stale(s *queue.State, o opts) error {
	if o.worker == "" {
		return errors.New("stale needs -worker")
	}
	for _, f := range s.Ordered() {
		line, changed, err := staleItem(s, f, o)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Feature, err)
		}
		if line != "" {
			fmt.Println(line)
		}
		if changed {
			if err := s.Save(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// staleItem is wf stale for one item: the line to print, and whether the
// item changed. It looks at an item in progress and homed here that has a PR
// recorded and has not reached Close, or is a feature that merged main in
// Publish.
func staleItem(s *queue.State, f *queue.Feature, o opts) (string, bool, error) {
	hasPR := f.PR != nil && f.PR.Number > 0
	open := hasPR && f.Phase <= f.PublishPhase()+1
	if f.Status != "in_progress" || s.Tracked(f) || (!open && !f.MergedMainInPublish()) {
		return "", false, nil
	}
	if hasPR && check.Merged(env(s, o), f) {
		line, changed := staleMerged(f, o)
		return line, changed, nil
	}
	head, err := remoteHead(o.repo, f.Branch)
	if err != nil {
		return "", false, err
	}
	if head == "" {
		what := ""
		if hasPR {
			what = fmt.Sprintf("PR #%d is not merged and ", f.PR.Number)
		}
		return fmt.Sprintf("gone\t%s\t%sorigin/%s is gone: no refresh", f.Feature, what,
			f.Branch), false, nil
	}
	return staleSeed(s, f, head, o)
}

// staleSeed seeds the refresh of an item whose branch is on origin at head
// and whose PR, if it has one, is not merged, when it needs one and has none
// pending. A PR that waits for the merge is then not ready: its pr.ci is set
// to pending. An item sent back with its PR open gets none: its next Publish
// merges main at its start.
func staleSeed(s *queue.State, f *queue.Feature, head string, o opts) (string, bool,
	error,
) {
	waits := f.PR != nil && f.PR.Number > 0 && f.AtMerge()
	if f.PendingRefresh() != nil || (!waits && !f.MergedMainInPublish()) {
		return "", false, nil
	}
	trunk, err := itemTrunk(s, f, s.ReposOf(f)[0])
	if err != nil {
		return "", false, err
	}
	var pr *queue.PR
	if waits {
		pr = f.PR
	}
	note, err := staleNote(o.repo, trunk, f.Branch, head, pr)
	if err != nil {
		return "", false, err
	}
	notes := []string{}
	if note != "" {
		notes = append(notes, note)
	}
	more, err := staleWork(s, f, o, waits)
	if err != nil {
		return "", false, err
	}
	if note = strings.Join(append(notes, more...), "; "); note == "" {
		return "", false, nil
	}
	st := queue.SeedRefresh(f, note, o.worker, o.now)
	if waits {
		f.PR.CI = "pending"
	}
	return fmt.Sprintf("refresh\t%s\t%s\t%s", f.Feature, st.ID, note), true, nil
}

// staleMerged is wf stale for an item whose PR the human has merged: no
// refresh is seeded, since a push would bring the deleted branch back
// (FLOW-16). At its merge step the item is named with the wf done that
// confirms it, which the tick or an attended session runs (FLOW-04); wf stale
// does not run it, so the merge's own check stays the proof. In Publish
// nothing is done: its gate passes on the merge.
// Before Publish, the item was sent back with its PR open, and the merge
// supersedes its phases (FLOW-08).
func staleMerged(f *queue.Feature, o opts) (line string, changed bool) {
	switch {
	case f.AtMerge():
		const confirm = "merged: %[1]s (confirm: wf done -feature %[1]s -step %[2]s)"
		for _, st := range f.Steps {
			if st.Status == "pending" && queue.IsMerge(&st) {
				return fmt.Sprintf(confirm, f.Feature, st.ID), false
			}
		}
		return "merged: " + f.Feature, false
	case f.Phase < f.PublishPhase():
		queue.Landed(f, o.worker, o.now)
		return fmt.Sprintf("landed\t%s\tPR #%d merged while it was sent back: "+
			"moved to Close with %s (FLOW-08)", f.Feature, f.PR.Number,
			queue.StepID(f.Round, f.Phase, "escalate-returned")), true
	}
	return "", false
}

// remoteHead is the commit origin has for the branch, "" when it has none.
func remoteHead(repo, branch string) (string, error) {
	out, err := git(repo, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil || out == "" {
		return "", err
	}
	return strings.Fields(out)[0], nil
}

// staleWork is the refresh notes of the item's branches in its other
// repositories, each against its own trunk (FLOW-10), naming the repository.
// A repository where the branch is not on the remote has nothing to
// refresh.
func staleWork(s *queue.State, f *queue.Feature, o opts, waits bool) ([]string, error) {
	var out []string
	for _, w := range f.Work {
		dir, err := check.Clone(env(s, o), w.Repo)
		if err != nil {
			return nil, err
		}
		trunk, err := itemTrunk(s, f, w.Repo)
		if err != nil {
			return nil, err
		}
		head, err := remoteHead(dir, w.Branch)
		if err != nil {
			return nil, err
		}
		if head == "" {
			continue
		}
		var pr *queue.PR
		if waits && w.PR != nil && w.PR.Number > 0 {
			pr = w.PR
		}
		note, err := staleNote(dir, trunk, w.Branch, head, pr)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", w.Repo, err)
		}
		if note != "" {
			out = append(out, w.Repo+": "+note)
		}
	}
	return out, nil
}

// staleNote says why the branch needs a refresh, or "" when it needs none:
// its trunk has moved past it, or, for a PR that waits for the merge, the
// branch's head is not the commit pr.ci was read for. head is the branch's
// commit on origin, which the checkout must have fetched; pr is nil when no
// PR waits.
func staleNote(repo, trunk, branch, head string, pr *queue.PR) (string, error) {
	if _, err := git(repo, "cat-file", "-e", head+"^{commit}"); err != nil {
		return "", fmt.Errorf("origin/%s is at %s, which %s does not have: "+
			"git fetch origin, then run wf stale again", branch, short(head), repo)
	}
	if _, err := git(repo, "merge-base", "--is-ancestor", trunk, head); err != nil {
		return movedNote(repo, trunk, head)
	}
	if pr != nil && !pr.HeadIs(head) {
		was := "no commit"
		if pr.Head != "" {
			was = short(pr.Head)
		}
		return fmt.Sprintf("origin/%s is at %s, and pr.head records %s: pr.ci was read "+
			"for another commit", branch, short(head), was), nil
	}
	return "", nil
}

// movedNote is a refresh step's note when main has moved past the branch's
// head: where main is, how many commits the branch lacks, and the files
// those commits and the branch both change, which the consolidation pass
// reads first.
func movedNote(repo, trunk, head string) (string, error) {
	main, err := git(repo, "rev-parse", trunk)
	if err != nil {
		return "", err
	}
	count, err := git(repo, "rev-list", "--count", head+".."+trunk)
	if err != nil {
		return "", err
	}
	base, err := git(repo, "merge-base", trunk, head)
	if err != nil {
		return "", err
	}
	var changed [2][]string
	for i, rev := range []string{trunk, head} {
		out, err := git(repo, "diff", "--name-only", "--no-renames", base, rev)
		if err != nil {
			return "", err
		}
		changed[i] = strings.Fields(out)
	}
	var both []string
	for _, p := range changed[0] {
		if slices.Contains(changed[1], p) {
			both = append(both, p)
		}
	}
	commits := "commits"
	if count == "1" {
		commits = "commit"
	}
	overlap := "no file changed by both"
	if len(both) > 0 {
		overlap = "both change " + strings.Join(both, ", ")
	}
	return fmt.Sprintf("%s at %s: %s %s since the branch merged it; %s",
		strings.TrimPrefix(trunk, "origin/"), short(main), count, commits, overlap), nil
}

// short abbreviates a commit id to 7 digits.
func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// printResults prints each check's outcome and reports whether all passed.
func printResults(rs []check.Result) bool {
	for _, r := range rs {
		mark := "ok  "
		if !r.OK {
			mark = "FAIL"
		}
		fmt.Printf("%s %s: %s\n", mark, r.Name, lastLines(r.Info, 6))
	}
	return check.OK(rs)
}

// drops compares main's tier 1 report with the branch's (FLOW-14).
func drops(o opts) error {
	if o.mainReport == "" || o.branchReport == "" {
		return fmt.Errorf("drops needs -main and -branch")
	}
	was, err := os.ReadFile(o.mainReport)
	if err != nil {
		return err
	}
	now, err := os.ReadFile(o.branchReport)
	if err != nil {
		return err
	}
	if !printResults(check.Drops(o.repo, o.base, o.head, was, now)) {
		return fmt.Errorf(
			"the branch drops main's tier 1 findings without an approved rule change")
	}
	return nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n     ")
}

// gate decides whether a machine's scheduled native session should start an
// agent, or (-record) stamps what a finished session saw.
func gate(s *queue.State, o opts) error {
	if o.machine == "" || o.stamp == "" {
		return fmt.Errorf("gate needs -machine and -stamp")
	}
	m, err := s.Machine(o.machine)
	if err != nil {
		return err
	}
	last, err := queue.ReadStamp(o.stamp)
	if err != nil {
		return err
	}
	g, err := s.Gate(m, o.repo, last, o.sweepDays, o.now)
	if err != nil {
		return err
	}
	if o.record {
		fmt.Printf("recorded\t%s\n", g.Print)
		return queue.WriteStamp(o.stamp, queue.GateStamp{Print: g.Print, At: o.now})
	}
	for _, r := range g.Reasons {
		fmt.Println(r)
	}
	if !g.Run {
		return errIdle
	}
	return nil
}

// validateCandidate is wf validate -areas: the candidate map's checks and
// what it does to the open items (FLOW-05).
func validateCandidate(s *queue.State, o opts) error {
	m, err := queue.LoadAreas(o.areas)
	if err != nil {
		return err
	}
	c := s.WithAreas(m)
	errs := c.Validate()
	for _, e := range errs {
		fmt.Println(e)
	}
	changed := false
	var open []*queue.Feature
	for _, f := range s.Listed(false) {
		if !f.IsProcess() {
			open = append(open, f)
		}
	}
	for i, a := range open {
		for _, b := range open[i+1:] {
			was, is := s.Relation(a, b), c.Relation(a, b)
			if was.Kind != is.Kind || was.Reason != is.Reason {
				fmt.Printf("%s, %s: %s -> %s\n", a.Feature, b.Feature, was, is)
				changed = true
			}
		}
	}
	if !changed {
		fmt.Println("relations: no change")
	}
	if err := candidateInFlight(s, c, o); err != nil {
		return err
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d problems", len(errs))
	}
	return nil
}

// candidateInFlight is wf validate -areas's check of the branches in
// flight and of the trunk's tree with the candidate map c, run with -repo.
func candidateInFlight(s, c *queue.State, o opts) error {
	if !o.given["repo"] {
		fmt.Println("in-flight branches: not checked")
		return nil
	}
	trunk, err := queueTrunk(s)
	if err != nil {
		return err
	}
	outside, err := inFlight(c, o.repo, trunk)
	if err != nil {
		return err
	}
	if err := tracedTree(c, o.repo, trunk); err != nil {
		return err
	}
	if outside > 0 {
		return fmt.Errorf("%d items would be outside their areas: settle them "+
			"before the map is saved (FLOW-05)", outside)
	}
	return nil
}

// inFlight prints each path of a declared item in progress that the state's
// map puts outside the item's areas, which is the gates' diff check run with
// that map, and returns how many items it named.
func inFlight(s *queue.State, repo, trunk string) (int, error) {
	named := 0
	for _, f := range s.Ordered() {
		if f.Status != "in_progress" || f.IsProcess() || s.Tracked(f) || f.Areas == nil ||
			f.Branch == "" {
			continue
		}
		if _, err := git(repo, "rev-parse", "--verify", "--quiet",
			"refs/remotes/origin/"+f.Branch); err != nil {
			fmt.Printf("%s: origin/%s is not on the remote: not checked\n", f.Feature,
				f.Branch)
			continue
		}
		out, err := git(repo, "diff", "--name-only", "--no-renames",
			trunk+"...origin/"+f.Branch)
		if err != nil {
			return 0, err
		}
		was := named
		for _, p := range strings.Fields(out) {
			area, err := s.Areas.AreaOf(p)
			if err != nil {
				return 0, err
			}
			if p != f.Design && !slices.Contains(*f.Areas, area) {
				fmt.Printf("%s: %s would be in %s, outside its areas %v\n",
					f.Feature, p, area, *f.Areas)
				if named == was {
					named++
				}
			}
		}
	}
	if named == 0 {
		fmt.Println("in-flight branches: every declared item stays inside its areas")
	}
	return named, nil
}

// tracedTree prints the state's map compared with the paths of origin/main:
// a pattern added ahead of its tree is printed as expected.
func tracedTree(s *queue.State, repo, trunk string) error {
	files, err := treeFiles(repo, trunk)
	if err != nil {
		return err
	}
	c, err := s.CheckAreas(files, nil, false)
	if err != nil {
		return err
	}
	for _, l := range c.Lines {
		fmt.Println(trunk + ": " + l)
	}
	return nil
}

// treeFiles lists the files of the revision's tree.
func treeFiles(repo, rev string) ([]string, error) {
	out, err := git(repo, "ls-tree", "-r", "--name-only", rev)
	if err != nil {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// areasCmd is wf areas -list and -check, of the queue repository's map or,
// with -repository, of that repository's under repos/.
func areasCmd(s *queue.State, o opts) error {
	s, o, err := areasFor(s, o)
	if err != nil {
		return err
	}
	if s.Areas == nil {
		return fmt.Errorf("%s has no areas.yaml: each repository is one exclusive area",
			o.state)
	}
	switch {
	case o.list:
		m := s.Areas
		for _, name := range m.Names() {
			a := m.Areas[name]
			line := name + "\t" + a.Mode
			if name == m.CatchAll {
				line += "\tcatch-all"
			}
			if len(a.Paths) > 0 {
				line += "\tpaths: " + strings.Join(a.Paths, ", ")
			}
			if len(a.Reaches) > 0 {
				line += "\treaches: " + strings.Join(a.Reaches, ", ")
			}
			fmt.Println(line)
		}
		return nil
	case o.check:
		return checkAreas(s, o)
	}
	return errors.New("areas needs -check or -list")
}

// checkAreas is wf areas -check. It is a report: what it finds does not fail
// it, and only a failure to run does.
func checkAreas(s *queue.State, o opts) error {
	sha, err := git(o.repo, "rev-parse", o.rev+"^{commit}")
	if err != nil {
		return err
	}
	files, err := treeFiles(o.repo, sha)
	if err != nil {
		return err
	}
	var edges []queue.Edge
	if o.edges != "" {
		r := os.Stdin
		if o.edges != "-" {
			if r, err = os.Open(o.edges); err != nil {
				return err
			}
			defer func() { _ = r.Close() }()
		}
		if edges, err = queue.ParseEdges(r); err != nil {
			return err
		}
	}
	c, err := s.CheckAreas(files, edges, o.edges != "")
	if err != nil {
		return err
	}
	for _, l := range c.Lines {
		fmt.Println(l)
	}
	if c.Differences == 0 {
		fmt.Printf("no difference from %s at %s\n", o.rev, short(sha))
	} else {
		fmt.Printf("%d differences from %s at %s\n", c.Differences, o.rev, short(sha))
	}
	if o.rev != o.trunk() {
		return nil
	}
	return s.RecordAreas(sha, c)
}
