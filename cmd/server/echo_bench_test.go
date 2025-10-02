package main

import (
	"bytes"
	"fmt"
	"testing"
)

var benchSink []byte

func BenchmarkMaterializeResponsePayload(b *testing.B) {
	sizes := []int{256, 1024, 4096}
	clones := []uint32{1, 8, 32}

	for _, size := range sizes {
		src := bytes.Repeat([]byte("a"), size)
		for _, clone := range clones {
			name := fmt.Sprintf("size=%d/clones=%d", size, clone)
			b.Run(name, func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(size) * int64(normalizeClones(clone)))
				for i := 0; i < b.N; i++ {
					benchSink = materializeResponsePayload(src, clone)
					if len(benchSink) == 0 && len(src) > 0 && clone > 0 {
						b.Fatal("unexpected empty payload")
					}
				}
			})
		}
	}
}
