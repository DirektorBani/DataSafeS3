package s3select

import (
	"encoding/binary"
	"hash/crc32"
	"io"
)

const (
	headerTypeString = 7
)

// WriteEvent writes one AWS event-stream message (prelude CRC + message CRC).
func WriteEvent(w io.Writer, eventType, contentType string, payload []byte) error {
	headers := encodeHeaders(map[string]string{
		":message-type": "event",
		":event-type":   eventType,
		":content-type": contentType,
	})
	return writeMessage(w, headers, payload)
}

// WriteError writes an event-stream error message.
func WriteError(w io.Writer, code, message string) error {
	headers := encodeHeaders(map[string]string{
		":message-type":  "error",
		":error-code":    code,
		":error-message": message,
	})
	return writeMessage(w, headers, nil)
}

func writeMessage(w io.Writer, headers, payload []byte) error {
	total := 12 + len(headers) + len(payload) + 4
	prelude := make([]byte, 8)
	binary.BigEndian.PutUint32(prelude[0:4], uint32(total))
	binary.BigEndian.PutUint32(prelude[4:8], uint32(len(headers)))
	preludeCRC := crc32.ChecksumIEEE(prelude)

	msg := make([]byte, 0, total)
	msg = append(msg, prelude...)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], preludeCRC)
	msg = append(msg, crcBuf[:]...)
	msg = append(msg, headers...)
	msg = append(msg, payload...)
	msgCRC := crc32.ChecksumIEEE(msg)
	binary.BigEndian.PutUint32(crcBuf[:], msgCRC)
	msg = append(msg, crcBuf[:]...)
	_, err := w.Write(msg)
	return err
}

func encodeHeaders(h map[string]string) []byte {
	// Stable order matching AWS S3 Select examples.
	order := []string{":message-type", ":event-type", ":content-type", ":error-code", ":error-message"}
	var out []byte
	seen := map[string]struct{}{}
	write := func(k, v string) {
		out = append(out, byte(len(k)))
		out = append(out, k...)
		out = append(out, headerTypeString)
		var lb [2]byte
		binary.BigEndian.PutUint16(lb[:], uint16(len(v)))
		out = append(out, lb[:]...)
		out = append(out, v...)
	}
	for _, k := range order {
		if v, ok := h[k]; ok {
			write(k, v)
			seen[k] = struct{}{}
		}
	}
	for k, v := range h {
		if _, ok := seen[k]; !ok {
			write(k, v)
		}
	}
	return out
}

// Message is one decoded event-stream frame.
type Message struct {
	Headers map[string]string
	Payload []byte
}

// DecodeAll reads every event-stream message from r.
func DecodeAll(r io.Reader) ([]Message, error) {
	var out []Message
	for {
		msg, err := readMessage(r)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out = append(out, msg)
	}
}

func readMessage(r io.Reader) (Message, error) {
	prelude := make([]byte, 8)
	if _, err := io.ReadFull(r, prelude); err != nil {
		return Message{}, err
	}
	total := binary.BigEndian.Uint32(prelude[0:4])
	hdrLen := binary.BigEndian.Uint32(prelude[4:8])
	var crcBuf [4]byte
	if _, err := io.ReadFull(r, crcBuf[:]); err != nil {
		return Message{}, err
	}
	if crc32.ChecksumIEEE(prelude) != binary.BigEndian.Uint32(crcBuf[:]) {
		return Message{}, io.ErrUnexpectedEOF
	}
	restLen := int(total) - 12
	rest := make([]byte, restLen)
	if _, err := io.ReadFull(r, rest); err != nil {
		return Message{}, err
	}
	headers := rest[:hdrLen]
	payload := rest[hdrLen : len(rest)-4]
	gotCRC := binary.BigEndian.Uint32(rest[len(rest)-4:])
	check := append(append([]byte{}, prelude...), crcBuf[:]...)
	check = append(check, rest[:len(rest)-4]...)
	if crc32.ChecksumIEEE(check) != gotCRC {
		return Message{}, io.ErrUnexpectedEOF
	}
	return Message{Headers: decodeHeaders(headers), Payload: payload}, nil
}

func decodeHeaders(b []byte) map[string]string {
	out := map[string]string{}
	i := 0
	for i < len(b) {
		if i >= len(b) {
			break
		}
		n := int(b[i])
		i++
		if i+n > len(b) {
			break
		}
		name := string(b[i : i+n])
		i += n
		if i >= len(b) {
			break
		}
		typ := b[i]
		i++
		if typ != headerTypeString || i+2 > len(b) {
			break
		}
		vl := int(binary.BigEndian.Uint16(b[i : i+2]))
		i += 2
		if i+vl > len(b) {
			break
		}
		out[name] = string(b[i : i+vl])
		i += vl
	}
	return out
}
