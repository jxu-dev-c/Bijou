//go:build !windows

package main

import "fmt"

func main() {
	fmt.Println("bijou-hevc-diag requires Windows x64 (amd64).")
}
