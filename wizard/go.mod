// This stub exists only so the Go tool treats wizard/ as a separate module and
// skips it: root "go test ./..." and "go vet ./..." would otherwise walk into
// wizard/node_modules and compile a Go package that an npm dependency ships.
module github.com/plainhome/ai-connector/wizard

go 1.27
