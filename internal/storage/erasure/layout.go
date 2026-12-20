package erasure

import (
	"fmt"
	"strconv"
	"strings"
)

// CodecXOR is the legacy lab codec (dev 2+1, lab 4+2).
const CodecXOR = "xor"

// CodecRS is Reed-Solomon used by production schemes.
const CodecRS = "rs"

// Total returns data+parity shard count.
func (l Layout) Total() int { return l.DataShards + l.ParityShards }

func (l Layout) total() int { return l.Total() }

// WriteQuorum is the minimum successful shard/meta writes. Losing up to
// ParityShards drives still leaves DataShards copies, which is enough to
// reconstruct and to keep a unique committed generation.
func (l Layout) WriteQuorum() int { return l.DataShards }

// ReadQuorum is the minimum valid shards required to reconstruct an object.
func (l Layout) ReadQuorum() int { return l.DataShards }

// String returns the N+M form.
func (l Layout) String() string {
	return fmt.Sprintf("%d+%d", l.DataShards, l.ParityShards)
}

// Named production Reed-Solomon schemes.
func Scheme2Plus1() Layout { return Layout{DataShards: 2, ParityShards: 1} }
func Scheme4Plus2() Layout { return Layout{DataShards: 4, ParityShards: 2} }
func Scheme6Plus2() Layout { return Layout{DataShards: 6, ParityShards: 2} }
func Scheme8Plus4() Layout { return Layout{DataShards: 8, ParityShards: 4} }

// ParseLayout maps a layout name to shard counts and codec.
//
//	dev         2+1 XOR (legacy lab data)
//	lab         4+2 XOR (legacy lab data)
//	production  4+2 Reed-Solomon
//	2+1, 4+2, 6+2, 8+4 and any N+M  Reed-Solomon
func ParseLayout(name string) (Layout, string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "", "dev":
		return DevLayout(), CodecXOR, nil
	case "lab":
		return LabLayout(), CodecXOR, nil
	case "production", "prod":
		return ProductionLayout(), CodecRS, nil
	}
	data, parity, ok := splitScheme(name)
	if !ok {
		return Layout{}, "", fmt.Errorf("erasure: unknown layout %q (want dev, lab, production, or N+M)", name)
	}
	if data < 1 || parity < 1 {
		return Layout{}, "", fmt.Errorf("%w: %s", ErrInvalidShardCount, name)
	}
	if data+parity > 64 {
		return Layout{}, "", fmt.Errorf("erasure: layout %s exceeds 64 shards", name)
	}
	return Layout{DataShards: data, ParityShards: parity}, CodecRS, nil
}

func splitScheme(name string) (int, int, bool) {
	a, b, ok := strings.Cut(name, "+")
	if !ok {
		return 0, 0, false
	}
	data, err1 := strconv.Atoi(strings.TrimSpace(a))
	parity, err2 := strconv.Atoi(strings.TrimSpace(b))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return data, parity, true
}
