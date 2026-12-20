package waa

import (
	"os"
	"testing"
)

func TestWAAHeapBytesFromEnv(t *testing.T) {
	const (
		defaultBytes uint32 = 1 << 30
		miB          uint32 = 1 << 20
	)

	cases := []struct {
		name  string
		unset bool
		value string
		want  uint32
	}{
		{name: "unset", unset: true, want: defaultBytes},
		{name: "empty", value: "", want: defaultBytes},
		{name: "whitespace", value: "   ", want: defaultBytes},
		{name: "valid_96", value: "96", want: 96 * miB},
		{name: "valid_with_spaces", value: " 128 ", want: 128 * miB},
		{name: "boundary_min_32", value: "32", want: 32 * miB},
		{name: "boundary_max_1024", value: "1024", want: 1024 * miB},
		{name: "clamp_low_8", value: "8", want: 32 * miB},
		{name: "clamp_low_1", value: "1", want: 32 * miB},
		{name: "clamp_high_4096", value: "4096", want: 1024 * miB},
		{name: "invalid_alpha", value: "abc", want: defaultBytes},
		{name: "invalid_negative", value: "-1", want: defaultBytes},
		{name: "invalid_zero", value: "0", want: defaultBytes},
		{name: "invalid_float", value: "64.5", want: defaultBytes},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.unset {
				// 先通过 t.Setenv 登记清理恢复逻辑，再真正取消环境变量
				t.Setenv("WAA_HEAP_MB", "")
				if err := os.Unsetenv("WAA_HEAP_MB"); err != nil {
					t.Fatalf("unset WAA_HEAP_MB: %v", err)
				}
			} else {
				t.Setenv("WAA_HEAP_MB", tc.value)
			}
			if got := waaHeapBytesFromEnv(); got != tc.want {
				t.Fatalf("WAA_HEAP_MB=%q (unset=%v): got %d bytes, want %d bytes", tc.value, tc.unset, got, tc.want)
			}
		})
	}
}
