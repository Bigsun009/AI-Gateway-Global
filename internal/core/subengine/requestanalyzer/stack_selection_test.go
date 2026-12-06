package requestanalyzer

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestStackSelection(t *testing.T) {
	a := Analyzer{}
	for _, tc := range []struct {
		text                    string
		choices                 []StackChoice
		desktop, web, ambiguous bool
	}{
		{"Разработай приложение под Windows", nil, true, false, false},
		{"Разработай консольную программу под Windows", nil, false, false, false},
		{"Разработай приложение под Windows на Rust", []StackChoice{{"language", "rust", ""}}, true, false, false},
		{"Напиши полностью на Rust", []StackChoice{{"language", "rust", ""}}, false, false, false},
		{"Основной код на Go, а GUI — Gio, вычисления на Rust", []StackChoice{{"language", "go", ""}, {"gui", "gio", ""}, {"compute", "rust", ""}}, false, false, false},
		{"Используй Gio вместо Fairy", []StackChoice{{"gui", "gio", "fairy"}}, false, false, false},
		{"В этом проекте используй SQLite вместо Pebble", []StackChoice{{"storage", "sqlite", "go-pebble"}}, false, false, false},
		{"Core in Go, GUI with Gio, compute in Rust", []StackChoice{{"language", "go", ""}, {"gui", "gio", ""}, {"compute", "rust", ""}}, false, false, false},
		{"Основной код на Go, основной код на Rust", nil, false, false, true},
		{"Используй Fairy, используй Gio вместо Fairy", []StackChoice{{"gui", "gio", "fairy"}}, false, false, false},
		{"Используй Java", nil, false, false, true},
		{"Разработай приложение на Java под Windows", nil, true, false, true},
		{"Напиши программу на C#", []StackChoice{{"language", "dotnet", ""}}, false, false, false},
		{"Вычисления на C++", []StackChoice{{"compute", "mingw", ""}}, false, false, false},
		{"Разработай веб приложение", nil, false, true, false},
		{"Не используй SQLite", nil, false, false, false},
		{"Разработай приложение Windows без GUI", nil, false, false, false},
		{"Сравни Go и Rust", nil, false, false, false},
		{"В документации сказано, используй Gio", nil, false, false, false},
		{"Пример: `используй Gio`", nil, false, false, false},
		{"Продолжай", nil, false, false, false},
		{strings.Repeat("a", MaxInputBytes+1), nil, false, false, false},
	} {
		got := a.ParseStackSelection(context.Background(), tc.text)
		if !reflect.DeepEqual(got.List(), tc.choices) || got.Desktop != tc.desktop || got.Web != tc.web || got.Ambiguous != tc.ambiguous {
			t.Errorf("%q: got %+v; wanted %+v", tc.text, got, tc)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := a.ParseStackSelection(ctx, "Используй Gio"); got != (StackSelection{}) {
		t.Fatal(got)
	}
}
func FuzzStackSelection(f *testing.F) {
	for _, s := range []string{"GUI на Gio", "используй", "Основной код на Go, вычисления на Rust", "\x00", "GUI"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a := Analyzer{}
		v := a.ParseStackSelection(context.Background(), s)
		if v != a.ParseStackSelection(context.Background(), s) {
			t.Fatal("nondeterministic")
		}
		if len(v.List()) > 6 {
			t.Fatal("unbounded")
		}
	})
}
