package commands

import (
	"bytes"
	"testing"

	"futrou-cli/src/deployer"
)

func TestLoaderWriterStopsTheSpinnerOnceAtTheFirstWrite(t *testing.T) {
	stops := 0
	var out bytes.Buffer
	w := &loaderWriter{w: &out, stop: func() { stops++ }}

	if stops != 0 {
		t.Fatal("the spinner must run until something is written")
	}
	for _, text := range []string{"one ", "two ", "three"} {
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if stops != 1 {
		t.Fatalf("stop was called %d times, want exactly 1", stops)
	}
	if out.String() != "one two three" {
		t.Fatalf("everything must pass through, got %q", out.String())
	}
}

func TestActionLabel(t *testing.T) {
	cases := []struct {
		action deployer.Action
		want   string
	}{
		{deployer.Action{Resource: "serverlet", Name: "web"}, "serverlet web"},
		{deployer.Action{Resource: "dns record", Name: "example.com / www"}, "dns record example.com www"},
		{deployer.Action{Resource: "serverlet", Name: "a / b"}, "serverlet a / b"},
	}
	for _, tc := range cases {
		if got := actionLabel(tc.action); got != tc.want {
			t.Errorf("actionLabel(%+v) = %q, want %q", tc.action, got, tc.want)
		}
	}
}

func TestEveryActionTypeHasVerbs(t *testing.T) {
	for _, kind := range []deployer.ActionType{deployer.Create, deployer.Update, deployer.Delete} {
		pair, ok := verbs[kind]
		if !ok || pair[0] == "" || pair[1] == "" {
			t.Errorf("action type %v has no verbs: %v", kind, pair)
		}
	}
}

func TestApplyReporterFinishWithoutStartIsSafe(t *testing.T) {
	newApplyReporter(nil).Finish()
}
