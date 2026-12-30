package main

import "testing"

func TestWPTURLIntegrityAndScorer(t *testing.T) {
	entries, err := loadWPT()
	if err != nil {
		t.Fatalf("loadWPT: %v", err)
	}
	if len(entries) != 987 {
		t.Fatalf("expected 987 WPT URL entries, got %d", len(entries))
	}

	// Self-verify parallel runner with an ideal oracle matching every WPT entry under -race.
	out := runSuite(entries, 4, func(_ int, e wptEntry) (workerResp, error) {
		if e.Failure {
			return workerResp{OK: false, Error: "malformed"}, nil
		}
		orig := ""
		if e.Origin != nil {
			orig = *e.Origin
		}
		return workerResp{
			OK:       true,
			Href:     e.Href,
			Origin:   orig,
			Protocol: e.Protocol,
			Username: e.Username,
			Password: e.Password,
			Host:     e.Host,
			Hostname: e.Hostname,
			Port:     e.Port,
			Pathname: e.Pathname,
			Search:   e.Search,
			Hash:     e.Hash,
		}, nil
	})
	for _, r := range out {
		if r.Outcome != "pass" {
			t.Fatalf("ideal WPT self-test failed on %s: %s", r.ID, r.Detail)
		}
	}

	// Verify scorer catches both false-accept and component mismatch.
	if s := scoreEntry(wptEntry{Index: 1, Input: "http://f:b", Failure: true}, workerResp{OK: true, Href: "http://f/"}); s.Outcome != "divergence" {
		t.Fatalf("expected false-accept to diverge, got %+v", s)
	}
	wantOrig := "https://example.org"
	if s := scoreEntry(wptEntry{Index: 2, Href: "https://example.org/", Origin: &wantOrig}, workerResp{OK: true, Href: "https://example.org/", Origin: "null"}); s.Outcome != "divergence" {
		t.Fatalf("expected origin mismatch to diverge, got %+v", s)
	}
}
