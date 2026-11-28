//go:build !lib

package main

import (
	"fmt"
	"os"
	"strconv"
)

func main() {
	port := 8765
	if v := os.Getenv("DSH_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			port = n
		}
	}
	if err := serve(port); err != nil {
		fmt.Println("serve error:", err)
	}
}
