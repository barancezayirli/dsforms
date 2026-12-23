package ownnet

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
)

// Resolver is the system's own resolver, with a name server that knows the names of this
// network: for what asks no Lookup of a test. Each question it sends counts as one time
// that a name is asked.
func (n *Net) Resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		ours, theirs := net.Pipe()
		go n.answer(theirs)
		return ours, nil
	}}
}

// answer reads one question and answers it (RFC 1035 §4; the length before each message
// is that of §4.2.2).
func (n *Net) answer(conn net.Conn) {
	defer conn.Close()
	var length [2]byte
	if _, err := io.ReadFull(conn, length[:]); err != nil {
		return
	}
	asked := make([]byte, binary.BigEndian.Uint16(length[:]))
	if _, err := io.ReadFull(conn, asked); err != nil {
		return
	}
	const head, inet, inet6 = 12, 1, 28
	var labels []string
	end := head
	for asked[end] != 0 {
		next := end + 1 + int(asked[end])
		labels = append(labels, string(asked[end+1:next]))
		end = next
	}
	end += 5 // the end of the name, the kind of address, and the class
	kind := binary.BigEndian.Uint16(asked[end-4:])

	said := append([]byte{}, asked[:end]...)
	copy(said[2:head], []byte{0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}) // an answer to one question
	addresses, err := n.Lookup(context.Background(), strings.Join(labels, "."))
	if err != nil {
		said[3] |= 3 // no such name
	}
	for _, a := range addresses {
		if a = a.Unmap(); kind == inet && a.Is4() || kind == inet6 && a.Is6() {
			said[7]++
			said = append(said, 0xc0, head, 0, byte(kind), 0, 1, 0, 0, 0, 0, 0, byte(a.BitLen()/8))
			said = append(said, a.AsSlice()...)
		}
	}
	conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(said))), said...))
}
