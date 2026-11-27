// Command cleancheck checks that published files are anonymous: no personal word, no home
// folder of a real account, no builder or process file.
//
//	go run ./tools/cleancheck [-words private/forbidden-words.txt] <zip|dir|file>...
//
// Every path is walked completely: a zip is opened (zips inside zips too, which covers the
// macOS zips and their .app), a directory is walked, text files are read line by line and
// binaries as byte strings (ASCII/UTF-8 and UTF-16LE, which Windows resources use).
// One line per hit:
//
//	path-inside:line-or-offset: [rule] excerpt
//
// Exit 0 and one "clean" line when there is no hit; exit 1 on any hit; exit 2 with a message
// when something cannot be read or the word list is missing: a check that silently reads
// nothing must not pass.
//
// Two kinds of rules. The GENERIC rules are compiled in (rules.go) and are safe to publish.
// The PRIVATE words are never in this program: they come from the file given with -words
// (syntax in words.go), which is kept out of git and out of every release.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("cleancheck", flag.ContinueOnError)
	fl.SetOutput(stderr)
	wordsFile := fl.String("words", "", "file with the private words (one per line); without it only the generic rules run")
	summary := fl.Bool("summary", false, "after the hits, print the number of hits per rule")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if fl.NArg() == 0 {
		fmt.Fprintln(stderr, "cleancheck: give at least one zip, directory or file")
		return 2
	}
	sc := &Scanner{}
	if *wordsFile != "" {
		w, err := loadWords(*wordsFile)
		if err != nil {
			fmt.Fprintln(stderr, "cleancheck:", err)
			return 2
		}
		sc.Words = w
	}
	for _, p := range fl.Args() {
		sc.ScanPath(p)
	}
	for _, f := range sc.Findings {
		fmt.Fprintln(stdout, f)
	}
	if *summary {
		counts := map[string]int{}
		for _, f := range sc.Findings {
			counts[f.Rule]++
		}
		var names []string
		for n := range counts {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(stdout, "count %-20s %d\n", n, counts[n])
		}
	}
	for _, e := range sc.Errors {
		fmt.Fprintln(stderr, "cleancheck:", e)
	}
	switch {
	case len(sc.Errors) > 0:
		fmt.Fprintf(stderr, "cleancheck: %d problem(s) reading; the result is not valid\n", len(sc.Errors))
		return 2
	case len(sc.Findings) > 0:
		fmt.Fprintf(stderr, "cleancheck: %d hit(s) in %d file(s) checked\n", len(sc.Findings), sc.Files)
		return 1
	}
	mode := "generic rules only"
	if len(sc.Words) > 0 {
		mode = fmt.Sprintf("generic rules and %d private words", len(sc.Words))
	} else if *wordsFile != "" {
		mode = "generic rules (the word list is empty)"
	}
	fmt.Fprintf(stdout, "clean: %d files checked, %s\n", sc.Files, mode)
	return 0
}
