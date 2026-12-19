package media

import (
	"encoding/binary"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type mp4Box struct {
	typ        [4]byte
	offset     uint64
	size       uint64
	headerSize uint64
	uuid       [16]byte
}

func (b mp4Box) payloadOffset() uint64 { return b.offset + b.headerSize }

func (b mp4Box) end() uint64 { return b.offset + b.size }

func (b mp4Box) payload(buf []byte, baseOffset uint64) []byte {
	start := b.payloadOffset() - baseOffset
	end := b.end() - baseOffset
	return buf[start:end]
}

func fourCC(s string) [4]byte {
	return [4]byte{s[0], s[1], s[2], s[3]}
}

func parseContentRangeTotal(cr string) (int64, bool) {
	slash := strings.LastIndexByte(cr, '/')
	if slash < 0 {
		return 0, false
	}
	raw := strings.TrimSpace(cr[slash+1:])
	if raw == "" || raw == "*" {
		return 0, false
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func parseBoxHeader(buf []byte, offset, parentEnd uint64) (mp4Box, error) {
	if len(buf) < 8 {
		return mp4Box{}, io.ErrUnexpectedEOF
	}
	sz32 := binary.BigEndian.Uint32(buf[0:4])
	var typ [4]byte
	copy(typ[:], buf[4:8])
	hdrSize := uint64(8)
	var size uint64
	switch sz32 {
	case 0:
		size = parentEnd - offset
	case 1:
		if len(buf) < 16 {
			return mp4Box{}, io.ErrUnexpectedEOF
		}
		size = binary.BigEndian.Uint64(buf[8:16])
		hdrSize = 16
	default:
		size = uint64(sz32)
	}
	var uuid [16]byte
	if typ == fourCC("uuid") {
		if uint64(len(buf)) < hdrSize+16 {
			return mp4Box{}, io.ErrUnexpectedEOF
		}
		copy(uuid[:], buf[hdrSize:hdrSize+16])
		hdrSize += 16
	}
	if size < hdrSize || offset > parentEnd || size > parentEnd-offset {
		return mp4Box{}, fmt.Errorf("box %q bounds invalid (offset=%d size=%d parentEnd=%d)", string(typ[:]), offset, size, parentEnd)
	}
	return mp4Box{
		typ:        typ,
		offset:     offset,
		size:       size,
		headerSize: hdrSize,
		uuid:       uuid,
	}, nil
}

func parseBoxes(buf []byte, baseOffset uint64) ([]mp4Box, error) {
	var out []mp4Box
	parentEnd := baseOffset + uint64(len(buf))
	pos := uint64(0)
	for pos+8 <= uint64(len(buf)) {
		b, err := parseBoxHeader(buf[pos:], baseOffset+pos, parentEnd)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
		pos += b.size
	}
	return out, nil
}

// parseSingleByteRange parses a single HTTP Range header against total file size.
// Returns (start, end, partial, ok). When ok is false, the caller should return 416.
func parseSingleByteRange(hdr string, total int64) (start, end int64, partial, ok bool) {
	if hdr == "" {
		return 0, total - 1, false, true
	}
	if !strings.HasPrefix(hdr, "bytes=") {
		return 0, 0, false, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(hdr, "bytes="))
	if spec == "" || strings.Contains(spec, ",") {
		// Multi-range requests fall back to full 200 OK per RFC 9110 §14.2.
		if strings.Contains(spec, ",") {
			return 0, total - 1, false, true
		}
		return 0, 0, false, false
	}
	dash := strings.IndexByte(spec, '-')
	if dash < 0 {
		return 0, 0, false, false
	}
	left := strings.TrimSpace(spec[:dash])
	right := strings.TrimSpace(spec[dash+1:])
	if left == "" && right == "" {
		return 0, 0, false, false
	}
	if left == "" {
		suffix, err := strconv.ParseInt(right, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, false, false
		}
		if suffix >= total {
			return 0, total - 1, true, true
		}
		return total - suffix, total - 1, true, true
	}
	s, err := strconv.ParseInt(left, 10, 64)
	if err != nil || s < 0 || s >= total {
		return 0, 0, false, false
	}
	if right == "" {
		return s, total - 1, true, true
	}
	e, err := strconv.ParseInt(right, 10, 64)
	if err != nil || e < s {
		return 0, 0, false, false
	}
	if e >= total {
		e = total - 1
	}
	return s, e, true, true
}
