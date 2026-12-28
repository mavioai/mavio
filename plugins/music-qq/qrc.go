package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// qrc3DESKey is QQ Music's 24-byte key for QRC word-timed lyric decryption.
var qrc3DESKey = []byte("!@#)(*$%123ZXC!@!@#)(NHL")

// Custom DES S-boxes and key schedule tables used by QQ Music's QRC cipher
// (ported from QQMusicApi / QQMusicDecoder, GPL-3.0).
var qrcSBox = [8][64]byte{
	{
		14, 4, 13, 1, 2, 15, 11, 8, 3, 10, 6, 12, 5, 9, 0, 7,
		0, 15, 7, 4, 14, 2, 13, 1, 10, 6, 12, 11, 9, 5, 3, 8,
		4, 1, 14, 8, 13, 6, 2, 11, 15, 12, 9, 7, 3, 10, 5, 0,
		15, 12, 8, 2, 4, 9, 1, 7, 5, 11, 3, 14, 10, 0, 6, 13,
	},
	{
		15, 1, 8, 14, 6, 11, 3, 4, 9, 7, 2, 13, 12, 0, 5, 10,
		3, 13, 4, 7, 15, 2, 8, 15, 12, 0, 1, 10, 6, 9, 11, 5,
		0, 14, 7, 11, 10, 4, 13, 1, 5, 8, 12, 6, 9, 3, 2, 15,
		13, 8, 10, 1, 3, 15, 4, 2, 11, 6, 7, 12, 0, 5, 14, 9,
	},
	{
		10, 0, 9, 14, 6, 3, 15, 5, 1, 13, 12, 7, 11, 4, 2, 8,
		13, 7, 0, 9, 3, 4, 6, 10, 2, 8, 5, 14, 12, 11, 15, 1,
		13, 6, 4, 9, 8, 15, 3, 0, 11, 1, 2, 12, 5, 10, 14, 7,
		1, 10, 13, 0, 6, 9, 8, 7, 4, 15, 14, 3, 11, 5, 2, 12,
	},
	{
		7, 13, 14, 3, 0, 6, 9, 10, 1, 2, 8, 5, 11, 12, 4, 15,
		13, 8, 11, 5, 6, 15, 0, 3, 4, 7, 2, 12, 1, 10, 14, 9,
		10, 6, 9, 0, 12, 11, 7, 13, 15, 1, 3, 14, 5, 2, 8, 4,
		3, 15, 0, 6, 10, 10, 13, 8, 9, 4, 5, 11, 12, 7, 2, 14,
	},
	{
		2, 12, 4, 1, 7, 10, 11, 6, 8, 5, 3, 15, 13, 0, 14, 9,
		14, 11, 2, 12, 4, 7, 13, 1, 5, 0, 15, 10, 3, 9, 8, 6,
		4, 2, 1, 11, 10, 13, 7, 8, 15, 9, 12, 5, 6, 3, 0, 14,
		11, 8, 12, 7, 1, 14, 2, 13, 6, 15, 0, 9, 10, 4, 5, 3,
	},
	{
		12, 1, 10, 15, 9, 2, 6, 8, 0, 13, 3, 4, 14, 7, 5, 11,
		10, 15, 4, 2, 7, 12, 9, 5, 6, 1, 13, 14, 0, 11, 3, 8,
		9, 14, 15, 5, 2, 8, 12, 3, 7, 0, 4, 10, 1, 13, 11, 6,
		4, 3, 2, 12, 9, 5, 15, 10, 11, 14, 1, 7, 6, 0, 8, 13,
	},
	{
		4, 11, 2, 14, 15, 0, 8, 13, 3, 12, 9, 7, 5, 10, 6, 1,
		13, 0, 11, 7, 4, 9, 1, 10, 14, 3, 5, 12, 2, 15, 8, 6,
		1, 4, 11, 13, 12, 3, 7, 14, 10, 15, 6, 8, 0, 5, 9, 2,
		6, 11, 13, 8, 1, 4, 10, 7, 9, 5, 0, 15, 14, 2, 3, 12,
	},
	{
		13, 2, 8, 4, 6, 15, 11, 1, 10, 9, 3, 14, 5, 0, 12, 7,
		1, 15, 13, 8, 10, 3, 7, 4, 12, 5, 6, 11, 0, 14, 9, 2,
		7, 11, 4, 1, 9, 12, 14, 2, 0, 6, 10, 13, 15, 3, 5, 8,
		2, 1, 14, 7, 4, 10, 8, 13, 15, 12, 9, 0, 3, 5, 6, 11,
	},
}

var qrcDecryptSchedule = qrcTripleDESKeySetup(qrc3DESKey, true)

func qrcSBoxBit(a byte) byte {
	return (a & 32) | ((a & 31) >> 1) | ((a & 1) << 4)
}

func qrcInitialPermutation(in [8]byte) (uint32, uint32) {
	v0 := binary.LittleEndian.Uint32(in[0:4])
	v1 := binary.LittleEndian.Uint32(in[4:8])

	s0 := ((v1>>6)&1)<<31 |
		((v1>>14)&1)<<30 |
		((v1>>22)&1)<<29 |
		((v1>>30)&1)<<28 |
		((v0>>6)&1)<<27 |
		((v0>>14)&1)<<26 |
		((v0>>22)&1)<<25 |
		((v0>>30)&1)<<24 |
		((v1>>4)&1)<<23 |
		((v1>>12)&1)<<22 |
		((v1>>20)&1)<<21 |
		((v1>>28)&1)<<20 |
		((v0>>4)&1)<<19 |
		((v0>>12)&1)<<18 |
		((v0>>20)&1)<<17 |
		((v0>>28)&1)<<16 |
		((v1>>2)&1)<<15 |
		((v1>>10)&1)<<14 |
		((v1>>18)&1)<<13 |
		((v1>>26)&1)<<12 |
		((v0>>2)&1)<<11 |
		((v0>>10)&1)<<10 |
		((v0>>18)&1)<<9 |
		((v0>>26)&1)<<8 |
		((v1>>0)&1)<<7 |
		((v1>>8)&1)<<6 |
		((v1>>16)&1)<<5 |
		((v1>>24)&1)<<4 |
		((v0>>0)&1)<<3 |
		((v0>>8)&1)<<2 |
		((v0>>16)&1)<<1 |
		((v0 >> 24) & 1)

	s1 := ((v1>>7)&1)<<31 |
		((v1>>15)&1)<<30 |
		((v1>>23)&1)<<29 |
		((v1>>31)&1)<<28 |
		((v0>>7)&1)<<27 |
		((v0>>15)&1)<<26 |
		((v0>>23)&1)<<25 |
		((v0>>31)&1)<<24 |
		((v1>>5)&1)<<23 |
		((v1>>13)&1)<<22 |
		((v1>>21)&1)<<21 |
		((v1>>29)&1)<<20 |
		((v0>>5)&1)<<19 |
		((v0>>13)&1)<<18 |
		((v0>>21)&1)<<17 |
		((v0>>29)&1)<<16 |
		((v1>>3)&1)<<15 |
		((v1>>11)&1)<<14 |
		((v1>>19)&1)<<13 |
		((v1>>27)&1)<<12 |
		((v0>>3)&1)<<11 |
		((v0>>11)&1)<<10 |
		((v0>>19)&1)<<9 |
		((v0>>27)&1)<<8 |
		((v1>>1)&1)<<7 |
		((v1>>9)&1)<<6 |
		((v1>>17)&1)<<5 |
		((v1>>25)&1)<<4 |
		((v0>>1)&1)<<3 |
		((v0>>9)&1)<<2 |
		((v0>>17)&1)<<1 |
		((v0 >> 25) & 1)

	return s0, s1
}

func qrcInversePermutation(s0, s1 uint32) [8]byte {
	var data [8]byte
	data[3] = byte(((s1>>24)&1)<<7 | ((s0>>24)&1)<<6 | ((s1>>16)&1)<<5 | ((s0>>16)&1)<<4 |
		((s1>>8)&1)<<3 | ((s0>>8)&1)<<2 | ((s1>>0)&1)<<1 | ((s0 >> 0) & 1))
	data[2] = byte(((s1>>25)&1)<<7 | ((s0>>25)&1)<<6 | ((s1>>17)&1)<<5 | ((s0>>17)&1)<<4 |
		((s1>>9)&1)<<3 | ((s0>>9)&1)<<2 | ((s1>>1)&1)<<1 | ((s0 >> 1) & 1))
	data[1] = byte(((s1>>26)&1)<<7 | ((s0>>26)&1)<<6 | ((s1>>18)&1)<<5 | ((s0>>18)&1)<<4 |
		((s1>>10)&1)<<3 | ((s0>>10)&1)<<2 | ((s1>>2)&1)<<1 | ((s0 >> 2) & 1))
	data[0] = byte(((s1>>27)&1)<<7 | ((s0>>27)&1)<<6 | ((s1>>19)&1)<<5 | ((s0>>19)&1)<<4 |
		((s1>>11)&1)<<3 | ((s0>>11)&1)<<2 | ((s1>>3)&1)<<1 | ((s0 >> 3) & 1))
	data[7] = byte(((s1>>28)&1)<<7 | ((s0>>28)&1)<<6 | ((s1>>20)&1)<<5 | ((s0>>20)&1)<<4 |
		((s1>>12)&1)<<3 | ((s0>>12)&1)<<2 | ((s1>>4)&1)<<1 | ((s0 >> 4) & 1))
	data[6] = byte(((s1>>29)&1)<<7 | ((s0>>29)&1)<<6 | ((s1>>21)&1)<<5 | ((s0>>21)&1)<<4 |
		((s1>>13)&1)<<3 | ((s0>>13)&1)<<2 | ((s1>>5)&1)<<1 | ((s0 >> 5) & 1))
	data[5] = byte(((s1>>30)&1)<<7 | ((s0>>30)&1)<<6 | ((s1>>22)&1)<<5 | ((s0>>22)&1)<<4 |
		((s1>>14)&1)<<3 | ((s0>>14)&1)<<2 | ((s1>>6)&1)<<1 | ((s0 >> 6) & 1))
	data[4] = byte(((s1>>31)&1)<<7 | ((s0>>31)&1)<<6 | ((s1>>23)&1)<<5 | ((s0>>23)&1)<<4 |
		((s1>>15)&1)<<3 | ((s0>>15)&1)<<2 | ((s1>>7)&1)<<1 | ((s0 >> 7) & 1))
	return data
}

func qrcFeistel(state uint32, key [6]byte) uint32 {
	t1 := ((state & 1) << 31) |
		((state & 0xF8000000) >> 1) |
		((state & 0x1F800000) >> 3) |
		((state & 0x01F80000) >> 5) |
		((state & 0x001F8000) >> 7)
	t2 := ((state & 0x0001F800) << 15) |
		((state & 0x00001F80) << 13) |
		((state & 0x000001F8) << 11) |
		((state & 0x0000001F) << 9) |
		((state & 0x80000000) >> 23)

	k0 := byte((t1>>24)&0xFF) ^ key[0]
	k1 := byte((t1>>16)&0xFF) ^ key[1]
	k2 := byte((t1>>8)&0xFF) ^ key[2]
	k3 := byte((t2>>24)&0xFF) ^ key[3]
	k4 := byte((t2>>16)&0xFF) ^ key[4]
	k5 := byte((t2>>8)&0xFF) ^ key[5]

	s := (uint32(qrcSBox[0][qrcSBoxBit(k0>>2)]) << 28) |
		(uint32(qrcSBox[1][qrcSBoxBit(((k0&0x03)<<4)|(k1>>4))]) << 24) |
		(uint32(qrcSBox[2][qrcSBoxBit(((k1&0x0F)<<2)|(k2>>6))]) << 20) |
		(uint32(qrcSBox[3][qrcSBoxBit(k2&0x3F)]) << 16) |
		(uint32(qrcSBox[4][qrcSBoxBit(k3>>2)]) << 12) |
		(uint32(qrcSBox[5][qrcSBoxBit(((k3&0x03)<<4)|(k4>>4))]) << 8) |
		(uint32(qrcSBox[6][qrcSBoxBit(((k4&0x0F)<<2)|(k5>>6))]) << 4) |
		uint32(qrcSBox[7][qrcSBoxBit(k5&0x3F)])

	return ((s>>16)&1)<<31 |
		((s>>25)&1)<<30 |
		((s>>12)&1)<<29 |
		((s>>11)&1)<<28 |
		((s>>3)&1)<<27 |
		((s>>20)&1)<<26 |
		((s>>4)&1)<<25 |
		((s>>15)&1)<<24 |
		((s>>31)&1)<<23 |
		((s>>17)&1)<<22 |
		((s>>9)&1)<<21 |
		((s>>6)&1)<<20 |
		((s>>27)&1)<<19 |
		((s>>14)&1)<<18 |
		((s>>1)&1)<<17 |
		((s>>22)&1)<<16 |
		((s>>30)&1)<<15 |
		((s>>24)&1)<<14 |
		((s>>8)&1)<<13 |
		((s>>18)&1)<<12 |
		((s>>0)&1)<<11 |
		((s>>5)&1)<<10 |
		((s>>29)&1)<<9 |
		((s>>23)&1)<<8 |
		((s>>13)&1)<<7 |
		((s>>19)&1)<<6 |
		((s>>2)&1)<<5 |
		((s>>26)&1)<<4 |
		((s>>10)&1)<<3 |
		((s>>21)&1)<<2 |
		((s>>28)&1)<<1 |
		((s >> 7) & 1)
}

func qrcDESBlock(in [8]byte, key *[16][6]byte) [8]byte {
	s0, s1 := qrcInitialPermutation(in)
	for idx := range 15 {
		prev := s1
		s1 = qrcFeistel(s1, key[idx]) ^ s0
		s0 = prev
	}
	s0 = qrcFeistel(s1, key[15]) ^ s0
	return qrcInversePermutation(s0, s1)
}

func qrcKeySchedule(key []byte, decrypt bool) [16][6]byte {
	var schedule [16][6]byte
	shifts := [16]uint{1, 1, 2, 2, 2, 2, 2, 2, 1, 2, 2, 2, 2, 2, 2, 1}
	permC := [28]uint{
		56, 48, 40, 32, 24, 16, 8, 0, 57, 49, 41, 33, 25, 17,
		9, 1, 58, 50, 42, 34, 26, 18, 10, 2, 59, 51, 43, 35,
	}
	permD := [28]uint{
		62, 54, 46, 38, 30, 22, 14, 6, 61, 53, 45, 37, 29, 21,
		13, 5, 60, 52, 44, 36, 28, 20, 12, 4, 27, 19, 11, 3,
	}
	comp := [48]uint{
		13, 16, 10, 23, 0, 4, 2, 27, 14, 5, 20, 9, 22, 18, 11, 3,
		25, 7, 15, 6, 26, 19, 12, 1, 40, 51, 30, 36, 46, 54, 29, 39,
		50, 44, 32, 47, 43, 48, 38, 55, 33, 52, 45, 41, 49, 35, 28, 31,
	}

	v0 := binary.LittleEndian.Uint32(key[0:4])
	v1 := binary.LittleEndian.Uint32(key[4:8])

	var c, d uint32
	for i, b := range permC {
		var bit uint32
		if b < 32 {
			bit = (v0 >> (31 - b)) & 1
		} else {
			bit = (v1 >> (63 - b)) & 1
		}
		c |= bit << (31 - uint(i))
	}
	for i, b := range permD {
		var bit uint32
		if b < 32 {
			bit = (v0 >> (31 - b)) & 1
		} else {
			bit = (v1 >> (63 - b)) & 1
		}
		d |= bit << (31 - uint(i))
	}

	for i := range 16 {
		sh := shifts[i]
		c = ((c << sh) | (c >> (28 - sh))) & 0xFFFFFFF0
		d = ((d << sh) | (d >> (28 - sh))) & 0xFFFFFFF0

		togen := i
		if decrypt {
			togen = 15 - i
		}
		for j := range 24 {
			bit := (c >> (31 - comp[j])) & 1
			schedule[togen][j/8] |= byte(bit << (7 - uint(j%8)))
		}
		for j := 24; j < 48; j++ {
			// QQ Music's custom QRC DES uses a -27 offset (instead of standard -28).
			bit := (d >> (31 - (comp[j] - 27))) & 1
			schedule[togen][j/8] |= byte(bit << (7 - uint(j%8)))
		}
	}
	return schedule
}

func qrcTripleDESKeySetup(key []byte, decrypt bool) [3][16][6]byte {
	if decrypt {
		return [3][16][6]byte{
			qrcKeySchedule(key[16:24], true),
			qrcKeySchedule(key[8:16], false),
			qrcKeySchedule(key[0:8], true),
		}
	}
	return [3][16][6]byte{
		qrcKeySchedule(key[0:8], false),
		qrcKeySchedule(key[8:16], true),
		qrcKeySchedule(key[16:24], false),
	}
}

func qrcTripleDESBlock(in [8]byte, sched *[3][16][6]byte) [8]byte {
	b := in
	for i := range 3 {
		b = qrcDESBlock(b, &sched[i])
	}
	return b
}

// decryptQRC hex-decodes, decrypts with QQ Music's custom 3DES, and
// zlib-decompresses a QRC lyric payload.
func decryptQRC(hexData string) (string, error) {
	hexData = strings.TrimSpace(hexData)
	if hexData == "" {
		return "", nil
	}
	raw, err := hex.DecodeString(hexData)
	if err != nil {
		return "", fmt.Errorf("qrc hex: %w", err)
	}
	if len(raw) < 8 || len(raw)%8 != 0 {
		return "", errors.New("qrc ciphertext length must be a non-empty multiple of 8")
	}
	plain := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 8 {
		var blk [8]byte
		copy(blk[:], raw[i:i+8])
		out := qrcTripleDESBlock(blk, &qrcDecryptSchedule)
		copy(plain[i:i+8], out[:])
	}
	zr, err := zlib.NewReader(bytes.NewReader(plain))
	if err != nil {
		return "", fmt.Errorf("qrc zlib: %w", err)
	}
	defer zr.Close()
	inflated, err := io.ReadAll(io.LimitReader(zr, 4<<20))
	if err != nil {
		return "", fmt.Errorf("qrc inflate: %w", err)
	}
	return strings.TrimPrefix(string(inflated), "\ufeff"), nil
}
