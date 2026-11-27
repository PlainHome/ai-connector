module github.com/plainhome/ai-connector

go 1.27

require (
	github.com/coder/websocket v1.8.15
	github.com/ebitengine/purego v0.11.3
	github.com/tidwall/gjson v1.20.5
	github.com/wailsapp/go-webview2 v1.0.23
	golang.org/x/crypto v0.59.0
	golang.org/x/net v0.62.0
	golang.org/x/sys v0.50.0
)

require (
	github.com/tidwall/match v1.1.1 // indirect
	github.com/tidwall/pretty v1.3.0 // indirect
)

// Vendored and patched, see third_party/go-webview2/PATCHES.md.
replace github.com/wailsapp/go-webview2 => ./third_party/go-webview2
