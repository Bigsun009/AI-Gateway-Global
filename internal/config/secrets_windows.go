package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"
)

const dpapiUIForbidden = 1

func crypt(in []byte, protect bool) ([]byte, error) {
	if len(in) == 0 || len(in) > 65536 {
		return nil, errors.New("invalid key envelope size")
	}
	b := windows.DataBlob{Size: uint32(len(in)), Data: &in[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&b, nil, nil, 0, nil, dpapiUIForbidden, &out)
	} else {
		err = windows.CryptUnprotectData(&b, nil, nil, 0, nil, dpapiUIForbidden, &out)
	}
	runtime.KeepAlive(in)
	if err != nil {
		return nil, errors.New("Windows DPAPI: key protection or recovery failed")
	}
	if out.Data == nil {
		return nil, errors.New("empty DPAPI result")
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	if out.Size == 0 || out.Size > 65536 {
		return nil, errors.New("invalid DPAPI result size")
	}
	raw := unsafe.Slice(out.Data, int(out.Size))
	result := bytes.Clone(raw)
	clear(raw)
	return result, nil
}
func Protect(keys map[string]string) (string, error) {
	if len(keys) != 4 {
		return "", errors.New("exactly four keys required")
	}
	b, e := json.Marshal(keys)
	if e != nil {
		return "", e
	}
	defer clear(b)
	v, e := crypt(b, true)
	if e != nil {
		return "", e
	}
	return base64.StdEncoding.EncodeToString(v), nil
}
func Unprotect(s string) (map[string]string, error) {
	if len(s) > 65536 {
		return nil, errors.New("key envelope too large")
	}
	b, e := base64.StdEncoding.DecodeString(s)
	if e != nil {
		return nil, errors.New("invalid protected keys")
	}
	v, e := crypt(b, false)
	if e != nil {
		return nil, e
	}
	defer clear(v)
	var keys map[string]string
	if e = json.Unmarshal(v, &keys); e != nil || len(keys) != 4 {
		return nil, errors.New("invalid protected key record")
	}
	return keys, nil
}

// SaveDesktop protects all keys and replaces only the exact configuration the
// operator opened. It does not write plaintext keys or change system PATH.
// A bounded temp file is flushed before the rename. A first save never overwrites.
func SaveDesktop(path string, c Config, keys map[string]string, expected []byte) error {
	if _, err := Validate(c, func(k string) string { return keys[k] }); err != nil {
		return err
	}
	var err error
	c.ProtectedKeys, err = Protect(keys)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > 65536 {
		return errors.New("configuration too large")
	}
	flags := uint32(windows.MOVEFILE_WRITE_THROUGH)
	if expected != nil {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		actual, err := io.ReadAll(io.LimitReader(f, 65537))
		f.Close()
		if err != nil {
			return err
		}
		if !bytes.Equal(actual, expected) {
			return errors.New("configuration changed externally; reopen before saving")
		}
		flags |= windows.MOVEFILE_REPLACE_EXISTING
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "gateway-config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	ce := tmp.Close()
	if err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	a, err := windows.UTF16PtrFromString(longPath(tmp.Name()))
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(longPath(path))
	if err != nil {
		return err
	}
	return windows.MoveFileEx(a, b, flags)
}
func longPath(path string) string {
	p, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if len(p) >= 4 && p[:4] == `\\?\` {
		return p
	}
	if len(p) >= 2 && p[:2] == `\\` {
		return `\\?\UNC\` + p[2:]
	}
	return `\\?\` + p
}
