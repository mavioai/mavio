package disc

import (
	"errors"
	"io"
	"io/fs"
	"sort"
	"time"
)

// ExtentReader presents a sequence of byte extents inside an underlying
// io.ReaderAt as a single contiguous, seekable read-only file. When rs is also
// provided, sequential Read calls use Seek+Read on rs so cached readers (such
// as rclone's block cache) activate their read-ahead window.
type ExtentReader struct {
	ra      io.ReaderAt
	rs      io.ReadSeeker
	rsPos   int64
	rsValid bool
	closer  io.Closer
	extents []Extent
	starts  []int64 // cumulative logical start offset of each extent
	size    int64
	pos     int64
	name    string
	modTime time.Time
}

// NewExtentReader creates an ExtentReader over extents of ra. If closer is
// non-nil, Close closes it.
func NewExtentReader(ra io.ReaderAt, closer io.Closer, extents []Extent, name string, modTime time.Time) *ExtentReader {
	starts := make([]int64, len(extents))
	var total int64
	for i, e := range extents {
		starts[i] = total
		total += e.Length
	}
	return &ExtentReader{
		ra:      ra,
		closer:  closer,
		extents: extents,
		starts:  starts,
		size:    total,
		name:    name,
		modTime: modTime,
	}
}

// WithReadSeeker attaches an underlying io.ReadSeeker used by sequential Read
// calls so that readers with read-ahead (such as rclone's block cache) can
// prefetch ahead of the current stream position.
func (r *ExtentReader) WithReadSeeker(rs io.ReadSeeker) *ExtentReader {
	r.rs = rs
	r.rsValid = false
	return r
}

// Size returns the total logical length in bytes.
func (r *ExtentReader) Size() int64 { return r.size }

// ReadAt implements io.ReaderAt.
func (r *ExtentReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("disc: negative offset")
	}
	if off >= r.size {
		return 0, io.EOF
	}
	if int64(len(p)) > r.size-off {
		p = p[:r.size-off]
	}
	total := 0
	for len(p) > 0 && off < r.size {
		idx := sort.Search(len(r.starts), func(i int) bool { return r.starts[i] > off }) - 1
		if idx < 0 || idx >= len(r.extents) {
			return total, io.EOF
		}
		ext := r.extents[idx]
		inExt := off - r.starts[idx]
		avail := ext.Length - inExt
		if avail <= 0 {
			return total, io.EOF
		}
		chunk := p
		if int64(len(chunk)) > avail {
			chunk = chunk[:avail]
		}
		n, err := r.ra.ReadAt(chunk, ext.Offset+inExt)
		total += n
		off += int64(n)
		p = p[n:]
		if err != nil {
			if errors.Is(err, io.EOF) && len(p) == 0 {
				return total, nil
			}
			return total, err
		}
		if n == 0 {
			return total, io.ErrUnexpectedEOF
		}
	}
	return total, nil
}

// Read implements io.Reader.
func (r *ExtentReader) Read(p []byte) (int, error) {
	if r.pos >= r.size {
		return 0, io.EOF
	}
	if r.rs == nil {
		n, err := r.ReadAt(p, r.pos)
		r.pos += int64(n)
		return n, err
	}
	if int64(len(p)) > r.size-r.pos {
		p = p[:r.size-r.pos]
	}
	idx := sort.Search(len(r.starts), func(i int) bool { return r.starts[i] > r.pos }) - 1
	if idx < 0 || idx >= len(r.extents) {
		return 0, io.EOF
	}
	ext := r.extents[idx]
	inExt := r.pos - r.starts[idx]
	avail := ext.Length - inExt
	if avail <= 0 {
		return 0, io.EOF
	}
	chunk := p
	if int64(len(chunk)) > avail {
		chunk = chunk[:avail]
	}
	target := ext.Offset + inExt
	if !r.rsValid || r.rsPos != target {
		if _, err := r.rs.Seek(target, io.SeekStart); err != nil {
			r.rsValid = false
			return 0, err
		}
		r.rsPos = target
		r.rsValid = true
	}
	n, err := r.rs.Read(chunk)
	r.pos += int64(n)
	r.rsPos += int64(n)
	if errors.Is(err, io.EOF) && r.pos < r.size {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

// Seek implements io.Seeker.
func (r *ExtentReader) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.pos + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return 0, errors.New("disc: invalid whence")
	}
	if next < 0 {
		return 0, errors.New("disc: negative seek position")
	}
	r.pos = next
	return next, nil
}

// Stat implements fs.File.
func (r *ExtentReader) Stat() (fs.FileInfo, error) {
	return extentFileInfo{name: r.name, size: r.size, modTime: r.modTime}, nil
}

// Close implements io.Closer.
func (r *ExtentReader) Close() error {
	if r.closer != nil {
		return r.closer.Close()
	}
	return nil
}

type extentFileInfo struct {
	name    string
	size    int64
	modTime time.Time
}

func (fi extentFileInfo) Name() string       { return fi.name }
func (fi extentFileInfo) Size() int64        { return fi.size }
func (fi extentFileInfo) Mode() fs.FileMode  { return 0o444 }
func (fi extentFileInfo) ModTime() time.Time { return fi.modTime }
func (fi extentFileInfo) IsDir() bool        { return false }
func (fi extentFileInfo) Sys() any           { return nil }
