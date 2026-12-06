package toolpolicy

import "testing"

func TestLimitsBounds(t *testing.T) {
	for _, l := range []Limits{Default(), {1, 128, 1}, {12, 1024, 4}} {
		if e := l.Validate(); e != nil {
			t.Fatal(e)
		}
	}
	for _, l := range []Limits{{0, 2048, 8}, {26, 2048, 8}, {25, 0, 8}, {25, 127, 8}, {25, 2049, 8}, {25, 2048, 0}, {25, 2048, 9}, {^uint32(0), 2048, 8}} {
		if l.Validate() == nil {
			t.Fatal("accepted", l)
		}
	}
	if Effective(nil) != Default() {
		t.Fatal("legacy default changed")
	}
	l := Limits{10, 512, 3}
	if Effective(&l) != l {
		t.Fatal("manual limit lost")
	}
}

func TestParseLimits(t *testing.T) {
	if l, e := Parse(" 12 ", "512", "3"); e != nil || l != (Limits{12, 512, 3}) {
		t.Fatal(l, e)
	}
	for _, x := range []string{"", "-1", "0", "4294967296", "1.5", "26"} {
		if _, e := Parse(x, "512", "3"); e == nil {
			t.Fatal(x)
		}
	}
}
