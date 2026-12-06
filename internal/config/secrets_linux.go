package config

import "errors"

func Unprotect(string) (map[string]string, error) {
	return nil, errors.New("DPAPI key envelope can only be opened by its Windows user")
}
