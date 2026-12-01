package check

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/buildwarden/buildwarden/tools/workflow/queue"
)

// approvedRe finds an approval in the design's Design review section: each
// approval names the commit the approved design was read at (FLOW-19): the
// human's "approved at", or, while FLOW-20 stands, a passed umbrella test or
// process test. The phrase may wrap across lines.
var approvedRe = regexp.MustCompile("(?i)(approved|umbrella\\s+test\\s+passed|" +
	"process\\s+test\\s+passed)\\s+at\\s+`?([0-9a-f]{7,40})")

// ruleApprovedRe finds the `rule change <ID> approved at <sha>` lines older
// designs carry; they are read past. The phrase may wrap across lines.
var ruleApprovedRe = regexp.MustCompile(
	"(?i:rule\\s+change)\\s+`?([A-Z]+-\\d{2})`?\\s+(?i:approved\\s+at)\\s+`?([0-9a-f]{7,40})")

// entryHeadRe matches the head of a Design review entry: its ID, r<N>,
// optionally after "Re-review".
var entryHeadRe = regexp.MustCompile(`^(?:Re-review\s+)?r\d+\b`)

// approvals returns the commits of the design's recorded approvals, oldest
// first, one per review entry (FLOW-19). An entry is a top-level bullet of the
// Design review section whose head is its ID; its approval is the first
// `approved at <sha>` in the whole bullet whose sha no earlier entry recorded,
// so a citation of an older approval, in the entry or in a bullet that is not
// an entry, neither moves the baseline nor counts as an approval. A
// `rule change <ID> approved at <sha>` line, which older designs carry, is
// not one, and a process test's line is one only for a process item
// (FLOW-20).
func approvals(d *Design, process bool) []string {
	out, _ := approvalEntries(d, process)
	return out
}

// approvalEntries returns approvals' commits and, with them, the index of
// the last approving entry among the section's top-level bullets.
func approvalEntries(d *Design, process bool) (out []string, last int) {
	for i, b := range reviewBullets(d.Sections["Design review"]) {
		b = ruleApprovedRe.ReplaceAllString(b, "")
		if !entryHeadRe.MatchString(bulletHead(b)) {
			continue
		}
		for _, m := range approvedRe.FindAllStringSubmatch(b, -1) {
			if !process && strings.HasPrefix(strings.ToLower(m[1]), "process") {
				continue
			}
			if !citedEarlier(out, m[2]) {
				out, last = append(out, m[2]), i
				break
			}
		}
	}
	return out, last
}

// citedEarlier reports whether an earlier entry recorded sha, a citation and not
// this entry's approval; two abbreviations of one commit match by prefix.
func citedEarlier(earlier []string, sha string) bool {
	for _, e := range earlier {
		if strings.HasPrefix(e, sha) || strings.HasPrefix(sha, e) {
			return true
		}
	}
	return false
}

// amendmentHeadRe matches the head of an amendment's bullet in the Design
// review section (FLOW-06).
var amendmentHeadRe = regexp.MustCompile(`(?i)^amendment\b`)

// questionRe finds the question ids a bullet names.
var questionRe = regexp.MustCompile(`\bq\d+\b`)

// baseline returns the commit the design is compared with since its
// approval (FLOW-19): the newest review entry's approval, or the commit a
// later amendment of Jeff's names, an `Amendment` bullet of the Design
// review section that carries `approved at <sha>` (FLOW-06). An amendment
// is not a review: it moves the baseline only once a review has approved
// the design, and it is no approval that a seeded review counts. It is
// Jeff's only when it names a blocking question the queue file holds as
// answered, since agents write Amendment bullets too; and a commit a
// review entry already recorded is a citation, which moves nothing.
func baseline(d *Design, f *queue.Feature) (string, bool) {
	a, last := approvalEntries(d, f.IsProcess())
	if len(a) == 0 {
		return "", false
	}
	base := a[len(a)-1]
	for i, b := range reviewBullets(d.Sections["Design review"]) {
		if i <= last || !amendmentHeadRe.MatchString(bulletHead(b)) ||
			!answeredIn(f, questionRe.FindAllString(b, -1)) {
			continue
		}
		for _, m := range approvedRe.FindAllStringSubmatch(b, -1) {
			if strings.HasPrefix(strings.ToLower(m[1]), "approved") &&
				!citedEarlier(a, m[2]) {
				base = m[2]
				break
			}
		}
	}
	return base, true
}

// answeredIn reports whether one of ids is a blocking question the item's
// queue file holds as answered.
func answeredIn(f *queue.Feature, ids []string) bool {
	for _, q := range f.Questions {
		if q.Kind == "blocking" && q.Status == "answered" && slices.Contains(ids, q.ID) {
			return true
		}
	}
	return false
}

// reviewBullets splits a Design review section into its top-level bullets,
// each without its "- ". A bullet runs to the next one, a heading, or an
// unindented line that is not a bullet; indented lines, nested bullets
// included, belong to it.
func reviewBullets(section string) []string {
	var out []string
	var cur *strings.Builder
	for _, line := range strings.Split(section, "\n") {
		switch {
		case strings.HasPrefix(line, "- "):
			out = append(out, "")
			cur = &strings.Builder{}
			cur.WriteString(line[2:])
		case strings.HasPrefix(line, "#"),
			line != "" && line[0] != ' ' && line[0] != '\t':
			cur = nil
		case cur != nil:
			cur.WriteString("\n" + line)
		}
		if cur != nil {
			out[len(out)-1] = cur.String()
		}
	}
	return out
}

// bulletHead returns a bullet's head: its leading **...** span, else its
// first line.
func bulletHead(b string) string {
	if rest, ok := strings.CutPrefix(b, "**"); ok {
		if head, _, found := strings.Cut(rest, "**"); found {
			return head
		}
	}
	head, _, _ := strings.Cut(b, "\n")
	return head
}

// reviewDecision is Design's part of FLOW-19: the design records
// design_review, the queue matches it, and a skip meets the criteria.
func (c *checker) reviewDecision(d *Design) {
	dr := d.Front.DesignReview
	ok := dr == "required" || dr == "skip" ||
		(dr == "umbrella" && c.f.Program && c.state().Config.HasProgramTrunk())
	c.add("design_review decided (FLOW-19, FLOW-20)", ok, "design_review %q", dr)
	c.add("design_review recorded in queue", dr != "" && dr == c.f.DesignReview,
		"design %q, queue %q", dr, c.f.DesignReview)
	if dr == "skip" {
		c.skipValid(d)
	}
}

// reviewed is FLOW-19's approval check, run when a design-review step is
// marked done (Review) and again at the Plan gate: every design review seeded
// so far has an approval recorded, or the skip is still valid against the
// design as planned.
func (c *checker) reviewed() {
	d, err := c.loadDesign(c.f.Branch)
	if err != nil {
		c.add("design reviewed (FLOW-19)", false, "%v", err)
		return
	}
	if c.f.Round != "process" && c.f.DesignReview == "skip" {
		c.skipValid(d)
		return
	}
	// Each review gate seeded so far needs its own approval: a feature's
	// design reviews and umbrella tests, a process item's process tests and
	// design reviews (FLOW-20), so a return to Design needs a fresh pass. A
	// process item with none seeded took the human's review in its Design.
	gates := []string{"-design-review", "-umbrella"}
	if c.f.Round == "process" {
		gates = []string{"-design-review", "-process-test"}
	}
	want := 0
	for _, st := range c.f.Steps {
		if slices.ContainsFunc(gates, func(g string) bool {
			return strings.Contains(st.ID, g)
		}) {
			want++
		}
	}
	if c.f.Round == "process" && want == 0 {
		want = 1
	}
	got := len(approvals(d, c.f.IsProcess()))
	c.add("design reviewed (FLOW-19)", want > 0 && got >= want,
		"%d approvals recorded in Design review, %d reviews seeded", got, want)
}

// approvalDelta is the Plan gate's guard (FLOW-19): planning leaves what the
// review decided as its last approval, or Jeff's amendment since, left it:
// seams, security_boundary, alters_relationships, the blocking hosts, repos
// and which rules change. Areas, surfaces, drivers, rules and the paths of
// a feature's rule change are amended in place (FLOW-06) and are not
// compared. A
// skipped review has no approval to compare; skipValid rechecks it, and
// reviewed reports a missing approval.
func (c *checker) approvalDelta() {
	const name = "design unchanged since its approval (FLOW-19)"
	if c.f.DesignReview == "skip" {
		return
	}
	d, err := c.loadDesign(c.f.Branch)
	if err != nil {
		c.add(name, false, "%v", err)
		return
	}
	base, ok := baseline(d, c.f)
	if !ok {
		return
	}
	prev, err := c.loadDesign(base)
	if err != nil {
		c.add(name, false, "approved design at %s: %v", base, err)
		return
	}
	var diffs []string
	if diff := impactDelta(&prev.Front, &d.Front); diff != "" {
		diffs = append(diffs, diff)
	}
	diffs = append(diffs, ruleChangesDelta(prev, d, c.f.IsProcess())...)
	if len(diffs) > 0 {
		c.add(name, false, "changed since the approval at %s: restore it; a repository "+
			"or a rule change is a return to Design, and the rest is Jeff's, asked "+
			"with wf declare -ask (FLOW-06): %s", base, strings.Join(diffs, "; "))
		return
	}
	c.add(name, true, "seams, security_boundary, alters_relationships, blocking "+
		"hosts, repos and the rules changed as approved at %s", base)
}

// ruleChangesDelta lists how d's rule_changes differ from the approved
// design's: the rule and the kind of change, which the review approved by
// name. A feature's paths are amended in place (FLOW-06). With paths set,
// for a process item, they are compared too: its process test read them.
func ruleChangesDelta(approved, d *Design, paths bool) []string {
	then := map[string]RuleChange{}
	for _, rc := range approved.Front.RuleChanges {
		then[rc.Rule] = rc
	}
	var out []string
	now := map[string]bool{}
	for _, rc := range d.Front.RuleChanges {
		now[rc.Rule] = true
		if was, ok := then[rc.Rule]; !ok || was.Change != rc.Change ||
			(paths && !sameSet(was.Paths, rc.Paths)) {
			out = append(out, fmt.Sprintf("rule_changes %s added or changed", rc.Rule))
		}
	}
	for _, rc := range approved.Front.RuleChanges {
		if !now[rc.Rule] {
			out = append(out, fmt.Sprintf("rule_changes %s dropped", rc.Rule))
		}
	}
	return out
}

// skipValid applies the FLOW-19 criteria for skipping a design review. A
// design never approved is judged on its own; a design already approved is
// judged on its delta from the design at its last approval, so a minimal
// change after a return to Design needs no re-approval. Neither may declare
// fewer repositories or areas than the queue records, or areas where it
// records none: that claims more room than the human agreed to at intake.
func (c *checker) skipValid(d *Design) {
	const name = "design review skip is valid (FLOW-19)"
	if n := len(d.Front.RuleChanges); n > 0 {
		c.add(name, false, "the design declares %d rule_changes, each approved in review",
			n)
		return
	}
	// wf declare refuses a narrowing while the design says skip, so the
	// queue still holds what intake recorded.
	if how := c.state().Narrows(c.f, d.Front.Repos, d.Front.Areas); how != "" {
		c.add(name, false, "the design declares less than the queue records: %s: "+
			"narrowing needs the design review", how)
		return
	}
	for _, q := range c.f.Questions {
		if (q.Kind == "assumed" && q.Status != "confirmed") ||
			(q.Kind == "blocking" && q.Status == "open") {
			c.add(name, false, "question %s is %s %s", q.ID, q.Status, q.Kind)
			return
		}
	}
	base := c.trunk()
	if last, ok := baseline(d, c.f); ok {
		base = last
		prev, err := c.loadDesign(base)
		if err != nil {
			c.add(name, false, "approved design at %s: %v", base, err)
			return
		}
		if diff := impactDelta(&prev.Front, &d.Front); diff != "" {
			c.add(name, false, "changed since the approval at %s: %s", base, diff)
			return
		}
	} else {
		for _, q := range c.f.Questions {
			if q.Kind == "assumed" {
				c.add(name, false, "assumed question %s needs a review to confirm",
					q.ID)
				return
			}
		}
		if why := impactOf(&d.Front); why != "" {
			c.add(name, false, "%s", why)
			return
		}
	}
	files, err := c.git("diff", "--name-only", base+"..."+c.f.Branch, "--",
		"docs/development/")
	if err != nil {
		c.add(name, false, "%v", err)
		return
	}
	c.add(name, files == "", "rules changed since %s: %q", base, files)
}

// impactOf returns why a design, judged on its own, needs a review.
func impactOf(fm *Front) string {
	switch {
	case fm.Alters == nil || *fm.Alters:
		return "alters_relationships is not false"
	case len(fm.Seams) > 0:
		return fmt.Sprintf("seams %v", fm.Seams)
	case fm.SecurityBoundary != "none":
		return "security_boundary " + fm.SecurityBoundary
	case len(blockingHosts(fm)) > 0:
		return fmt.Sprintf("blocking native validation on %v", blockingHosts(fm))
	}
	return ""
}

// impactDelta returns how the impact fields and repos changed between two
// versions of a design, or "": what only Jeff changes after an approval
// (FLOW-06, FLOW-19). Areas are not compared: an agent may add one, and wf
// declare refuses one removed.
func impactDelta(was, now *Front) string {
	var out []string
	if ptr(was.Alters) != ptr(now.Alters) {
		out = append(out, fmt.Sprintf("alters_relationships %s -> %s", ptr(was.Alters),
			ptr(now.Alters)))
	}
	if !sameSet(was.Seams, now.Seams) {
		out = append(out, fmt.Sprintf("seams %v -> %v", was.Seams, now.Seams))
	}
	if was.SecurityBoundary != now.SecurityBoundary {
		out = append(out, fmt.Sprintf("security_boundary %s -> %s", was.SecurityBoundary,
			now.SecurityBoundary))
	}
	if !sameSet(blockingHosts(was), blockingHosts(now)) {
		out = append(out, fmt.Sprintf("blocking hosts %v -> %v", blockingHosts(was),
			blockingHosts(now)))
	}
	// The first repository is the item's home, so the order counts.
	if !slices.Equal(was.Repos, now.Repos) {
		out = append(out, fmt.Sprintf("repos %v -> %v", was.Repos, now.Repos))
	}
	return strings.Join(out, "; ")
}

func blockingHosts(fm *Front) []string {
	var out []string
	for _, nv := range fm.NativeValidation {
		if nv.Blocking != nil && *nv.Blocking {
			out = append(out, nv.Host)
		}
	}
	return out
}

func sameSet(a, b []string) bool {
	a, b = append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(a)
	sort.Strings(b)
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}
