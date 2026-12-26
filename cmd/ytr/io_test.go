package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/skarm/ytr"
)

func BenchmarkWriteJSON(b *testing.B) {
	for _, tc := range []struct {
		name  string
		count int
	}{{"single", 1}, {"page", 1024}, {"large", 16384}} {
		b.Run(tc.name, func(b *testing.B) {
			const row = `{"key": "SDK-1", "summary": "Some text with spaces", "version": 1}`
			const compact = `{"key":"SDK-1","summary":"Some text with spaces","version":1}`
			body := []byte("[\n" + strings.Repeat(row+",\n", tc.count-1) + row + "\n]")
			want := []byte("[" + strings.Repeat(compact+",", tc.count-1) + compact + "]\n")
			var out bytes.Buffer
			out.Grow(len(want))
			r := runner{stdout: &out}
			response := &ytr.Response{Body: body}
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				out.Reset()
				if err := r.writeJSON(response); err != nil {
					b.Fatal(err)
				}
			}
			if !bytes.Equal(out.Bytes(), want) {
				b.Fatal("unexpected JSON output")
			}
		})
	}
}
