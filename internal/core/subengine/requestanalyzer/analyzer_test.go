package requestanalyzer

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestCorpus(t *testing.T) {
	cases := []struct {
		text     string
		want     Intent
		contours Contours
		noBuild  bool
	}{
		{"Собери программу на Go", Build, SDK, false},
		{"Теперь собери рабочий EXE", Build, SDK, false},
		{"Пожалуйста, скомпилируй проект", Build, SDK, false},
		{"Build the project", Build, SDK, false},
		{"Please compile the program", Build, SDK, false},
		{"Расскажи, как собрать программу на Go", Consult, Model, false},
		{"Покажи команду для сборки", Consult, Model, false},
		{"What is a compiler?", Consult, Model, false},
		{"Show me the command to build a project", Consult, Model, false},
		{"Пока не собирай программу", Unknown, 0, true},
		{"Не надо собирать проект, просто объясни", Unknown, 0, true},
		{"Do not build the project", Unknown, 0, true},
		{"После исправления собери программу", Unknown, 0, true},
		{"Build the project after tests", Unknown, 0, true},
		{"Собери программу без сети", Build, SDK, false},
		{"Раньше мы собирали программу на Go", Unknown, 0, false},
		{"Yesterday we built the project", Unknown, 0, false},
		{"Проверь, собирается ли программа", Build, SDK, false},
		{"Check whether it compiles", Build, SDK, false},
		{"Почему программа не собирается?", Unknown, 0, true},
		{"Запусти тесты", Test, SDK, false},
		{"Run tests", Test, SDK, false},
		{"Напиши программу на Go", Generate, Model, false},
		{"Исправь ошибки и собери рабочий EXE", Complex, Model | Agent | SDK, false},
		{"Fix the code and build the project", Complex, Model | Agent | SDK, false},
		{"Собери проект и запусти тесты", Complex, SDK, false},
		{"Продолжай", Continue, 0, false},
		{"Cancel task", Cancel, 0, false},
		{"Можешь собрать проект?", Unknown, 0, false},
		{"Это пример команды build project", Unknown, 0, false},
		{"Собери \"программу\"", Unknown, 0, false},
		{"```go build ./...```", Unknown, 0, false},
		{"Собери", Unknown, 0, false},
		{"СОБЕРИ ПРОЕКТ", Build, SDK, false},
		{"Сборка программы на Go", Unknown, 0, false},
		{"", Unknown, 0, false},
	}
	a := Analyzer{}
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			r := a.Analyze(context.Background(), Input{Text: c.text})
			if r.Intent != c.want || r.Contours != c.contours || r.NoBuild != c.noBuild {
				t.Fatalf("got %+v", r)
			}
		})
	}
}
func TestLimitsAndContext(t *testing.T) {
	a := Analyzer{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := a.Analyze(ctx, Input{Text: "build project"}); r.Reason != Cancelled {
		t.Fatal(r)
	}
	for _, c := range []struct {
		s      string
		reason Reason
	}{{strings.Repeat("a", MaxInputBytes+1), TooLarge}, {strings.Repeat("a ", MaxTokens+1), TooLarge}, {string([]byte{0xff}), InvalidInput}} {
		if r := a.Analyze(context.Background(), Input{Text: c.s}); r.Reason != c.reason {
			t.Fatal(r)
		}
	}
	in := Input{Text: "продолжай", Continuation: Continuation{Next: Build, Contours: SDK}}
	if r := a.Analyze(context.Background(), in); !r.NeedsContext || r.Contours != 0 {
		t.Fatal(r)
	}
	in.Continuation.Verified = true
	if r := a.Analyze(context.Background(), in); r.NeedsContext || r.Contours != SDK || r.Reason != VerifiedContinuation {
		t.Fatal(r)
	}
	in.Continuation.Contours = 128
	if r := a.Analyze(context.Background(), in); !r.NeedsContext || r.Contours != 0 {
		t.Fatal(r)
	}
}
func TestOfflineAndWeights(t *testing.T) {
	a := Analyzer{}
	r := a.Analyze(context.Background(), Input{Text: "Собери программу без сети"})
	if !r.OfflineRequested || r.BuildScore != 6 || r.Intent != Build {
		t.Fatal(r)
	}
	r = a.Analyze(context.Background(), Input{Text: "Build project and test it"})
	if r.BuildScore != 6 || r.TestScore != 5 || r.Intent != Complex {
		t.Fatal(r)
	}
	r = a.Analyze(context.Background(), Input{Text: "Check if it compiles"})
	if r.Intent != Build {
		t.Fatal(r)
	}
}
func TestConcurrent(t *testing.T) {
	a := Analyzer{}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if r := a.Analyze(context.Background(), Input{Text: "Собери программу на Go"}); r.Intent != Build {
					t.Error(r)
				}
			}
		}()
	}
	wg.Wait()
}
func FuzzAnalyze(f *testing.F) {
	for _, s := range []string{"build project", "не собирай проект", "продолжай", "\x00", "", strings.Repeat("a", MaxInputBytes+1)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a := Analyzer{}
		in := Input{Text: s}
		r := a.Analyze(context.Background(), in)
		if r != a.Analyze(context.Background(), in) {
			t.Fatal("nondeterministic result")
		}
		if r.Contours & ^(Model|Agent|SDK) != 0 || r.RuleVersion != RuleVersion {
			t.Fatal(r)
		}
		if r.NoBuild && r.Contours&SDK != 0 {
			t.Fatal(r)
		}
	})
}
func BenchmarkAnalyze(b *testing.B) {
	a := Analyzer{}
	in := Input{Text: "Исправь ошибки и собери рабочий EXE"}
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		a.Analyze(ctx, in)
	}
}

func TestEngineeringHints(t *testing.T) {
	a := Analyzer{}
	for _, c := range []struct{ text, want string }{
		{"Разработай приложение Go Pebble + Roaring64", "go-indexed"},
		{"Explain SQLite and DuckDB", "local-sql,local-analytics"},
		{"Разработай приложение Fairy GUI", "go-gui"},
		{"Explain Next.js React", "frontend-next"},
		{"Разработай приложение C# .NET", "dotnet-project"},
		{"Explain ASP.NET Core", "dotnet-web"},
		{"Разработай приложение WPF C#", "dotnet-gui"},
		{"Explain PowerShell and Flask", "python-flask,powershell"},
		{"Explain net/http", ""},
		{"Не используй SQLite", ""},
		{"Продолжай", ""},
		{"Explain `SQLite`", ""},
		{"We built a SQLite project yesterday", ""},
		{"Build project", ""},
	} {
		r := a.Analyze(context.Background(), Input{Text: c.text})
		if strings.Join(r.EngineeringProfiles.List(), ",") != c.want {
			t.Fatalf("%q: %+v", c.text, r)
		}
	}
}
