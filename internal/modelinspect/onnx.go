// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.
package modelinspect

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

type ONNXInfo struct {
	IRVersion       uint64
	ProducerName    string
	ProducerVersion string
	Domain          string
	ModelVersion    uint64
	HasGraph        bool
	GraphName       string
	Inputs          []string
	Outputs         []string
	Ops             []string
}

// ParseONNXHeader validates ModelProto and semantically samples GraphProto without
// loading tensor data. Initializers/weights are skipped by protobuf length, so a
// multi-gigabyte ONNX can still be inspected with bounded memory.
func ParseONNXHeader(path string) (*ONNXInfo, error) {
	f, opened, err := openPinnedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if opened.Size < 4 {
		return nil, fmt.Errorf("слишком маленький ONNX")
	}
	r := bufio.NewReaderSize(f, 64<<10)
	info := &ONNXInfo{}
	var consumed int64
	for consumed < opened.Size {
		key, n, err := readUvarintCount(r)
		consumed += int64(n)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("protobuf key: %w", err)
		}
		field := int(key >> 3)
		wire := int(key & 7)
		if field <= 0 {
			return nil, fmt.Errorf("неверный protobuf field=%d", field)
		}
		switch wire {
		case 0:
			v, n, e := readUvarintCount(r)
			consumed += int64(n)
			if e != nil {
				return nil, e
			}
			switch field {
			case 1:
				info.IRVersion = v
			case 5:
				info.ModelVersion = v
			}
		case 1:
			if _, e := io.CopyN(io.Discard, r, 8); e != nil {
				return nil, e
			}
			consumed += 8
		case 2:
			ln, n, e := readUvarintCount(r)
			consumed += int64(n)
			if e != nil {
				return nil, e
			}
			if ln > uint64(opened.Size) {
				return nil, fmt.Errorf("неверная длина protobuf=%d", ln)
			}
			switch field {
			case 7:
				info.HasGraph = true
				lr := &io.LimitedReader{R: r, N: int64(ln)}
				if e := parseONNXGraph(lr, info); e != nil {
					return nil, fmt.Errorf("graph: %w", e)
				}
				if lr.N > 0 {
					if _, e := io.CopyN(io.Discard, lr, lr.N); e != nil {
						return nil, e
					}
				}
				consumed += int64(ln)
			case 2, 3, 4:
				s, e := readSmallProtoString(r, ln, 1<<20)
				if e != nil {
					return nil, e
				}
				consumed += int64(ln)
				switch field {
				case 2:
					info.ProducerName = s
				case 3:
					info.ProducerVersion = s
				case 4:
					info.Domain = s
				}
			default:
				if _, e := io.CopyN(io.Discard, r, int64(ln)); e != nil {
					return nil, e
				}
				consumed += int64(ln)
			}
		case 5:
			if _, e := io.CopyN(io.Discard, r, 4); e != nil {
				return nil, e
			}
			consumed += 4
		default:
			return nil, fmt.Errorf("неподдерживаемый protobuf wire=%d", wire)
		}
	}
	if info.IRVersion == 0 || !info.HasGraph {
		return nil, fmt.Errorf("файл не похож на ONNX ModelProto: ir_version=%d graph=%v", info.IRVersion, info.HasGraph)
	}
	info.Inputs = uniqueStrings(info.Inputs, 32)
	info.Outputs = uniqueStrings(info.Outputs, 32)
	info.Ops = uniqueStrings(info.Ops, 48)
	return info, nil
}

func parseONNXGraph(lr *io.LimitedReader, info *ONNXInfo) error {
	r := bufio.NewReaderSize(lr, 64<<10)
	for lr.N > 0 {
		key, _, err := readUvarintCount(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		field, wire := int(key>>3), int(key&7)
		switch wire {
		case 0:
			if _, _, err := readUvarintCount(r); err != nil {
				return err
			}
		case 1:
			if _, err := io.CopyN(io.Discard, r, 8); err != nil {
				return err
			}
		case 2:
			ln, _, err := readUvarintCount(r)
			if err != nil {
				return err
			}
			switch field {
			case 1:
				nr := &io.LimitedReader{R: r, N: int64(ln)}
				if len(info.Ops) < 48 {
					if err := parseONNXNode(nr, info); err != nil {
						return err
					}
				}
				if nr.N > 0 {
					if _, err := io.CopyN(io.Discard, nr, nr.N); err != nil {
						return err
					}
				}
			case 2:
				s, err := readSmallProtoString(r, ln, 1<<16)
				if err != nil {
					return err
				}
				if info.GraphName == "" {
					info.GraphName = s
				}
			case 11, 12:
				vr := &io.LimitedReader{R: r, N: int64(ln)}
				name, err := parseValueInfoName(vr)
				if err != nil {
					return err
				}
				if vr.N > 0 {
					if _, err := io.CopyN(io.Discard, vr, vr.N); err != nil {
						return err
					}
				}
				if name != "" {
					if field == 11 && len(info.Inputs) < 32 {
						info.Inputs = append(info.Inputs, name)
					}
					if field == 12 && len(info.Outputs) < 32 {
						info.Outputs = append(info.Outputs, name)
					}
				}
			default:
				if _, err := io.CopyN(io.Discard, r, int64(ln)); err != nil {
					return err
				}
			}
		case 5:
			if _, err := io.CopyN(io.Discard, r, 4); err != nil {
				return err
			}
		default:
			return fmt.Errorf("неподдерживаемый GraphProto wire=%d", wire)
		}
	}
	return nil
}

func parseONNXNode(lr *io.LimitedReader, info *ONNXInfo) error {
	r := bufio.NewReaderSize(lr, 8<<10)
	for lr.N > 0 {
		key, _, err := readUvarintCount(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		field, wire := int(key>>3), int(key&7)
		switch wire {
		case 0:
			if _, _, err := readUvarintCount(r); err != nil {
				return err
			}
		case 1:
			if _, err := io.CopyN(io.Discard, r, 8); err != nil {
				return err
			}
		case 2:
			ln, _, err := readUvarintCount(r)
			if err != nil {
				return err
			}
			if field == 4 {
				s, err := readSmallProtoString(r, ln, 1<<14)
				if err != nil {
					return err
				}
				if s != "" {
					info.Ops = append(info.Ops, s)
				}
			} else {
				if _, err := io.CopyN(io.Discard, r, int64(ln)); err != nil {
					return err
				}
			}
		case 5:
			if _, err := io.CopyN(io.Discard, r, 4); err != nil {
				return err
			}
		default:
			return fmt.Errorf("неподдерживаемый NodeProto wire=%d", wire)
		}
	}
	return nil
}

func parseValueInfoName(lr *io.LimitedReader) (string, error) {
	r := bufio.NewReaderSize(lr, 4<<10)
	for lr.N > 0 {
		key, _, err := readUvarintCount(r)
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		field, wire := int(key>>3), int(key&7)
		switch wire {
		case 0:
			if _, _, err := readUvarintCount(r); err != nil {
				return "", err
			}
		case 1:
			if _, err := io.CopyN(io.Discard, r, 8); err != nil {
				return "", err
			}
		case 2:
			ln, _, err := readUvarintCount(r)
			if err != nil {
				return "", err
			}
			if field == 1 {
				return readSmallProtoString(r, ln, 1<<16)
			}
			if _, err := io.CopyN(io.Discard, r, int64(ln)); err != nil {
				return "", err
			}
		case 5:
			if _, err := io.CopyN(io.Discard, r, 4); err != nil {
				return "", err
			}
		default:
			return "", fmt.Errorf("неподдерживаемый ValueInfoProto wire=%d", wire)
		}
	}
	return "", nil
}

func readSmallProtoString(r io.Reader, ln uint64, max uint64) (string, error) {
	if ln > max {
		if _, err := io.CopyN(io.Discard, r, int64(ln)); err != nil {
			return "", err
		}
		return "", nil
	}
	b := make([]byte, int(ln))
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return string(b), nil
}

func uniqueStrings(in []string, max int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if len(out) >= max {
			break
		}
	}
	return out
}

func readUvarintCount(r io.ByteReader) (uint64, int, error) {
	var x uint64
	for s, n := uint(0), 0; ; s, n = s+7, n+1 {
		if s >= 64 {
			return 0, n, fmt.Errorf("varint overflow")
		}
		b, err := r.ReadByte()
		if err != nil {
			return 0, n, err
		}
		x |= uint64(b&0x7f) << s
		if b < 0x80 {
			return x, n + 1, nil
		}
	}
}
