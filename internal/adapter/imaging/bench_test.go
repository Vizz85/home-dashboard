package imaging

import (
	"bytes"
	"image/jpeg"
	"testing"
)

func BenchmarkProcess12MP(b *testing.B) {
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, sample(4000, 3000), &jpeg.Options{Quality: 90})
	p := New(Size{2560, 1600}, Size{400, 400}, berlin)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := p.Process(buf.Bytes()); err != nil {
			b.Fatal(err)
		}
	}
}
