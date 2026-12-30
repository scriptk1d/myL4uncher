package cryptolab

import (
	"bytes"
	"context"
	"testing"
)

func BenchmarkBakeMultiStepPipeline64KB(b *testing.B) {
	payload := bytes.Repeat([]byte(`{"user":"alice","roles":["admin","ops"],"token":"0123456789abcdef"}`+"\n"), 950)
	steps := []RecipeStep{
		{ID: "s1", OpID: "gzip_compress"},
		{ID: "s2", OpID: "to_base64"},
		{ID: "s3", OpID: "from_base64"},
		{ID: "s4", OpID: "gzip_decompress"},
		{ID: "s5", OpID: "hash_digest"},
	}
	ctx := context.Background()
	if res, err := Bake(ctx, payload, steps); err != nil || len(res.Output) == 0 {
		b.Fatalf("Bake sanity check failed: %v", err)
	}
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := Bake(ctx, payload, steps)
		if err != nil || len(res.Output) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkDetectMagic(b *testing.B) {
	samples := [][]byte{
		[]byte("SGVsbG8sIHdvcmxkISBUaGlzIGlzIGEgdGVzdCBwYXlsb2FkIGZvciBtYWdpYyBkZXRlY3Rpb24u"),
		[]byte("48656c6c6f20776f726c642066726f6d20686578207061796c6f6164"),
		[]byte("eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"),
		[]byte("https%3A%2F%2Fexample.com%2Fapi%2Fv1%3Fquery%3Dhello%2Bworld"),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = DetectMagic(samples[i%len(samples)])
	}
}
