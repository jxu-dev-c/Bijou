package media

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
)

// bareTS identifies HLS transport-stream segments for subtitle extraction.
func bareTS(data []byte) []byte {
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b, 0x08}) {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		defer zr.Close()
		if data, err = io.ReadAll(io.LimitReader(zr, maxTSSegmentSize+1)); err != nil || len(data) > maxTSSegmentSize {
			return nil
		}
	}
	if len(data) < 3*tsPacketSize || data[0] != 0x47 || data[tsPacketSize] != 0x47 || data[2*tsPacketSize] != 0x47 {
		return nil
	}
	return data
}

// isVideoStreamType tells a stream type of the PMT that carries pictures.
func isVideoStreamType(t byte) bool {
	switch t {
	case 0x01, 0x02, 0x10, 0x1B, 0x20, 0x24, 0x42, 0xD1, 0xEA:
		return true
	}
	return false
}

// tsStreams returns the PIDs of the streams of keep's types the segment's
// first PMT lists.
func tsStreams(ts []byte, keep func(byte) bool) ([]uint16, bool) {
	pmtPID := -1
	for i := 0; i+tsPacketSize <= len(ts); i += tsPacketSize {
		pkt := ts[i : i+tsPacketSize]
		if pkt[0] != 0x47 {
			continue
		}
		pid := int(binary.BigEndian.Uint16(pkt[1:3]) & 0x1FFF)
		if pid == 0 && pmtPID < 0 {
			if payload, ok := tsPayload(pkt); ok {
				if p := parsePAT(payload, pkt[1]&0x40 != 0); p != 0 {
					pmtPID = int(p)
				}
			}
		} else if pid == pmtPID {
			if kept, ok := pmtStreams(pkt, keep); ok {
				return kept, true
			}
		}
	}
	return nil, false
}

// tsPayload is a packet's payload, after its adaptation field.
func tsPayload(pkt []byte) ([]byte, bool) {
	afc := (pkt[3] >> 4) & 3
	off := 4
	if afc == 2 || afc == 0 {
		return nil, false
	}
	if afc == 3 {
		off += 1 + int(pkt[4])
	}
	if off >= len(pkt) {
		return nil, false
	}
	return pkt[off:], true
}

func pmtStreams(pkt []byte, keep func(byte) bool) ([]uint16, bool) {
	if pkt[1]&0x40 == 0 {
		return nil, false
	}
	payload, ok := tsPayload(pkt)
	if !ok || len(payload) < 1 {
		return nil, false
	}
	head := len(pkt) - len(payload) + 1 + int(payload[0]) // where the section starts
	if head+12 > len(pkt) || pkt[head] != 0x02 {
		return nil, false
	}
	sec := pkt[head:]
	secLen := int(sec[1]&0x0F)<<8 | int(sec[2])
	if 3+secLen > len(sec) || secLen < 13 {
		return nil, false // a section over more than one packet
	}
	infoLen := int(sec[10]&0x0F)<<8 | int(sec[11])
	end := 3 + secLen - 4
	if 12+infoLen > end {
		return nil, false
	}
	var kept []uint16
	for off := 12 + infoLen; off+5 <= end; {
		esLen := int(sec[off+3]&0x0F)<<8 | int(sec[off+4])
		if off+5+esLen > end {
			return nil, false
		}
		if keep(sec[off]) {
			kept = append(kept, binary.BigEndian.Uint16(sec[off+1:off+3])&0x1FFF)
		}
		off += 5 + esLen
	}
	if len(kept) == 0 {
		return nil, false
	}
	return kept, true
}
