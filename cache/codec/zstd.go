package codec

import (
	"encoding/binary"
	"fmt"

	"github.com/klauspost/compress/zstd"
)

// Zstd is a size-bounded compression filter. It can also compress and decode
// payloads whose enclosing format already records their decoded length.
type Zstd struct {
	maxDecoded int
	encoder    *zstd.Encoder
	decoder    *zstd.Decoder
}

func NewZstd(maxDecoded int) (*Zstd, error) {
	if maxDecoded < 1024 || maxDecoded > 1<<30 {
		return nil, fmt.Errorf("zstd decoded size limit must be between 1024 and %d bytes", 1<<30)
	}
	encoder, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1),
		zstd.WithZeroFrames(true), zstd.WithSingleSegment(true))
	if err != nil {
		return nil, err
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecodeAllCapLimit(true),
		zstd.WithDecoderMaxMemory(uint64(maxDecoded)), zstd.WithDecoderMaxWindow(uint64(maxDecoded)))
	if err != nil {
		encoder.Close()
		return nil, err
	}
	return &Zstd{maxDecoded: maxDecoded, encoder: encoder, decoder: decoder}, nil
}

func (z *Zstd) Encode(raw []byte) ([]byte, error) {
	return z.compress(raw, binary.BigEndian.AppendUint32(nil, uint32(len(raw))))
}

func (z *Zstd) Decode(stored []byte) ([]byte, error) {
	if len(stored) <= 4 {
		return nil, fmt.Errorf("invalid zstd cache frame")
	}
	return z.Decompress(stored[4:], int(binary.BigEndian.Uint32(stored[:4])))
}

func (z *Zstd) Compress(raw []byte) ([]byte, error) {
	return z.compress(raw, nil)
}

func (z *Zstd) compress(raw, dst []byte) ([]byte, error) {
	if len(raw) > z.maxDecoded {
		return nil, fmt.Errorf("decoded cache entry exceeds %d bytes", z.maxDecoded)
	}
	return z.encoder.EncodeAll(raw, dst), nil
}

func (z *Zstd) Decompress(stored []byte, size int) ([]byte, error) {
	if size < 0 || size > z.maxDecoded || len(stored) == 0 {
		return nil, fmt.Errorf("invalid zstd cache payload or decoded length")
	}
	raw, err := z.decoder.DecodeAll(stored, make([]byte, 0, size))
	if err != nil {
		return nil, err
	}
	if len(raw) != size {
		return nil, fmt.Errorf("zstd cache payload does not match its decoded length")
	}
	return raw, nil
}
