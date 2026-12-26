// Package memory provides a pool of buffers.
package memory

import (
	"bytes"
	"sync"
)

var (
	// _pool holds the buffers that are not in use.
	_pool sync.Pool
)

// init creates the pool.
func init() {
	_pool = sync.Pool{
		New: func() any {
			return bytes.NewBuffer([]byte{})
		},
	}
}

// Alloc returns an empty buffer from the pool with room for at least size
// bytes. Zero stands for any size.
func Alloc(size int) *bytes.Buffer {
	buffer := _pool.Get().(*bytes.Buffer)
	if size != 0 && buffer.Cap() < size {
		buffer.Grow(size)
	}
	return buffer
}

// Dealloc returns a buffer to the pool. Neither the buffer nor slices of its
// content can be used afterwards.
func Dealloc(buffer *bytes.Buffer) {
	buffer.Reset()
	_pool.Put(buffer)
}
