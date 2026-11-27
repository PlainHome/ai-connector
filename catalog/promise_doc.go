package catalog

import (
	"fmt"
	"strings"
)

// PromiseMarkdown writes the README's promise section from the data and the
// English texts: the four lines, the two lists as tables, the window
// paragraph with what was measured, and how to check. The README holds this
// text between two marker comments; a test fails when it differs, so the
// README cannot say something the data does not.
func (c *Catalog) PromiseMarkdown() string {
	t := c.Texts("en")
	p := &c.promise
	var b strings.Builder
	cell := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
		return strings.ReplaceAll(s, "|", "\\|")
	}
	fmt.Fprintf(&b, "- %s\n- %s\n- %s\n- %s\n\n", t["ui.promise.l1"], t["ui.promise.l2"], t["ui.promise.l3"], t["ui.promise.l4"])

	fmt.Fprintf(&b, "**%s**\n\n1. %s\n2. %s\n3. %s\n\n", t["ui.promise.top.heading"], t["ui.promise.top.1"], t["ui.promise.top.2"], t["ui.promise.top.3"])
	fmt.Fprintf(&b, "#### %s\n\n%s\n\n", t["ui.promise.connects.heading"], t["ui.promise.connects.intro"])
	b.WriteString("| Who | When | What is sent | What is never sent |\n|---|---|---|---|\n")
	for _, d := range p.Destinations {
		who := t["ui.promise.dest."+d.ID+".who"]
		if len(d.Hosts) > 0 && d.Kind == DestFixed {
			who += " (`" + strings.Join(d.Hosts, "`, `") + "`)"
		}
		if d.Kind == DestNameLookup {
			who += " Names: `" + strings.Join(d.Names, "`, `") + "`."
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", cell(who), cell(t["ui.promise.dest."+d.ID+".when"]),
			cell(t["ui.promise.dest."+d.ID+".sent"]), cell(t["ui.promise.dest."+d.ID+".never"]))
	}
	fmt.Fprintf(&b, "\n**%s**\n\n%s\n\n", t["ui.promise.links.heading"], t["ui.promise.links.intro"])
	b.WriteString("| Pages | When |\n|---|---|\n")
	for _, l := range p.Links {
		who := t["ui.promise.link."+l.ID+".who"]
		if len(l.Hosts) > 0 {
			who += " (`" + strings.Join(l.Hosts, "`, `") + "`)"
		}
		fmt.Fprintf(&b, "| %s | %s |\n", cell(who), cell(t["ui.promise.link."+l.ID+".when"]))
	}
	fmt.Fprintf(&b, "\n**%s**\n\n%s\n\n", t["ui.promise.handed.heading"], t["ui.promise.handed.intro"])
	b.WriteString("| Program | What happens |\n|---|---|\n")
	for _, h := range p.HandedOver {
		fmt.Fprintf(&b, "| %s | %s |\n", cell(t["ui.promise.handed."+h.ID+".who"]), cell(t["ui.promise.handed."+h.ID+".what"]))
	}

	fmt.Fprintf(&b, "\n#### %s\n\n%s\n\n", t["ui.promise.asks.heading"], t["ui.promise.asks.intro"])
	b.WriteString("| What | What happens | Level |\n|---|---|---|\n")
	for _, a := range p.Asks {
		level := "Control and Full helper"
		if a.Level == "full" {
			level = t["ui.promise.asks.level_full"]
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", cell(t["ui.promise.asks."+a.ID+".name"]), cell(t["ui.promise.asks."+a.ID+".what"]), level)
	}
	fmt.Fprintf(&b, "\n#### %s\n\n%s\n\n", t["ui.promise.saves.heading"], strings.Replace(t["ui.promise.saves.intro"], " The places below are the ones for this computer.", " The wizard's own page shows the exact places for the computer it runs on.", 1))
	b.WriteString("| File | Windows | macOS | Linux | What is in it | Can it hold a secret? | What Undo does |\n|---|---|---|---|---|---|---|\n")
	for _, f := range p.Files {
		paths := func(sys string) string {
			ps := f.Paths[sys]
			if len(ps) == 0 {
				return "not made"
			}
			out := make([]string, len(ps))
			for i, x := range ps {
				out[i] = "`" + strings.ReplaceAll(x, "|", "\\|") + "`"
			}
			return strings.Join(out, "<br>")
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", cell(t["ui.promise.file."+f.ID+".name"]), paths("windows"), paths("darwin"), paths("linux"),
			cell(t["ui.promise.file."+f.ID+".what"]), cell(t["ui.promise.secret."+f.Secret]), cell(t["ui.promise.file."+f.ID+".undo"]))
	}
	fmt.Fprintf(&b, "\n%s\n\n", t["ui.promise.saves.dated"])
	for _, o := range p.OutsideControl {
		fmt.Fprintf(&b, "- %s\n", t["ui.promise.outside."+o])
	}

	fmt.Fprintf(&b, "\n**%s**\n\n%s\n\n", t["ui.promise.kept.heading"], t["ui.promise.kept.intro"])
	b.WriteString("| What | Name | What it holds | When it goes away |\n|---|---|---|---|\n")
	for _, k := range p.BrowserKeeps {
		names := ""
		if len(k.Names) > 0 {
			names = "`" + strings.Join(k.Names, "`, `") + "`"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", cell(t["ui.promise.kept."+k.ID+".name"]), names, cell(t["ui.promise.kept."+k.ID+".what"]), cell(t["ui.promise.kept."+k.ID+".goes"]))
	}

	fmt.Fprintf(&b, "\n#### %s\n\n", t["ui.promise.window.heading"])
	w := p.WebView["windows"]
	fmt.Fprintf(&b, "%s\n\n", strings.Replace(t["ui.promise.window.windows"], "{date}", w.Date, 1))
	for _, it := range w.Items {
		host := ""
		if it.Host != "" {
			host = " (`" + it.Host + "`)"
		}
		fmt.Fprintf(&b, "- %s%s %s\n", t[WebViewItemKey(it.ID, "what")], host, t[WebViewItemKey(it.ID, "result")])
	}
	fmt.Fprintf(&b, "\n%s\n\n", t["ui.promise.window.windows_after"])
	d := p.WebView["darwin"]
	if d.Status == "not_measured" {
		fmt.Fprintf(&b, "%s\n\n", t["ui.promise.window.darwin"])
	}
	fmt.Fprintf(&b, "%s\n\n%s\n\n", t["ui.promise.window.linux"], t["ui.promise.window.avoid"])

	fmt.Fprintf(&b, "#### %s\n\n", t["ui.promise.check.heading"])
	fmt.Fprintf(&b, "1. %s\n2. %s\n3. %s\n4. %s\n5. %s\n6. %s\n", t["ui.promise.check.1"], t["ui.promise.check.2"], t["ui.promise.check.2b"], t["ui.promise.check.3_nolog"], t["ui.promise.check.4"], t["ui.promise.check.5"])
	return b.String()
}
