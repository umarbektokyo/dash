package auth

import (
	"encoding/binary"
	"errors"
)

// just enough CBOR (RFC 8949) to read what passkeys send: unsigned and
// negative ints, byte and text strings, arrays, maps, true/false/null.
// anything else (floats, tags, indefinite lengths) is refused.

var errCBOR = errors.New("cbor: malformed or unsupported")

// decodes one value and returns what's left after it
func cbor(b []byte) (any, []byte, error) {
	return cborDepth(b, 0)
}

func cborDepth(b []byte, depth int) (any, []byte, error) {
	if len(b) == 0 || depth > 16 {
		return nil, nil, errCBOR
	}
	major, info := b[0]>>5, b[0]&0x1f
	b = b[1:]

	var n uint64
	switch {
	case info < 24:
		n = uint64(info)
	case info == 24 && len(b) >= 1:
		n, b = uint64(b[0]), b[1:]
	case info == 25 && len(b) >= 2:
		n, b = uint64(binary.BigEndian.Uint16(b)), b[2:]
	case info == 26 && len(b) >= 4:
		n, b = uint64(binary.BigEndian.Uint32(b)), b[4:]
	case info == 27 && len(b) >= 8:
		n, b = binary.BigEndian.Uint64(b), b[8:]
	default:
		return nil, nil, errCBOR
	}

	switch major {
	case 0: // unsigned int
		if n > 1<<62 {
			return nil, nil, errCBOR
		}
		return int64(n), b, nil
	case 1: // negative int: -1 - n
		if n > 1<<62 {
			return nil, nil, errCBOR
		}
		return -1 - int64(n), b, nil
	case 2, 3: // byte string, text string
		if n > uint64(len(b)) {
			return nil, nil, errCBOR
		}
		if major == 2 {
			return b[:n], b[n:], nil
		}
		return string(b[:n]), b[n:], nil
	case 4: // array
		if n > uint64(len(b)) {
			return nil, nil, errCBOR
		}
		list := make([]any, 0, n)
		for range n {
			v, rest, err := cborDepth(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			list, b = append(list, v), rest
		}
		return list, b, nil
	case 5: // map, keys are ints or strings
		if n > uint64(len(b)) {
			return nil, nil, errCBOR
		}
		m := make(map[any]any, n)
		for range n {
			k, rest, err := cborDepth(b, depth+1)
			if err != nil {
				return nil, nil, err
			}
			switch k.(type) {
			case int64, string:
			default:
				return nil, nil, errCBOR
			}
			v, rest, err := cborDepth(rest, depth+1)
			if err != nil {
				return nil, nil, err
			}
			m[k], b = v, rest
		}
		return m, b, nil
	case 7: // simple values
		switch info {
		case 20:
			return false, b, nil
		case 21:
			return true, b, nil
		case 22:
			return nil, b, nil
		}
	}
	return nil, nil, errCBOR
}
