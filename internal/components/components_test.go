package components

import (
	"path/filepath"
	"testing"
)

func TestNormalizeAndTargets(t *testing.T) {
	p := filepath.Join(t.TempDir(), "Unsloth.exe")
	v := normalize([]Candidate{{App: Unsloth, Target: p, Kind: "exe"}, {App: Unsloth, Target: p, Kind: "exe", Running: true}, {App: "Other", Target: p}})
	if len(v) != 1 || !v[0].Running {
		t.Fatal(v)
	}
	if _, e := CheckUserTarget(Unsloth, p); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"Unsloth.exe", "cmd.exe /c Hermes.exe", `shell:AppsFolder\Other_123!App`, `shell:AppsFolder\Hermes_123!App;cmd`} {
		if _, e := CheckUserTarget(Hermes, p); e == nil {
			t.Fatal(p)
		}
	}
	if _, e := CheckUserTarget(Hermes, `shell:AppsFolder\NousResearch.Hermes_123!App`); e != nil {
		t.Fatal(e)
	}
}
