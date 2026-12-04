package acquire

import (
	"bytes"
	"errors"
	"fmt"
	"path"
	"strconv"
)

// TorrentFile is a file of a torrent, as its torrent file lists it.
type TorrentFile struct {
	// Index is the file's position in the torrent's file list, by which
	// download clients select it.
	Index int
	// Path is slash-separated, under the torrent's name for a torrent of
	// several files.
	Path string
	Size int64
}

// errTorrent is the error of a torrent file that does not decode.
var errTorrent = errors.New("not a torrent file")

// TorrentFiles reads the file list of a BitTorrent v1 torrent file (BEP 3):
// a single file's name and length, or the files of info.files under
// info.name. Padding files (BEP 47) are left out, keeping the indexes of
// the others.
func TorrentFiles(data []byte) ([]TorrentFile, error) {
	d := &bdecoder{data: data}
	v, err := d.value(0)
	if err != nil {
		return nil, err
	}
	root, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: the root is not a dictionary", errTorrent)
	}
	info, ok := root["info"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: no info dictionary", errTorrent)
	}
	name := utf8Field(info, "name")
	files, ok := info["files"].([]any)
	if !ok {
		length, ok := info["length"].(int64)
		if !ok || name == "" {
			return nil, fmt.Errorf("%w: neither files nor a length", errTorrent)
		}
		return []TorrentFile{{Path: name, Size: length}}, nil
	}
	out := make([]TorrentFile, 0, len(files))
	for i, f := range files {
		fd, ok := f.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: file %d is not a dictionary", errTorrent, i)
		}
		if attr, _ := fd["attr"].([]byte); bytes.ContainsRune(attr, 'p') {
			continue
		}
		parts, _ := fd["path.utf-8"].([]any)
		if len(parts) == 0 {
			parts, _ = fd["path"].([]any)
		}
		elems := []string{name}
		for _, p := range parts {
			b, ok := p.([]byte)
			if !ok {
				return nil, fmt.Errorf("%w: file %d has a path that is not a string", errTorrent, i)
			}
			elems = append(elems, string(b))
		}
		if len(elems) == 1 {
			return nil, fmt.Errorf("%w: file %d has no path", errTorrent, i)
		}
		length, _ := fd["length"].(int64)
		out = append(out, TorrentFile{Index: i, Path: path.Join(elems...), Size: length})
	}
	return out, nil
}

func utf8Field(d map[string]any, key string) string {
	if b, ok := d[key+".utf-8"].([]byte); ok {
		return string(b)
	}
	b, _ := d[key].([]byte)
	return string(b)
}

// bdecoder decodes bencoding: integers as int64, strings as []byte, lists
// as []any and dictionaries as map[string]any.
type bdecoder struct {
	data []byte
	pos  int
}

// maxDepth bounds the nesting of lists and dictionaries.
const maxDepth = 64

func (d *bdecoder) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, fmt.Errorf("%w: nested too deep", errTorrent)
	}
	if d.pos >= len(d.data) {
		return nil, fmt.Errorf("%w: unexpected end", errTorrent)
	}
	switch c := d.data[d.pos]; {
	case c == 'i':
		end := bytes.IndexByte(d.data[d.pos:], 'e')
		if end < 0 {
			return nil, fmt.Errorf("%w: unterminated integer", errTorrent)
		}
		n, err := strconv.ParseInt(string(d.data[d.pos+1:d.pos+end]), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errTorrent, err)
		}
		d.pos += end + 1
		return n, nil
	case c == 'l':
		d.pos++
		var out []any
		for d.pos < len(d.data) && d.data[d.pos] != 'e' {
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		if d.pos >= len(d.data) {
			return nil, fmt.Errorf("%w: unterminated list", errTorrent)
		}
		d.pos++
		return out, nil
	case c == 'd':
		d.pos++
		out := map[string]any{}
		for d.pos < len(d.data) && d.data[d.pos] != 'e' {
			k, err := d.str()
			if err != nil {
				return nil, err
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			out[string(k)] = v
		}
		if d.pos >= len(d.data) {
			return nil, fmt.Errorf("%w: unterminated dictionary", errTorrent)
		}
		d.pos++
		return out, nil
	case c >= '0' && c <= '9':
		return d.str()
	default:
		return nil, fmt.Errorf("%w: unexpected %q at %d", errTorrent, c, d.pos)
	}
}

func (d *bdecoder) str() ([]byte, error) {
	colon := bytes.IndexByte(d.data[d.pos:], ':')
	if colon < 0 {
		return nil, fmt.Errorf("%w: a string without a length", errTorrent)
	}
	n, err := strconv.Atoi(string(d.data[d.pos : d.pos+colon]))
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%w: a string's length at %d", errTorrent, d.pos)
	}
	start := d.pos + colon + 1
	if n > len(d.data)-start {
		return nil, fmt.Errorf("%w: a string past the end", errTorrent)
	}
	d.pos = start + n
	return d.data[start:d.pos], nil
}
