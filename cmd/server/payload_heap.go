//go:build !goexperiment.arenas

package main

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

	chunks := make([][]byte, copies)
	for i := range chunks {
		chunk := make([]byte, len(src))
		copy(chunk, src)
		chunks[i] = chunk
	}

	out := make([]byte, len(src)*copies)
	offset := 0
	for _, chunk := range chunks {
		offset += copy(out[offset:], chunk)
	}
	return out
}
