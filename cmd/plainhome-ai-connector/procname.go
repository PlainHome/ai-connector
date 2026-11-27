package main

import "strings"

// isOurName: is a program file named like this program? Its own file name
// (someone may have renamed it), or any name that starts with "plainhome-ai-connector"
// (a browser saves a second download as "plainhome-ai-connector (1).exe"). Case does not
// matter.
func isOurName(name, own string) bool {
	n := strings.ToLower(name)
	if n == "" {
		return false
	}
	return strings.HasPrefix(n, "plainhome-ai-connector") || (own != "" && n == strings.ToLower(own))
}
