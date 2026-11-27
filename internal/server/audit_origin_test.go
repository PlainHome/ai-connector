package server

import (
	"encoding/json"
	"testing"
)

// Audit, Task 5b: /api/catalog serves the origin address as `origin`, for every language
// (also an unknown one), so the wizard never holds the address itself.
func TestCatalogServesTheOriginAddress(t *testing.T) {
	s, _, ck := newFakeServer(t)
	for _, q := range []string{"?lang=en", "?lang=zz", ""} {
		w := request(s, contractRoute{"GET", "/api/catalog" + q, ""}, "GET", ck, nil)
		var c map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
			t.Fatal(err)
		}
		if got, _ := c["origin"].(string); got != "https://github.com/PlainHome/ai-connector" {
			t.Errorf("%q: catalog origin = %v, want https://github.com/PlainHome/ai-connector", q, c["origin"])
		}
	}
}
