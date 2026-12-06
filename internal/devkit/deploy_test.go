package devkit

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const zstdFixtureText = "DevKit Zstandard fixture\n"

func writeZstdFixture(t *testing.T, z *zip.Writer, kind string) {
	t.Helper()
	// A single raw block in a Zstandard frame advertising a 32 MiB window.
	// The frame omits its content size. The ZIP entry supplies the size and CRC.
	frame := append([]byte{0x28, 0xb5, 0x2f, 0xfd, 0x00, 0x78, 0xc9, 0x00, 0x00}, zstdFixtureText...)
	sum := crc32.ChecksumIEEE([]byte(zstdFixtureText))
	switch kind {
	case "zstd-crc":
		sum ^= 1
	case "zstd-window":
		frame[5] = 0x80 // Advertise a 64 MiB history window.
	}
	w, err := z.CreateRaw(&zip.FileHeader{
		Name:               "DevKit/zstd-fixture.txt",
		Method:             zipZstandard,
		CRC32:              sum,
		CompressedSize64:   uint64(len(frame)),
		UncompressedSize64: uint64(len(zstdFixtureText)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(frame); err != nil {
		t.Fatal(err)
	}
}

func deploymentFixture(t *testing.T, parent, bad string) string {
	t.Helper()
	root := t.TempDir()
	fixture(t, root, "1.0")
	base := filepath.Join(root, "SDK", "Go")
	if e := os.MkdirAll(filepath.Dir(base), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.Rename(filepath.Join(root, "components", "go"), base); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(root, "components")); e != nil {
		t.Fatal(e)
	}
	data := []byte("fixture-exe")
	description := map[string]any{"schema": 1, "plugin_id": "ai-devkit", "devkit_version": Version, "platform": "windows-amd64", "active_package_count": 1}
	if bad != "data-only" {
		description["executable_sha256"] = fmt.Sprintf("%x", sha256.Sum256(data))
		if bad == "launcher-mismatch" {
			data = []byte("other launcher")
		}
		if e := os.WriteFile(filepath.Join(root, "AI DevKit.exe"), data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	m, _ := json.Marshal(description)
	for name, b := range map[string][]byte{"DevKit.json": m, "DevKit.txt": m, "SDK/Go/active.txt": []byte("1.0\n")} {
		if e := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if bad == "tamper" {
		if e := os.WriteFile(filepath.Join(base, "1.0", "go", "bin", "go.exe"), []byte("changed"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	f, e := os.Create(filepath.Join(parent, DistributionName))
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	e = filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			return nil
		}
		n, e := filepath.Rel(root, p)
		if e != nil {
			return e
		}
		w, e := z.Create("DevKit/" + filepath.ToSlash(n))
		if e != nil {
			return e
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return e
		}
		_, e = w.Write(b)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	switch bad {
	case "zstd", "zstd-crc", "zstd-window":
		writeZstdFixture(t, z, bad)
	}
	if bad == "traversal" || bad == "collision" {
		n := "DevKit/../escape"
		if bad == "collision" {
			n = "DevKit/devkit.json"
		}
		w, e := z.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		_, e = w.Write([]byte("bad"))
		if e != nil {
			t.Fatal(e)
		}
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(f.Name())
	if e != nil {
		t.Fatal(e)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func TestDeployAdjacent(t *testing.T) {
	for _, kind := range []string{"ok", "data-only", "launcher-mismatch", "zstd", "zstd-crc", "zstd-window", "tamper", "traversal", "collision", "wronghash", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			p := t.TempDir()
			h := deploymentFixture(t, p, kind)
			ctx := context.Background()
			if kind == "wronghash" {
				h = fmt.Sprintf("%064d", 0)
			}
			if kind == "cancel" {
				c, stop := context.WithCancel(ctx)
				stop()
				ctx = c
			}
			err := DeployAdjacent(ctx, p, h, nil)
			target := filepath.Join(p, "DevKit")
			if kind == "ok" || kind == "zstd" || kind == "data-only" {
				if err != nil {
					t.Fatal(err)
				}
				path, e := ActivePath(ctx, target, "go")
				if e != nil || path != filepath.Join(target, "SDK", "Go", "1.0", "go", "bin", "go.exe") {
					t.Fatal(path, e)
				}
				if kind == "zstd" {
					b, e := os.ReadFile(filepath.Join(target, "zstd-fixture.txt"))
					if e != nil || string(b) != zstdFixtureText {
						t.Fatalf("Zstandard payload: %q, %v", b, e)
					}
				}
				if _, e = os.Stat(filepath.Join(target, "AI DevKit.exe")); !os.IsNotExist(e) {
					t.Fatal("legacy launcher was installed", e)
				}
				if e = DeployAdjacent(ctx, p, h, nil); e == nil {
					t.Fatal("overwrote installation")
				}
			} else {
				if err == nil {
					t.Fatal("invalid deployment accepted")
				}
				if _, e := os.Stat(target); !os.IsNotExist(e) {
					t.Fatal("partial publication", e)
				}
			}
			if _, e := os.Stat(filepath.Join(p, DistributionName)); e != nil {
				t.Fatal("source archive lost", e)
			}
			if _, e := os.Stat(filepath.Join(p, "escape")); !os.IsNotExist(e) {
				t.Fatal("escape", e)
			}
			if _, e := os.Stat(filepath.Join(p, ".devkit-deploy.lock")); !os.IsNotExist(e) {
				t.Fatal("lock leak", e)
			}
		})
	}
}
func TestDeploymentPath(t *testing.T) {
	for _, s := range []string{"DevKit/../x", "DevKit/CON.txt", "DevKit/AUX", "DevKit/a:b", "DevKit/a\\b", "DevKit/foo.", "DevKit/foo ", "DevKit/COM¹"} {
		if deploymentPath(s) {
			t.Fatal(s)
		}
	}
	if !deploymentPath("DevKit/Каталог SDK/Файл.exe") {
		t.Fatal("Unicode rejected")
	}
}
func TestDeployCopyLimit(t *testing.T) {
	r, w := io.Pipe()
	_ = r.Close()
	_ = w.Close()
	if _, e := copyDeploy(context.Background(), io.Discard, r, make([]byte, 16), 16); e == nil {
		t.Fatal("read failure accepted")
	}
}
