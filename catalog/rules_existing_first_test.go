package catalog

import (
	"regexp"
	"strings"
	"testing"
)

// The rule "use what exists before building": one numbered item of the house
// rules. The anchors are meaning-bearing words, not whole sentences. The Danish
// anchors are the test writer's guess; if the fixer's natural Danish does not
// fit them, the fixer asks the test writer to adjust them (the fixer never edits
// this file).

type efLang struct {
	code string
	// order: anchors whose first occurrences in the block must come in this order.
	order []string
	// notChecked, origin, ask, before, install, never, yes: anchors for rules 2 and 3.
	notChecked, origin, ask, before, install, yes *regexp.Regexp
	// exception: a "never install" sentence must carry one of these to be consistent.
	exception *regexp.Regexp
	neverInst *regexp.Regexp // finds the flat "never install" sentence
}

func efLangs() []efLang {
	return []efLang{
		{
			code: "en",
			order: []string{
				`built[- ]in(to)?`,
				`official`,
				`community`,
				`write it yourself|build it yourself|your own|write (it|one|something) yourself|build (it|one|something) yourself`,
			},
			notChecked: regexp.MustCompile(`(?i)\b(not|never|isn't|aren't|no one)\b[^.]{0,60}\b(checked|tested|reviewed|vetted)\b`),
			origin:     regexp.MustCompile(`(?i)where (it|they|that|this) (comes?|came|is|are) from|\bsource\b|who made`),
			ask:        regexp.MustCompile(`(?i)\bask\b`),
			before:     regexp.MustCompile(`(?i)\bbefore\b`),
			install:    regexp.MustCompile(`(?i)\binstall`),
			yes:        regexp.MustCompile(`(?i)\byes\b`),
			exception:  regexp.MustCompile(`(?i)\bask\b|\byes\b|\bwithout\b|\bpermission\b|\bagree`),
			neverInst:  regexp.MustCompile(`(?i)never install`),
		},
		{
			code: "da",
			order: []string{
				`indbygget|indbyggede`,
				`officiel`,
				`community|fællesskab`,
				`\bselv\b`,
			},
			notChecked: regexp.MustCompile(`(?i)\bikke\b[^.]{0,60}(tjekket|testet|gennemgået|kontrolleret|set igennem)`),
			origin:     regexp.MustCompile(`(?i)kommer fra|stammer fra|\bkilde|hvem der har lavet`),
			ask:        regexp.MustCompile(`(?i)spørg`),
			before:     regexp.MustCompile(`(?i)\binden\b|\bfør\b`),
			install:    regexp.MustCompile(`(?i)install`),
			yes:        regexp.MustCompile(`(?i)\bja\b`),
			exception:  regexp.MustCompile(`(?i)spørg|\bja\b|\buden\b|tilladelse|samtykke`),
			neverInst:  regexp.MustCompile(`(?i)install[ée]r\b[^.]{0,40}\baldrig`),
		},
	}
}

var reItemStart = regexp.MustCompile(`^\s{0,3}\d+\.\s`)

var reWS = regexp.MustCompile(`\s+`)

// normWS collapses every run of whitespace (line breaks included) to one space,
// so that the wrapping of a line can never break a match.
func normWS(s string) string { return strings.TrimSpace(reWS.ReplaceAllString(s, " ")) }

// items splits the rules into numbered list items (an item runs to the next
// numbered line or heading).
func efItems(rules string) []string {
	var out []string
	cur := -1
	for _, line := range strings.Split(rules, "\n") {
		switch {
		case reItemStart.MatchString(line):
			out = append(out, line)
			cur = len(out) - 1
		case strings.HasPrefix(line, "#"):
			cur = -1
		case cur >= 0:
			out[cur] += "\n" + line
		}
	}
	return out
}

func efRender(c *Catalog, lang string, helper string) string {
	return c.Rules(lang, map[string]string{"folder": "/x", "ha_url": "http://ha", "helper": helper, "ws": "ws.py"})
}

func efBlock(t *testing.T, rules, lang string) string {
	t.Helper()
	for _, it := range efItems(rules) {
		it = normWS(it)
		l := strings.ToLower(it)
		if strings.Contains(l, "marketplace") && strings.Contains(l, "hacs") {
			return it
		}
	}
	t.Fatalf("%s: no numbered rule names both Marketplace and HACS (the rule 'use what exists before building' is missing)", lang)
	return ""
}

func efEach(t *testing.T, f func(t *testing.T, l efLang, rules string)) {
	c := mustLoad(t)
	for _, l := range efLangs() {
		if !ownRules(l.code) {
			t.Fatalf("%s: expected house rules of its own", l.code)
		}
		for _, helper := range []string{"", "ha_ssh.ps1"} {
			name := l.code + "/nohelper"
			if helper != "" {
				name = l.code + "/helper"
			}
			rules := efRender(c, l.code, helper)
			t.Run(name, func(t *testing.T) { f(t, l, rules) })
		}
	}
}

func TestExistingFirstOrder(t *testing.T) {
	efEach(t, func(t *testing.T, l efLang, rules string) {
		block := efBlock(t, rules, l.code)
		prev, prevName := -1, ""
		for _, a := range l.order {
			loc := regexp.MustCompile(`(?i)` + a).FindStringIndex(block)
			if loc == nil {
				t.Errorf("%s: anchor /%s/ is missing from the rule:\n%s", l.code, a, block)
				continue
			}
			if loc[0] < prev {
				t.Errorf("%s: /%s/ comes before /%s/; the order must be built in, official, community, own", l.code, a, prevName)
			}
			prev, prevName = loc[0], a
		}
	})
}

func TestExistingFirstCommunityNotCheckedAskBeforeInstall(t *testing.T) {
	efEach(t, func(t *testing.T, l efLang, rules string) {
		block := efBlock(t, rules, l.code)
		for name, re := range map[string]*regexp.Regexp{
			"not checked by the makers": l.notChecked,
			"say where it comes from":   l.origin,
			"ask":                       l.ask,
			"before":                    l.before,
			"install":                   l.install,
		} {
			if !re.MatchString(block) {
				t.Errorf("%s: the rule lacks %q (/%s/):\n%s", l.code, name, re, block)
			}
		}
		// "ask" must sit with "before" and "install" in one sentence.
		ok := false
		for _, s := range strings.Split(block, ".") {
			if l.ask.MatchString(s) && l.before.MatchString(s) && l.install.MatchString(s) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: no one sentence says to ask before installing:\n%s", l.code, block)
		}
	})
}

func TestExistingFirstMarketplaceAndHACSNeedAYes(t *testing.T) {
	efEach(t, func(t *testing.T, l efLang, rules string) {
		block := efBlock(t, rules, l.code)
		low := strings.ToLower(block)
		if !strings.Contains(low, "marketplace") || !strings.Contains(low, "hacs") {
			t.Errorf("%s: Marketplace and HACS must both be named", l.code)
		}
		if !l.yes.MatchString(block) {
			t.Errorf("%s: the rule must say the store is never used without a yes (/%s/)", l.code, l.yes)
		}
		if !(regexp.MustCompile(`(?i)\bnever\b|\baldrig\b`).MatchString(block)) {
			t.Errorf("%s: the rule must say 'never' (or 'aldrig') install without a yes", l.code)
		}
	})
}

func TestExistingFirstNoContradictionWithNeverInstall(t *testing.T) {
	efEach(t, func(t *testing.T, l efLang, rules string) {
		found := false
		for _, it := range efItems(rules) {
			for _, s := range strings.Split(normWS(it), ".") {
				if !l.neverInst.MatchString(s) {
					continue
				}
				found = true
				if !l.exception.MatchString(s) {
					t.Errorf("%s: another rule still says flatly: %q (needs an exception that points to asking the person)", l.code, strings.TrimSpace(s))
				}
			}
		}
		_ = found // the line may be reworded away entirely; that is fine
	})
}

func TestExistingFirstWritesHomeAssistantInFull(t *testing.T) {
	short := regexp.MustCompile(`\bHA\b`)
	efEach(t, func(t *testing.T, l efLang, rules string) {
		block := efBlock(t, rules, l.code)
		if short.MatchString(block) {
			t.Errorf("%s: the rule uses the short form HA:\n%s", l.code, block)
		}
		if !strings.Contains(block, "Home Assistant") {
			t.Errorf("%s: the rule must write the product as Home Assistant:\n%s", l.code, block)
		}
	})
}
