package queue

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Declaration is what an item's design declares, as wf declare copies it into
// the queue file (FLOW-02): the front matter's repos, areas, seams, the rule
// IDs of its rule_changes, alters_relationships and design_review.
type Declaration struct {
	// Commit is the commit of the item's branch the design was read at,
	// which the queue file records as declared.
	Commit       string
	Repos        []string
	Areas        *[]string
	Seams        []string
	RulesChanged []string
	Alters       *bool
	DesignReview string
	// MergeFirst are the design's merge_first: the repositories after the
	// home whose pull request merges before the home's is ready (FLOW-08).
	MergeFirst []string
	// Live are the repositories of the item's work entries whose branch
	// exists on that repository's remote: an entry the declaration would
	// drop is refused while its branch exists.
	Live []string
	// Within is the design an added driver's area is judged in after Design.
	Within Within
}

// Within is the design an agent's added driver's area is judged in, once
// Design is done: the item's design at the commit its last approval or
// approved amendment names, not on the branch, which the same agent is
// editing.
type Within struct {
	// Commit is the commit the design's last approval names. It is empty
	// with OnBranch, and when the design has neither an approval nor a
	// skipped review.
	Commit string
	// OnBranch says the design's review was skipped: it has no approved
	// commit, so it was read on the branch, and the history line says so.
	OnBranch bool
	// Areas are the areas that design declares.
	Areas *[]string
	// Drivers are that design's drivers.
	Drivers []string
}

// An agent's declaration after Design is refused in one of two ways
// (FLOW-06). jeffs: the change is Jeff's, asked as one blocking question,
// with no return. designChange: a repository, a rule change or the merge
// order is new work, which Design and its review decide.
const (
	jeffs = "Jeff's to change: ask with wf declare -ask, and the item stays " +
		"in its phase (FLOW-06)"
	designChange = "a design change: back to Design (FLOW-06)"
)

// Declare copies what the item's design declares into its queue file and
// records the commit as declared (FLOW-02). What it accepts depends on where
// the item is and who asks:
//
//   - Until Design is done, any value from any worker; but with
//     design_review: skip a change that narrows is refused, since the review
//     is where the human agrees to more room (FLOW-19).
//   - After Design, from an agent only added areas, each in the area map; a
//     driver's area only where the approved design (Within) lists the driver
//     and declares no shared area. A changed repository, rule change or
//     merge order is a design change, for a return to Design; every other
//     difference is Jeff's (FLOW-06): Ask raises it as one blocking question.
//   - After Design, any value from a human: this is how the review narrows,
//     how Jeff's answer to such a question is applied, and how an item that
//     finished Design before wf declare is declared.
//
// No declaration is accepted that adds a limit finding to Validate: the
// change is applied, the limits' predicate is run, and the item is restored
// when a set is newly over. A process item is outside the relations, so only
// its repos are recorded.
func (s *State) Declare(f *Feature, d Declaration, worker string, now time.Time) error {
	if err := s.MayDeclare(f, worker); err != nil {
		return err
	}
	if !commitRe.MatchString(d.Commit) {
		return fmt.Errorf("the design's commit %q is not a commit id", d.Commit)
	}
	to := s.target(f, d)
	within, err := s.declarable(f, to, d, worker)
	if err != nil {
		return err
	}
	changes := s.changes(f, to, within)
	if d.Within.OnBranch && len(within) > 0 {
		changes += " (design on the branch: review skipped)"
	}
	work, err := declaredWork(f, to.Repos, d.MergeFirst, d.Live)
	if err != nil {
		return err
	}
	if w := workChange(f.Work, work); w != "" {
		if changes == "nothing changed" {
			changes = ""
		} else {
			changes += "; "
		}
		changes += "work " + w
	}
	before, was := *f, s.limitFindings()
	f.Repos, f.Areas, f.Seams, f.RulesChanged = to.Repos, to.Areas, to.Seams, to.RulesChanged
	f.Work = work
	f.AltersRelationships, f.DesignReview = to.Alters, to.DesignReview
	if f.Lead != "" {
		// A lead says where the work must run: wf declare never clears it,
		// and refuses repositories no machine serving it lists (FLOW-04).
		if err := s.MayLeadOn(f, f.Lead); err != nil {
			*f = before
			return fmt.Errorf("%v; wf declare changed nothing", err)
		}
	}
	if flips := s.trunkFlips(f); flips != "" {
		*f = before
		return fmt.Errorf("the declaration would change the trunk the item recorded "+
			"(%s); wf declare changed nothing: back to Design to split it (FLOW-06, "+
			"FLOW-20)", flips)
	}
	if over := s.newLimitFindings(was); len(over) > 0 {
		*f = before
		then := jeffs
		if f.Phase <= 1 {
			then = "raise a blocking question (FLOW-07)"
		}
		return fmt.Errorf("%s; wf declare changed nothing: %s", strings.Join(over, "; "),
			then)
	}
	f.Declared = d.Commit
	f.Log(now, worker, "declared at %s: %s", d.Commit, changes)
	return s.PinTrunks(f, worker, now)
}

// declaredWork is the item's work as the design declares it: one entry per
// repository after the home, on the home's branch name, first when
// merge_first names it. An entry it keeps keeps its pull request and merge.
// It refuses to drop an entry whose branch is live on its remote: the
// branch would then be one no gate sees.
func declaredWork(f *Feature, repos, mergeFirst, live []string) ([]Work, error) {
	var out []Work
	for i, r := range repos {
		if i == 0 {
			continue
		}
		w := Work{Repo: r, Branch: f.Branch}
		for _, old := range f.Work {
			if old.Repo == r {
				w.PR, w.Merged, w.Trunk = old.PR, old.Merged, old.Trunk
			}
		}
		w.First = slices.Contains(mergeFirst, r)
		out = append(out, w)
	}
	for _, old := range f.Work {
		if !slices.ContainsFunc(out, func(w Work) bool { return w.Repo == old.Repo }) &&
			slices.Contains(live, old.Repo) {
			return nil, fmt.Errorf("%s: the design no longer names %s, but the "+
				"item's branch %s exists there; wf declare changed nothing "+
				"(FLOW-16)",
				f.Feature, old.Repo, old.Branch)
		}
	}
	return out, nil
}

// mergeFirstOf is the declaration's merge_first, limited to the repositories
// it names after the home, as declaredWork reads it.
func mergeFirstOf(d Declaration) []string {
	var out []string
	for i, r := range d.Repos {
		if i > 0 && slices.Contains(d.MergeFirst, r) {
			out = append(out, r)
		}
	}
	return out
}

// mergeFirstChange describes how the declaration changes which work entries
// are first, or "". An item declared before work existed gains its entries
// at its next declaration, which changes no repository, so it has none.
func mergeFirstChange(f *Feature, to Declaration) string {
	if len(f.Work) == 0 {
		return ""
	}
	var was []string
	for _, w := range f.Work {
		if w.First {
			was = append(was, w.Repo)
		}
	}
	return delta(was, mergeFirstOf(to))
}

// workChange describes the change of the work entries' repositories and
// their first marks, or "".
func workChange(was, now []Work) string {
	names := func(ws []Work) []string {
		var out []string
		for _, w := range ws {
			n := w.Repo
			if w.First {
				n += " (first)"
			}
			out = append(out, n)
		}
		return out
	}
	return delta(names(was), names(now))
}

// MayDeclare says why the item has nothing for wf declare to copy, before its
// design is read: no worker is named, the item is tracked, whose design is in
// a repository wf cannot read, or it is done.
func (s *State) MayDeclare(f *Feature, worker string) error {
	switch {
	case worker == "":
		return errors.New("wf declare needs -worker")
	case s.Tracked(f):
		return fmt.Errorf("%s is tracked: wf cannot read its design in %s; wf new "+
			"records what it declares", f.Feature, s.Home(f))
	case f.Status == "done":
		return fmt.Errorf("%s is done", f.Feature)
	}
	return nil
}

// target is what the declaration makes of the item's declared fields. A
// process item keeps all but its repos and their work: the relations do not
// read the rest.
func (s *State) target(f *Feature, d Declaration) Declaration {
	if !f.IsProcess() {
		return d
	}
	review := f.DesignReview
	if s.Config.HasProgramTrunk() {
		// While FLOW-20 stands a process item's Design records which review
		// settles it: the process test or the human's (FLOW-20).
		review = d.DesignReview
	}
	return Declaration{Repos: d.Repos, Areas: f.Areas, Seams: f.Seams,
		RulesChanged: f.RulesChanged, Alters: f.AltersRelationships,
		DesignReview: review, MergeFirst: d.MergeFirst, Live: d.Live}
}

// declarable applies the rule for where the item is and who asks. For an
// agent's widening it returns, for each added driver's area, why it is
// within the approved design.
func (s *State) declarable(
	f *Feature, to, d Declaration, worker string,
) (map[string]string, error) {
	switch {
	case f.Phase <= 1:
		how := s.Narrows(f, to.Repos, to.Areas)
		if how != "" && to.DesignReview == "skip" {
			return nil, fmt.Errorf("%s: %s: narrowing needs the design review "+
				"(FLOW-19)", f.Feature, how)
		}
	case Kind(worker) == "human":
	default:
		return s.widening(f, to, d.Within)
	}
	return nil, nil
}

// reposOr returns the repositories as ReposOf reads a written list: a design
// or a queue file that names none works only in the queue's repository.
func (s *State) reposOr(repos []string) []string {
	if len(repos) > 0 {
		return repos
	}
	return []string{s.Config.Repository}
}

// Narrows says how the repositories and areas narrow what the queue records
// for the item, or "": a repository or an area the queue has is removed, or
// areas are declared where the queue has none, which ends the item's
// collision with every item in its repositories. Narrowing claims more room
// to run beside other items than the human agreed to.
func (s *State) Narrows(f *Feature, repos []string, areas *[]string) string {
	if gone := minus(s.ReposOf(f), s.reposOr(repos)); len(gone) > 0 {
		return "it removes the repository " + strings.Join(gone, ", ")
	}
	switch {
	case areas == nil:
		return ""
	case f.Areas == nil:
		return "it declares areas where the queue records none"
	}
	if gone := minus(*f.Areas, *areas); len(gone) > 0 {
		return "it removes the area " + strings.Join(gone, ", ")
	}
	return ""
}

// minus returns the names of a that b lacks, in a's order.
func minus(a, b []string) []string {
	var out []string
	for _, n := range a {
		if !slices.Contains(b, n) {
			out = append(out, n)
		}
	}
	return out
}

// delta is "+x -y" for the names added to and removed from was.
func delta(was, now []string) string {
	var out []string
	for _, n := range minus(now, was) {
		out = append(out, "+"+n)
	}
	for _, n := range minus(was, now) {
		out = append(out, "-"+n)
	}
	return strings.Join(out, " ")
}

func sameAreas(a, b *[]string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return delta(*a, *b) == ""
}

func boolOrUnset(b *bool) string {
	if b == nil {
		return "unset"
	}
	return fmt.Sprint(*b)
}

func orUnset(v string) string {
	if v == "" {
		return "unset"
	}
	return v
}

// changes describes what the declaration changes in the item's queue file,
// for its history. within gives, for an added area, why it is within the
// approved design.
func (s *State) changes(f *Feature, to Declaration, within map[string]string) string {
	var out []string
	add := func(field, change string) {
		if change != "" {
			out = append(out, field+" "+change)
		}
	}
	add("repos", delta(s.ReposOf(f), s.reposOr(to.Repos)))
	add("areas", areasChange(f.Areas, to.Areas, within))
	add("seams", delta(f.Seams, to.Seams))
	add("rules_changed", delta(f.RulesChanged, to.RulesChanged))
	if was, now := boolOrUnset(f.AltersRelationships), boolOrUnset(to.Alters); was != now {
		add("alters_relationships", was+" -> "+now)
	}
	if f.DesignReview != to.DesignReview {
		add("design_review", orUnset(f.DesignReview)+" -> "+orUnset(to.DesignReview))
	}
	if len(out) == 0 {
		return "nothing changed"
	}
	return strings.Join(out, "; ")
}

// areasChange describes a change of the areas: the names added and removed,
// or the step between undeclared and declared.
func areasChange(was, now *[]string, within map[string]string) string {
	switch {
	case was == nil && now == nil:
		return ""
	case now == nil:
		return "undeclared, were " + listOrNone(*was)
	case was == nil:
		return "declared: " + listOrNone(*now)
	}
	var out []string
	for _, n := range minus(*now, *was) {
		if why := within[n]; why != "" {
			n += " (" + why + ")"
		}
		out = append(out, "+"+n)
	}
	for _, n := range minus(*was, *now) {
		out = append(out, "-"+n)
	}
	return strings.Join(out, " ")
}

func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// widening is the rule for an agent once Design is done: the declaration may
// differ from the queue file only by added areas, each of which the map has.
// It returns, for each added driver's area, why it is within the approved
// design.
func (s *State) widening(f *Feature, to Declaration, w Within) (map[string]string, error) {
	var differs []string
	for field, change := range map[string]string{
		"repos":         delta(s.ReposOf(f), s.reposOr(to.Repos)),
		"rules_changed": delta(f.RulesChanged, to.RulesChanged),
		"merge_first":   mergeFirstChange(f, to),
	} {
		if change != "" {
			differs = append(differs, field+" "+change)
		}
	}
	then := jeffs
	if len(differs) > 0 {
		then = designChange
	}
	if change := delta(f.Seams, to.Seams); change != "" {
		differs = append(differs, "seams "+change)
	}
	if was, now := boolOrUnset(f.AltersRelationships), boolOrUnset(to.Alters); was != now {
		differs = append(differs, "alters_relationships "+was+" -> "+now)
	}
	if f.DesignReview != to.DesignReview {
		differs = append(differs, "design_review "+orUnset(f.DesignReview)+" -> "+
			orUnset(to.DesignReview))
	}
	var added []string
	switch {
	case f.Areas == nil || to.Areas == nil:
		if change := areasChange(f.Areas, to.Areas, nil); change != "" {
			differs = append(differs, "areas "+change)
		}
	default:
		if gone := minus(*f.Areas, *to.Areas); len(gone) > 0 {
			differs = append(differs, "areas -"+strings.Join(gone, " -"))
		}
		added = minus(*to.Areas, *f.Areas)
	}
	if len(differs) > 0 {
		slices.Sort(differs)
		return nil, fmt.Errorf("%s: %s: %s", f.Feature, strings.Join(differs, "; "),
			then)
	}
	return s.addedWithin(f, added, w)
}

// addedWithin judges the areas an agent adds after Design. One the map
// lacks is a wrong name, not a question; a driver's area outside the
// approved design is Jeff's. It returns why each added driver's area is
// within the design.
func (s *State) addedWithin(f *Feature, added []string, w Within) (map[string]string, error) {
	within := map[string]string{}
	for _, area := range added {
		if s.Areas == nil || !s.Areas.Has(area) {
			return nil, fmt.Errorf("%s: area %s is not in the area map: use an "+
				"area of the map (wf areas -list)", f.Feature, area)
		}
		why, err := s.within(f, area, w)
		if err != nil {
			return nil, fmt.Errorf("%s: %w: %s", f.Feature, err, jeffs)
		}
		if why != "" {
			within[area] = why
		}
	}
	return within, nil
}

// within judges an added area of the map. A driver's
// area, which holds that driver's tree, is the one kind an agent adds only
// inside the approved design: the design lists the driver and declares no
// shared area, since a change to a shared package lists every driver and
// edits none of their trees. A driver's tree the design did not plan to edit
// can add a validation host, which is Jeff's choice. within returns why such
// an area is inside the design, and "" for any other area of the map.
func (s *State) within(f *Feature, area string, w Within) (string, error) {
	m := s.Areas
	driver := ""
	for _, d := range sortedDrivers(m) {
		if m.Implies.Drivers[d] == area {
			driver = d
		}
	}
	if driver == "" {
		return "", nil
	}
	if w.Commit == "" && !w.OnBranch {
		return "", fmt.Errorf("area %s, the tree of the driver %s, is added, and "+
			"there is no approved design to judge it in: the design has no approval "+
			"and its review was not skipped", area, driver)
	}
	design := "the approved design (at " + w.Commit + ")"
	if w.OnBranch {
		design = "the design on the branch, whose review was skipped"
	}
	if !slices.Contains(w.Drivers, driver) {
		return "", fmt.Errorf("area %s is outside %s: it is the tree of the driver %s, "+
			"which that design does not list", area, design, driver)
	}
	if shared := s.declaresShared(f, w); shared != "" {
		return "", fmt.Errorf("area %s is outside %s: it declares the shared "+
			"area %s, so it lists the driver %s without editing its tree",
			area, design, shared, driver)
	}
	return "within drivers: " + driver, nil
}

// sortedDrivers are the drivers the map gives an area, in name order.
func sortedDrivers(m *AreaMap) []string {
	out := make([]string, 0, len(m.Implies.Drivers))
	for d := range m.Implies.Drivers {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// Ask raises one blocking question on an item in progress, for an amendment
// of its approved design that is Jeff's to make (FLOW-06): the next free
// q<N>, with a human step <phase>-answer-q<N> that wf answer completes. The
// item stays in its phase; the open question keeps unattended workers off
// its steps until Jeff answers. options are the answers the question
// offers, the recommended one first; with none it is a yes or no, yes
// recommended. It returns the question's id.
func (f *Feature) Ask(
	text string, options []string, worker string, now time.Time,
) (string, error) {
	switch {
	case worker == "":
		return "", errors.New("wf declare -ask needs -worker")
	case strings.TrimSpace(text) == "":
		return "", errors.New("wf declare -ask needs the question: the change and why")
	case f.Status != "in_progress":
		return "", fmt.Errorf("%s is %s: only an item in progress is asked about",
			f.Feature, f.Status)
	}
	id := f.nextQuestionID()
	answer := Step{ID: StepID(f.Round, f.Phase, "answer-"+id), Phase: f.Phase,
		Affinity: "human", Status: "pending"}
	if f.hasStep(answer.ID) {
		return "", fmt.Errorf("%s already has a step %s", f.Feature, answer.ID)
	}
	if len(options) == 0 {
		options = []string{"yes", "no"}
	}
	if slices.ContainsFunc(options, func(o string) bool {
		return strings.TrimSpace(o) == ""
	}) {
		return "", errors.New("wf declare -ask: an -option is empty")
	}
	f.Questions = append(f.Questions, Question{ID: id, Kind: "blocking", Status: "open",
		Question: text, Options: options, Recommended: options[0]})
	f.Steps = append([]Step{answer}, f.Steps...)
	f.Log(now, worker, "asked %s (%s), no phase change: %s", id, answer.ID, text)
	return id, nil
}

// declaresShared returns a shared area (the map's implies.shared) that the
// approved design or the queue file declares, or "". The queue file counts
// too: a human's declaration after the approval is part of the design the
// approval names.
func (s *State) declaresShared(f *Feature, w Within) string {
	for _, areas := range []*[]string{w.Areas, f.Areas} {
		if areas == nil {
			continue
		}
		for _, a := range *areas {
			if slices.Contains(s.Areas.Implies.Shared, a) {
				return a
			}
		}
	}
	return ""
}

// limitFindings are Validate's limit findings as the state stands, by their
// text.
func (s *State) limitFindings() map[string]bool {
	out := map[string]bool{}
	for _, err := range s.validateLimits() {
		out[err.Error()] = true
	}
	return out
}

// newLimitFindings returns the limit findings the state has that was lacks.
func (s *State) newLimitFindings(was map[string]bool) []string {
	var out []string
	for _, err := range s.validateLimits() {
		if !was[err.Error()] {
			out = append(out, err.Error())
		}
	}
	return out
}

// Relate records, or with clear removes, the human's word that the item
// collides with the named item, whatever the areas say (FLOW-05). Only a
// human worker may: it changes what may run side by side. It is refused, as
// a declaration is, when the collision would put a limit over.
func (s *State) Relate(f *Feature, with string, clear bool, worker string, now time.Time,
) error {
	if Kind(worker) != "human" {
		return errors.New("only a human names a collision (FLOW-05)")
	}
	if _, err := s.Find(with); err != nil {
		return err
	}
	has := slices.Contains(f.CollidesWith, with)
	switch {
	case with == f.Feature:
		return fmt.Errorf("%s cannot collide with itself", f.Feature)
	case clear && !has:
		return fmt.Errorf("%s does not name %s in collides_with", f.Feature, with)
	case clear:
		f.CollidesWith = slices.DeleteFunc(slices.Clone(f.CollidesWith),
			func(n string) bool { return n == with })
		f.Log(now, worker, "no longer collides with %s by the human's word (FLOW-05)",
			with)
		return nil
	case has:
		return fmt.Errorf("%s already names %s in collides_with", f.Feature, with)
	}
	before, was := f.CollidesWith, s.limitFindings()
	f.CollidesWith = append(slices.Clone(f.CollidesWith), with)
	if over := s.newLimitFindings(was); len(over) > 0 {
		f.CollidesWith = before
		return fmt.Errorf("%s; wf relate changed nothing", strings.Join(over, "; "))
	}
	f.Log(now, worker, "collides with %s: named by the human (FLOW-05)", with)
	return nil
}
