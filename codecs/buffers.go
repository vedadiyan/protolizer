package codecs

import "sync"

// _buffers holds buffers for encoding.
var _buffers = sync.Pool{
	New: func() any {
		return new([]byte)
	},
}

// maxPooledSize is the capacity up to which a buffer is kept for later messages.
const maxPooledSize = 1 << 20

// release returns a copy of out, which was written to buffer, and keeps the buffer for
// later messages. If encoding has failed, it returns the error.
func release(buffer *[]byte, out []byte, err error) ([]byte, error) {
	var res []byte
	if err == nil {
		res = make([]byte, len(out))
		copy(res, out)
		if cap(out) <= maxPooledSize {
			*buffer = out
		}
	}
	_buffers.Put(buffer)
	return res, err
}
