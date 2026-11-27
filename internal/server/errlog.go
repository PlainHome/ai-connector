package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// errCapture notes the status and the JSON body of an error answer, so the
// server can log what it told the wizard.
type errCapture struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (c *errCapture) WriteHeader(st int) {
	if c.status == 0 {
		c.status = st
	}
	c.ResponseWriter.WriteHeader(st)
}

func (c *errCapture) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.status >= 400 && c.body.Len() < 4096 {
		c.body.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

func (c *errCapture) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the real writer.
func (c *errCapture) Unwrap() http.ResponseWriter { return c.ResponseWriter }

var (
	queryRE = regexp.MustCompile(`\?\S*`)
	// Anything that looks like a token or key: a long run of token characters.
	secretRE = regexp.MustCompile(`[A-Za-z0-9_\-.~+/=]{24,}`)
)

// scrubDetail makes an error's detail safe for the log: no query string, no
// long token-like run, no line breaks, and short.
func scrubDetail(d string) string {
	d = strings.Join(strings.Fields(d), " ")
	d = queryRE.ReplaceAllString(d, "?[removed]")
	d = secretRE.ReplaceAllString(d, "[removed]")
	if len(d) > 120 {
		cut := 120
		for cut > 0 && !utf8.RuneStart(d[cut]) { // never in the middle of a character
			cut--
		}
		d = d[:cut] + "..."
	}
	return d
}

// logErrors wraps w so that an error answer is logged when done is called.
// The route is logged only when it is one the server knows (a made-up path is
// not echoed).
func (s *Server) logErrors(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, func()) {
	s.vmu.RLock()
	logf := s.logf
	tr := s.trail
	s.vmu.RUnlock()
	if logf == nil {
		return w, func() {}
	}
	started := time.Now()
	c := &errCapture{ResponseWriter: w}
	return c, func() {
		var e struct {
			Error  string `json:"error"`
			Detail string `json:"detail"`
		}
		if c.status >= 400 {
			_ = json.Unmarshal(c.body.Bytes(), &e)
		}
		route := "(unknown route)"
		quiet := false
		for _, rt := range s.table() {
			if rt.path == r.URL.Path {
				route = r.Method + " " + rt.path
				// the page asks for these every second or keeps them open: not worth a line each
				quiet = rt.path == "/api/state" || rt.path == "/api/events" || rt.path == "/api/backup/status"
				break
			}
		}
		if c.status < 400 {
			if !quiet && c.status != 0 {
				tr.Detailf("call: %s -> %d in %d ms", route, c.status, time.Since(started).Milliseconds())
			}
			return
		}
		tr.Detailf("call: %s -> %d %s in %d ms", route, c.status, e.Error, time.Since(started).Milliseconds())
		logf("error shown to the person: key=%s status=%d route=%s detail=%q", e.Error, c.status, route, scrubDetail(e.Detail))
	}
}
