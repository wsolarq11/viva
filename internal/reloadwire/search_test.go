package reloadwire

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestSearchProtocolRejectsPriorVersionBeforePayload(t *testing.T) {
	var encoded bytes.Buffer
	if err := writeFrame(&encoded, frame{kind: messagePaint, payload: []byte{1, 2, 3}}); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	if got := binary.LittleEndian.Uint16(data[4:6]); got != ProtocolVersion {
		t.Fatalf("writer version=%d", got)
	}
	binary.LittleEndian.PutUint16(data[4:6], ProtocolVersion-1)
	// Header only: a mismatched peer must be rejected before any old payload is read.
	if _, err := readFrame(bytes.NewReader(data[:16])); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("prior protocol accepted or payload consumed: %v", err)
	}
}
