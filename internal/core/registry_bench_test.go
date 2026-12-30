package core

import (
	"testing"
)

func BenchmarkInspectTextMixed(b *testing.B) {
	inputs := []string{
		"v",
		"vsc",
		"chrome",
		"json",
		`{"service":"launcher","port":8080,"ok":true}`,
		"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkFsaWNlIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
		"#4f7cff",
		"rgba(79, 124, 255, 0.95)",
		"550e8400-e29b-41d4-a716-446655440000",
		"1735488000",
		"https://github.com/scriptk1d/myL4uncher/releases",
		"SGVsbG8gV29ybGQgZnJvbSBteUw0dW5jaGVyIQ==",
		"(1024 * 64) + 0xFF",
		"1536 mib to gib",
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, s := range inputs {
			_ = InspectText(s)
		}
	}
}
