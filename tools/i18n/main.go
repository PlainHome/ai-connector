// Command i18n reports on the translations in catalog/locales and records
// which English text each translated sentence was made from.
//
//	go run ./tools/i18n status            per language: missing, out of date, extra, placeholders, plural forms
//	go run ./tools/i18n check             strict: exits 1 on anything in any language folder that ships:
//	                                      missing keys, missing plural forms, out-of-date keys, a folder
//	                                      without meta.json, extra keys, placeholder mismatches
//	go run ./tools/i18n stamp -all de     records the current English as the source of every German text
//	go run ./tools/i18n stamp -keys a,b de   the same for the named keys only
//
// `status` only lists. The program itself never breaks on an out-of-date sentence: it shows it in
// English until it is translated again and stamped. A change to the English of any form of a counted
// text puts all its forms out of date in every language; a typo fix in English does the same to
// that key in every language until it is stamped again.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/plainhome/ai-connector/catalog"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, out, errw *os.File) int {
	fs := flag.NewFlagSet("i18n", flag.ContinueOnError)
	fs.SetOutput(errw)
	dir := fs.String("dir", "catalog", "the catalog folder")
	all := fs.Bool("all", false, "status: list every key, not the first ten of each kind; stamp: mark every key current")
	keys := fs.String("keys", "", "stamp: only these keys, comma separated")
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	switch cmd {
	case "status", "check":
		reps, err := catalog.Status(os.DirFS(*dir))
		if err != nil {
			fmt.Fprintln(errw, "i18n:", err)
			return 1
		}
		problems := 0
		for _, r := range reps {
			print(out, r, *all)
			if r.NoMeta {
				fmt.Fprintf(out, "%s: no %s: everything counts as out of date\n", r.Code, catalog.MetaFile)
			}
			problems += r.StrictProblems()
		}
		// Every folder that is present ships, so every folder must be declared.
		declared := map[string]bool{"en": true}
		for _, r := range reps {
			declared[r.Code] = true
		}
		if ents, err := os.ReadDir(filepath.Join(*dir, "locales")); err == nil {
			for _, e := range ents {
				if e.IsDir() && !declared[e.Name()] {
					fmt.Fprintf(out, "locales/%s is not declared in languages.json\n", e.Name())
					problems++
				}
			}
		}
		if cmd == "check" && problems > 0 {
			fmt.Fprintf(errw, "i18n check: %d problem(s): a language that ships must be complete, current, have its meta file, and have no extra key or differing placeholder\n", problems)
			return 1
		}
		return 0
	case "stamp":
		if fs.NArg() != 1 {
			fmt.Fprintln(errw, "usage: i18n stamp (-all | -keys a,b) <language>")
			return 2
		}
		if err := stamp(*dir, fs.Arg(0), *keys, *all, out); err != nil {
			fmt.Fprintln(errw, "i18n:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(errw, "usage: i18n status|check|stamp [flags]")
	return 2
}

func print(out *os.File, r catalog.LangReport, all bool) {
	fmt.Fprintf(out, "%s: %d keys expected; missing %d, plural forms missing %d, out of date %d, extra %d, placeholder mismatches %d\n",
		r.Code, r.Total, len(r.Missing), len(r.PluralMissing), len(r.OutOfDate), len(r.Extra), len(r.Placeholders))
	list := func(name string, ks []string) {
		for i, k := range ks {
			if !all && i == 10 {
				fmt.Fprintf(out, "    ... and %d more (-all lists them)\n", len(ks)-10)
				break
			}
			if i == 0 {
				fmt.Fprintf(out, "  %s:\n", name)
			}
			fmt.Fprintf(out, "    %s\n", k)
		}
	}
	list("missing", r.Missing)
	list("plural forms missing", r.PluralMissing)
	list("out of date", r.OutOfDate)
	list("extra", r.Extra)
	list("placeholder mismatches", r.Placeholders)
}

func stamp(dir, lang, keys string, all bool, out *os.File) error {
	if lang == "en" {
		return fmt.Errorf("English is the source and has no meta file")
	}
	fsys := os.DirFS(dir)
	en, err := catalog.ReadLangTexts(fsys, "en")
	if err != nil {
		return err
	}
	tx, err := catalog.ReadLangTexts(fsys, lang)
	if err != nil {
		return err
	}
	if len(tx) == 0 {
		return fmt.Errorf("language %s has no texts", lang)
	}
	meta, _, err := catalog.ReadMeta(fsys, lang)
	if err != nil {
		return err
	}
	var only map[string]bool
	if keys == "" && !all {
		rep := catalog.Report(lang, en, tx, meta)
		return fmt.Errorf("refusing to mark every text current: %d of them are out of date, and one careless run would hide that; name the keys with -keys, or say -all", len(rep.OutOfDate))
	}
	if keys != "" {
		only = map[string]bool{}
		for _, k := range strings.Split(keys, ",") {
			only[strings.TrimSpace(k)] = true
		}
	}
	next := catalog.Stamp(lang, en, tx, meta, only)
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: recorded the current English for %d text(s)\n", lang, len(next.Hashes))
	return os.WriteFile(filepath.Join(dir, "locales", lang, catalog.MetaFile), append(b, '\n'), 0o644)
}
