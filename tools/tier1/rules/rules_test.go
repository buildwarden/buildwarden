package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/tools/tier1"
)

// TestRealIndex runs the self-check against the real docs/development/ and
// rules.yaml: both must stay clean, so a new automated rule fails here first.
func TestRealIndex(t *testing.T) {
	ix, err := Load(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Rules) < 50 {
		t.Fatalf("parsed %d rules; the header format changed?", len(ix.Rules))
	}
	c, err := ParseConfig(tier1.RulesYAML)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range SelfCheck(ix, c) {
		t.Errorf("%s:%d %s", f.File, f.Line, f.Message)
	}
	if got := ix.Severity("BOOT-07"); got != "MUST-review" {
		t.Errorf("BOOT-07 severity %q", got)
	}
}

const doc = `# Things

### AAA-01 — Fine

**Severity:** MUST
**Check:** automated (Arm A) + agent-judgment (Arm B)

---

### AAA-02 — No severity

**Check:** agent-judgment

### AAA-03 — Bad check

**Severity:** SHOULD
**Check:** automatic

### AAA-04 — Judgment only

**Severity:** MUST-review
**Check:** agent-judgment

### AAA-05 — Bad severity

**Severity:** MAYBE
**Check:** agent-judgment
`

func TestSelfCheckFixtures(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(Dir))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	readme := "### ZZZ-01 — Format example\n\n**Severity:** MUST\n**Check:** automated\n"
	err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(readme), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	ix, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Rules) != 5 {
		t.Fatalf("rules %+v; README.md must be skipped", ix.Rules)
	}
	if ix.Severity("AAA-04") != "MUST-review" || ix.Severity("ZZZ-01") != "MUST" {
		t.Errorf("severities %q %q; a rule the index lacks is a MUST",
			ix.Severity("AAA-04"), ix.Severity("ZZZ-01"))
	}
	c, err := ParseConfig([]byte("rules:\n  AAA-04: {owner: x}\n" +
		"  GONE-01: {follow-up: y}\n  AAA-02: {check: [nope]}\n" +
		"  AAA-03: {owner: x, follow-up: y}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range SelfCheck(ix, c) {
		got = append(got, f.Message)
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{
		"AAA-02: no **Severity:** line",
		`AAA-03: check "automatic"`,
		`AAA-05: severity "MAYBE" is not MUST, MUST-review or SHOULD`,
		"AAA-01: automated-tagged",
		"GONE-01: mapped in rules.yaml but no such rule",
		`AAA-02: unknown check "nope"`,
		"AAA-03: needs exactly one",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if len(got) != 7 {
		t.Errorf("%d findings, want 7:\n%s", len(got), all)
	}
}

func TestUnknownKey(t *testing.T) {
	if _, err := ParseConfig([]byte("rulez: {}\n")); err == nil {
		t.Error("an unknown rules.yaml key parsed")
	}
	if _, err := ParseConfig([]byte("rules:\n  AAA-01: {chek: [x]}\n")); err == nil {
		t.Error("an unknown key of a rules.yaml entry parsed")
	}
}

// TestSchemaDocConfig pins schema_doc's layout form: a pair list from the old
// form, or a misspelt key, is an error rather than an empty check.
func TestSchemaDocConfig(t *testing.T) {
	yml := "schema_doc:\n  root: specs/\n  prose_only: [build-ledger]\n"
	c, err := ParseConfig([]byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	if c.SchemaDoc.Root != "specs/" || len(c.SchemaDoc.ProseOnly) != 1 ||
		c.SchemaDoc.ProseOnly[0] != "build-ledger" {
		t.Errorf("schema_doc = %+v", c.SchemaDoc)
	}
	for _, bad := range []string{
		"schema_doc:\n  - {code: schemas/, doc: spec.md}\n",
		"schema_doc:\n  roots: specs/\n",
	} {
		if _, err := ParseConfig([]byte(bad)); err == nil {
			t.Errorf("parsed %q", bad)
		}
	}
}
