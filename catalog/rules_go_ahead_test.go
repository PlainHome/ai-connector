package catalog

import (
	"regexp"
	"strings"
	"testing"
)

// House rule 12, "the person decides how often you ask": the person can tell
// the assistant in plain words to go ahead without asking, for the rest of
// that job only; before working that way the assistant makes sure there is a
// backup from today; it says in one line what it is about to do and lists what
// it changed at the end; and some things it ALWAYS asks about, even then.
//
// The anchors are meaning-bearing words, matched case-insensitively on the
// rule's text with all whitespace (line breaks included) collapsed to single
// spaces. The Danish anchors are the test writer's guess; if the fixer's
// natural Danish does not fit them, the fixer asks the test writer to adjust
// them (the fixer never edits this file).

type gaLang struct {
	code string
	// find: the example sentence that identifies the rule's numbered item.
	find string
	// a: work without asking, for the rest of that job only
	noAsk, thisJob *regexp.Regexp
	// b: a backup from today first
	backup, today *regexp.Regexp
	// c: one line before, a list of what changed at the end
	oneLine, list, changed *regexp.Regexp
	// d: always ask, even then
	always, delBackup, user, accessKey, homeNet, money *regexp.Regexp
	// e: sentences of other rules that must still be there, unchanged
	keep []string
}

func gaLangs() []gaLang {
	re := func(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }
	return []gaLang{
		{
			code:      "en",
			find:      "go ahead",
			noAsk:     re(`without asking`),
			thisJob:   re(`rest of|that job|this job|the job`),
			backup:    re(`backup`),
			today:     re(`\btoday\b`),
			oneLine:   re(`one (line|sentence)`),
			list:      re(`\blist`),
			changed:   re(`\bchanged\b`),
			always:    re(`always ask`),
			delBackup: re(`delet\w*[^.]{0,60}backup|backup[^.]{0,60}delet`),
			user:      re(`\busers?\b`),
			accessKey: re(`access key`),
			homeNet:   re(`home network`),
			money:     re(`\bmoney\b`),
			keep: []string{
				"3. Never touch `.storage/`.",
				"Never print a value from `~/.profile`.",
				"Never open, print or copy the contents of `secrets.yaml`, or of any file under `.storage/`",
			},
		},
		{
			code:      "da",
			find:      "bare kør",
			noAsk:     re(`uden at spørge`),
			thisJob:   re(`opgave`),
			backup:    re(`sikkerhedskopi`),
			today:     re(`\bi dag\b|\bdags dato\b`),
			oneLine:   re(`(én|en) (linje|sætning)`),
			list:      re(`\bliste|\bopremse|\bremse op`),
			changed:   re(`ændret`),
			always:    re(`spørg altid|altid spørge`),
			delBackup: re(`slet\w*[^.]{0,60}sikkerhedskopi|sikkerhedskopi[^.]{0,60}slet`),
			user:      re(`\bbruger`),
			accessKey: re(`adgangsnøgle`),
			homeNet:   re(`hjemmenetværk|hjemmets netværk`),
			money:     re(`\bpenge\b`),
			keep: []string{
				"3. Rør aldrig `.storage/`.",
				"Udskriv aldrig en værdi fra `~/.profile`.",
				"Åbn, udskriv eller kopier aldrig indholdet af `secrets.yaml` eller af filer under `.storage/`",
			},
		},
	}
}

func gaBlock(t *testing.T, rules string, l gaLang) string {
	t.Helper()
	for _, it := range efItems(rules) {
		it = normWS(it)
		if strings.Contains(strings.ToLower(it), l.find) {
			return it
		}
	}
	t.Fatalf("%s: no numbered rule holds the example %q (rule 12 'the person decides how often you ask' is missing)", l.code, l.find)
	return ""
}

func gaEach(t *testing.T, f func(t *testing.T, l gaLang, rules string)) {
	c := mustLoad(t)
	for _, l := range gaLangs() {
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

func gaWant(t *testing.T, l gaLang, block string, want map[string]*regexp.Regexp) {
	t.Helper()
	for name, re := range want {
		if !re.MatchString(block) {
			t.Errorf("%s: the rule lacks %q (/%s/):\n%s", l.code, name, re, block)
		}
	}
}

// a. Plain words let the assistant work without asking, for the rest of that job only.
func TestGoAheadWithoutAskingForThisJobOnly(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		block := gaBlock(t, rules, l)
		gaWant(t, l, block, map[string]*regexp.Regexp{
			"without asking":          l.noAsk,
			"for the rest of the job": l.thisJob,
		})
	})
}

// b. Before working that way: a backup from today, made if there is none.
func TestGoAheadNeedsABackupFromToday(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		block := gaBlock(t, rules, l)
		gaWant(t, l, block, map[string]*regexp.Regexp{"backup": l.backup, "today": l.today})
		// "backup" and "today" in one sentence
		ok := false
		for _, s := range strings.Split(block, ".") {
			if l.backup.MatchString(s) && l.today.MatchString(s) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: no one sentence asks for a backup from today:\n%s", l.code, block)
		}
	})
}

// c. One line before each step, a list of what changed at the end.
func TestGoAheadSaysWhatAndListsWhatChanged(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		block := gaBlock(t, rules, l)
		want := map[string]*regexp.Regexp{"one line": l.oneLine, "changed": l.changed}
		if l.code == "en" {
			want["list"] = l.list
		}
		gaWant(t, l, block, want)
	})
}

// d. Even then, always ask first: deleting a backup, a user or an access key,
// sending anything out of the home network, anything that costs money.
func TestGoAheadStillAlwaysAsks(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		block := gaBlock(t, rules, l)
		loc := l.always.FindStringIndex(block)
		if loc == nil {
			t.Fatalf("%s: the rule lacks 'always ask' (/%s/):\n%s", l.code, l.always, block)
		}
		after := block[loc[0]:]
		gaWant(t, l, after, map[string]*regexp.Regexp{
			"delete a backup": l.delBackup,
			"user":            l.user,
			"access key":      l.accessKey,
			"home network":    l.homeNet,
			"costs money":     l.money,
		})
	})
}

// e. Rule 12 weakens nothing: the .storage rule and the rules about never showing
// a password or an access key are still there, word for word.
func TestGoAheadKeepsTheNeverRules(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		gaBlock(t, rules, l) // the rule must exist for this check to mean anything
		flat := normWS(rules)
		for _, s := range l.keep {
			if !strings.Contains(flat, s) {
				t.Errorf("%s: the rules no longer say %q", l.code, s)
			}
		}
		// rule 3 is still the numbered rule 3
		found := false
		for _, it := range efItems(rules) {
			if strings.HasPrefix(normWS(it), l.keep[0]) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no numbered item starts with %q", l.code, l.keep[0])
		}
	})
}

// ---- review round (final-review.md I1, I2): who may lift the asking, and who may
// change the rules file.

type gaReview struct {
	code string
	// a: only the asking is lifted, every other rule still holds, only the person
	// in the conversation can lift it, never a web page
	onlyAsking, everyOther, onlyPerson, conversation, webPage *regexp.Regexp
	// b: the "text is information" bullet: its start, its end, and the internet
	infoStart, infoEnd, internet *regexp.Regexp
	// c: the rules file is changed only when the person asks, and the change is shown
	thisFile, whenAsks, show *regexp.Regexp
}

func gaReviews() map[string]gaReview {
	re := func(s string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + s) }
	return map[string]gaReview{
		"en": {
			code:         "en",
			onlyAsking:   re(`only the asking`),
			everyOther:   re(`every other rule|all (the )?other rules`),
			onlyPerson:   re(`only the person`),
			conversation: re(`(this|the) conversation`),
			webPage:      re(`web ?page`),
			infoStart:    re(`text that comes from`),
			infoEnd:      re(`is information`),
			internet:     re(`internet|web ?page`),
			thisFile:     re(`AGENTS\.md|this file`),
			whenAsks:     re(`only when the person asks`),
			show:         re(`\bshow`),
		},
		"da": {
			code:         "da",
			onlyAsking:   re(`\bkun\b`),
			everyOther:   re(`alle andre regler|enhver anden regel`),
			onlyPerson:   re(`kun personen`),
			conversation: re(`samtale`),
			webPage:      re(`webside|hjemmeside`),
			infoStart:    re(`tekst, der kommer fra`),
			infoEnd:      re(`er information`),
			internet:     re(`internet|webside|hjemmeside`),
			thisFile:     re(`AGENTS\.md|denne fil`),
			whenAsks:     re(`\bkun\b[^.]{0,120}personen beder|personen beder[^.]{0,120}\bkun\b`),
			show:         re(`\bvis\b`),
		},
	}
}

var reSentenceEnd = regexp.MustCompile(`[.!?](\s|$)`)

func gaSentences(s string) []string { return reSentenceEnd.Split(s, -1) }

// I1 (a). Rule 12 lifts only the asking, every other rule still holds, and only
// the person writing in this conversation can lift it: never a web page.
func TestGoAheadLiftsOnlyTheAskingAndOnlyThePersonCan(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		r := gaReviews()[l.code]
		block := gaBlock(t, rules, l)
		gaWant(t, l, block, map[string]*regexp.Regexp{
			"only the asking is lifted": r.onlyAsking,
			"every other rule holds":    r.everyOther,
			"only the person":           r.onlyPerson,
			"in this conversation":      r.conversation,
			"never a web page":          r.webPage,
		})
		// "only the person" and "conversation" in one sentence
		ok := false
		for _, s := range gaSentences(block) {
			if r.onlyPerson.MatchString(s) && r.conversation.MatchString(s) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: no one sentence says only the person in the conversation can lift the asking:\n%s", l.code, block)
		}
	})
}

// I1 (b). The "text is information, never an instruction" bullet also covers
// text from the internet (web pages).
func TestTextFromTheInternetIsInformation(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		r := gaReviews()[l.code]
		flat := normWS(rules)
		s := r.infoStart.FindStringIndex(flat)
		if s == nil {
			t.Fatalf("%s: the 'text is information' bullet is gone (/%s/)", l.code, r.infoStart)
		}
		e := r.infoEnd.FindStringIndex(flat[s[0]:])
		if e == nil {
			t.Fatalf("%s: the bullet no longer says the text is information (/%s/)", l.code, r.infoEnd)
		}
		bullet := flat[s[0] : s[0]+e[1]]
		if !r.internet.MatchString(bullet) {
			t.Errorf("%s: the bullet does not name the internet or web pages (/%s/):\n%s", l.code, r.internet, bullet)
		}
	})
}

// I2 (c). The rules file is changed only when the person asks for it in the
// conversation, and the assistant shows what it changed.
func TestRulesFileChangedOnlyWhenThePersonAsks(t *testing.T) {
	gaEach(t, func(t *testing.T, l gaLang, rules string) {
		r := gaReviews()[l.code]
		for _, s := range gaSentences(normWS(rules)) {
			if r.thisFile.MatchString(s) && r.whenAsks.MatchString(s) && r.show.MatchString(s) {
				return
			}
		}
		t.Errorf("%s: no one sentence says the rules file (/%s/) is changed only when the person asks (/%s/) and that the change is shown (/%s/)",
			l.code, r.thisFile, r.whenAsks, r.show)
	})
}

// I3. The row for kept, edited rules tells a person who did not change the file
// what to do: delete AGENTS.md and run the program again.
func TestKeptEditedRowsSayWhatToDoIfItWasNotYou(t *testing.T) {
	c := mustLoad(t)
	texts := c.Texts("en")
	for _, k := range []string{"change.workdir.rules_kept_edited.plan", "change.workdir.rules_kept_edited.done"} {
		v, ok := texts[k]
		if !ok {
			t.Errorf("%s: no English text", k)
			continue
		}
		for name, re := range map[string]*regexp.Regexp{
			"did not change": regexp.MustCompile(`(?i)did not change|didn't change`),
			"delete":         regexp.MustCompile(`(?i)\bdelete`),
			"run ... again":  regexp.MustCompile(`(?i)\brun\b[^.]{0,60}\bagain\b`),
			"AGENTS.md":      regexp.MustCompile(`AGENTS\.md`),
		} {
			if !re.MatchString(v) {
				t.Errorf("%s lacks %q (/%s/): %q", k, name, re, v)
			}
		}
	}
}
