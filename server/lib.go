//go:build lib

package main

/*
#include <stdlib.h>
*/
import "C"

func main() {}

//export StartDSH
func StartDSH(port C.int) C.int {
	go func() {
		p := int(port)
		if p <= 0 {
			p = 8765
		}
		if err := serve(p); err != nil {
			logf("serve error: %v", err)
		}
	}()
	return 0
}
