package swr

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"time"

	"github.com/klauspost/compress/zstd"
)

const frameSize = 57

type CodecConfig struct {
	CompressAt int
	MaxStored  int
	MaxDecoded int
}

type codec struct {
	CodecConfig
	encoder *zstd.Encoder
	decoder *zstd.Decoder
}

func newCodec(cfg CodecConfig) (codec, error) {
	if cfg == (CodecConfig{}) {
		cfg = CodecConfig{CompressAt: 64 << 10, MaxStored: 1 << 20, MaxDecoded: 4 << 20}
	}
	if cfg.CompressAt <= 0 || cfg.MaxStored <= frameSize || cfg.MaxDecoded < 1024 || cfg.MaxDecoded > 1<<30 {
		return codec{}, fmt.Errorf("invalid cache encoding limits")
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1))
	if err != nil {
		return codec{}, err
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecodeAllCapLimit(true),
		zstd.WithDecoderMaxMemory(uint64(cfg.MaxDecoded)), zstd.WithDecoderMaxWindow(uint64(cfg.MaxDecoded)))
	if err != nil {
		enc.Close()
		return codec{}, err
	}
	return codec{CodecConfig: cfg, encoder: enc, decoder: dec}, nil
}

func (c codec) encode(key string, v any, observation observation) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(raw) > c.MaxDecoded {
		return nil, fmt.Errorf("decoded cache entry exceeds %d bytes", c.MaxDecoded)
	}
	payload, encoding := raw, byte(0)
	if len(raw) >= c.CompressAt {
		compressed := c.encoder.EncodeAll(raw, nil)
		if int64(len(compressed))*100 <= int64(len(raw))*85 {
			payload, encoding = compressed, 1
		}
	}
	if len(payload)+frameSize > c.MaxStored {
		return nil, fmt.Errorf("stored cache entry exceeds %d bytes", c.MaxStored)
	}
	out := make([]byte, frameSize, frameSize+len(payload))
	copy(out, "GSC1")
	out[4] = encoding
	binary.BigEndian.PutUint64(out[5:13], uint64(observation.ValidatedAt.UnixMilli()))
	// The head enforces the exact deadline. Round the frame deadline up so
	// the millisecond timestamp cannot reject a body before the head expires.
	serveUntil := observation.ServeUntil.UnixMilli()
	if observation.ServeUntil.Nanosecond()%int(time.Millisecond) != 0 {
		serveUntil++
	}
	binary.BigEndian.PutUint64(out[13:21], uint64(serveUntil))
	binary.BigEndian.PutUint32(out[21:25], uint32(len(raw)))
	digest := sha256.Sum256([]byte(key))
	copy(out[25:], digest[:])
	return append(out, payload...), nil
}

func (c codec) decode(key string, data []byte, now time.Time) ([]byte, error) {
	if len(data) < frameSize || len(data) > c.MaxStored || string(data[:4]) != "GSC1" {
		return nil, fmt.Errorf("invalid cache frame")
	}
	length := int(binary.BigEndian.Uint32(data[21:25]))
	digest := sha256.Sum256([]byte(key))
	if length < 1 || length > c.MaxDecoded || !bytes.Equal(digest[:], data[25:frameSize]) ||
		now.UnixMilli() >= int64(binary.BigEndian.Uint64(data[13:21])) {
		return nil, fmt.Errorf("expired or invalid cache payload")
	}
	payload := data[frameSize:]
	switch data[4] {
	case 0:
	case 1:
		var err error
		payload, err = c.decoder.DecodeAll(payload, make([]byte, 0, length))
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown cache encoding %d", data[4])
	}
	if len(payload) != length || !json.Valid(payload) {
		return nil, fmt.Errorf("cache JSON does not match its frame")
	}
	return payload, nil
}
