//go:build goexperiment.arenas

package main

import (
	"arena"
	"runtime"
)

func materializeResponsePayload(src []byte, clones uint32) []byte {
	copies := normalizeClones(clones)
	if len(src) == 0 {
		return nil
	}
	if copies == 1 {
		dst := make([]byte, len(src))
		copy(dst, src)
		return dst
	}

	a := arena.NewArena()
	defer a.Free()

	chunks := arena.MakeSlice[[]byte](a, copies, copies)
	for i := 0; i < copies; i++ {
		chunk := arena.MakeSlice[byte](a, len(src), len(src))
		copy(chunk, src)
		chunks[i] = chunk
	}

	out := make([]byte, len(src)*copies)
	offset := 0
	for _, chunk := range chunks {
		offset += copy(out[offset:], chunk)
	}
	runtime.KeepAlive(chunks)
	return out
}
