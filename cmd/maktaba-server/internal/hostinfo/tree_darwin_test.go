package hostinfo

import "testing"

func TestParseFootprint(t *testing.T) {
	one := "=====\npostgres [2783]: 64-bit    Footprint: 1997537280 B (16384 bytes per page)\n=====\n"
	if n := parseFootprint(one); n != 1997537280 {
		t.Fatal(n)
	}
	if n := parseFootprint(one + one + "Summary Footprint: 2100000000 B\n"); n != 2100000000 {
		t.Fatal(n)
	}
	if n := parseFootprint(one + one); n != 0 {
		t.Fatalf("two processes with no summary: %d", n)
	}
}
