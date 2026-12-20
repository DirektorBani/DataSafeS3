package erasure

// ShardCodec splits and joins object payloads into erasure shards.
type ShardCodec interface {
	Layout() Layout
	Encode(data []byte) ([][]byte, error)
	Decode(shards [][]byte, origLen int) ([]byte, error)
}

// NewCodec selects XOR (legacy lab) or Reed-Solomon (production N+M schemes).
func NewCodec(layoutName string) (ShardCodec, error) {
	layout, kind, err := ParseLayout(layoutName)
	if err != nil {
		return nil, err
	}
	if kind == CodecXOR {
		return xorCodec{layout: layout}, nil
	}
	return NewRSCodec(layout)
}

type xorCodec struct {
	layout Layout
}

func (x xorCodec) Layout() Layout { return x.layout }

func (x xorCodec) Encode(data []byte) ([][]byte, error) { return Encode(data, x.layout) }

func (x xorCodec) Decode(shards [][]byte, origLen int) ([]byte, error) {
	return Decode(shards, x.layout, origLen)
}
