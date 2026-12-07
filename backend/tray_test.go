package main

import (
	"testing"
	"unsafe"
)

func TestTrayWin32StructSizesAndEmbeddedIcon(t *testing.T) {
	if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
		t.Fatalf("unexpected notifyIconDataW size: got %d, want 976", got)
	}
	if got := unsafe.Sizeof(wndClassExW{}); got != 80 {
		t.Fatalf("unexpected wndClassExW size: got %d, want 80", got)
	}
	if got := unsafe.Sizeof(winMsg{}); got != 48 {
		t.Fatalf("unexpected winMsg size: got %d, want 48", got)
	}
	for _, sz := range []int{16, 20, 24, 32, 48} {
		hIcon := loadIconFromEmbeddedICO(sz)
		if hIcon == 0 {
			t.Fatalf("loadIconFromEmbeddedICO(%d) returned 0", sz)
		}
	}
}
