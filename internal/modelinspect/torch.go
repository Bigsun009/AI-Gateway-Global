// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
)

type TorchInfo struct {
	Archive       bool
	TorchScript   bool
	SelfContained bool
	Entries       int
	Version       string
}

func InspectTorch(path string) (*TorchInfo, error) {
	f, opened, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	magic := make([]byte, 4)
	n, _ := io.ReadFull(f, magic)
	if n >= 2 && bytes.Equal(magic[:2], []byte{'P', 'K'}) {
		zr, err := zip.NewReader(f, opened.Size)
		if err != nil {
			return nil, fmt.Errorf("PT/PTH имеет ZIP-сигнатуру, но архив повреждён: %w", err)
		}
		inf := &TorchInfo{Archive: true, Entries: len(zr.File)}
		for _, z := range zr.File {
			low := strings.ToLower(z.Name)
			if strings.Contains(low, "code/") || strings.HasSuffix(low, "constants.pkl") {
				inf.TorchScript = true
			}
			if strings.HasSuffix(low, "/version") || low == "version" {
				r, e := z.Open()
				if e == nil {
					b, _ := io.ReadAll(io.LimitReader(r, 64))
					r.Close()
					inf.Version = strings.TrimSpace(string(b))
				}
			}
		}
		inf.SelfContained = inf.TorchScript
		return inf, nil
	}

	if len(magic) > 0 && (magic[0] == 0x80 || magic[0] == 0x89) {
		return &TorchInfo{Archive: false, TorchScript: false}, nil
	}
	return nil, fmt.Errorf("файл не похож на PyTorch/TorchScript")
}
