package components

import "fmt"

func Discover() Report {
	return Report{Candidates: []Candidate{}, Warnings: []string{"Windows discovery unavailable on Linux"}}
}
func Open(c Candidate) error { return fmt.Errorf("Windows desktop activation unavailable") }
func IsRunning(c Candidate) (bool, error) {
	return false, fmt.Errorf("Windows process inspection unavailable")
}
