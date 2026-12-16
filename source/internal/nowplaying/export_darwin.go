//go:build darwin

package nowplaying

/*
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"log"
)

//export ynpEmitGo
func ynpEmitGo(cmd *C.char, pos C.double) {
	mu.Lock()
	emit := emitFn
	mu.Unlock()
	if emit == nil {
		return
	}
	command := C.GoString(cmd)
	log.Printf("nowplaying: remote event %q pos=%.2f", command, float64(pos))
	if command == "seek" {
		command = fmt.Sprintf("seek %.3f", float64(pos))
	}
	emit(command)
}
