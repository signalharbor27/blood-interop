package main

import "testing"

func TestYamlSuiteIntegrityAndScoring(t *testing.T) {
	cases, err := loadSuite()
	if err != nil {
		t.Fatalf("loadSuite: %v", err)
	}
	if len(cases) != 402 {
		t.Fatalf("expected 402 yaml-test-suite cases, got %d", len(cases))
	}

	// Self-verify parallel runner & scorer: an ideal oracle matching every valid test.event
	// and rejecting every expect_fail case must score 402/402 cleanly under -race.
	out := runSuite(cases, 4, func(_ int, tc yamlCase) (bool, string, string, error) {
		if tc.ExpectFail {
			return false, "", "syntax error", nil
		}
		return true, tc.TestEvent, "", nil
	})
	if len(out) != 402 {
		t.Fatalf("expected 402 results, got %d", len(out))
	}
	for _, r := range out {
		if r.Outcome != "pass" {
			t.Fatalf("ideal oracle self-test failed on %s: %s", r.ID, r.Detail)
		}
	}

	// Verify faulty responses are flagged as divergences (both false-accept and wrong events).
	badInvalid := scoreCase(yamlCase{ID: "ERR1", Name: "bad", ExpectFail: true}, true, "+STR\n-STR\n", "")
	if badInvalid.Outcome != "divergence" {
		t.Fatalf("expected false-accept on invalid YAML to diverge, got %+v", badInvalid)
	}
	badValid := scoreCase(yamlCase{ID: "OK1", Name: "ok", TestEvent: "+STR\n=VAL :a\n-STR\n"}, true, "+STR\n=VAL :b\n-STR\n", "")
	if badValid.Outcome != "divergence" {
		t.Fatalf("expected event mismatch on valid YAML to diverge, got %+v", badValid)
	}
}
