package server

import (
	"bytes"
	"sync"
)

type Bpool struct {
	pool sync.Pool
}

var bpool = Bpool{pool: sync.Pool{
	New: func() any {
		return &bytes.Buffer{}
	},
}}

// Get returns a buffer from the pool or creates a new one if
// the pool is empty.
func (p *Bpool) Get() *bytes.Buffer {
	b := p.pool.Get()
	return b.(*bytes.Buffer)
}

// Put returns a buffer into the pool.
func (p *Bpool) Put(b *bytes.Buffer) {
	b.Reset()
	p.pool.Put(b)
}
