package amule

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// The External Connections protocol of aMule 2.3 to 3.2: packets of
// opcodes and tags, without compression or UTF-8 numbers, which a client
// that does not offer them is never sent.

// Opcodes.
const (
	opNoop              = 0x01
	opAuthReq           = 0x02
	opAuthFail          = 0x03
	opAuthOK            = 0x04
	opFailed            = 0x05
	opStrings           = 0x06
	opMiscData          = 0x07
	opAddLink           = 0x09
	opGetConnState      = 0x0B
	opGetDloadQueue     = 0x0D
	opGetSharedFiles    = 0x10
	opPartfileDelete    = 0x1D
	opDloadQueue        = 0x1F
	opSharedFiles       = 0x22
	opSharedFilesReload = 0x23
	opSearchStart       = 0x26
	opSearchStop        = 0x27
	opSearchResults     = 0x28
	opSearchProgress    = 0x29
	opAuthSalt          = 0x4F
	opAuthPasswd        = 0x50
)

// Tag names.
const (
	tagString            = 0x0000
	tagPasswdHash        = 0x0001
	tagProtocolVersion   = 0x0002
	tagConnState         = 0x0005
	tagPasswdSalt        = 0x000B
	tagClientName        = 0x0100
	tagClientVersion     = 0x0101
	tagServerVersion     = 0x050B
	tagPartfile          = 0x0300
	tagPartfileName      = 0x0301
	tagPartfileSizeFull  = 0x0303
	tagPartfileSizeDone  = 0x0306
	tagPartfileSpeed     = 0x0307
	tagPartfileStatus    = 0x0308
	tagPartfileSources   = 0x030A
	tagPartfileXfer      = 0x030D
	tagPartfileStopped   = 0x0317
	tagPartfileHash      = 0x031E
	tagKnownfile         = 0x0400
	tagKnownfileFilename = 0x0408
	tagSearchFile        = 0x0700
	tagSearchType        = 0x0701
	tagSearchName        = 0x0702
	tagSearchMinSize     = 0x0703
	tagSearchMaxSize     = 0x0704
	tagSearchFileType    = 0x0705
	tagSearchStatus      = 0x0708
)

// Tag types.
const (
	typeCustom = 1
	typeUint8  = 2
	typeUint16 = 3
	typeUint32 = 4
	typeUint64 = 5
	typeString = 6
	typeHash16 = 9
)

// protocolVersion is the protocol of aMule 2.3 to 3.2.
const protocolVersion = 0x0204

// flagsBase is set in every packet's flags; the others offer what this
// client does not take.
const flagsBase = 0x20

// maxPacket is the largest packet read, beyond aMule's own largest.
const maxPacket = 64 << 20

// The connection states of tagConnState.
const (
	connEd2k       = 0x01
	connKad        = 0x04
	connKadRunning = 0x10
)

// tag is an EC tag: a name, a type, its data and its children.
type tag struct {
	name     uint16
	typ      byte
	data     []byte
	children []tag
}

// intTag returns a tag of an integer, in the fewest bytes, as aMule
// sends them.
func intTag(name uint16, v uint64, children ...tag) tag {
	t := tag{name: name, children: children}
	switch {
	case v <= 0xFF:
		t.typ, t.data = typeUint8, []byte{byte(v)}
	case v <= 0xFFFF:
		t.typ, t.data = typeUint16, binary.BigEndian.AppendUint16(nil, uint16(v))
	case v <= 0xFFFFFFFF:
		t.typ, t.data = typeUint32, binary.BigEndian.AppendUint32(nil, uint32(v))
	default:
		t.typ, t.data = typeUint64, binary.BigEndian.AppendUint64(nil, v)
	}
	return t
}

// stringTag returns a tag of a string.
func stringTag(name uint16, s string, children ...tag) tag {
	return tag{name: name, typ: typeString, data: append([]byte(s), 0), children: children}
}

// hashTag returns a tag of an MD4 hash in hex.
func hashTag(name uint16, hash string) (tag, error) {
	b, err := hex.DecodeString(hash)
	if err != nil || len(b) != 16 {
		return tag{}, fmt.Errorf("invalid eD2k hash %q", hash)
	}
	return tag{name: name, typ: typeHash16, data: b}, nil
}

// uint returns an integer tag's value.
func (t tag) uint() uint64 {
	var v uint64
	for _, b := range t.data {
		v = v<<8 | uint64(b)
	}
	return v
}

// string returns a string tag's value.
func (t tag) string() string { return strings.TrimRight(string(t.data), "\x00") }

// hash returns a hash tag's value in upper-case hex.
func (t tag) hash() string { return strings.ToUpper(hex.EncodeToString(t.data)) }

// child returns the first child of a name.
func (t tag) child(name uint16) (tag, bool) {
	for _, c := range t.children {
		if c.name == name {
			return c, true
		}
	}
	return tag{}, false
}

// size returns the bytes the tag takes as a child.
func (t tag) size() int {
	n := 7 + len(t.data)
	if len(t.children) > 0 {
		n += 2
		for _, c := range t.children {
			n += c.size()
		}
	}
	return n
}

func (t tag) append(b []byte) []byte {
	name := t.name << 1
	if len(t.children) > 0 {
		name |= 1
	}
	b = binary.BigEndian.AppendUint16(b, name)
	b = append(b, t.typ)
	// The length counts the children, not their count.
	n := len(t.data)
	for _, c := range t.children {
		n += c.size()
	}
	b = binary.BigEndian.AppendUint32(b, uint32(n))
	if len(t.children) > 0 {
		b = binary.BigEndian.AppendUint16(b, uint16(len(t.children)))
		for _, c := range t.children {
			b = c.append(b)
		}
	}
	return append(b, t.data...)
}

// packet is an EC packet: an opcode and its tags.
type packet struct {
	op   byte
	tags []tag
}

// tag returns the first tag of a name.
func (p packet) tag(name uint16) (tag, bool) {
	for _, t := range p.tags {
		if t.name == name {
			return t, true
		}
	}
	return tag{}, false
}

// message returns the packet's string, such as why a request failed.
func (p packet) message() string {
	t, _ := p.tag(tagString)
	return t.string()
}

func (p packet) marshal() []byte {
	payload := []byte{p.op}
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(p.tags)))
	for _, t := range p.tags {
		payload = t.append(payload)
	}
	b := binary.BigEndian.AppendUint32(nil, flagsBase)
	b = binary.BigEndian.AppendUint32(b, uint32(len(payload)))
	return append(b, payload...)
}

// readPacket reads a packet.
func readPacket(r io.Reader) (packet, error) {
	var head [8]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return packet{}, err
	}
	flags, n := binary.BigEndian.Uint32(head[:4]), binary.BigEndian.Uint32(head[4:])
	if flags&0x60 != flagsBase || flags&0x03 != 0 {
		return packet{}, fmt.Errorf("unsupported packet flags %#x", flags)
	}
	if n > maxPacket || n < 3 {
		return packet{}, fmt.Errorf("invalid packet length %d", n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return packet{}, err
	}
	d := decoder{b: payload[3:]}
	p := packet{op: payload[0]}
	count := int(binary.BigEndian.Uint16(payload[1:3]))
	for range count {
		t, err := d.tag()
		if err != nil {
			return packet{}, err
		}
		p.tags = append(p.tags, t)
	}
	return p, nil
}

// decoder reads tags.
type decoder struct{ b []byte }

var errShort = errors.New("truncated tag")

func (d *decoder) tag() (tag, error) {
	if len(d.b) < 7 {
		return tag{}, errShort
	}
	name, typ, n := binary.BigEndian.Uint16(d.b), d.b[2], int(binary.BigEndian.Uint32(d.b[3:7]))
	d.b = d.b[7:]
	t := tag{name: name >> 1, typ: typ}
	if name&1 != 0 {
		if len(d.b) < 2 {
			return tag{}, errShort
		}
		count := int(binary.BigEndian.Uint16(d.b))
		d.b = d.b[2:]
		for range count {
			c, err := d.tag()
			if err != nil {
				return tag{}, err
			}
			t.children = append(t.children, c)
			n -= c.size()
		}
	}
	if n < 0 || len(d.b) < n {
		return tag{}, errShort
	}
	t.data, d.b = d.b[:n:n], d.b[n:]
	return t, nil
}

// errAuth is aMule refusing the password.
var errAuth = errors.New("aMule refused the password")

// conn is a connection to aMule, signed in.
type conn struct {
	c net.Conn
	r *bufio.Reader
	// version is aMule's.
	version string
}

// newConn returns a connection to aMule, which login signs in.
func newConn(nc net.Conn) *conn { return &conn{c: nc, r: bufio.NewReader(nc)} }

// login signs in with aMule's External Connections password, as aMule's
// remote GUI does: the salt aMule sends is hashed with the MD5 of the
// password.
func (c *conn) login(ctx context.Context, password string) error {
	resp, err := c.do(ctx, packet{op: opAuthReq, tags: []tag{
		stringTag(tagClientName, "Mavio"), stringTag(tagClientVersion, "1.0"), intTag(tagProtocolVersion, protocolVersion),
	}})
	if err != nil {
		return err
	}
	switch resp.op {
	case opAuthSalt:
	case opAuthFail:
		return fmt.Errorf("%w: %s", errAuth, resp.message())
	default:
		return fmt.Errorf("unexpected answer %#x to signing in", resp.op)
	}
	salt, ok := resp.tag(tagPasswdSalt)
	if !ok {
		return errors.New("aMule sent no salt")
	}
	if resp, err = c.do(ctx, packet{op: opAuthPasswd, tags: []tag{{name: tagPasswdHash, typ: typeHash16, data: passwordHash(password, salt.uint())}}}); err != nil {
		return err
	}
	switch resp.op {
	case opAuthOK:
		v, _ := resp.tag(tagServerVersion)
		c.version = v.string()
		return nil
	case opAuthFail:
		return fmt.Errorf("%w: %s", errAuth, resp.message())
	}
	return fmt.Errorf("unexpected answer %#x to the password", resp.op)
}

// passwordHash returns the MD5 of the MD5 of the password and of the
// salt in upper-case hex, both in lower-case hex.
func passwordHash(password string, salt uint64) []byte {
	pw := md5.Sum([]byte(password))
	s := md5.Sum([]byte(strings.ToUpper(strconv.FormatUint(salt, 16))))
	sum := md5.Sum([]byte(hex.EncodeToString(pw[:]) + hex.EncodeToString(s[:])))
	return sum[:]
}

// do sends a request and reads its answer, within the context's
// deadline or a minute.
func (c *conn) do(ctx context.Context, p packet) (packet, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(time.Minute)
	}
	_ = c.c.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = c.c.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	if _, err := c.c.Write(p.marshal()); err != nil {
		return packet{}, contextErr(ctx, err)
	}
	resp, err := readPacket(c.r)
	if err != nil {
		return packet{}, contextErr(ctx, err)
	}
	return resp, nil
}

// contextErr returns the context's error when it ended, else err.
func contextErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (c *conn) Close() error { return c.c.Close() }
